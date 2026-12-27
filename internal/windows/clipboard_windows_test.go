//go:build windows

package windows

import (
	"bytes"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/zakuro9715/DvorakZ/internal/logging"
	"github.com/zakuro9715/DvorakZ/keyboard"
)

type fakeClipboardEnv struct {
	open           bool
	openFailCount  int
	openAlwaysFail bool
	emptyFail      bool
	setFailFormat  uintptr
	allocFailAfter int
	lockFail       bool
	getFailFormat  uintptr
	sizeZero       bool
	registerFail   string
	nextHandle     uintptr
	formats        []string
	blocks         map[uintptr][]uint16
	freed          map[uintptr]bool
	clip           map[uintptr]uintptr
	sleepCalls     int
	pinner         runtime.Pinner
}

// sharedClipboardEnv backs all fake clipboard callbacks, which are compiled only once
// because the Go runtime limits their number per process.
var sharedClipboardEnv fakeClipboardEnv

const registeredFormatBase = 0xC000

func (env *fakeClipboardEnv) format(name string) uintptr {
	index := slices.Index(env.formats, name)
	if index < 0 {
		index = len(env.formats)
		env.formats = append(env.formats, name)
	}
	return registeredFormatBase + uintptr(index)
}

// publish places units on the clipboard as another application would.
func (env *fakeClipboardEnv) publish(format uintptr, units ...uint16) {
	env.nextHandle++
	env.blocks[env.nextHandle] = units
	env.clip[format] = env.nextHandle
}

func newFakeClipboardEnv(t *testing.T) *fakeClipboardEnv {
	t.Helper()
	env := &sharedClipboardEnv
	*env = fakeClipboardEnv{
		allocFailAfter: -1,
		nextHandle:     0x1000,
		blocks:         make(map[uintptr][]uint16),
		freed:          make(map[uintptr]bool),
		clip:           make(map[uintptr]uintptr),
	}
	t.Cleanup(func() { env.pinner.Unpin() })

	origSleep := clipboardSleep
	clipboardSleep = func(_ time.Duration) { env.sleepCalls++ }
	t.Cleanup(func() { clipboardSleep = origSleep })

	for slot, address := range fakeClipboardProcedures() {
		original := *slot
		*slot = address
		t.Cleanup(func() { *slot = original })
	}
	return env
}

var fakeClipboardProcedures = sync.OnceValue(func() map[*procedure]procedure {
	env := &sharedClipboardEnv
	procedures := make(map[*procedure]procedure)
	add := func(slot *procedure, callback any) {
		procedures[slot] = callbackAddress(syscall.NewCallback(callback))
	}
	add(&procOpenClipboard, func(_ uintptr) uintptr {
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
	add(&procCloseClipboard, func() uintptr {
		env.open = false
		return 1
	})
	add(&procEmptyClipboard, func() uintptr {
		if env.emptyFail {
			return 0
		}
		clear(env.clip)
		return 1
	})
	add(&procCountClipboardFormats, func() uintptr { return uintptr(len(env.clip)) })
	add(&procRegisterClipboardFormatW, func(name *uint16) uintptr {
		var units []uint16
		for ptr := name; *ptr != 0; ptr = (*uint16)(unsafe.Add(unsafe.Pointer(ptr), 2)) {
			units = append(units, *ptr)
		}
		decoded := string(utf16.Decode(units))
		if decoded == env.registerFail {
			return 0
		}
		return env.format(decoded)
	})
	add(&procIsClipboardFormatAvailable, func(format uintptr) uintptr {
		if _, ok := env.clip[format]; ok {
			return 1
		}
		return 0
	})
	add(&procGetClipboardData, func(format uintptr) uintptr {
		if env.getFailFormat == format {
			return 0
		}
		return env.clip[format]
	})
	add(&procSetClipboardData, func(format, hMem uintptr) uintptr {
		if env.setFailFormat == format {
			return 0
		}
		env.clip[format] = hMem
		return hMem
	})
	add(&procGlobalAlloc, func(_, size uintptr) uintptr {
		if env.allocFailAfter == 0 {
			return 0
		}
		env.allocFailAfter--
		env.nextHandle++
		env.blocks[env.nextHandle] = make([]uint16, (size+1)/2)
		return env.nextHandle
	})
	add(&procGlobalFree, func(h uintptr) uintptr {
		env.freed[h] = true
		return 0
	})
	add(&procGlobalLock, func(h uintptr) uintptr {
		buf := env.blocks[h]
		if env.lockFail || len(buf) == 0 {
			return 0
		}
		env.pinner.Pin(&buf[0])
		return uintptr(unsafe.Pointer(&buf[0]))
	})
	add(&procGlobalUnlock, func(_ uintptr) uintptr { return 1 })
	add(&procGlobalSize, func(h uintptr) uintptr {
		if env.sizeZero {
			return 0
		}
		return uintptr(len(env.blocks[h])) * 2
	})
	add(&procRtlMoveMemory, func(dst, src *uint16, size uintptr) uintptr {
		count := size / 2
		copy(unsafe.Slice(dst, count), unsafe.Slice(src, count))
		return 0
	})
	return procedures
})

func clipboardText(text string) keyboard.ClipboardContent {
	return keyboard.ClipboardContent{Format: keyboard.ClipboardText, Text: text}
}

func checkRead(t *testing.T, clip *winClipboard, want keyboard.ClipboardContent) {
	t.Helper()
	if got, err := clip.Read(); err != nil || got != want {
		t.Fatalf("Read() = (%+v, %v), want %+v", got, err, want)
	}
}

func TestWinClipboardWriteReadClear(t *testing.T) {
	env := newFakeClipboardEnv(t)
	var log bytes.Buffer
	clip := &winClipboard{logOptions: logging.Options{Output: &log, Level: logging.Debug}}
	checkRead(t, clip, keyboard.ClipboardContent{})

	env.openFailCount = 1
	want := clipboardText("hello\n日本語😀")
	if err := clip.Write(want); err != nil {
		t.Fatalf("Write() = %v", err)
	}
	if env.open || env.sleepCalls != 1 || len(env.freed) != 0 || len(env.clip) != 1 {
		t.Fatalf("unexpected state after Write: %+v", env)
	}
	checkRead(t, clip, want)
	if strings.Contains(log.String(), "hello") || strings.Contains(log.String(), "日本語") {
		t.Fatalf("debug log exposed clipboard text: %q", log.String())
	}

	if err := clip.Clear(); err != nil {
		t.Fatalf("Clear() = %v", err)
	}
	checkRead(t, clip, keyboard.ClipboardContent{})

	const cfBitmap = 2
	env.publish(cfBitmap, 1)
	checkRead(t, clip, keyboard.ClipboardContent{Format: keyboard.ClipboardOther})
}

func TestWinClipboardPrivateText(t *testing.T) {
	private := clipboardText("a")
	private.Private = true
	for _, tc := range []struct {
		name   string
		format string
		units  []uint16
		want   keyboard.ClipboardContent
	}{
		{"excluded from monitors", excludeFromMonitorsFormat, []uint16{0}, private},
		{"excluded from history", includeInHistoryFormat, []uint16{0, 0}, private},
		{"excluded from cloud", uploadToCloudFormat, []uint16{0, 0}, private},
		{"malformed value", uploadToCloudFormat, []uint16{1}, private},
		{"allowed in history", includeInHistoryFormat, []uint16{1, 0}, clipboardText("a")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFakeClipboardEnv(t)
			clip := &winClipboard{}
			env.publish(cfUnicodeText, 'a', 0)
			env.publish(env.format(tc.format), tc.units...)
			checkRead(t, clip, tc.want)

			if err := clip.Write(tc.want); err != nil {
				t.Fatal(err)
			}
			if _, marked := env.clip[env.format(excludeFromMonitorsFormat)]; marked != tc.want.Private {
				t.Errorf("exclusion mark = %t, want %t", marked, tc.want.Private)
			}
			checkRead(t, clip, tc.want)
		})
	}
}

func TestWinClipboardWriteErrors(t *testing.T) {
	// Every failure must free the memory that the system did not take.
	for _, tc := range []struct {
		name  string
		setup func(*fakeClipboardEnv)
		freed int
	}{
		{"register", func(env *fakeClipboardEnv) { env.registerFail = excludeFromMonitorsFormat }, 0},
		{"allocate mark", func(env *fakeClipboardEnv) { env.allocFailAfter = 0 }, 0},
		{"allocate text", func(env *fakeClipboardEnv) { env.allocFailAfter = 1 }, 1},
		{"lock", func(env *fakeClipboardEnv) { env.lockFail = true }, 1},
		{"open", func(env *fakeClipboardEnv) { env.openAlwaysFail = true }, 2},
		{"empty", func(env *fakeClipboardEnv) { env.emptyFail = true }, 2},
		{"set mark", func(env *fakeClipboardEnv) { env.setFailFormat = env.format(excludeFromMonitorsFormat) }, 2},
		{"set text", func(env *fakeClipboardEnv) { env.setFailFormat = cfUnicodeText }, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFakeClipboardEnv(t)
			tc.setup(env)
			content := clipboardText("a")
			content.Private = true
			if err := (&winClipboard{}).Write(content); err == nil || len(env.freed) != tc.freed || env.open {
				t.Fatalf("err = %v, freed = %v, open = %t, want %d freed", err, env.freed, env.open, tc.freed)
			}
			if tc.name == "open" && env.sleepCalls != clipboardOpenRetries-1 {
				t.Errorf("slept %d times", env.sleepCalls)
			}
		})
	}
}

func TestWinClipboardReadAndClearErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*fakeClipboardEnv)
	}{
		{"open", func(env *fakeClipboardEnv) { env.openAlwaysFail = true }},
		{"get", func(env *fakeClipboardEnv) { env.getFailFormat = cfUnicodeText }},
		{"size", func(env *fakeClipboardEnv) { env.sizeZero = true }},
		{"lock", func(env *fakeClipboardEnv) { env.lockFail = true }},
		{"register exclusion", func(env *fakeClipboardEnv) { env.registerFail = excludeFromMonitorsFormat }},
		{"register history", func(env *fakeClipboardEnv) { env.registerFail = includeInHistoryFormat }},
		{"get history", func(env *fakeClipboardEnv) {
			env.publish(env.format(includeInHistoryFormat), 1, 0)
			env.getFailFormat = env.format(includeInHistoryFormat)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFakeClipboardEnv(t)
			env.publish(cfUnicodeText, 'a', 0)
			tc.setup(env)
			if _, err := (&winClipboard{}).Read(); err == nil || env.open {
				t.Fatalf("Read() err = %v, open = %t", err, env.open)
			}
		})
	}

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
}
