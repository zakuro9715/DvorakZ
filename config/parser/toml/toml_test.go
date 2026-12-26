package toml

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTypeNameFallback(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `"struct {}"`, typeName(struct{}{}))
}
