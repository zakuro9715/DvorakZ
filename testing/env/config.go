package env

import (
	"path/filepath"
	"runtime"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
	"github.com/zakuro9715/DvorakZ/config/parser"
)

func newConfiguredEnvironment(t testingT, text string) *Environment {
	t.Helper()
	return New(t).Config(text)
}

// Config configures the environment from TOML text.
func (environment *Environment) Config(text string) *Environment {
	environment.t.Helper()
	return environment.ConfigSource("input.toml", text)
}

// ConfigSource configures the environment from configuration text, choosing .toml or .dvk from path.
func (environment *Environment) ConfigSource(path, text string) *Environment {
	environment.t.Helper()
	loaded, err := parser.ParseFile(path, []byte(text), environment.parserOptions()...)
	return environment.applyParsed(loaded, err)
}

func loadConfig(t testingT, path string) *Environment {
	t.Helper()
	return New(t).loadConfig(path, 3)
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
	loaded, err := parser.LoadFile(path, environment.parserOptions()...)
	return environment.applyParsed(loaded, err)
}

func (environment *Environment) applyParsed(loaded config.Config, err error) *Environment {
	environment.t.Helper()
	if err != nil {
		environment.t.Fatalf("\n%s", diag.FormatError(err, environment.color))
	}
	environment.replaceConfig(loaded)
	return environment
}

func (environment *Environment) parserOptions() []parser.Option {
	if !environment.hasEnv {
		return nil
	}
	vars := environment.envVars
	return []parser.Option{parser.WithLookupEnv(func(key string) (string, bool) {
		val, ok := vars[key]
		return val, ok
	})}
}
