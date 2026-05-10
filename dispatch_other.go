//go:build !amd64

package sgrep

// HasAVX512 is always false on non-amd64 architectures.
const HasAVX512 = false

// CountLines is the scalar implementation on non-amd64 platforms.
func CountLines(haystack, pattern []byte) int {
	return CountLinesScalar(haystack, pattern)
}

// CountLinesAVX512 falls back to the scalar implementation off amd64 so callers
// don't need build-tagged dispatch.
func CountLinesAVX512(haystack, pattern []byte) int {
	return CountLinesScalar(haystack, pattern)
}
