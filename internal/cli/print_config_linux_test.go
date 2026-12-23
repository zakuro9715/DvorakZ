package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/zakuro9715/DvorakZ/config/parser"
)

func TestPrintConfigTTY(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[base]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const want = "[base]\n[meta]\ndefault = 'base'\n"
	ansi := regexp.MustCompile("\x1b\\[[0-9;]*m")
	for _, test := range []struct {
		name, term, noColor string
		colored             bool
	}{
		{name: "color", term: "xterm", colored: true},
		{name: "no color", term: "xterm", noColor: "1"},
		{name: "dumb terminal", term: "dumb"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("TERM", test.term)
			t.Setenv("NO_COLOR", test.noColor)
			master, slave := openPrintConfigPTY(t)
			printErr := printConfig(slave, path, parser.FormatAuto, parser.FormatAuto)
			closeErr := slave.Close()
			if err := errors.Join(printErr, closeErr); err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(master)
			// Linux reports EIO on the master when the last slave closes.
			if err != nil && !errors.Is(err, unix.EIO) {
				t.Fatal(err)
			}
			if got := ansi.Match(data); got != test.colored {
				t.Fatalf("output = %q, want ANSI colors = %t", data, test.colored)
			}
			if got := strings.ReplaceAll(ansi.ReplaceAllString(string(data), ""), "\r\n", "\n"); got != want {
				t.Fatalf("output = %q, want %q", got, want)
			}
		})
	}
}

func openPrintConfigPTY(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		t.Skipf("pseudoterminal unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = master.Close() })
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := os.OpenFile(filepath.Join("/dev/pts", strconv.Itoa(number)), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return master, slave
}
