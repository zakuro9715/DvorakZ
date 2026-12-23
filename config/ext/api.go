// Package ext classifies configuration file extensions.
//
// Extensions that are neither TOML nor unsupported are read as DVK.
package ext

// IsTOML reports whether extension, such as ".toml", is read as TOML. Case is ignored.
func IsTOML(extension string) bool {
	return contains(toml, extension)
}

// IsUnsupported reports whether extension, such as ".yaml", belongs to a known unsupported format. Case is ignored.
func IsUnsupported(extension string) bool {
	return contains(unsupported, extension)
}
