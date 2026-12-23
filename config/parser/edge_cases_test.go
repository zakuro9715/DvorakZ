package parser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/zakuro9715/DvorakZ/config"
	"github.com/zakuro9715/DvorakZ/config/diag"
)

func parseDVK(data []byte) (config.Config, error) {
	return Parse(data, FormatDVK)
}

func TestIncludeEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("include directory, regular file, and read errors", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		sub := filepath.Join(dir, "subdir")
		require.NoError(t, os.Mkdir(sub, 0o755))
		root := filepath.Join(dir, "config.dvk")
		require.NoError(t, os.WriteFile(root, []byte("include { subdir }\n"), 0o600))
		_, err := LoadFile(root)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "must be a regular file")

		// Path traversing through a regular file triggers non-ErrNotExist resolve error.
		filePath := filepath.Join(dir, "file.dvk")
		require.NoError(t, os.WriteFile(filePath, []byte("global {}\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { file.dvk/child.dvk }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "resolve include")

		// Unquoted path preserves consecutive spaces.
		spacedPath := filepath.Join(dir, "my  file.dvk")
		require.NoError(t, os.WriteFile(spacedPath, []byte("global { remaps { a: b } }\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { my  file.dvk }\n"), 0o600))
		cfg, err := LoadFile(root)
		require.NoError(t, err)
		assert.Contains(t, diag.FormatConfig(cfg), "a -> b")

		// readRegularIncludeFile error branches.
		sp := span{source: &configSource{path: root, data: []byte("include { x }")}, offset: 0, length: 1}
		_, err = readRegularIncludeFile("missing", filepath.Join(dir, "does-not-exist"), sp, io.ReadAll)
		require.Error(t, err)
		_, err = readRegularIncludeFile("dir", sub, sp, io.ReadAll)
		require.Error(t, err)
		_, err = readRegularIncludeFile("file", filePath, sp, func(io.Reader) ([]byte, error) {
			return nil, errors.New("boom")
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boom")
	})

	t.Run("include exceeding max reads", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		leaf := filepath.Join(dir, "leaf.dvk")
		require.NoError(t, os.WriteFile(leaf, []byte("global {}\n"), 0o600))
		var b strings.Builder
		b.WriteString("include {\n")
		for range maxIncludeReads + 1 {
			b.WriteString("  leaf.dvk\n")
		}
		b.WriteString("}\n")
		root := filepath.Join(dir, "config.dvk")
		require.NoError(t, os.WriteFile(root, []byte(b.String()), 0o600))
		_, err := LoadFile(root)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds the limit")
	})

	t.Run("windows namespace path check", func(t *testing.T) {
		t.Parallel()
		sp := span{source: &configSource{path: "a.dvk", data: []byte("include { x }")}, offset: 0, length: 1}
		trav := &includeTraversal{active: make(map[string]bool)}
		_, err := resolveAndLoadIncludeWithOS("windows", "dir/root.dvk", `\\?\C:\foo.dvk`, sp, trav, io.ReadAll)
		require.Error(t, err)
		_, err = resolveAndLoadIncludeWithOS("windows", `\\?\C:\dir\root.dvk`, "sub.dvk", sp, trav, io.ReadAll)
		require.Error(t, err)

		// readRegularIncludeFile error inside resolveAndLoadIncludeWithOS
		dir := t.TempDir()
		leaf := filepath.Join(dir, "leaf.dvk")
		require.NoError(t, os.WriteFile(leaf, []byte("global {}\n"), 0o600))
		_, err = resolveAndLoadIncludeWithOS("linux", filepath.Join(dir, "root.dvk"), "leaf.dvk", sp, trav, func(io.Reader) ([]byte, error) {
			return nil, errors.New("read failed")
		})
		require.Error(t, err)

		err = checkRegularIncludeFile("missing", sp, func() (os.FileInfo, error) {
			return os.Stat(filepath.Join(dir, "missing"))
		})
		require.Error(t, err)
	})

	t.Run("toml merge and src override", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.toml"), []byte("[src]\ndef = ['1', '2']\n[l1]\ndef = ['a', 'b']\n"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "b.toml"), []byte("[src]\ndef = '3 4'\n[l1]\ndef = 'c d'\n"), 0o600))
		root := filepath.Join(dir, "config.dvk")
		require.NoError(t, os.WriteFile(root, []byte("include { a.toml, b.toml }\nsrc { 5 6 }\nl1 { def { x y } }\n"), 0o600))
		cfg, err := LoadFile(root)
		require.NoError(t, err)
		assert.Contains(t, diag.FormatConfig(cfg), "5 -> x")
	})
}

func TestTOMLIncludeEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("toml syntax error", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.toml"), []byte("[global\n"), 0o600))
		root := filepath.Join(dir, "config.dvk")
		require.NoError(t, os.WriteFile(root, []byte("include { bad.toml }\n"), 0o600))
		_, err := LoadFile(root)
		require.Error(t, err)
		var syntaxErr *diag.SyntaxError
		assert.ErrorAs(t, err, &syntaxErr)
	})

	t.Run("toml array table, dotted keys, and primitive types", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		root := filepath.Join(dir, "config.dvk")

		require.NoError(t, os.WriteFile(filepath.Join(dir, "inc_arr.toml"), []byte("include = ['a', 1]\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { inc_arr.toml }\n"), 0o600))
		_, err := LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "inc_empty.toml"), []byte("include = \"\"\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { inc_empty.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "inc_num.toml"), []byte("include = 123\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { inc_num.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		tomlSrc := `
meta = false
global = 2
[[arr]]
x = 1
[arr.sub]
y = 2
[l1]
remaps.a = 1
remaps.b = true
remaps.c = 2020-01-01
remaps.d = 12:00:00
remaps.e = 2020-01-01T00:00:00Z
remaps.f = { send-keys = [
  'a', # comment
  'b',
] }
remaps.g = [
  1,
  true,
]
[l1.actions]
act1 = 1
act2 = { delay = 1 }
act3 = { layer-switch = 1 }
act4 = { keys = [1] }
[l1.tap-dance]
a = 1
[l2]
def = [1]
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "types.toml"), []byte(tomlSrc), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { types.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)
		assert.Equal(t, `"struct {}"`, tomlTypeName(struct{}{}))
		assert.Equal(t, "unknown", (&valueNode{kind: valueOther}).describeType())

		// TOML src.def non-string array element & non-array/string src.def
		require.NoError(t, os.WriteFile(filepath.Join(dir, "src_arr.toml"), []byte("[src]\ndef = [1]\n[l1]\ndef = ['a']\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { src_arr.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "src_num.toml"), []byte("[src]\ndef = 1\n[l1]\ndef = ['a']\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { src_num.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "layer_def_num.toml"), []byte("[src]\ndef = ['1']\n[l1]\ndef = 1\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { layer_def_num.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)
	})

	t.Run("toml tap-dance arrays are target lists", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		tomlPath := filepath.Join(dir, "dance.toml")
		root := filepath.Join(dir, "config.dvk")
		require.NoError(t, os.WriteFile(root, []byte("include { dance.toml }\n"), 0o600))

		require.NoError(t, os.WriteFile(tomlPath, []byte("[global.tap-dance]\na = ['x', 'y']\nb = { to = ['x', ['y', 'z']] }\n"), 0o600))
		cfg, err := LoadFile(root)
		require.NoError(t, err)
		formatted := diag.FormatConfig(cfg)
		assert.Contains(t, formatted, "[a, a] (200ms) -> [x, y]")
		assert.Contains(t, formatted, "[b, b] (200ms) -> [x, inline(multi(keys(y), keys(z)))]")

		for value, message := range map[string]string{
			"['x']":                                 "tap-dance target array must contain at least 2 elements",
			"'x'":                                   "invalid tap-dance entry: expected array or table, got string",
			"{ to = 'x' }":                          `tap-dance "to" must be an array, got string`,
			"{ to = ['x', 'y'], timeout = ['1s'] }": "tap-dance timeout must be a string, got array",
			"{ to = ['x', 'y'], timeout = { a = 'b' } }": "tap-dance timeout must be a string, got table",
		} {
			require.NoError(t, os.WriteFile(tomlPath, []byte("[global.tap-dance]\na = "+value+"\n"), 0o600))
			_, err = LoadFile(root)
			require.ErrorContains(t, err, message)
		}
	})

	t.Run("call as tap-dance timeout", func(t *testing.T) {
		t.Parallel()
		_, err := parseDVK([]byte("global { tap-dance { a { to: x y, timeout: (delay 1s) } } }\n"))
		require.ErrorContains(t, err, "tap-dance timeout must be a string, got action")
	})

	t.Run("toml source and definition edge cases", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		tomlSrc := `
[src]
def = ['1', '{bad']
extra = 1
[global]
def = "a"
[l1]
def = """
# comment

  """
[l2]
def = "a {}"
[l3]
def = "a {{b}}"
[l4]
def = "a b{c}"
[l5]
def = "a } b"
[l6]
def = """\x61 \u0062 \U00000063 \\ \
  d"""
[l7]
def = "{"
[l8]
def = 1
[l9]
def = ["{a", "{_}"]
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "defs.toml"), []byte(tomlSrc), 0o600))
		root := filepath.Join(dir, "config.dvk")
		require.NoError(t, os.WriteFile(root, []byte("include { defs.toml }\n"), 0o600))
		_, err := LoadFile(root)
		require.Error(t, err)

		// Valid TOML escapes, multiline text, and {,} escape in def string
		validToml := "[meta]\ndefault = 'l1'\n[src]\ndef = ['1', '2', '3', '4', '5', '6', '7', '8']\n[l1]\ndef = \"\"\"\r\n\\x61 \\u0062 \\U00000063 \\\\ \\\r\n  d\n{,} _ e\"\"\"\n[l2]\ndef = ['_', '%', '!', '?', '{', '}', '@', 'g']\n[l2.remaps]\n'{' = 'a'\n'C-{' = 'b'\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "valid_esc.toml"), []byte(validToml), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { valid_esc.toml }\n"), 0o600))
		cfg, err := LoadFile(root)
		require.NoError(t, err)
		assert.Contains(t, diag.FormatConfig(cfg), "1 -> a")
		assert.Contains(t, diag.FormatConfig(cfg), "2 -> S-5")
		assert.Contains(t, diag.FormatConfig(cfg), "C-S-[ -> b")

		// Synthetic mismatch span fallback in definition.go
		v := validator{rootSource: &configSource{path: "m.toml", data: []byte(`"abc"`)}}
		node := &valueNode{kind: valueScalar, span: span{source: v.rootSource, offset: 0, length: 5}, fromTOML: true, scalar: "xy"}
		tokens := v.splitTOMLDefinition(node, "l1.def")
		require.Len(t, tokens, 1)
		errNode := &valueNode{kind: valueScalar, span: span{source: v.rootSource, offset: 0, length: 5}, fromTOML: true, scalar: "{bad"}
		require.Nil(t, v.splitTOMLDefinition(errNode, "l1.def"))
		require.NotEmpty(t, v.issues)
		invalidCRLF := "[src]\ndef = ['1', '2']\n[l1]\ndef = \"\"\"a\r\n{bad\"\"\"\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "bad_crlf.toml"), []byte(invalidCRLF), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { bad_crlf.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		// Valid TOML CRLF definition triggers sliceTOMLDefSpan length mismatch fallback on tokens.
		validCRLF := "[src]\ndef = ['1', '2']\n[l1]\ndef = \"\"\"a\r\nb\"\"\"\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "valid_crlf.toml"), []byte(validCRLF), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { valid_crlf.toml }\n"), 0o600))
		cfg, err = LoadFile(root)
		require.NoError(t, err)
		assert.Contains(t, diag.FormatConfig(cfg), "1 -> a")
	})

	t.Run("toml missing src def and empty array src", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		root := filepath.Join(dir, "config.dvk")

		require.NoError(t, os.WriteFile(filepath.Join(dir, "nosrcdef.toml"), []byte("[src]\n[l1]\ndef = ['a']\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { nosrcdef.toml }\n"), 0o600))
		_, err := LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "arrsrc.toml"), []byte("[src]\ndef = []\n[l1]\ndef = ['a']\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { arrsrc.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "badsrc.toml"), []byte("src = 1\n[l1]\ndef = ['a']\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { badsrc.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "badmeta.toml"), []byte("meta = 1\nl1 = 2\n"), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { badmeta.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)
	})

	t.Run("toml action tables", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		root := filepath.Join(dir, "config.dvk")

		validTOML := `
[meta]
default = 'base'
[src]
def = ['a', 'b']
[base]
def = ['ctrl c', { _ = [] }]
[base.remaps]
r = 'ctrl c'
[base.actions]
a1 = { noop = [] }
a2 = { _ = [] }
a3 = { send-keys = 'a b' }
a4 = { keys = ['ctrl', 'c'] }
a5 = { delay = '10ms' }
a6 = { delay = ['20ms'] }
a7 = { layer-switch = 'base' }
a8 = { layer-toggle = ['base'] }
a9 = 'ctrl c'
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "actions.toml"), []byte(validTOML), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { actions.toml }\n"), 0o600))
		cfg, err := LoadFile(root)
		require.NoError(t, err)
		assert.Contains(t, diag.FormatConfig(cfg), "a3: send-keys(a, b)")

		invalidTOML := `
[src]
def = ['a']
[base]
[base.actions]
e1 = {}
e2 = { noop = 'a' }
e3 = { _ = 'a' }
e4 = { send-keys = [] }
e5 = { send-keys = [1] }
e6 = { send-keys = '   ' }
e7 = { send-keys = 'unknown' }
e8 = { keys = ['a', 'unknown'] }
e9 = { delay = [] }
e10 = { delay = [1] }
e11 = { delay = 'bad' }
e12 = { delay = '0ms' }
e13 = { layer-switch = '' }
e14 = { layer-toggle = 'missing' }
e15 = { unknown = [] }
e16 = []
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "bad_actions.toml"), []byte(invalidTOML), 0o600))
		require.NoError(t, os.WriteFile(root, []byte("include { bad_actions.toml }\n"), 0o600))
		_, err = LoadFile(root)
		require.Error(t, err)
	})
}

func TestLexerSyntaxErrorsAndEdgeCases(t *testing.T) {
	t.Parallel()

	invalidSyntax := []string{
		"include: base.dvk\n",
		"include: [base.dvk]\n",
		"include {}\ninclude {}\n",
		"include { a.dvk\n",
		"include { , }\n",
		"include { /* unclosed",
		"include { a.dvk /* unclosed",
		"include { \"a\" \"b\" }\n",
		"include { \"a\" /* unclosed",
		"include { \"unterminated",
		"include { \"a.dvk\" extra }\n",
		"include { a.dvk /* c */ b.dvk }\n",
		"include: /* bad",
		"include:\n",
		"meta {} \nmeta {}\n",
		"src {} \nsrc {}\n",
		"global {} \nglobal {}\n",
		"l1 {} \nl1 {}\n",
		"layer l1 {} \nlayer l1 {}\n",
		"foo: bar\n",
		"foo: /* unclosed",
		"foo:",
		"foo bar {}\n",
		"foo\n",
		"foo",
		"layer /* bad",
		"layer: bar\n",
		"layer\n",
		"layer",
		"layer \"unterminated\n",
		": bar\n",
		"global /* unclosed",
		"global {\n  // comment\n  /* unclosed",
		"global { a",
		"global { a: b",
		"global { : b }\n",
		"global { a }\n",
		"global { a: }\n",
		"global { a: ",
		"global { a: /* unclosed",
		"global { a: \"b\" c }\n",
		"global { a: \"b\" /* unclosed",
		"global { remaps { a: b\n remaps {} }\n",
		"global { remaps { a: b\n a: c } }\n",
		"global { remaps {} \n remaps {} }\n",
		"global { remaps { a: \"b\" \"c\" } }\n",
		"global { remaps { a: \"b\" /* unclosed",
		"global { remaps { a: \"b\"",
		"global { actions { a: (x",
		"global { actions { a: ((x)) } }\n",
		"global { actions { a: ((ctrl c)) } }\n",
		"global { actions { a: send-keys \"a\"b } }\n",
		"global { actions { a: send-keys \"a\"\"b\" } }\n",
		"src { {,}x }\n",
		"src { \"a\"b }\n",
		"src { a\"b\" }\n",
		"src { \"unterminated }\n",
		"src { 1 }\nl1 { def { {,}x } }\n",
		"src { 1 }\nl1 { def { (a)b } }\n",
		"src { 1 }\nl1 { def { (a)(b) } }\n",
		"src { 1 }\nl1 { def { \"a\"b } }\n",
		"src { 1 }\nl1 { def { a\"b\" } }\n",
		"src { 1 }\nl1 { def { \"unterminated } }\n",
		"global { tap-dance { a: x(y) } }\n",
		"global { tap-dance { a: (x)y } }\n",
		"global { tap-dance { a: \"x\"y } }\n",
		"global { taps { \"a\"b c: d } }\n",
		"global { taps { \"unterminated a: b } }\n",
		"global { taps { \"a\"",
		"global { taps { a /* unclosed",
		"global { taps { /* unclosed",
		"global { taps { a: b",
		"global { tap-dance { a: (x)",
		"global { tap-dance { a: \"x\"",
		"src { \"a\"",
		"global { remaps { a: b } extra }\n",
		"global { remaps { /* unclosed",
		"meta: {}\n",
		"src: {}\n",
		"global: {}\n",
		"main: {}\n",
		"layer: {}\n",
		"layer other: {}\n",
		"\"layer#name\": {}\n",
		"include: { a: b }\n",
		"l1 { def: { a } }\n",
		"l1 { def-0: { a } }\n",
		"l1 { def:ctrl: { a } }\n",
		"l1 { \"def:shift\": { a } }\n",
		"global { remaps: { a: b } }\n",
		"global { taps { a b: { to: c } } }\n",
		"global { remaps: { a: ({ x: 1 }) } }\n",
		"global { remaps { a: b, c } }\n",
		"global { actions { b {\n { send-keys: x }\n 10ms\n}\n}\n}\n",
		"global { remaps { a { x: \"b\" \"c\" } } }\n",
		"global { remaps { a { x: y\n x: z } } }\n",
		"global { remaps { a { x: y\n z } } }\n",
		"global { remaps { a { x: 1 extra } } }\n",
		"global { remaps { a {\n  /* unclosed",
		"global { remaps { a { x: 1\n  /* unclosed",
		"global { remaps { a { b\n",
		"global { remaps { a { b } }\n  /* unclosed",
		"global { remaps { a { b: c } /* unclosed",
		"global { remaps { a { b /* unclosed",
		"global { remaps { a { b: 1 } extra }\n",
		"global { remaps { a { \"b\"\n",
		"global { remaps { a { \"b\" /* unclosed",
		"global { remaps { a { \"unterminated\n} } }\n",
		"global { remaps { a { x /* unclosed\n} } }\n",
		"global { remaps { a { x: 1, } }\n",
		"global { remaps { a { x\n  \"y\": 1 } } }\n",
		"global { remaps { a { send-keys \"unterminated\n} } }\n",
		"global { remaps { a { send-keys x",
		"global { remaps { a { ",
		"global { remaps { a { \"b\" \"c\" } } }\n",
		"global { remaps { a { x: 1, y: 2 } } }\n",
		"global { remaps { a {\n  b\n  /* unclosed",
		"global { remaps { a {\n  b\n  \"unterminated",
		"global { remaps { a {\n  b\n  \"c\" extra",
		"global { remaps { a {\n  \"b\" \"c\"\n} } }\n",
		"global { remaps { a {\n  b /* unclosed",
		"global { remaps { a { (send-keys x) extra } } }\n",
		"global { remaps { a { (send-keys x) /* unclosed",
		"global { remaps { a: send-keys /* unclosed\n} }\n",
		"global { remaps { a: send-keys \"unterminated\n} }\n",
		"global { remaps { a: \"unterminated\n} }\n",
		"global { remaps { a: \"unterminated",
		"global { remaps { a: \"bad\\",
		"global { remaps { a: \"\\q\" } }\n",
		"global { remaps { a: \"\\x",
		"global { remaps { a: \"\\x1\" } }\n",
		"global { remaps { a: \"\\xzz\" } }\n",
		"global { remaps { a: \"\\Uffffffff\" } }\n",
		"global {\n  // trailing newline before EOF\n",
		"src { a b",
		"src { {a\n}",
		"src { {a",
		"src { {{a}} }",
		"src { {} }",
		"src { a{b} }",
		"src { /* unclosed",
		"global { def: /* unclosed",
		"global { remaps { a: b /* unclosed",
		"global { remaps { a: /* unclosed",
		"global { remaps { a /* unclosed",
		"global { a /* unclosed",
		"global { a\n  /* unclosed",
		"global { remaps { a: send-keys /* c */ b\n",
		"l1 { a\n",
		"l1 { : a }\n",
		"l1 { a }\n",
		"l1 { a /* unclosed",
		"l1 { def: (a,) }\n",
		"l1 { def-0: (a,) }\n",
		"l1 { def:ctrl: (a,) }\n",
		"l1 { def: a b }\n",
		"l1 { def:a b }\n",
		"l1 { def: /* unclosed",
		"l1 { def:ctrl: /* unclosed",
		"l1 { def:",
		"l1 { def:ctrl /* unclosed",
		"l1 { def {\n",
		"l1 { def { a }\n",
		"l1 { def { /* unclosed",
		"l1 { def { a(b) }\n",
		"l1 { def { ) }\n",
		"l1 { def { (unclosed }\n",
		"l1 { def { a{b} }\n",
		"l1 { def { ( /* unclosed }\n",
		"l1 { def { ((a) extra) } }\n",
		"l1 { def { (a, b\n",
		"l1 { def { (a, b /* unclosed }\n",
		"l1 { def { {{a}} }\n",
		"l1 { def { {a\n}\n",
		"l1 { def { {a",
		"l1 { def { {} }\n",
		"global { actions { a: (unclosed } }\n",
		"global { actions { a: (,) } }\n",
		"global { actions { a: (a, , b) } }\n",
		"global { actions { a: (a\n } }\n",
		"global { actions { a: (a /* unclosed ) } }\n",
		"global { actions { a: ((x) extra) } }\n",
		"global { actions { a: ((x) /* unclosed) } }\n",
		"global { actions { a: ({bad) } }\n",
		"global { actions { a: (\"unterminated) } }\n",
		"global { actions { a: ( /* unclosed ) } }\n",
		"global { actions { a: (noop /* unclosed ) } }\n",
		"global { actions { a: (send-keys (a)) } }\n",
		"global { actions { a: (a(b)) } }\n",
		"global { remaps { : a } }\n",
		"global { remaps { \"unterminated\n",
		"global { tap-dance { a: \n } }\n",
		"global { tap-dance { a: x /* unclosed } }\n",
		"global { tap-dance { a: \"unterminated } }\n",
		"global { tap-dance { a: { b: 1 } } }\n",
		"global { tap-dance { a { /* unclosed",
		"global { tap-dance { a {\n",
		"meta { a /* unclosed",
		"global { remaps { ,: a } }\n",
		"global { remaps { C-,: a } }\n",
		"global { remaps { a: , } }\n",
		"global { remaps { a: ,x } }\n",
		"global { remaps { a: C-,, b: x } }\n",
		"global { taps { , ,: a } }\n",
		"global { taps { a ,: x } }\n",
		"global { tap-dance { a: , x } }\n",
		"global { tap-dance { a: x , y } }\n",
	}
	for _, input := range invalidSyntax {
		_, err := parseDVK([]byte(input))
		require.Error(t, err, "expected syntax error for:\n%s", input)
	}

	// Valid edge-case syntax: EOF include, block comments in def, escapes \n \t \r
	validConfigs := []string{
		"include { \"base.dvk\" }",
		"include { \"base.dvk\" } // comment\n",
		"include {\n  \"base.dvk\" // comment\n  base.dvk /* c */\n}\n",
		"src { // line\n a /* c */ b }\n",
		"src { {'} {,} }\n",
		"src { 1 2 }\nl1 { def-ctrl { a | (_) } }\nl2 { def-a { b _ } }\nl3 { def { {[} /* c */ {]} } }\nl4 { def { [/* c */ ] } }\nl5 { def { [|] } }\nl6 { def { [// c\n ] } }\nmeta { default: l1 }\n",
		"global {\n  actions {\n    a: (noop)\n    b: (\"@a\",\n      (send-keys y)\n    )\n    c: (send-keys \"a\",\n      10ms\n    )\n    d: (send-keys x,\n      pause)\n    e: (send-keys x // c\n      , pause)\n    f: (send-keys x/* c */ // line\n    )\n    g: (send-keys /* c */ a)\n    h: (\"b\",\n      10ms\n    )\n    i: (send-keys x // line\n      y)\n    j: (a,)\n    k: ((ctrl c), 25ms, _)\n  }\n  remaps {\n    a: [\n    b: ]\n    c: ([, ])\n  }\n  taps {\n    a b { to: c, }\n  }\n}\n",
		"global {\n  actions {\n    a: noop\n  }\n  remaps {\n    a: (@a, 10ms)\n  }\n}\n",
		"global { remaps { a: ] } }\n",
		"global {\n  tap-dance {\n    a: x/* c */ | \"y\" (ctrl c) (send-keys z, 10ms)\n    b { to: 1 2 }\n  }\n}\n",
		"\"\\n\\t\\r\" {}\n",
		"src { / }\nbase { def { # } }\n",
		"src { 1 }\nl1 { def { {_} } }\n",
		"src { \",\" \"'\" \"[\" \"]\" }\nbase {\n  def { \"|\" \"(\" \")\" \"{\" }\n  def-ctrl { \"_\" {|} {(} {)} }\n}\n",
		"global {\n  actions {\n    a1: noop\n    a2: \"{\"\n    a3: {:}\n    a4: {@}\n    a5: {\"}\n    a6: send-keys \"{\" \"}\" \"C-{\"\n  }\n  remaps {\n    \"{\": \"}\"\n    \"C-{\": @\n    \"@\": {:}\n    \"}\": {_}\n    \"a\": \"b\"\n  }\n  taps {\n    a {,}: x\n    b \",\": y\n    \",\" a: z\n    a /* c */ b: w\n    \"x y\": @\n  }\n  tap-dance {\n    q w e {\n      to {\n        @a1\n        (send-keys x, 10ms)\n        @\n      }\n      timeout: 300ms\n    }\n  }\n}\n",
		"global { remaps { a: b /* outer /* inner */ outer */ }\n}\n",
	}
	for i, input := range validConfigs {
		if i <= 2 {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "base.dvk"), []byte("global {}\n"), 0o600))
			root := filepath.Join(dir, "config.dvk")
			require.NoError(t, os.WriteFile(root, []byte(input), 0o600))
			_, err := LoadFile(root)
			require.NoError(t, err)
			continue
		}
		_, err := parseDVK([]byte(input))
		require.NoError(t, err, input)
	}
}

func TestValidationAndActionLimits(t *testing.T) {
	t.Parallel()

	t.Run("validation branches", func(t *testing.T) {
		t.Parallel()
		for _, input := range []string{
			"global { def { a } }\n",
			"l1 { def-ctrl { a } }\n",
			"src {}\n",
			"src { 1 }\nl1 { def {} }\n",
			"src { 1 }\nl1 { def { (unknown) } }\n",
			"src { 1 }\nl1 { def { {bad} } }\n",
			"src { 1 }\nl1 { def { ((ctrl unknown),) } }\n",
			"src { 1 }\nl1 { def { \"@missing\" } }\n",
			"l1 {}\nl2 {}\n",
			"meta {}\nl1 {}\nl2 {}\n",
			"meta { default: (l1, l2) }\nl1 {}\n",
			"meta { default: \"\" }\nl1 {}\n",
			"global { actions: bad\n remaps: bad\n taps: bad\n tap-dance: bad }\n",
			"global { def-ctrl-shift { a }\n def-shift-ctrl { b } }\nsrc { 1 }\n",
			"global {\n  actions {\n    a: (_ x)\n    b: _ x\n    c: ++1s\n    d: .s\n    e: -5ms\n    f: +0ms\n    g: (send-keys \"\")\n    h: (send-keys \"   \")\n    i: send-keys {bad\n    j: (keys a unknown)\n    k: (layer-toggle missing)\n    l: ()\n    m: \"ctrl unknown\"\n    n: (delay 0ms)\n    o: \"{pause}\"\n    p: (send-keys \"{pause}\")\n  }\n}\n",
			"global {\n  actions {\n    pass: _\n    m1: (@pass, @pass)\n  }\n  remaps {\n    a: (@pass, _)\n    b: (send-keys x, _)\n    c: ()\n    d: ctrl unknown\n    e: \"{}\"\n    f: \"{a{b}}\"\n    g: \"a{b}\"\n    h { noop: a }\n    i: (@missing,)\n    j: \"{pause}\"\n  }\n  taps {\n    \"{bad a\": 1\n    a {bad: 1\n    C-ctrl a: 1\n    a a: \"\"\n    b b { to: unknown }\n    \"a\": 1\n  }\n  tap-dance {\n    \"\": 1 2\n    \"{bad\": 1 2\n    a { timeout: 0ms }\n    b: (unknown, 2)\n    c { to: (1,), timeout: 100ms }\n    d: (send-keys x)\n    e { to: () }\n    f { to { x: 1 } }\n    g: unknown1 unknown2\n    h { to: unknown1 unknown2 }\n    i { to { a } }\n    j { extra { x: 1 } }\n  }\n}\n",
		} {
			_, err := parseDVK([]byte(input))
			require.Error(t, err, input)
		}

		// Test lineText out-of-range and valid line after trailing newline error path
		assert.Empty(t, lineText([]string{"a"}, 2))
		_, err := parseDVK([]byte("global { remaps { a: \n"))
		require.Error(t, err)
		assert.Contains(t, diag.FormatError(err, false), "expected value")
	})

	t.Run("action reference step limit 4096", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		b.WriteString("global {\n  actions {\n    a0: send-keys a\n")
		for i := 1; i <= 13; i++ {
			fmt.Fprintf(&b, "    a%d: (@a%d, @a%d)\n", i, i-1, i-1)
		}
		b.WriteString("  }\n}\n")
		_, err := parseDVK([]byte(b.String()))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds the limit")
	})

	t.Run("config total reference cost limit 65536", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		b.WriteString("global {\n  actions {\n    k32: send-keys")
		for range 32 {
			b.WriteString(" a")
		}
		b.WriteString("\n    a0: (@k32, @k32)\n")
		for i := 1; i <= 10; i++ {
			fmt.Fprintf(&b, "    a%d: (@a%d, @a%d)\n", i, i-1, i-1)
		}
		for i := range 2 {
			fmt.Fprintf(&b, "    u%d: (@a10,)\n", i)
		}
		b.WriteString("  }\n}\n")
		_, err := parseDVK([]byte(b.String()))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "configuration limit")
	})
}
