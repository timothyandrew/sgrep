// Package sgrep counts the number of lines in a buffer that contain a given
// literal byte pattern. It exposes both a portable scalar implementation and,
// on amd64 with AVX-512BW, a SIMD implementation that scans 64 bytes per
// iteration using two anchor-byte compares.
package sgrep

import "bytes"

// CountLinesScalar counts the number of newline-delimited lines in haystack
// that contain at least one occurrence of pattern. A trailing line without a
// terminating '\n' still counts. Matches that span newlines are impossible
// because pattern is treated as opaque bytes; if pattern itself contains a
// '\n' the count will be 0 by definition (a single line cannot contain a
// newline character).
func CountLinesScalar(haystack, pattern []byte) int {
	if len(pattern) == 0 || len(haystack) == 0 {
		return 0
	}
	if bytes.IndexByte(pattern, '\n') >= 0 {
		return 0
	}
	count := 0
	pos := 0
	for pos < len(haystack) {
		idx := bytes.Index(haystack[pos:], pattern)
		if idx < 0 {
			break
		}
		count++
		nl := bytes.IndexByte(haystack[pos+idx:], '\n')
		if nl < 0 {
			break
		}
		pos += idx + nl + 1
	}
	return count
}
