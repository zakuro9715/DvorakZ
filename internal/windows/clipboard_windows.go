//go:build windows

package windows

import (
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

	excludeFromMonitorsFormat = "ExcludeClipboardContentFromMonitorProcessing"
	includeInHistoryFormat    = "CanIncludeInClipboardHistory"
	uploadToCloudFormat       = "CanUploadToCloudClipboard"
)

var (
	procOpenClipboard              procedure = user32.NewProc("OpenClipboard")
	procCloseClipboard             procedure = user32.NewProc("CloseClipboard")
	procEmptyClipboard             procedure = user32.NewProc("EmptyClipboard")
	procIsClipboardFormatAvailable procedure = user32.NewProc("IsClipboardFormatAvailable")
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

type clipboardItem struct {
	format uintptr
	hMem   uintptr
}

type winClipboard struct {
	logOptions logging.Options
}

// Write marks private text before publishing it, so the text never appears without the mark.
func (c *winClipboard) Write(content keyboard.ClipboardContent) error {
	var items []clipboardItem
	defer func() {
		// The system owns the memory of published items.
		for _, item := range items {
			freeGlobal(item.hMem)
		}
	}()
	add := func(format uintptr, units []uint16) error {
		hMem, err := newGlobal(units)
		if err == nil {
			items = append(items, clipboardItem{format: format, hMem: hMem})
		}
		return err
	}
	if content.Private {
		format, err := registerClipboardFormat(excludeFromMonitorsFormat)
		if err != nil {
			return err
		}
		if err := add(format, []uint16{1, 0}); err != nil {
			return err
		}
	}
	if err := add(cfUnicodeText, append(utf16.Encode([]rune(content.Text)), 0)); err != nil {
		return err
	}

	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()

	ok, _, emptyErr := syscall.SyscallN(procEmptyClipboard.Addr())
	if ok == 0 {
		return fmt.Errorf("empty clipboard: %w", emptyErr)
	}
	for len(items) > 0 {
		handle, _, setErr := syscall.SyscallN(procSetClipboardData.Addr(), items[0].format, items[0].hMem)
		if handle == 0 {
			return fmt.Errorf("set clipboard data: %w", setErr)
		}
		items = items[1:]
	}
	debugf(c.logOptions.Output, "clipboard write (%d bytes)", len(content.Text))
	return nil
}

func (c *winClipboard) Clear() error {
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()

	ok, _, err := syscall.SyscallN(procEmptyClipboard.Addr())
	if ok == 0 {
		return fmt.Errorf("empty clipboard: %w", err)
	}
	debugf(c.logOptions.Output, "clipboard clear")
	return nil
}

func (c *winClipboard) Read() (keyboard.ClipboardContent, error) {
	if err := openClipboard(); err != nil {
		return keyboard.ClipboardContent{}, err
	}
	defer closeClipboard()

	if !hasClipboardFormat(cfUnicodeText) {
		count, _, _ := syscall.SyscallN(procCountClipboardFormats.Addr())
		if count == 0 {
			return keyboard.ClipboardContent{}, nil
		}
		return keyboard.ClipboardContent{Format: keyboard.ClipboardOther}, nil
	}
	units, err := readClipboardData(cfUnicodeText)
	if err != nil {
		return keyboard.ClipboardContent{}, err
	}
	private, err := isClipboardPrivate()
	if err != nil {
		return keyboard.ClipboardContent{}, err
	}
	if nul := slices.Index(units, 0); nul >= 0 {
		units = units[:nul]
	}
	text := string(utf16.Decode(units))
	debugf(c.logOptions.Output, "clipboard read (%d bytes)", len(text))
	return keyboard.ClipboardContent{Format: keyboard.ClipboardText, Text: text, Private: private}, nil
}

// isClipboardPrivate reports whether the owner excluded the content from history or cloud sync.
func isClipboardPrivate() (bool, error) {
	format, err := registerClipboardFormat(excludeFromMonitorsFormat)
	if err != nil {
		return false, err
	}
	if hasClipboardFormat(format) {
		return true, nil
	}
	for _, name := range []string{includeInHistoryFormat, uploadToCloudFormat} {
		format, err := registerClipboardFormat(name)
		if err != nil {
			return false, err
		}
		if !hasClipboardFormat(format) {
			continue
		}
		// These formats hold a DWORD, and zero means exclusion.
		units, err := readClipboardData(format)
		if err != nil {
			return false, err
		}
		if len(units) < 2 || units[0] == 0 && units[1] == 0 {
			return true, nil
		}
	}
	return false, nil
}

func registerClipboardFormat(name string) (uintptr, error) {
	units := append(utf16.Encode([]rune(name)), 0)
	format, _, err := syscall.SyscallN(procRegisterClipboardFormatW.Addr(), uintptr(unsafe.Pointer(&units[0])))
	if format == 0 {
		return 0, fmt.Errorf("register clipboard format %s: %w", name, err)
	}
	return format, nil
}

func hasClipboardFormat(format uintptr) bool {
	available, _, _ := syscall.SyscallN(procIsClipboardFormatAvailable.Addr(), format)
	return available != 0
}

func readClipboardData(format uintptr) ([]uint16, error) {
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

	units := make([]uint16, size/2)
	if len(units) > 0 {
		_, _, _ = syscall.SyscallN(procRtlMoveMemory.Addr(), uintptr(unsafe.Pointer(&units[0])), ptr, uintptr(len(units))*2)
	}
	return units, nil
}

func newGlobal(units []uint16) (uintptr, error) {
	byteLen := uintptr(len(units)) * 2
	hMem, _, allocErr := syscall.SyscallN(procGlobalAlloc.Addr(), gmemMoveable, byteLen)
	if hMem == 0 {
		return 0, fmt.Errorf("allocate clipboard memory: %w", allocErr)
	}
	ptr, _, lockErr := syscall.SyscallN(procGlobalLock.Addr(), hMem)
	if ptr == 0 {
		freeGlobal(hMem)
		return 0, fmt.Errorf("lock clipboard memory: %w", lockErr)
	}
	_, _, _ = syscall.SyscallN(procRtlMoveMemory.Addr(), ptr, uintptr(unsafe.Pointer(&units[0])), byteLen)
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
