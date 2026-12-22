package diff

// Tokens returns aligned columns for the expected and actual token sequences.
func Tokens(want, got string) []Column {
	return tokens(want, got)
}

// Format returns aligned, colored expected and actual diff lines.
func Format(want, got string) (string, string) {
	return format(want, got)
}

// NewFormatter returns a formatter with colors enabled.
func NewFormatter() *Formatter {
	return newFormatter()
}
