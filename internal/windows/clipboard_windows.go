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
)

const (
	cfUnicodeText        = 13
	gmemMoveable         = 0x0002
	clipboardOpenRetries = 5
	clipboardRetryDelay  = 5 * time.Millisecond
)

var (
	procOpenClipboard              procedure = user32.NewProc("OpenClipboard")
	procCloseClipboard             procedure = user32.NewProc("CloseClipboard")
	procEmptyClipboard             procedure = user32.NewProc("EmptyClipboard")
	procIsClipboardFormatAvailable procedure = user32.NewProc("IsClipboardFormatAvailable")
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

func (c *winClipboard) WriteText(text string) error {
	units := append(utf16.Encode([]rune(text)), 0)
	byteLen := uintptr(len(units)) * 2
	hMem, _, allocErr := syscall.SyscallN(procGlobalAlloc.Addr(), gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("allocate clipboard memory: %w", allocErr)
	}
	ptr, _, lockErr := syscall.SyscallN(procGlobalLock.Addr(), hMem)
	if ptr == 0 {
		freeGlobal(hMem)
		return fmt.Errorf("lock clipboard memory: %w", lockErr)
	}
	_, _, _ = syscall.SyscallN(procRtlMoveMemory.Addr(), ptr, uintptr(unsafe.Pointer(&units[0])), byteLen)
	_, _, _ = syscall.SyscallN(procGlobalUnlock.Addr(), hMem)

	if err := openClipboard(); err != nil {
		freeGlobal(hMem)
		return err
	}
	defer closeClipboard()

	ok, _, emptyErr := syscall.SyscallN(procEmptyClipboard.Addr())
	if ok == 0 {
		freeGlobal(hMem)
		return fmt.Errorf("empty clipboard: %w", emptyErr)
	}
	handle, _, setErr := syscall.SyscallN(procSetClipboardData.Addr(), cfUnicodeText, hMem)
	if handle == 0 {
		freeGlobal(hMem)
		return fmt.Errorf("set clipboard data: %w", setErr)
	}
	debugf(c.logOptions.Output, "clipboard write (%d bytes)", len(text))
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

func (c *winClipboard) ReadText() (string, bool, error) {
	if err := openClipboard(); err != nil {
		return "", false, err
	}
	defer closeClipboard()

	avail, _, _ := syscall.SyscallN(procIsClipboardFormatAvailable.Addr(), cfUnicodeText)
	if avail == 0 {
		return "", false, nil
	}
	hMem, _, getErr := syscall.SyscallN(procGetClipboardData.Addr(), cfUnicodeText)
	if hMem == 0 {
		return "", false, fmt.Errorf("get clipboard data: %w", getErr)
	}
	size, _, sizeErr := syscall.SyscallN(procGlobalSize.Addr(), hMem)
	if size == 0 {
		return "", false, fmt.Errorf("get clipboard size: %w", sizeErr)
	}
	ptr, _, lockErr := syscall.SyscallN(procGlobalLock.Addr(), hMem)
	if ptr == 0 {
		return "", false, fmt.Errorf("lock clipboard data: %w", lockErr)
	}
	defer func() {
		_, _, _ = syscall.SyscallN(procGlobalUnlock.Addr(), hMem)
	}()

	units := make([]uint16, size/2)
	if len(units) > 0 {
		_, _, _ = syscall.SyscallN(procRtlMoveMemory.Addr(), uintptr(unsafe.Pointer(&units[0])), ptr, uintptr(len(units))*2)
	}
	if nul := slices.Index(units, 0); nul >= 0 {
		units = units[:nul]
	}
	text := string(utf16.Decode(units))
	debugf(c.logOptions.Output, "clipboard read (%d bytes)", len(text))
	return text, true, nil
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
