//go:build windows && e2e

// Package env provides the Windows end-to-end test harness.
package env

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	createWindow    = user32.NewProc("CreateWindowExW")
	destroyWindow   = user32.NewProc("DestroyWindow")
	setForeground   = user32.NewProc("SetForegroundWindow")
	allowForeground = user32.NewProc("AllowSetForegroundWindow")
	getForeground   = user32.NewProc("GetForegroundWindow")
	setFocus        = user32.NewProc("SetFocus")
	peekMessage     = user32.NewProc("PeekMessageW")
	dispatchMessage = user32.NewProc("DispatchMessageW")
	sendInput       = user32.NewProc("SendInput")
)

type keyboardMessage struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type keyboardInput struct {
	kind                 uint32
	_                    uint32
	virtualKey, scanCode uint16
	flags, time          uint32
	extraInfo            uintptr
	_                    [8]byte
}

var (
	_ [unsafe.Sizeof(keyboardInput{}) - 40]byte
	_ [40 - unsafe.Sizeof(keyboardInput{})]byte
)

type keyEvent struct {
	scanCode uint16
	up       bool
}

func buildRemapper(t *testing.T) string {
	t.Helper()

	tempDir := t.TempDir()
	exe := filepath.Join(tempDir, "dvorakz.exe")
	buildCtx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", exe, "github.com/zakuro9715/DvorakZ/cmd/dvorakz")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build dvorakz: %v\n%s", err, output)
	}
	t.Logf("built dvorakz: %s", exe)
	return exe
}

func newReceiver(t *testing.T) uintptr {
	t.Helper()

	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	class, err := syscall.UTF16PtrFromString("EDIT")
	if err != nil {
		t.Fatal(err)
	}
	title, err := syscall.UTF16PtrFromString("DvorakZ E2E")
	if err != nil {
		t.Fatal(err)
	}
	const visibleOverlappedWindow = 0x10CF0000
	window, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		visibleOverlappedWindow, 0, 0, 320, 120, 0, 0, 0, 0)
	if window == 0 {
		t.Fatalf("create window: %v", err)
	}
	t.Cleanup(func() { _, _, _ = destroyWindow.Call(window) })
	focusWindow(t, window)
	return window
}

func focusWindow(t *testing.T, window uintptr) {
	t.Helper()
	_, _, _ = setForeground.Call(window)
	_, _, _ = setFocus.Call(window)
	if foreground, _, _ := getForeground.Call(); foreground != window {
		t.Fatalf("window %#x is not in the foreground (foreground %#x)", window, foreground)
	}
}

// allowProcessForeground lets another process activate its window.
func allowProcessForeground(t *testing.T, pid int) {
	t.Helper()
	ok, _, err := allowForeground.Call(uintptr(pid))
	if ok == 0 {
		t.Fatalf("allow process %d to activate its window: %v", pid, err)
	}
}

// saveForeground returns a function that restores the active window.
func saveForeground(t *testing.T) func() {
	t.Helper()
	window, _, _ := getForeground.Call()
	return func() {
		if ok, _, err := setForeground.Call(window); ok == 0 {
			t.Errorf("restore foreground window %#x: %v", window, err)
		}
	}
}

func startRemapper(t *testing.T, exe, configText string) *Remapper {
	t.Helper()
	config := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(config, []byte(configText), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(exe, "--config", config, "--debug")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("starting dvorakz with config %s", config)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	remapper := &Remapper{lines: make(chan string, 1024), done: make(chan struct{})}
	ready := make(chan struct{})
	t.Cleanup(func() {
		t.Logf("stopping dvorakz (PID %d)", cmd.Process.Pid)
		_ = cmd.Process.Kill()
		<-remapper.done
	})
	go func() {
		defer close(remapper.done)
		defer func() { _ = cmd.Wait() }()
		defer close(remapper.lines)
		scanner := bufio.NewScanner(stderr)
		signaled := false
		for scanner.Scan() {
			line := scanner.Text()
			t.Logf("dvorakz: %s", line)
			select {
			case remapper.lines <- line:
			default: // Nobody is waiting for the output of this test.
			}
			if !signaled && strings.Contains(line, "keyboard hook installed") {
				signaled = true
				close(ready)
			}
		}
		if err := scanner.Err(); err != nil {
			t.Logf("read dvorakz stderr: %v", err)
			_, _ = io.Copy(io.Discard, stderr)
		}
	}()
	t.Logf("waiting for keyboard hook (PID %d)", cmd.Process.Pid)
	select {
	case <-ready:
		t.Log("keyboard hook ready")
	case <-remapper.done:
		t.Fatal("dvorakz exited before the keyboard hook was ready")
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the keyboard hook")
	}
	return remapper
}

func (r *Remapper) waitLog(t *testing.T, text string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case line, ok := <-r.lines:
			if !ok {
				t.Fatalf("dvorakz exited before logging %q", text)
			}
			if strings.Contains(line, text) {
				return
			}
		case <-timeout:
			t.Fatalf("timed out waiting for dvorakz to log %q", text)
		}
	}
}

func (r *Remapper) waitExit(t *testing.T) {
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for dvorakz to exit")
	}
}

func assertKey(t *testing.T, window uintptr, source, destination uint16) {
	t.Helper()
	want := keyTap(destination)
	if got := sendKey(t, window, source); !slices.Equal(got, want) {
		t.Fatalf("input scan code %#x: got %+v, want %+v", source, got, want)
	}
}

func assertKeyAfterFocus(t *testing.T, window uintptr, source, destination, previous uint16) {
	t.Helper()
	want := keyTap(destination)
	old := keyTap(previous)
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := sendKey(t, window, source)
		if slices.Equal(got, want) {
			return
		}
		if !slices.Equal(got, old) || time.Now().After(deadline) {
			t.Fatalf("input scan code %#x after focus change: got %+v, want %+v", source, got, want)
		}
	}
}

func keyTap(scanCode uint16) []keyEvent {
	return []keyEvent{{scanCode: scanCode}, {scanCode: scanCode, up: true}}
}

func sendKey(t *testing.T, window uintptr, source uint16) []keyEvent {
	t.Helper()

	const (
		scanCodeFlag  = 0x0008
		keyUpFlag     = 0x0002
		inputKeyboard = 1
		wmKeyDown     = 0x0100
		wmKeyUp       = 0x0101
		pmRemove      = 0x0001
	)
	if foreground, _, _ := getForeground.Call(); foreground != window {
		t.Fatalf("window %#x is not in the foreground (foreground %#x)", window, foreground)
	}
	t.Logf("sending press and release for scan code %#02x", source)
	inputs := [...]keyboardInput{
		{kind: inputKeyboard, scanCode: source, flags: scanCodeFlag},
		{kind: inputKeyboard, scanCode: source, flags: scanCodeFlag | keyUpFlag},
	}
	size := unsafe.Sizeof(inputs[0])
	sent, _, err := sendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), size)
	if sent != uintptr(len(inputs)) {
		if sent == 1 {
			// Release the source key if Windows accepted only the press.
			_, _, _ = sendInput.Call(1, uintptr(unsafe.Pointer(&inputs[1])), size)
		}
		t.Fatalf("SendInput sent %d of %d events: %v", sent, len(inputs), err)
	}

	var got []keyEvent
	deadline := time.Now().Add(2 * time.Second)
	complete := false
	for time.Now().Before(deadline) {
		var msg keyboardMessage
		for {
			pending, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove)
			if pending == 0 {
				break
			}
			if msg.window == window && (msg.message == wmKeyDown || msg.message == wmKeyUp) {
				got = append(got, keyEvent{scanCode: uint16(msg.lParam >> 16 & 0xff), up: msg.message == wmKeyUp})
				if len(got) > 2 {
					return got
				}
			}
			_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
		if len(got) == 2 && !complete {
			complete = true
			// Keep pumping briefly to catch delayed duplicate or original events.
			deadline = time.Now().Add(100 * time.Millisecond)
		}
		time.Sleep(time.Millisecond)
	}
	return got
}
