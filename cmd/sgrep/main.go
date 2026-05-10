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
	"flag"
	"fmt"
	"io"
	"os"
	"syscall"

	"github.com/timothyandrew/sgrep"
)

func main() {
	scalar := flag.Bool("scalar", false, "force the scalar implementation")
	info := flag.Bool("info", false, "print runtime CPU/impl info and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [--scalar] [--info] PATTERN [FILE]\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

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
		data, cleanup, err = mmapFile(flag.Arg(1))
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

// mmapFile maps the entire file read-only. The returned slice aliases the
// kernel's page cache directly — no userspace copy — which is the same trick
// GNU grep uses, so file-mode comparisons are apples-to-apples.
func mmapFile(path string) ([]byte, func(), error) {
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
	return data, func() {
		syscall.Munmap(data)
		f.Close()
	}, nil
}
