package ext_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/zakuro9715/DvorakZ/config/ext"
)

func TestIsTOML(t *testing.T) {
	t.Parallel()

	for _, extension := range []string{".toml", ".TOML"} {
		assert.True(t, ext.IsTOML(extension), extension)
	}
	for _, extension := range []string{"", ".dvk", ".yaml"} {
		assert.False(t, ext.IsTOML(extension), extension)
	}
}

func TestIsUnsupported(t *testing.T) {
	t.Parallel()

	for _, extension := range []string{".yaml", ".YAML", ".ini", ".hcl", ".ahk"} {
		assert.True(t, ext.IsUnsupported(extension), extension)
	}
	for _, extension := range []string{"", ".dvk", ".toml", ".conf", ".txt", ".kbd", ".keymap"} {
		assert.False(t, ext.IsUnsupported(extension), extension)
	}
}
