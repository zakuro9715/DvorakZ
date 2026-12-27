package keys

import (
	"strings"
	"testing"
)

func TestKeyNamesAreUnique(t *testing.T) {
	t.Parallel()

	seenNames := make(map[string]bool)
	seenKeys := make(map[Key]bool)
	for _, entry := range keyNames {
		if seenKeys[entry.key] {
			t.Errorf("duplicate key %#v (%q)", entry.key, entry.name)
		}
		seenKeys[entry.key] = true
		for _, name := range append([]string{entry.name}, entry.aliases...) {
			if seenNames[name] {
				t.Errorf("duplicate key name %q", name)
			}
			seenNames[name] = true
			if name != strings.ToLower(name) {
				t.Errorf("key name %q must be lowercase", name)
			}
		}
	}
	for name := range usShiftedKeys {
		if seenNames[name] {
			t.Errorf("shifted key name %q duplicates a key name", name)
		}
	}
}
