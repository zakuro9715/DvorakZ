package configtests

import (
	"testing"

	"github.com/zakuro9715/DvorakZ/testing/configtest"
)

func TestConfigValid(t *testing.T) {
	if err := configtest.RunValid(t, "valid"); err != nil {
		t.Fatal(err)
	}
}

func TestConfigErrors(t *testing.T) {
	if err := configtest.RunErrors(t, "errors"); err != nil {
		t.Fatal(err)
	}
}

func TestConfigWarnings(t *testing.T) {
	if err := configtest.RunWarnings(t, "warnings"); err != nil {
		t.Fatal(err)
	}
}
