package benchmarks_test

import (
	"embed"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed *.toml
var fixtures embed.FS

func TestBenchmarks(t *testing.T) {
	if err := behavior.Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkBehavior(b *testing.B) {
	if err := behavior.Bench(b, fixtures); err != nil {
		b.Fatal(err)
	}
}
