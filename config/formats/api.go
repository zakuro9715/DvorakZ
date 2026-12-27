// Package formats defines configuration file formats and selects them from names or file paths.
package formats

// Format identifies a configuration file format.
type Format string

// Supported configuration formats.
const (
	// Auto selects the format from the file extension.
	Auto Format = ""
	DVK  Format = "dvk"
	// DvorakZ is an alias for DVK.
	DvorakZ Format = "dvorakz"
	TOML    Format = "toml"
)

// Canonical returns the underlying format for an alias.
func (f Format) Canonical() Format {
	if f == DvorakZ {
		return DVK
	}
	return f
}

// Parse validates and normalizes an explicit configuration format name.
func Parse(name string) (Format, error) {
	return parse(name)
}

// FromPath selects the configuration format for path from its extension.
// Paths with a .toml extension (case-insensitive) return TOML, known unsupported
// formats such as .yaml return an error, and all other paths return DVK.
func FromPath(path string) (Format, error) {
	return fromPath(path)
}

// Resolve selects the format for path when format is Auto, or validates format otherwise.
func Resolve(path string, format Format) (Format, error) {
	return resolve(path, format)
}
