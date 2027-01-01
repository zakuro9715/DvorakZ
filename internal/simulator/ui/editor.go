package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/zakuro9715/DvorakZ/config/formats"
)

// splitCommand splits a command line on whitespace outside single or double quotes.
// Backslashes are kept as is because they separate Windows paths.
func splitCommand(command string) []string {
	var quote rune
	var fields []string
	var field strings.Builder
	flush := func() {
		if field.Len() > 0 {
			fields = append(fields, field.String())
			field.Reset()
		}
	}
	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote = r
		case quote == 0 && unicode.IsSpace(r):
			flush()
		default:
			field.WriteRune(r)
		}
	}
	flush()
	return fields
}

func resolveEditorCommand(getenv func(string) string, lookPath func(string) (string, error)) (string, []string) {
	for _, envName := range []string{"VISUAL", "EDITOR"} {
		value := strings.TrimSpace(getenv(envName))
		if value == "" {
			continue
		}
		// An unquoted path may contain spaces.
		if _, err := lookPath(value); err == nil {
			return value, nil
		}
		if fields := splitCommand(value); len(fields) > 0 {
			return fields[0], fields[1:]
		}
	}
	if runtime.GOOS == "windows" {
		return "notepad", nil
	}
	for _, candidate := range []string{"nvim", "vim", "nano", "vi"} {
		if _, err := lookPath(candidate); err == nil {
			return candidate, nil
		}
	}
	return "vi", nil
}

func defaultEditorCmd(path string) *exec.Cmd {
	name, args := resolveEditorCommand(os.Getenv, exec.LookPath)
	cmdArgs := make([]string, 0, len(args)+1)
	cmdArgs = append(cmdArgs, args...)
	cmdArgs = append(cmdArgs, path)
	return exec.Command(name, cmdArgs...)
}

// isGUIEditor reports whether cmd is known to open its own window.
func isGUIEditor(cmd *exec.Cmd) bool {
	name := strings.ToLower(filepath.Base(cmd.Path))
	switch extension := filepath.Ext(name); extension {
	case ".exe", ".cmd", ".bat":
		name = strings.TrimSuffix(name, extension)
	}
	switch name {
	case "code", "code-insiders", "codium", "vscodium", "cursor", "windsurf", "zed", "zeditor",
		"subl", "sublime_text", "gvim", "mvim", "gedit", "gnome-text-editor", "kate", "kwrite",
		"mousepad", "xed", "pluma", "geany", "bbedit", "mate", "notepad", "notepad++":
		return true
	default:
		return false
	}
}

func writeConfigFile(path, source string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return os.WriteFile(path, []byte(source), 0o644) // There is no file to protect yet.
	}
	return replaceFile(target, source)
}

// replaceFile swaps in the new content at once, so that a failed write keeps the
// old file and other programs never read a partial one.
func replaceFile(path, source string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("cannot overwrite non-regular file %q", path)
	}
	// Renaming would also replace a read-only file, so check for write access.
	existing, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err := existing.Close(); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	_, err = temp.WriteString(source)
	err = errors.Join(err, temp.Sync(), temp.Close(), os.Chmod(temp.Name(), info.Mode().Perm()))
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, path[1:]), nil
}

func formatLabel(format formats.Format) string {
	return strings.ToUpper(string(format))
}

func toggleFormat(format formats.Format) formats.Format {
	if format.Canonical() == formats.TOML {
		return formats.DVK
	}
	return formats.TOML
}
