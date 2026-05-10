// sgrep counts the number of lines containing a literal pattern.
//
//   sgrep PATTERN FILE                 # mmap the file (fast path)
//   sgrep PATTERN < FILE               # read from stdin
//
// Flags:
//
//   --scalar   force the portable byte-loop, bypassing AVX-512 even when present
//   --info     print which implementation is in use, then exit
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/timothyandrew/sgrep"
)

// Linux-specific madvise hints, hardcoded to keep this file buildable on
// darwin/bsd. On non-Linux kernels the corresponding madvise call will fail
// with EINVAL/ENOSYS, which we surface to stderr but otherwise ignore.
const (
	madvHugepage     = 14 // MADV_HUGEPAGE
	madvPopulateRead = 22 // MADV_POPULATE_READ (Linux 5.14+)
)

func adviseFlag(s string) (int, bool) {
	switch s {
	case "", "none":
		return 0, false
	case "sequential":
		return unix.MADV_SEQUENTIAL, true
	case "willneed":
		return unix.MADV_WILLNEED, true
	case "hugepage":
		return madvHugepage, true
	case "populate":
		return madvPopulateRead, true
	default:
		fmt.Fprintf(os.Stderr, "sgrep: unknown --advise=%q (using none)\n", s)
		return 0, false
	}
}

func main() {
	scalar := flag.Bool("scalar", false, "force the scalar implementation")
	info := flag.Bool("info", false, "print runtime CPU/impl info and exit")
	advise := flag.String("advise", "hugepage", "madvise hint for file-mode mmap: none|sequential|hugepage|willneed|populate")
	benchBW := flag.Bool("bench-bw", false, "memory-bandwidth probe: time a pure SIMD load+xor loop over the file and exit")
	bwIters := flag.Int("bench-iters", 10, "iterations for --bench-bw")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [--scalar] [--info] [--advise=H] [--bench-bw] PATTERN [FILE]\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	if *benchBW {
		if flag.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "sgrep: --bench-bw needs FILE (no PATTERN)")
			os.Exit(2)
		}
		runBandwidthProbe(flag.Arg(0), *advise, *bwIters)
		return
	}

	if *info {
		fmt.Printf("avx512=%v\n", sgrep.HasAVX512)
		return
	}

	if flag.NArg() < 1 || flag.NArg() > 2 {
		flag.Usage()
		os.Exit(2)
	}
	pattern := []byte(flag.Arg(0))

	var (
		data    []byte
		cleanup func()
	)
	if flag.NArg() == 2 {
		var err error
		data, cleanup, err = mmapFile(flag.Arg(1), *advise)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sgrep: %v\n", err)
			os.Exit(1)
		}
		defer cleanup()
	} else {
		var err error
		data, err = io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sgrep: read stdin: %v\n", err)
			os.Exit(1)
		}
	}

	var n int
	if *scalar {
		n = sgrep.CountLinesScalar(data, pattern)
	} else {
		n = sgrep.CountLines(data, pattern)
	}
	fmt.Println(n)
}

// runBandwidthProbe times three load loops over the file to estimate the
// effective sequential read bandwidth available to a single core. Reports the
// first iteration separately because it pays the page-fault cost; subsequent
// iterations are warm in TLB+page cache and represent the steady-state ceiling.
//
//   xor-simd : VMOVDQU8 + VPXORQ per 64-byte chunk (load-bound, no compares)
//   indexbyte: bytes.IndexByte for a guaranteed-absent byte (Go's runtime memchr)
//   no-op    : empty loop touching the slice header — measures syscall+setup
func runBandwidthProbe(path, advise string, iters int) {
	data, cleanup, err := mmapFile(path, advise)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sgrep: %v\n", err)
		os.Exit(1)
	}
	defer cleanup()

	bytesMB := float64(len(data)) / (1 << 20)
	fmt.Printf("file: %s (%.1f MB), advise=%s, iters=%d\n", path, bytesMB, advise, iters)

	type result struct {
		name string
		fn   func() uint64
	}

	var sink uint64
	results := []result{
		{"xor-simd", func() uint64 {
			var acc [64]byte
			sgrep.XorBytesAVX512(data, &acc)
			var s uint64
			for j := 0; j < 64; j += 8 {
				s ^= binary.LittleEndian.Uint64(acc[j:])
			}
			return s
		}},
		{"indexbyte", func() uint64 {
			// 0xFF never appears in our a-z corpus, so IndexByte scans the
			// whole buffer. On other corpora pick a byte you know is absent.
			return uint64(bytes.IndexByte(data, 0xFF))
		}},
	}

	for _, r := range results {
		var first time.Duration
		var rest time.Duration
		for k := 0; k < iters; k++ {
			t0 := time.Now()
			sink ^= r.fn()
			d := time.Since(t0)
			if k == 0 {
				first = d
			} else {
				rest += d
			}
		}
		warmAvg := rest / time.Duration(iters-1)
		gbpsFirst := bytesMB / 1024 / first.Seconds()
		gbpsWarm := bytesMB / 1024 / warmAvg.Seconds()
		fmt.Printf("  %-10s  iter1=%6.1f ms (%.2f GB/s)   warm-avg=%6.1f ms (%.2f GB/s)\n",
			r.name, float64(first.Microseconds())/1000, gbpsFirst,
			float64(warmAvg.Microseconds())/1000, gbpsWarm)
	}

	// Force the compiler to keep `sink` live so the loops can't be optimized away.
	if sink == 0xdeadbeefcafebabe {
		fmt.Fprintln(os.Stderr, sink)
	}
}

// mmapFile maps the entire file read-only. The returned slice aliases the
// kernel's page cache directly — no userspace copy — which is the same trick
// GNU grep uses, so file-mode comparisons are apples-to-apples.
//
// The advise argument controls a single madvise call after mapping:
//
//	"none"        no advice
//	"sequential"  MADV_SEQUENTIAL (default; bigger readahead, drop behind pages)
//	"hugepage"    MADV_HUGEPAGE   (request 2 MB pages; reduces TLB + PTE setups)
//	"willneed"    MADV_WILLNEED   (kernel starts populating PTEs/page cache async)
//	"populate"    MADV_POPULATE_READ (synchronously fault all pages in upfront)
//
// Hugepage and populate are Linux-only and degrade silently to no-op on other
// kernels via syscall.Madvise's behavior of returning ENOSYS.
func mmapFile(path, advise string) ([]byte, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	size := int(fi.Size())
	if size == 0 {
		f.Close()
		return nil, func() {}, nil
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, nil, fmt.Errorf("mmap %s: %w", path, err)
	}
	if hint, ok := adviseFlag(advise); ok {
		// Best-effort: report failures on stderr but proceed. EINVAL on
		// platforms that don't support a given hint is fine.
		if err := unix.Madvise(data, hint); err != nil {
			fmt.Fprintf(os.Stderr, "sgrep: madvise %s: %v (continuing)\n", advise, err)
		}
	}
	return data, func() {
		syscall.Munmap(data)
		f.Close()
	}, nil
}

