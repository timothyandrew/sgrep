package sgrep

import (
	"bytes"
	"math/rand"
	"testing"
)

// makeCorpus produces a deterministic, line-broken corpus of approximately
// `size` bytes where `pattern` appears on roughly hitRatio * lines.
func makeCorpus(size int, pattern []byte, hitRatio float64) []byte {
	r := rand.New(rand.NewSource(42))
	var buf bytes.Buffer
	buf.Grow(size)
	for buf.Len() < size {
		lineLen := 40 + r.Intn(80)
		line := make([]byte, lineLen)
		for i := range line {
			line[i] = byte('a' + r.Intn(26))
		}
		if r.Float64() < hitRatio {
			pos := r.Intn(len(line) - len(pattern) + 1)
			copy(line[pos:], pattern)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

var benchPattern = []byte("needleneedle")

func benchmark(b *testing.B, size int, fn func([]byte, []byte) int) {
	corpus := makeCorpus(size, benchPattern, 0.05)
	b.SetBytes(int64(len(corpus)))
	b.ResetTimer()
	var sink int
	for i := 0; i < b.N; i++ {
		sink = fn(corpus, benchPattern)
	}
	_ = sink
}

func BenchmarkScalar_64KB(b *testing.B)   { benchmark(b, 64<<10, CountLinesScalar) }
func BenchmarkScalar_1MB(b *testing.B)    { benchmark(b, 1<<20, CountLinesScalar) }
func BenchmarkScalar_16MB(b *testing.B)   { benchmark(b, 16<<20, CountLinesScalar) }

func BenchmarkAVX512_64KB(b *testing.B)   { benchmark(b, 64<<10, CountLinesAVX512) }
func BenchmarkAVX512_1MB(b *testing.B)    { benchmark(b, 1<<20, CountLinesAVX512) }
func BenchmarkAVX512_16MB(b *testing.B)   { benchmark(b, 16<<20, CountLinesAVX512) }
