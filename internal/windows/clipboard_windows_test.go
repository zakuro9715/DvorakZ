//go:build windows

package windows

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/internal/logging"
)

type fakeClipboardEnv struct {
	open           bool
	openFailCount  int
	openAlwaysFail bool
	emptyFail      bool
	setFail        bool
	allocFail      bool
	lockFail       bool
	getFail        bool
	sizeZero       bool
	formatAvail    bool
	nextHandle     uintptr
	blocks         map[uintptr][]uint16
	freed          map[uintptr]bool
	clipHandle     uintptr
	sleepCalls     int
}

func newFakeClipboardEnv(t *testing.T) *fakeClipboardEnv {
	t.Helper()
	var pinner runtime.Pinner
	t.Cleanup(pinner.Unpin)

	env := &fakeClipboardEnv{
		nextHandle: 0x1000,
		blocks:     make(map[uintptr][]uint16),
		freed:      make(map[uintptr]bool),
	}

	origSleep := clipboardSleep
	clipboardSleep = func(_ time.Duration) { env.sleepCalls++ }
	t.Cleanup(func() { clipboardSleep = origSleep })

	stubProcedure(t, &procOpenClipboard, func(_ uintptr) uintptr {
		if env.openAlwaysFail {
			return 0
		}
		if env.openFailCount > 0 {
			env.openFailCount--
			return 0
		}
		env.open = true
		return 1
	})
	stubProcedure(t, &procCloseClipboard, func() uintptr {
		env.open = false
		return 1
	})
	stubProcedure(t, &procEmptyClipboard, func() uintptr {
		if env.emptyFail {
			return 0
		}
		env.clipHandle = 0
		env.formatAvail = false
		return 1
	})
	stubProcedure(t, &procIsClipboardFormatAvailable, func(format uintptr) uintptr {
		if format == cfUnicodeText && env.formatAvail {
			return 1
		}
		return 0
	})
	stubProcedure(t, &procGetClipboardData, func(format uintptr) uintptr {
		if env.getFail || format != cfUnicodeText {
			return 0
		}
		return env.clipHandle
	})
	stubProcedure(t, &procSetClipboardData, func(format, hMem uintptr) uintptr {
		if env.setFail || format != cfUnicodeText {
			return 0
		}
		env.clipHandle = hMem
		env.formatAvail = true
		return hMem
	})
	stubProcedure(t, &procGlobalAlloc, func(_, size uintptr) uintptr {
		if env.allocFail {
			return 0
		}
		h := env.nextHandle
		env.nextHandle++
		buf := make([]uint16, (size+1)/2)
		if len(buf) > 0 {
			pinner.Pin(&buf[0])
		}
		env.blocks[h] = buf
		return h
	})
	stubProcedure(t, &procGlobalFree, func(h uintptr) uintptr {
		env.freed[h] = true
		delete(env.blocks, h)
		return 0
	})
	stubProcedure(t, &procGlobalLock, func(h uintptr) uintptr {
		if env.lockFail {
			return 0
		}
		buf := env.blocks[h]
		if len(buf) == 0 {
			return 0
		}
		return uintptr(unsafe.Pointer(&buf[0]))
	})
	stubProcedure(t, &procGlobalUnlock, func(_ uintptr) uintptr { return 1 })
	stubProcedure(t, &procGlobalSize, func(h uintptr) uintptr {
		if env.sizeZero {
			return 0
		}
		return uintptr(len(env.blocks[h])) * 2
	})
	stubProcedure(t, &procRtlMoveMemory, func(dst, src *uint16, size uintptr) uintptr {
		count := size / 2
		copy(unsafe.Slice(dst, count), unsafe.Slice(src, count))
		return 0
	})
	return env
}

func TestWinClipboardWriteReadClear(t *testing.T) {
	env := newFakeClipboardEnv(t)
	var log bytes.Buffer
	clip := &winClipboard{logOptions: logging.Options{Output: &log, Level: logging.Debug}}

	text, ok, err := clip.ReadText()
	if err != nil || ok || text != "" {
		t.Fatalf("ReadText(empty) = (%q, %t, %v)", text, ok, err)
	}

	env.openFailCount = 1
	want := "hello\n日本語😀"
	if err := clip.WriteText(want); err != nil {
		t.Fatalf("WriteText() = %v", err)
	}
	if env.open || env.sleepCalls != 1 || len(env.freed) != 0 {
		t.Fatalf("unexpected state after WriteText: open=%t sleepCalls=%d freed=%v", env.open, env.sleepCalls, env.freed)
	}

	got, ok, err := clip.ReadText()
	if err != nil || !ok || got != want {
		t.Fatalf("ReadText() = (%q, %t, %v), want (%q, true, nil)", got, ok, err, want)
	}
	if strings.Contains(log.String(), "hello") || strings.Contains(log.String(), "日本語") {
		t.Fatalf("debug log exposed clipboard text: %q", log.String())
	}

	if err := clip.Clear(); err != nil {
		t.Fatalf("Clear() = %v", err)
	}
	if _, ok, err := clip.ReadText(); err != nil || ok {
		t.Fatalf("ReadText(after clear) = (%t, %v), want (false, nil)", ok, err)
	}
}

func TestWinClipboardErrors(t *testing.T) {
	t.Run("GlobalAlloc failure", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		env.allocFail = true
		if err := (&winClipboard{}).WriteText("a"); err == nil {
			t.Fatal("expected GlobalAlloc error")
		}
	})
	t.Run("GlobalLock failure on write frees memory", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		env.lockFail = true
		if err := (&winClipboard{}).WriteText("a"); err == nil || len(env.freed) != 1 {
			t.Fatalf("expected GlobalLock error and free, err=%v freed=%v", err, env.freed)
		}
	})
	t.Run("OpenClipboard failure on write frees memory", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		env.openAlwaysFail = true
		if err := (&winClipboard{}).WriteText("a"); err == nil || len(env.freed) != 1 || env.sleepCalls != clipboardOpenRetries-1 {
			t.Fatalf("unexpected open failure state: err=%v freed=%v sleep=%d", err, env.freed, env.sleepCalls)
		}
	})
	t.Run("EmptyClipboard failure on write frees memory", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		env.emptyFail = true
		if err := (&winClipboard{}).WriteText("a"); err == nil || len(env.freed) != 1 {
			t.Fatalf("expected EmptyClipboard error and free, err=%v freed=%v", err, env.freed)
		}
	})
	t.Run("SetClipboardData failure frees memory", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		env.setFail = true
		if err := (&winClipboard{}).WriteText("a"); err == nil || len(env.freed) != 1 {
			t.Fatalf("expected SetClipboardData error and free, err=%v freed=%v", err, env.freed)
		}
	})
	t.Run("Clear open and empty failures", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		env.openAlwaysFail = true
		if err := (&winClipboard{}).Clear(); err == nil {
			t.Fatal("expected OpenClipboard error")
		}
		env.openAlwaysFail = false
		env.emptyFail = true
		if err := (&winClipboard{}).Clear(); err == nil {
			t.Fatal("expected EmptyClipboard error")
		}
	})
	t.Run("ReadText errors", func(t *testing.T) {
		env := newFakeClipboardEnv(t)
		clip := &winClipboard{}
		if err := clip.WriteText("abc"); err != nil {
			t.Fatal(err)
		}

		env.openAlwaysFail = true
		if _, _, err := clip.ReadText(); err == nil {
			t.Fatal("expected OpenClipboard error")
		}
		env.openAlwaysFail = false

		env.getFail = true
		if _, _, err := clip.ReadText(); err == nil {
			t.Fatal("expected GetClipboardData error")
		}
		env.getFail = false

		env.sizeZero = true
		if _, _, err := clip.ReadText(); err == nil {
			t.Fatal("expected GlobalSize error")
		}
		env.sizeZero = false

		env.lockFail = true
		if _, _, err := clip.ReadText(); err == nil {
			t.Fatal("expected GlobalLock error")
		}
	})
}
