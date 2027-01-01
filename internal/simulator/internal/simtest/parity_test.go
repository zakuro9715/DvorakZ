package simtest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRunParitySuiteSelf(t *testing.T) {
	RunParitySuite(t, func(t *testing.T, cfg Config) Driver {
		t.Helper()
		return newReferenceDriver(t, cfg)
	})
}

func TestSortedKeys(t *testing.T) {
	assert.Nil(t, SortedKeys(nil))
	assert.Equal(t, []string{"a", "c"}, SortedKeys(map[string]bool{
		"c": true,
		"b": false,
		"a": true,
	}))
}
