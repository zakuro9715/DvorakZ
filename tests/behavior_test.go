package tests

import (
	"embed"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed *.toml
var fixtures embed.FS

func TestBehavior(t *testing.T) {
	if err := behavior.Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkBehavior(b *testing.B) {
	if err := behavior.Bench(b, fixtures); err != nil {
		b.Fatal(err)
	}
}
