package examples_test

import (
	"embed"
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/behavior"
)

//go:embed *.toml *.dvk
var fixtures embed.FS

func TestConfigAndBehavior(t *testing.T) {
	if err := behavior.Run(t, fixtures); err != nil {
		t.Fatal(err)
	}
}
