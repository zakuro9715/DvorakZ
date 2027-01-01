package tests

import (
	"embed"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed */*.toml */*.dvk multi-tap/exit/*.toml multi-tap/exit/*.dvk
var fixtures embed.FS

var fixtureDirectories = []string{
	"actions",
	"app",
	"clipboard",
	"control",
	"definitions",
	"delay",
	"env",
	"include",
	"key-output",
	"layers",
	"layouts",
	"modifiers",
	"mouse",
	"multi-tap",
	"remaps",
	"tap-dance",
	"unicode",
}

func TestBehavior(t *testing.T) {
	if err := behavior.Run(t, fixtures, fixtureDirectories...); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkBehavior(b *testing.B) {
	if err := behavior.Bench(b, fixtures, fixtureDirectories...); err != nil {
		b.Fatal(err)
	}
}

func TestExitWhileFlushingMultiTap(t *testing.T) {
	if err := behavior.Run(t, fixtures, "multi-tap/exit"); err != nil {
		t.Fatal(err)
	}
}
