package env

import (
	"path/filepath"
	"runtime"

	configerrors "github.com/zakuro9715/DvorakZ/config/errors"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

// Config configures the environment from TOML text.
func Config(t testingT, text string) *Environment {
	t.Helper()
	return New(t).Config(text)
}

// Config configures the environment from TOML text.
func (environment *Environment) Config(text string) *Environment {
	environment.t.Helper()
	return environment.ConfigSource("<input>", text)
}

// ConfigSource configures the environment from TOML text and names its source in diagnostics.
func (environment *Environment) ConfigSource(path, text string) *Environment {
	environment.t.Helper()
	loaded, err := parser.ParseFile(path, []byte(text))
	if err != nil {
		environment.t.Fatalf("\n%s", configerrors.Format(err, environment.color))
	}
	environment.replaceConfig(loaded)
	return environment
}

// LoadConfig configures the environment from a file relative to the calling test source.
func LoadConfig(t testingT, path string) *Environment {
	t.Helper()
	return New(t).loadConfig(path, 2)
}

// LoadConfig configures the environment from a file relative to the calling test source.
func (environment *Environment) LoadConfig(path string) *Environment {
	environment.t.Helper()
	return environment.loadConfig(path, 2)
}

func (environment *Environment) loadConfig(path string, callerSkip int) *Environment {
	environment.t.Helper()
	if !filepath.IsAbs(path) {
		_, file, _, ok := runtime.Caller(callerSkip)
		if !ok {
			environment.t.Fatalf("locate test source for config %q", path)
			return environment
		}
		path = filepath.Join(filepath.Dir(file), path)
	}
	path = filepath.ToSlash(path)
	loaded, err := parser.LoadFile(path)
	if err != nil {
		environment.t.Fatalf("\n%s", configerrors.Format(err, environment.color))
	}
	environment.replaceConfig(loaded)
	return environment
}
