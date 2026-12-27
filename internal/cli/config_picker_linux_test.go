package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfigPickerRequiresTerminalOutput(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range defaultConfigNames {
		path := filepath.Join(filepath.Dir(executable), name)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	master, slave := openPrintConfigPTY(t)
	t.Cleanup(func() { _ = slave.Close() })

	var output strings.Builder
	command := newCommand(nil)
	command.Reader, command.Writer, command.ErrWriter = slave, &output, &output
	err = command.Run(t.Context(), []string{"dvorakz", "--print-config"})
	if err == nil || !strings.Contains(err.Error(), "--config") {
		t.Errorf("expected --config guidance, got %v", err)
	}
	if output.Len() != 0 {
		t.Errorf("unexpected output %q", output.String())
	}

	go func() {
		// Enter is only recognized once the picker has switched the terminal to raw mode.
		var screen strings.Builder
		buf := make([]byte, 1024)
		sent := false
		for {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			screen.Write(buf[:n])
			if !sent && strings.Contains(screen.String(), "Select") {
				_, _ = master.WriteString("\r")
				sent = true
			}
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	command = newCommand(nil)
	command.Reader, command.Writer, command.ErrWriter = slave, &output, slave
	if err := command.Run(ctx, []string{"dvorakz", "--print-config"}); err != nil {
		t.Errorf("picker failed on a terminal: %v", err)
	}
}
