//go:build windows && e2e

package env

import (
	"bufio"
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

const (
	otherWindowEnv   = "DVORAKZ_E2E_OTHER_WINDOW"
	otherWindowReady = "other window ready\n"
)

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
	// Initialize the child's GUI state before the parent grants foreground access.
	restore := saveForeground(t)
	if _, err := io.WriteString(os.Stderr, otherWindowReady); err != nil {
		t.Fatal(err)
	}
	var granted [1]byte
	if _, err := io.ReadFull(os.Stdin, granted[:]); err != nil {
		t.Fatal(err)
	}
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
	child.Stdout = &output
	stderr, err := child.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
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
	childErrors := bufio.NewReader(stderr)
	ready, err := childErrors.ReadString('\n')
	if err != nil || ready != otherWindowReady {
		t.Fatalf("waiting for other window readiness: got %q (%v)", ready, err)
	}
	allowProcessForeground(t, child.Process.Pid)
	if _, err := stdin.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	diagnostics, readErr := io.ReadAll(childErrors)
	if err := child.Wait(); err != nil {
		t.Fatalf("other window: %v\n%s%s", err, output.String(), diagnostics)
	}
	if readErr != nil {
		t.Fatalf("read other window diagnostics: %v", readErr)
	}
	t.Logf("%s%s", output.String(), diagnostics)
}
