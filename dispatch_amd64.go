package sgrep

import (
	"bytes"

	"golang.org/x/sys/cpu"
)

// HasAVX512 reports whether the AVX-512 line-counter is available on this CPU.
// AVX-512BW is required for 64-byte byte-granular compares (VPCMPEQB ZMM) and
// 64-bit mask registers (KANDQ/KMOVQ).
var HasAVX512 = cpu.X86.HasAVX512F && cpu.X86.HasAVX512BW

// CountLines dispatches to the AVX-512 implementation when available and the
// pattern is in the supported size range, falling back to the scalar version
// otherwise.
func CountLines(haystack, pattern []byte) int {
	if HasAVX512 && len(pattern) >= 2 && len(pattern) <= 64 {
		return CountLinesAVX512(haystack, pattern)
	}
	return CountLinesScalar(haystack, pattern)
}

// CountLinesAVX512 counts lines containing pattern using the AVX-512 candidate
// scanner. The scanner finds positions where the first and last bytes of the
// pattern both match in a 64-byte window; this Go wrapper verifies the full
// pattern and handles the trailing window that is too short for SIMD.
func CountLinesAVX512(haystack, pattern []byte) int {
	plen := len(pattern)
	if plen < 2 || plen > 64 {
		return CountLinesScalar(haystack, pattern)
	}
	if len(haystack) == 0 {
		return 0
	}
	if bytes.IndexByte(pattern, '\n') >= 0 {
		return 0
	}

	first := pattern[0]
	last := pattern[plen-1]
	offset := plen - 1

	count := 0
	pos := 0
	for pos < len(haystack) {
		idx := findNextAVX512(haystack[pos:], pattern, first, last, offset)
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

// findNextAVX512 returns the first index in sub where pattern occurs, or -1.
// Uses the assembly candidate scanner with a Go-side memcmp verification step
// and a scalar fallback for the trailing <64-byte window.
func findNextAVX512(sub, pattern []byte, first, last byte, offset int) int {
	plen := len(pattern)
	n := len(sub)
	if n < plen {
		return -1
	}

	pos := 0
	for {
		remaining := n - pos
		// SIMD requires room for two 64-byte loads at offsets 0 and (plen-1).
		if remaining < offset+64 {
			t := bytes.Index(sub[pos:], pattern)
			if t < 0 {
				return -1
			}
			return pos + t
		}
		cand := ScanAVX512(sub[pos:], first, last, offset)
		if cand < 0 {
			// SIMD covered positions [pos, pos+remaining-offset-64].
			// The tail of length offset+63 still needs scanning.
			tailStart := pos + remaining - offset - 63
			if tailStart <= pos {
				return -1
			}
			t := bytes.Index(sub[tailStart:], pattern)
			if t < 0 {
				return -1
			}
			return tailStart + t
		}
		absPos := pos + cand
		if absPos+plen <= n && bytes.Equal(sub[absPos:absPos+plen], pattern) {
			return absPos
		}
		// Anchor pair matched but full pattern didn't — advance one byte.
		pos = absPos + 1
	}
}
