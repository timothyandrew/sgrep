package sgrep

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// referenceCount is an obviously-correct (and slow) line-containment counter
// used as the oracle for property tests against the scalar and AVX paths.
func referenceCount(haystack, pattern []byte) int {
	if len(pattern) == 0 {
		return 0
	}
	n := 0
	for _, line := range bytes.Split(haystack, []byte("\n")) {
		if bytes.Contains(line, pattern) {
			n++
		}
	}
	return n
}

var basicCases = []struct {
	name    string
	hay     string
	pat     string
	want    int
}{
	{"empty haystack", "", "foo", 0},
	{"empty pattern", "abc\ndef\n", "", 0},
	{"no match", "alpha\nbeta\ngamma\n", "delta", 0},
	{"single match", "alpha\nbeta\ngamma\n", "beta", 1},
	{"two lines match", "alpha\nbeta\nbetamax\n", "beta", 2},
	{"same-line dup counts once", "betabeta\nfoo\n", "beta", 1},
	{"no trailing newline", "alpha\nbeta", "beta", 1},
	{"match at start", "needle stuff\nother\n", "needle", 1},
	{"match at end", "stuff needle\nother\n", "needle", 1},
	{"pattern across newline does not match", "ab\ncd\n", "b\nc", 0},
	{"long pattern", strings.Repeat("x", 100) + "needleneedleneedle\nfoo\n", "needleneedleneedle", 1},
}

func TestBasic_Scalar(t *testing.T) {
	for _, tc := range basicCases {
		t.Run(tc.name, func(t *testing.T) {
			got := CountLinesScalar([]byte(tc.hay), []byte(tc.pat))
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBasic_AVX(t *testing.T) {
	for _, tc := range basicCases {
		t.Run(tc.name, func(t *testing.T) {
			got := CountLinesAVX512([]byte(tc.hay), []byte(tc.pat))
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// TestProperty_ScalarMatchesReference is the oracle test for the scalar impl.
func TestProperty_ScalarMatchesReference(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 200; i++ {
		hay := randomCorpus(r, 1+r.Intn(8000))
		pat := randomPattern(r, hay)
		want := referenceCount(hay, pat)
		got := CountLinesScalar(hay, pat)
		if got != want {
			t.Fatalf("iter %d (pat=%q): got %d, want %d", i, pat, got, want)
		}
	}
}

// TestProperty_AVXMatchesScalar is the meaningful AVX correctness test on
// amd64; on other arches CountLinesAVX512 == CountLinesScalar and this is a
// tautology, which is fine.
func TestProperty_AVXMatchesScalar(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 500; i++ {
		hay := randomCorpus(r, 1+r.Intn(8000))
		pat := randomPattern(r, hay)
		if len(pat) < 2 || len(pat) > 64 {
			continue
		}
		want := CountLinesScalar(hay, pat)
		got := CountLinesAVX512(hay, pat)
		if got != want {
			t.Fatalf("iter %d (len(hay)=%d, pat=%q): AVX=%d scalar=%d",
				i, len(hay), pat, got, want)
		}
	}
}

// TestBoundary_TailHandling stresses the SIMD/tail boundary by sweeping
// haystack lengths around multiples of 64 with a pattern placed at the last
// possible position.
func TestBoundary_TailHandling(t *testing.T) {
	pat := []byte("needle")
	for n := 0; n < 200; n++ {
		hay := append(bytes.Repeat([]byte("a"), n), pat...)
		hay = append(hay, '\n')
		want := 1
		if got := CountLinesAVX512(hay, pat); got != want {
			t.Fatalf("n=%d: AVX got %d, want %d", n, got, want)
		}
		if got := CountLinesScalar(hay, pat); got != want {
			t.Fatalf("n=%d: scalar got %d, want %d", n, got, want)
		}
	}
}

func randomCorpus(r *rand.Rand, size int) []byte {
	const alphabet = "abcdefghij \n\n"
	b := make([]byte, size)
	for i := range b {
		b[i] = alphabet[r.Intn(len(alphabet))]
	}
	return b
}

// randomPattern picks either a substring of the corpus (likely to match) or a
// short random string (likely not to match). This biases tests toward both
// hits and misses.
func randomPattern(r *rand.Rand, hay []byte) []byte {
	plen := 2 + r.Intn(8)
	if plen > len(hay) {
		plen = len(hay)
	}
	if plen == 0 {
		return []byte("xx")
	}
	if r.Float32() < 0.5 && len(hay) > plen {
		start := r.Intn(len(hay) - plen)
		out := make([]byte, plen)
		copy(out, hay[start:start+plen])
		// Patterns must not contain '\n' (per CountLines contract).
		for i := range out {
			if out[i] == '\n' {
				out[i] = 'z'
			}
		}
		return out
	}
	out := make([]byte, plen)
	for i := range out {
		out[i] = byte('a' + r.Intn(26))
	}
	return out
}

func TestRefImpl(t *testing.T) {
	// Sanity check the oracle itself.
	cases := []struct {
		hay, pat string
		want     int
	}{
		{"a\nb\na\n", "a", 2},
		{"aa\naa\n", "aa", 2},
		{"", "x", 0},
	}
	for i, c := range cases {
		if got := referenceCount([]byte(c.hay), []byte(c.pat)); got != c.want {
			t.Errorf("case %d: got %d, want %d", i, got, c.want)
		}
	}
	// Demonstrate the oracle does not handle this corner — pat with newline
	// is undefined territory for our API; documenting via test, not asserting.
	_ = fmt.Sprint(referenceCount([]byte("ab\ncd"), []byte("b\nc")))
}
