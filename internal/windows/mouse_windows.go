//go:build windows

package windows

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/keyboard"
	"github.com/zakuro9715/DvorakZ/keys"
)

const (
	whMouseLL = 14

	inputMouse = 0

	smSwapButton = 23

	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmXButtonDown = 0x020B
	wmXButtonUp   = 0x020C
	wmMouseHWheel = 0x020E

	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfMiddleDown = 0x0020
	mouseeventfMiddleUp   = 0x0040
	mouseeventfXDown      = 0x0080
	mouseeventfXUp        = 0x0100
	mouseeventfWheel      = 0x0800
	mouseeventfHWheel     = 0x1000

	xbutton1 = 0x0001
	xbutton2 = 0x0002

	wmSyncMouseHook = wmForegroundRetry + 1

	mouseHookRetryInterval = time.Second
)

type mouseInput struct {
	DX        int32
	DY        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type mouseHook struct {
	Point     point
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// physicalMouseButton returns the button to inject for a logical button.
// Windows applies the primary button setting to injected input as well.
func physicalMouseButton(button uint16) uint16 {
	if button != keys.VirtualKeyMouseLeft && button != keys.VirtualKeyMouseRight {
		return button
	}
	if swapped, _, _ := syscall.SyscallN(procGetSystemMetrics.Addr(), smSwapButton); swapped == 0 {
		return button
	}
	if button == keys.VirtualKeyMouseLeft {
		return keys.VirtualKeyMouseRight
	}
	return keys.VirtualKeyMouseLeft
}

func mouseSendParams(event keyboard.Event) (flags, mouseData uint32) {
	if keys.IsWheel(event.Key) {
		delta := event.Delta
		if delta == 0 {
			delta = config.DefaultWheelDelta
		}
		switch event.Key.Wheel {
		case keys.WheelUp:
			return mouseeventfWheel, uint32(delta)
		case keys.WheelDown:
			return mouseeventfWheel, uint32(-delta)
		case keys.WheelRight:
			return mouseeventfHWheel, uint32(delta)
		case keys.WheelLeft:
			return mouseeventfHWheel, uint32(-delta)
		}
	}
	isUp := event.Kind == keyboard.Release
	switch physicalMouseButton(event.Key.VirtualKeyCode) {
	case keys.VirtualKeyMouseLeft:
		if isUp {
			return mouseeventfLeftUp, 0
		}
		return mouseeventfLeftDown, 0
	case keys.VirtualKeyMouseRight:
		if isUp {
			return mouseeventfRightUp, 0
		}
		return mouseeventfRightDown, 0
	case keys.VirtualKeyMouseMiddle:
		if isUp {
			return mouseeventfMiddleUp, 0
		}
		return mouseeventfMiddleDown, 0
	case keys.VirtualKeyMouseBack:
		if isUp {
			return mouseeventfXUp, xbutton1
		}
		return mouseeventfXDown, xbutton1
	default: // VirtualKeyMouseForward
		if isUp {
			return mouseeventfXUp, xbutton2
		}
		return mouseeventfXDown, xbutton2
	}
}

func sendMouse(event keyboard.Event, logOptions logging.Options) error {
	if keys.IsWheel(event.Key) && event.Kind == keyboard.Release {
		return nil
	}
	flags, mouseData := mouseSendParams(event)
	eventInput := mouseEventInput{
		Type: inputMouse,
		Mi: mouseInput{
			MouseData: mouseData,
			Flags:     flags,
			ExtraInfo: injectionMarker,
		},
	}
	sent, _, err := syscall.SyscallN(procSendInput.Addr(), 1, uintptr(unsafe.Pointer(&eventInput)), unsafe.Sizeof(eventInput))
	if sent == 0 {
		return err
	}
	eventType := eventTypeName(event.Kind)
	if event.Delta != 0 {
		eventType = fmt.Sprintf("%s delta=%d", eventType, event.Delta)
	}
	if logOptions.Level == logging.Trace {
		debugf(logOptions.Output, "output key=%s (%s) sent", keys.Name(event.Key), eventType)
	} else if logOptions.Output != nil {
		debugf(logOptions.Output, "send key=%s (%s)", keys.Name(event.Key), eventType)
	}
	return nil
}

func mouseHookEvent(wParam uintptr, mouseData uint32) (keys.Key, keyboard.EventKind, bool) {
	switch wParam {
	case wmLButtonDown:
		return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, keyboard.Press, true
	case wmLButtonUp:
		return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseLeft}, keyboard.Release, true
	case wmRButtonDown:
		return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, keyboard.Press, true
	case wmRButtonUp:
		return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseRight}, keyboard.Release, true
	case wmMButtonDown:
		return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}, keyboard.Press, true
	case wmMButtonUp:
		return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseMiddle}, keyboard.Release, true
	case wmXButtonDown, wmXButtonUp:
		kind := keyboard.Press
		if wParam == wmXButtonUp {
			kind = keyboard.Release
		}
		switch mouseData >> 16 {
		case xbutton1:
			return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseBack}, kind, true
		case xbutton2:
			return keys.Key{VirtualKeyCode: keys.VirtualKeyMouseForward}, kind, true
		default:
			return keys.Key{}, 0, false
		}
	case wmMouseWheel:
		switch delta := int16(mouseData >> 16); {
		case delta > 0:
			return keys.Key{Wheel: keys.WheelUp}, keyboard.Press, true
		case delta < 0:
			return keys.Key{Wheel: keys.WheelDown}, keyboard.Press, true
		default:
			return keys.Key{}, 0, false
		}
	case wmMouseHWheel:
		switch delta := int16(mouseData >> 16); {
		case delta > 0:
			return keys.Key{Wheel: keys.WheelRight}, keyboard.Press, true
		case delta < 0:
			return keys.Key{Wheel: keys.WheelLeft}, keyboard.Press, true
		default:
			return keys.Key{}, 0, false
		}
	default:
		return keys.Key{}, 0, false
	}
}

// wheelNotches converts high-resolution wheel input to whole notches.
type wheelNotches struct {
	direction keys.WheelDirection
	covered   int32 // Remaining input covered by the last counted notch.
	binding   keyboard.BindingPreview
}

// advance returns the number of notches to press. A notch counts as soon as it starts.
func (w *wheelNotches) advance(direction keys.WheelDirection, amount int32) int32 {
	if w.direction != direction {
		*w = wheelNotches{direction: direction}
	}
	if amount <= w.covered {
		w.covered -= amount
		return 0
	}
	amount -= w.covered
	notches := (amount + config.DefaultWheelDelta - 1) / config.DefaultWheelDelta
	w.covered = notches*config.DefaultWheelDelta - amount
	return notches
}

func handleWheel(simulated *keyboard.SimulatedKeyboard, key keys.Key, notches int32, now time.Time) (keyboard.Disposition, error) {
	var handled keyboard.Disposition
	var result error
	for i := range notches {
		disp, pressErr := simulated.Handle(keyboard.Event{Key: key, Kind: keyboard.Press}, now)
		_, releaseErr := simulated.Handle(keyboard.Event{Key: key, Kind: keyboard.Release}, now)
		result = errors.Join(result, pressErr, releaseErr)
		if i == 0 {
			handled = disp
		}
	}
	return handled, result
}

func handleMouseHookEvent(
	simulated *keyboard.SimulatedKeyboard,
	wheel *wheelNotches,
	timer *hookTimer,
	foreground *foregroundWatcher,
	logOptions logging.Options,
	rawCode, wParam uintptr,
	event *mouseHook,
) uintptr {
	code := int(int32(rawCode))
	if code < 0 || event.ExtraInfo == injectionMarker {
		return callNextMouse(code, wParam, event)
	}
	key, kind, ok := mouseHookEvent(wParam, event.MouseData)
	if !ok {
		return callNextMouse(code, wParam, event)
	}
	// Foreground notifications can arrive after mouse input.
	if foreground != nil {
		foreground.syncWindow()
	}
	eventType := eventTypeName(kind)
	if logOptions.Level == logging.Trace {
		debugf(logOptions.Output, "input key=%s (%s)", keys.Name(key), eventType)
	}
	now := time.Now()
	var handled keyboard.Disposition
	var err error
	if keys.IsWheel(key) {
		// The rest of a notch belongs only to the binding that it triggered.
		if !reflect.DeepEqual(wheel.binding, simulated.Preview(key)) {
			*wheel = wheelNotches{}
		}
		delta := int32(int16(event.MouseData >> 16))
		notches := wheel.advance(key.Wheel, max(delta, -delta))
		if notches == 0 {
			return 1
		}
		handled, err = handleWheel(simulated, key, notches, now)
		wheel.binding = simulated.Preview(key)
		if handled == keyboard.PassThrough {
			// Forward every message of unmapped scrolling, including partial notches.
			*wheel = wheelNotches{}
		}
	} else {
		handled, err = simulated.Handle(keyboard.Event{Key: key, Kind: kind}, now)
	}
	timer.sync(simulated.NextDeadline())
	if err != nil {
		debugf(logOptions.Output, "SendInput failed for key=%s: %v", keys.Name(key), err)
	}
	if handled == keyboard.PassThrough {
		if logOptions.Level == logging.Trace {
			debugf(logOptions.Output, "output key=%s (%s) passed through", keys.Name(key), eventType)
		}
		return callNextMouse(code, wParam, event)
	}
	if logOptions.Output != nil {
		debugf(logOptions.Output, "remap key=%s (%s)", keys.Name(key), eventType)
	}
	return 1
}

func callNextMouse(code int, wParam uintptr, event *mouseHook) uintptr {
	result, _, _ := syscall.SyscallN(procCallNextHookEx.Addr(), 0, uintptr(code), wParam, uintptr(unsafe.Pointer(event)))
	return result
}

func usesMouseInput(cfg config.Config) bool {
	if layerUsesMouseInput(cfg.Global) {
		return true
	}
	for _, layer := range cfg.Layers {
		if layerUsesMouseInput(layer) {
			return true
		}
	}
	return false
}

func layerUsesMouseInput(layer config.Layer) bool {
	for key := range layer.Definition {
		if keys.IsMouse(key) {
			return true
		}
	}
	for cond, bindings := range layer.ShiftedDefinitions {
		if keys.IsMouse(cond.Key) {
			return true
		}
		for key := range bindings {
			if keys.IsMouse(key) {
				return true
			}
		}
	}
	for chord := range layer.Remaps {
		if keys.IsMouse(chord.Key) {
			return true
		}
	}
	for _, tap := range layer.Taps {
		for _, chord := range tap.Sequence {
			if keys.IsMouse(chord.Key) {
				return true
			}
		}
	}
	for _, dance := range layer.TapDances {
		for _, chord := range dance.Sequence {
			if keys.IsMouse(chord.Key) {
				return true
			}
		}
	}
	return false
}

// mouseHookManager installs and uninstalls WH_MOUSE_LL on the hook thread
// only while the active configuration contains mouse triggers or a mouse button
// pressed under an earlier configuration is still held.
type mouseHookManager struct {
	simulated  *keyboard.SimulatedKeyboard
	wheel      wheelNotches
	timer      *hookTimer
	foreground **foregroundWatcher
	logOptions logging.Options
	callback   uintptr
	hook       uintptr
	want       atomic.Bool

	retryInterval time.Duration
	retryTimer    *time.Timer // Set while an install is failing.
}

func newMouseHookManager(
	simulated *keyboard.SimulatedKeyboard,
	timer *hookTimer,
	foreground **foregroundWatcher,
	logOptions logging.Options,
) *mouseHookManager {
	return &mouseHookManager{
		simulated:  simulated,
		timer:      timer,
		foreground: foreground,
		logOptions: logOptions,

		retryInterval: mouseHookRetryInterval,
	}
}

func (m *mouseHookManager) postSync() {
	_, _, _ = syscall.SyscallN(procPostThreadMessageW.Addr(), m.timer.threadID, wmSyncMouseHook, 0, 0)
}

func (m *mouseHookManager) handle(rawCode, wParam uintptr, event *mouseHook) uintptr {
	result := handleMouseHookEvent(m.simulated, &m.wheel, m.timer, *m.foreground, m.logOptions, rawCode, wParam, event)
	// Uninstall outside the hook callback once deferred releases have arrived.
	if !m.want.Load() && !m.simulated.MouseHeld() {
		m.postSync()
	}
	return result
}

func (m *mouseHookManager) sync() error {
	want := m.want.Load()
	if want && m.hook == 0 {
		if m.callback == 0 {
			m.callback = syscall.NewCallback(m.handle)
		}
		hook, _, err := syscall.SyscallN(procSetWindowsHookExW.Addr(), whMouseLL, m.callback, 0, 0)
		if hook == 0 {
			return fmt.Errorf("install low-level mouse hook: %w", err)
		}
		m.hook = hook
		debugf(m.logOptions.Output, "mouse hook installed")
	} else if !want && m.hook != 0 && !m.simulated.MouseHeld() {
		m.stop()
	}
	return nil
}

// syncOrRetry retries a failed install until it succeeds or the hook is no longer needed.
func (m *mouseHookManager) syncOrRetry() {
	err := m.sync()
	if err == nil {
		m.stopRetry()
		return
	}
	if m.retryTimer != nil {
		m.retryTimer.Reset(m.retryInterval)
		return
	}
	fmt.Fprintf(os.Stderr, "dvorakz: mouse remapping is unavailable, retrying: %v\n", err)
	m.retryTimer = time.AfterFunc(m.retryInterval, m.postSync)
}

func (m *mouseHookManager) stopRetry() {
	if m.retryTimer != nil {
		m.retryTimer.Stop()
		m.retryTimer = nil
	}
}

func (m *mouseHookManager) stop() {
	m.stopRetry()
	if m.hook != 0 {
		_, _, _ = syscall.SyscallN(procUnhookWindowsHookEx.Addr(), m.hook)
		m.hook = 0
		// Scrolling is not tracked while the hook is uninstalled.
		m.wheel = wheelNotches{}
		debugf(m.logOptions.Output, "mouse hook stopped")
	}
}
