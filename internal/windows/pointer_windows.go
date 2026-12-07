//go:build windows

package windows

import (
	"fmt"
	"io"
	"syscall"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/internal/keyboard"
)

const (
	whMouseLL = 14

	wmLeftButtonDown   = 0x0201
	wmLeftButtonUp     = 0x0202
	wmRightButtonDown  = 0x0204
	wmRightButtonUp    = 0x0205
	wmMiddleButtonDown = 0x0207
	wmMiddleButtonUp   = 0x0208
	wmMouseWheel       = 0x020A
	wmXButtonDown      = 0x020B
	wmXButtonUp        = 0x020C
	wmMouseHWheel      = 0x020E
)

type mouseHook struct {
	Point     point
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type buttonDelivery uint8

const (
	buttonIdle buttonDelivery = iota
	buttonBlocked
	buttonForwarded
)

type pointerRecovery struct {
	buttons [5]buttonDelivery
}

func (p *pointerRecovery) consume(message uintptr, data uint32, recoverModifiers func() bool) bool {
	switch message {
	case wmLeftButtonDown, wmLeftButtonUp:
		return p.button(0, message == wmLeftButtonDown, recoverModifiers)
	case wmRightButtonDown, wmRightButtonUp:
		return p.button(1, message == wmRightButtonDown, recoverModifiers)
	case wmMiddleButtonDown, wmMiddleButtonUp:
		return p.button(2, message == wmMiddleButtonDown, recoverModifiers)
	case wmXButtonDown, wmXButtonUp:
		switch data >> 16 {
		case 1:
			return p.button(3, message == wmXButtonDown, recoverModifiers)
		case 2:
			return p.button(4, message == wmXButtonDown, recoverModifiers)
		}
	case wmMouseWheel, wmMouseHWheel:
		return recoverModifiers()
	}
	return false
}

func (p *pointerRecovery) button(index int, down bool, recoverModifiers func() bool) bool {
	if down {
		if !recoverModifiers() {
			p.buttons[index] = buttonForwarded
			return false
		}
		if p.buttons[index] != buttonForwarded {
			p.buttons[index] = buttonBlocked
		}
		return true
	}
	blocked := p.buttons[index] == buttonBlocked
	p.buttons[index] = buttonIdle
	return blocked
}

func installPointerRecovery(simulated *keyboard.SimulatedKeyboard, debugOutput io.Writer) (uintptr, error) {
	var pointer pointerRecovery
	recoverModifiers := func() bool {
		attempted, err := simulated.PreparePointerInput()
		if err != nil {
			debugf(debugOutput, "release modifiers before pointer input: %v", err)
		}
		return attempted
	}
	mouseCallback := func(rawCode, wParam uintptr, event *mouseHook) uintptr {
		if int32(rawCode) >= 0 && pointer.consume(wParam, event.MouseData, recoverModifiers) {
			return 1
		}
		result, _, _ := syscall.SyscallN(procCallNextHookEx.Addr(), 0, rawCode, wParam, uintptr(unsafe.Pointer(event)))
		return result
	}
	mouse, _, err := syscall.SyscallN(procSetWindowsHookExW.Addr(), whMouseLL, syscall.NewCallback(mouseCallback), 0, 0)
	if mouse == 0 {
		return 0, fmt.Errorf("install low-level mouse hook: %w", err)
	}
	return mouse, nil
}
