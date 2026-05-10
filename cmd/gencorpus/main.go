// gencorpus writes a deterministic line-broken corpus to stdout for use by the
// CLI benchmarks. Identical seed → identical bytes, so grep, ripgrep, and
// sgrep all see exactly the same input.
//
//   gencorpus -size 256 -hits 0.05 -pattern needleneedle > corpus.txt
package main

import (
	"bufio"
	"flag"
	"fmt"
	"math/rand"
	"os"
)

func main() {
	sizeMB := flag.Int("size", 256, "approximate output size in MB")
	hitRatio := flag.Float64("hits", 0.05, "fraction of lines that contain the pattern")
	pattern := flag.String("pattern", "needleneedle", "pattern to inject into hit lines")
	seed := flag.Int64("seed", 42, "RNG seed (deterministic output)")
	flag.Parse()

	target := int64(*sizeMB) << 20
	pat := []byte(*pattern)
	r := rand.New(rand.NewSource(*seed))
	w := bufio.NewWriterSize(os.Stdout, 1<<20)
	defer w.Flush()

	var written int64
	line := make([]byte, 0, 256)
	for written < target {
		line = line[:40+r.Intn(80)]
		for i := range line {
			line[i] = byte('a' + r.Intn(26))
		}
		if r.Float64() < *hitRatio && len(line) >= len(pat) {
			pos := r.Intn(len(line) - len(pat) + 1)
			copy(line[pos:], pat)
		}
		n, err := w.Write(line)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		w.WriteByte('\n')
		written += int64(n) + 1
	}
}
