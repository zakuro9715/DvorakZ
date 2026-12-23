//go:build windows && e2e

package env

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

const otherWindowEnv = "DVORAKZ_E2E_OTHER_WINDOW"

func copyExecutable(t *testing.T, executable string) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other-window.exe")
	binary, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, binary, 0o700); err != nil {
		t.Fatal(err)
	}
	return other
}

func newOtherWindow(t *testing.T) uintptr {
	t.Helper()
	if os.Getenv(otherWindowEnv) != "1" {
		t.Skip("run by the parent window test")
	}
	var ready [1]byte
	if _, err := io.ReadFull(os.Stdin, ready[:]); err != nil {
		t.Fatal(err)
	}
	restore := saveForeground(t)
	window := newReceiver(t)
	t.Cleanup(restore)
	return window
}

func runOtherWindow(t *testing.T, executable, testName string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, executable, "-test.run=^"+regexp.QuoteMeta(testName)+"$", "-test.v")
	child.Env = append(os.Environ(), otherWindowEnv+"=1")
	var output bytes.Buffer
	child.Stdout, child.Stderr = &output, &output
	stdin, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	allowProcessForeground(t, child.Process.Pid)
	if _, err := stdin.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("other window: %v\n%s", err, output.String())
	}
	t.Log(output.String())
}
