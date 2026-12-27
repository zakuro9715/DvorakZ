package toml

import (
	"fmt"
	"strings"

	"github.com/zakuro9715/DvorakZ/config/parser/internal/ast"
)

const (
	envPrefix       = "env:"
	envSuffixMarker = ":env:"
)

// parseEnvKey splits the conditions from a key. The base key is empty for an "env:" table.
func parseEnvKey(key string) (baseKey string, conds []ast.EnvCondition, errMsg string) {
	if rest, ok := strings.CutPrefix(key, envPrefix); ok {
		conds, errMsg = parseEnvConditions(key, rest)
		return "", conds, errMsg
	}
	base, suffix, ok := strings.Cut(key, envSuffixMarker)
	if !ok {
		return key, nil, ""
	}
	baseKey = strings.TrimSpace(base)
	if baseKey == "" {
		return "", nil, fmt.Sprintf("invalid env condition key %q: missing key before %q", key, envSuffixMarker)
	}
	conds, errMsg = parseEnvConditions(key, suffix)
	return baseKey, conds, errMsg
}

func parseEnvConditions(fullKey, rest string) ([]ast.EnvCondition, string) {
	parts := strings.Split(rest, envSuffixMarker)
	conds := make([]ast.EnvCondition, len(parts))
	for i, part := range parts {
		cond, ok := ast.ParseEnvCondition(part)
		if cond.Name == "" {
			return nil, fmt.Sprintf("invalid env condition in key %q: missing variable name", fullKey)
		}
		if !ok {
			return nil, fmt.Sprintf("invalid env condition variable name %q in key %q", cond.Name, fullKey)
		}
		conds[i] = cond
	}
	return conds, ""
}
