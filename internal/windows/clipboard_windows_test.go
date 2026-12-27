//go:build windows

package windows

import (
	"bytes"
	"errors"
	"reflect"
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
	blocks         map[uintptr][]byte
	freed          map[uintptr]bool
	clip           map[uintptr]uintptr
	order          []uintptr
	sleepCalls     int
	sequence       uintptr
	onOpen         func()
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
func (env *fakeClipboardEnv) publish(format uintptr, data ...byte) {
	env.nextHandle++
	env.blocks[env.nextHandle] = data
	env.clip[format] = env.nextHandle
	env.order = append(env.order, format)
	env.sequence++
}

func newFakeClipboardEnv(t *testing.T) *fakeClipboardEnv {
	t.Helper()
	env := &sharedClipboardEnv
	*env = fakeClipboardEnv{
		allocFailAfter: -1,
		nextHandle:     0x1000,
		blocks:         make(map[uintptr][]byte),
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
		if env.onOpen != nil {
			env.onOpen()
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
		env.order = nil
		env.sequence++
		return 1
	})
	add(&procGetClipboardSequenceNumber, func() uintptr { return env.sequence })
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
	add(&procEnumClipboardFormats, func(format uintptr) uintptr {
		next := slices.Index(env.order, format) + 1
		if next == len(env.order) {
			return 0
		}
		return env.order[next]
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
		env.order = append(env.order, format)
		env.sequence++
		return hMem
	})
	add(&procGlobalAlloc, func(_, size uintptr) uintptr {
		if env.allocFailAfter == 0 {
			return 0
		}
		env.allocFailAfter--
		env.nextHandle++
		env.blocks[env.nextHandle] = make([]byte, size)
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
		return uintptr(len(env.blocks[h]))
	})
	add(&procRtlMoveMemory, func(dst, src *byte, size uintptr) uintptr {
		copy(unsafe.Slice(dst, size), unsafe.Slice(src, size))
		return 0
	})
	return procedures
})

const (
	cfDIB   = 8
	cfHDrop = 15
)

func checkRead(t *testing.T, clip *winClipboard, want ...keyboard.ClipboardItem) {
	t.Helper()
	if got, err := clip.Read(); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Read() = (%v, %v), want %v", got, err, want)
	}
}

func TestWinClipboardWriteTextAndClear(t *testing.T) {
	env := newFakeClipboardEnv(t)
	var log bytes.Buffer
	clip := &winClipboard{logOptions: logging.Options{Output: &log, Level: logging.Debug}}
	checkRead(t, clip)

	env.openFailCount = 1
	if err := clip.Write(clip.EncodeText("aé"), 0); err != nil {
		t.Fatalf("Write() = %v", err)
	}
	if env.open || env.sleepCalls != 1 || len(env.freed) != 0 {
		t.Fatalf("unexpected state after Write: %+v", env)
	}
	checkRead(t, clip, keyboard.ClipboardItem{Format: cfUnicodeText, Data: []byte{'a', 0, 0xE9, 0, 0, 0}})
	if strings.Contains(log.String(), "é") {
		t.Fatalf("debug log exposed clipboard text: %q", log.String())
	}

	if err := clip.Write(nil, 0); err != nil {
		t.Fatalf("Write(nil) = %v", err)
	}
	checkRead(t, clip)
}

func TestWinClipboardRestoresAllFormats(t *testing.T) {
	env := newFakeClipboardEnv(t)
	clip := &winClipboard{}
	png, exclude, history := env.format("PNG"), env.format(privacyFormats[0]), env.format(privacyFormats[1])
	env.publish(cfBitmap, 1)
	env.publish(0x0300, 1) // CF_GDIOBJFIRST
	env.publish(env.format("DataObject"), 1)
	env.publish(cfDIB, 1, 2, 3)
	env.publish(png, 4)
	env.publish(cfHDrop, 5)
	env.publish(history, 1, 0, 0, 0)
	env.publish(exclude) // Presence matters even without data.
	env.getFailFormat = cfHDrop

	want := []keyboard.ClipboardItem{
		{Format: cfDIB, Data: []byte{1, 2, 3}},
		{Format: uint32(png), Data: []byte{4}},
		{Format: uint32(history), Data: []byte{1, 0, 0, 0}},
		{Format: uint32(exclude), Data: []byte{0, 0, 0, 0}},
	}
	checkRead(t, clip, want...)
	if err := clip.Write(clip.EncodeText("temp"), 0); err != nil {
		t.Fatal(err)
	}
	if err := clip.Write(want, 0); err != nil {
		t.Fatal(err)
	}
	checkRead(t, clip, want...)
}

func TestWinClipboardWriteErrors(t *testing.T) {
	// Every failure must free the memory that the system did not take.
	for _, tc := range []struct {
		name  string
		setup func(*fakeClipboardEnv)
		freed int
		kept  bool
	}{
		{"allocate", func(env *fakeClipboardEnv) { env.allocFailAfter = 1 }, 1, true},
		{"lock", func(env *fakeClipboardEnv) { env.lockFail = true }, 1, true},
		{"open", func(env *fakeClipboardEnv) { env.openAlwaysFail = true }, 2, true},
		{"empty", func(env *fakeClipboardEnv) { env.emptyFail = true }, 2, true},
		{"set", func(env *fakeClipboardEnv) { env.setFailFormat = cfHDrop }, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newFakeClipboardEnv(t)
			env.publish(cfUnicodeText, 'a', 0)
			tc.setup(env)
			err := (&winClipboard{}).Write([]keyboard.ClipboardItem{{Format: cfDIB, Data: []byte{1}}, {Format: cfHDrop, Data: []byte{2}}}, 0)
			if err == nil || len(env.freed) != tc.freed || env.open {
				t.Fatalf("err = %v, freed = %v, open = %t, want %d freed", err, env.freed, env.open, tc.freed)
			}
			if errors.Is(err, keyboard.ErrClipboardCleared) == tc.kept {
				t.Errorf("err = %v, want kept = %t", err, tc.kept)
			}
			if kept := len(env.clip) == 1; kept != tc.kept || len(env.clip) > 1 {
				t.Errorf("clipboard = %v, want kept = %t", env.clip, tc.kept)
			}
			if tc.name == "open" && env.sleepCalls != clipboardOpenRetries-1 {
				t.Errorf("slept %d times", env.sleepCalls)
			}
		})
	}
}

func TestWinClipboardWriteKeepsNewerContent(t *testing.T) {
	env := newFakeClipboardEnv(t)
	clip := &winClipboard{}
	env.publish(cfHDrop, 1)
	if err := clip.Write(clip.EncodeText("a"), clip.Sequence()); err != nil {
		t.Fatalf("Write() with the current sequence = %v", err)
	}
	for _, items := range [][]keyboard.ClipboardItem{clip.EncodeText("b"), nil} {
		sequence := clip.Sequence()
		env.onOpen = func() { env.publish(cfDIB, 2) }
		err := clip.Write(items, sequence)
		env.onOpen = nil
		if !errors.Is(err, keyboard.ErrClipboardChanged) || env.open {
			t.Fatalf("Write() = %v, open = %t, want %v", err, env.open, keyboard.ErrClipboardChanged)
		}
		if data, err := readClipboardData(cfDIB); err != nil || !bytes.Equal(data, []byte{2}) {
			t.Fatalf("content = %v, err = %v, want the newer content", data, err)
		}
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
		{"register privacy", func(env *fakeClipboardEnv) { env.registerFail = privacyFormats[0] }},
		{"register descriptors", func(env *fakeClipboardEnv) { env.registerFail = descriptorFormats[0] }},
		{"only descriptors", func(env *fakeClipboardEnv) {
			env.getFailFormat = cfUnicodeText
			env.publish(cfLocale, 9, 4, 0, 0)
			env.publish(env.format(descriptorFormats[0]), 1)
		}},
		{"register OLE", func(env *fakeClipboardEnv) { env.registerFail = oleFormats[0] }},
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
	if err := (&winClipboard{}).Write(nil, 0); err == nil {
		t.Fatal("expected OpenClipboard error")
	}
	env.openAlwaysFail = false
	env.emptyFail = true
	if err := (&winClipboard{}).Write(nil, 0); err == nil {
		t.Fatal("expected EmptyClipboard error")
	}
}

// TestWinClipboardNative uses the real API in a temporary window station, which has its own
// clipboard, so the user's clipboard is not touched.
func TestWinClipboardNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	getStation := user32.NewProc("GetProcessWindowStation")
	setStation := user32.NewProc("SetProcessWindowStation")
	const winstaAllAccess = 0x37F
	station, _, err := user32.NewProc("CreateWindowStationW").Call(0, 0, winstaAllAccess, 0)
	if station == 0 {
		t.Skipf("create window station: %v", err)
	}
	original, _, _ := getStation.Call()
	if ok, _, err := setStation.Call(station); ok == 0 {
		t.Skipf("set window station: %v", err)
	}
	defer func() {
		_, _, _ = setStation.Call(original)
		_, _, _ = user32.NewProc("CloseWindowStation").Call(station)
	}()

	clip := &winClipboard{}
	if err := clip.Write(nil, 0); err != nil {
		t.Fatal(err)
	}
	checkRead(t, clip)

	formats, err := registerClipboardFormats([]string{"PNG", privacyFormats[0]})
	if err != nil {
		t.Fatal(err)
	}
	// A 1x1 32-bit BITMAPINFOHEADER image.
	dib := make([]byte, 44)
	dib[0], dib[4], dib[8], dib[12], dib[14], dib[40] = 40, 1, 1, 1, 32, 0x7F
	content := []keyboard.ClipboardItem{
		{Format: cfDIB, Data: dib},
		{Format: uint32(formats[0]), Data: []byte("png data")},
		{Format: uint32(formats[1]), Data: []byte{1, 0, 0, 0}},
	}
	if err := clip.Write(content, 0); err != nil {
		t.Fatal(err)
	}
	saved, err := clip.Read()
	if err != nil {
		t.Fatal(err)
	}
	sequence := clip.Sequence()
	if err := clip.Write(clip.EncodeText("temp"), 0); err != nil {
		t.Fatal(err)
	}
	if err := clip.Write(saved, 0); err != nil {
		t.Fatal(err)
	}
	if clip.Sequence() == sequence {
		t.Error("Sequence() did not change after writes")
	}
	restored, err := clip.Read()
	if err != nil || !reflect.DeepEqual(restored, saved) {
		t.Fatalf("restored = (%v, %v), want %v", restored, err, saved)
	}
	for _, want := range content {
		if !slices.ContainsFunc(restored, func(item keyboard.ClipboardItem) bool {
			// Windows may round up the size of global memory.
			return item.Format == want.Format && bytes.HasPrefix(item.Data, want.Data)
		}) {
			t.Errorf("format %#x was not restored: %v", want.Format, restored)
		}
	}
}
