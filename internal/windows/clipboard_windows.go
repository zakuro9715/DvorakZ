//go:build windows

package windows

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

const (
	cfUnicodeText        = 13
	gmemMoveable         = 0x0002
	clipboardOpenRetries = 100
	clipboardRetryDelay  = 5 * time.Millisecond

	cfLocale = 16

	// Owner-managed and GDI handles, which are not global memory.
	cfBitmap          = 2
	cfMetafilePict    = 3
	cfPalette         = 9
	cfEnhMetafile     = 14
	cfOwnerDisplay    = 0x0080
	cfDspBitmap       = 0x0082
	cfDspMetafilePict = 0x0083
	cfDspEnhMetafile  = 0x008E
	cfPrivateFirst    = 0x0200
	cfGdiObjLast      = 0x03FF
)

var (
	// privacyFormats exclude content from clipboard history or cloud sync.
	privacyFormats = []string{
		"ExcludeClipboardContentFromMonitorProcessing",
		"CanIncludeInClipboardHistory",
		"CanUploadToCloudClipboard",
	}
	// oleFormats refer to a live object of the owner and are stale after a restore.
	oleFormats = []string{"DataObject", "Ole Private Data"}
	// descriptorFormats only describe the data of other formats.
	descriptorFormats = []string{"FileGroupDescriptorW", "FileGroupDescriptor", "Preferred DropEffect"}
)

var (
	procOpenClipboard              procedure = user32.NewProc("OpenClipboard")
	procCloseClipboard             procedure = user32.NewProc("CloseClipboard")
	procEmptyClipboard             procedure = user32.NewProc("EmptyClipboard")
	procGetClipboardSequenceNumber procedure = user32.NewProc("GetClipboardSequenceNumber")
	procEnumClipboardFormats       procedure = user32.NewProc("EnumClipboardFormats")
	procCountClipboardFormats      procedure = user32.NewProc("CountClipboardFormats")
	procRegisterClipboardFormatW   procedure = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardData           procedure = user32.NewProc("GetClipboardData")
	procSetClipboardData           procedure = user32.NewProc("SetClipboardData")

	procGlobalAlloc   procedure = kernel32.NewProc("GlobalAlloc")
	procGlobalFree    procedure = kernel32.NewProc("GlobalFree")
	procGlobalLock    procedure = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  procedure = kernel32.NewProc("GlobalUnlock")
	procGlobalSize    procedure = kernel32.NewProc("GlobalSize")
	procRtlMoveMemory procedure = kernel32.NewProc("RtlMoveMemory")

	clipboardSleep = time.Sleep
)

type winClipboard struct {
	logOptions logging.Options
}

func (c *winClipboard) EncodeText(text string) []keyboard.ClipboardItem {
	units := append(utf16.Encode([]rune(text)), 0)
	data := make([]byte, 0, len(units)*2)
	for _, unit := range units {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return []keyboard.ClipboardItem{{Format: cfUnicodeText, Data: data}}
}

func (c *winClipboard) Sequence() uint32 {
	sequence, _, _ := syscall.SyscallN(procGetClipboardSequenceNumber.Addr())
	return uint32(sequence)
}

func (c *winClipboard) Write(items []keyboard.ClipboardItem) error {
	// Allocate everything first, so that a failure keeps the current content.
	handles := make([]uintptr, 0, len(items))
	defer func() {
		// The system owns the memory of published items.
		for _, hMem := range handles {
			freeGlobal(hMem)
		}
	}()
	size := 0
	for _, item := range items {
		hMem, err := newGlobal(item.Data)
		if err != nil {
			return err
		}
		handles = append(handles, hMem)
		size += len(item.Data)
	}

	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()

	if err := emptyClipboard(); err != nil {
		return err
	}
	for _, item := range items {
		handle, _, setErr := syscall.SyscallN(procSetClipboardData.Addr(), uintptr(item.Format), handles[0])
		if handle == 0 {
			// Do not publish partial content, which could lack its privacy formats.
			return errors.Join(keyboard.ErrClipboardCleared, fmt.Errorf("set clipboard data: %w", setErr), emptyClipboard())
		}
		handles = handles[1:]
	}
	debugf(c.logOptions.Output, "clipboard write (%d formats, %d bytes)", len(items), size)
	return nil
}

func (c *winClipboard) Clear() error {
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()

	if err := emptyClipboard(); err != nil {
		return err
	}
	debugf(c.logOptions.Output, "clipboard clear")
	return nil
}

// Read copies every format stored in global memory. Windows synthesizes such formats for
// bitmaps, so images are covered. Formats that the owner fails to provide are skipped.
func (c *winClipboard) Read() ([]keyboard.ClipboardItem, error) {
	privacy, err := registerClipboardFormats(privacyFormats)
	if err != nil {
		return nil, err
	}
	ole, err := registerClipboardFormats(oleFormats)
	if err != nil {
		return nil, err
	}
	descriptors, err := registerClipboardFormats(descriptorFormats)
	if err != nil {
		return nil, err
	}
	descriptors = append(descriptors, cfLocale)
	if err := openClipboard(); err != nil {
		return nil, err
	}
	defer closeClipboard()

	var items []keyboard.ClipboardItem
	var skipped error
	size := 0
	hasContent := false
	format := uintptr(0)
	for {
		format, _, _ = syscall.SyscallN(procEnumClipboardFormats.Addr(), format)
		if format == 0 {
			break
		}
		if !isGlobalMemoryFormat(format) || slices.Contains(ole, format) {
			continue
		}
		data, err := readClipboardData(format)
		isPrivacy := slices.Contains(privacy, format)
		if err != nil && !isPrivacy {
			skipped = err
			continue
		}
		if err != nil {
			// A privacy format may have no data. A zero DWORD means exclusion.
			data = make([]byte, 4)
		}
		hasContent = hasContent || !isPrivacy && !slices.Contains(descriptors, format)
		items = append(items, keyboard.ClipboardItem{Format: uint32(format), Data: data})
		size += len(data)
	}
	if !hasContent {
		if count, _, _ := syscall.SyscallN(procCountClipboardFormats.Addr()); count == 0 {
			return nil, nil
		}
		// Fail instead of saving nothing, so that a macro does not overwrite the content.
		return nil, errors.Join(errors.New("clipboard has no restorable format"), skipped)
	}
	debugf(c.logOptions.Output, "clipboard read (%d formats, %d bytes)", len(items), size)
	return items, nil
}

func isGlobalMemoryFormat(format uintptr) bool {
	switch format {
	case cfBitmap, cfMetafilePict, cfPalette, cfEnhMetafile, cfOwnerDisplay, cfDspBitmap, cfDspMetafilePict, cfDspEnhMetafile:
		return false
	}
	return format < cfPrivateFirst || format > cfGdiObjLast
}

func registerClipboardFormats(names []string) ([]uintptr, error) {
	formats := make([]uintptr, len(names))
	for i, name := range names {
		units := append(utf16.Encode([]rune(name)), 0)
		format, _, err := syscall.SyscallN(procRegisterClipboardFormatW.Addr(), uintptr(unsafe.Pointer(&units[0])))
		if format == 0 {
			return nil, fmt.Errorf("register clipboard format %s: %w", name, err)
		}
		formats[i] = format
	}
	return formats, nil
}

func emptyClipboard() error {
	ok, _, err := syscall.SyscallN(procEmptyClipboard.Addr())
	if ok == 0 {
		return fmt.Errorf("empty clipboard: %w", err)
	}
	return nil
}

func readClipboardData(format uintptr) ([]byte, error) {
	hMem, _, getErr := syscall.SyscallN(procGetClipboardData.Addr(), format)
	if hMem == 0 {
		return nil, fmt.Errorf("get clipboard data: %w", getErr)
	}
	size, _, sizeErr := syscall.SyscallN(procGlobalSize.Addr(), hMem)
	if size == 0 {
		return nil, fmt.Errorf("get clipboard size: %w", sizeErr)
	}
	ptr, _, lockErr := syscall.SyscallN(procGlobalLock.Addr(), hMem)
	if ptr == 0 {
		return nil, fmt.Errorf("lock clipboard data: %w", lockErr)
	}
	defer func() {
		_, _, _ = syscall.SyscallN(procGlobalUnlock.Addr(), hMem)
	}()

	data := make([]byte, size)
	_, _, _ = syscall.SyscallN(procRtlMoveMemory.Addr(), uintptr(unsafe.Pointer(&data[0])), ptr, size)
	return data, nil
}

func newGlobal(data []byte) (uintptr, error) {
	size := uintptr(len(data))
	hMem, _, allocErr := syscall.SyscallN(procGlobalAlloc.Addr(), gmemMoveable, size)
	if hMem == 0 {
		return 0, fmt.Errorf("allocate clipboard memory: %w", allocErr)
	}
	ptr, _, lockErr := syscall.SyscallN(procGlobalLock.Addr(), hMem)
	if ptr == 0 {
		freeGlobal(hMem)
		return 0, fmt.Errorf("lock clipboard memory: %w", lockErr)
	}
	_, _, _ = syscall.SyscallN(procRtlMoveMemory.Addr(), ptr, uintptr(unsafe.Pointer(&data[0])), size)
	_, _, _ = syscall.SyscallN(procGlobalUnlock.Addr(), hMem)
	return hMem, nil
}

func openClipboard() error {
	var err error
	for attempt := range clipboardOpenRetries {
		var ok uintptr
		ok, _, err = syscall.SyscallN(procOpenClipboard.Addr(), 0)
		if ok != 0 {
			return nil
		}
		if attempt+1 < clipboardOpenRetries {
			clipboardSleep(clipboardRetryDelay)
		}
	}
	return fmt.Errorf("open clipboard: %w", err)
}

func closeClipboard() {
	_, _, _ = syscall.SyscallN(procCloseClipboard.Addr())
}

func freeGlobal(hMem uintptr) {
	_, _, _ = syscall.SyscallN(procGlobalFree.Addr(), hMem)
}
