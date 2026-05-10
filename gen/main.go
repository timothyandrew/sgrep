//go:build ignore

// Generates scan_amd64.s + scan_amd64.go via avo.
//
//   go run ./gen -out scan_amd64.s -stubs scan_amd64.go -pkg sgrep
package main

import (
	. "github.com/mmcloughlin/avo/build"
	. "github.com/mmcloughlin/avo/operand"
)

func main() {
	Package("github.com/timothyandrew/sgrep")
	ConstraintExpr("amd64")

	TEXT("ScanAVX512", NOSPLIT, "func(haystack []byte, first, last byte, offset int) int")
	Doc("ScanAVX512 returns the first index i in haystack such that",
		"haystack[i] == first AND haystack[i+offset] == last,",
		"or -1 if no such index exists in [0, len(haystack)-offset-64].",
		"The caller is responsible for verifying the full pattern match",
		"and for handling the trailing window of <64 bytes.")

	base := Load(Param("haystack").Base(), GP64())
	length := Load(Param("haystack").Len(), GP64())
	firstByte := Load(Param("first"), GP8())
	lastByte := Load(Param("last"), GP8())
	offset := Load(Param("offset"), GP64())

	// Zero-extend bytes to 32-bit for the EVEX r32 form of VPBROADCASTB.
	firstReg := GP32()
	lastReg := GP32()
	MOVBLZX(firstByte, firstReg)
	MOVBLZX(lastByte, lastReg)

	// limit = length - offset - 64; if negative, no SIMD iteration is possible.
	limit := GP64()
	MOVQ(length, limit)
	SUBQ(offset, limit)
	SUBQ(Imm(64), limit)

	notFound := GP64()
	MOVQ(I64(-1), notFound)

	CMPQ(limit, Imm(0))
	JL(LabelRef("done_notfound"))

	firstVec := ZMM()
	lastVec := ZMM()
	VPBROADCASTB(firstReg, firstVec)
	VPBROADCASTB(lastReg, lastVec)

	i := GP64()
	XORQ(i, i)

	Label("loop")
	CMPQ(i, limit)
	JG(LabelRef("done_notfound"))

	chunkA := ZMM()
	chunkB := ZMM()
	VMOVDQU8(Mem{Base: base, Index: i, Scale: 1}, chunkA)

	idxB := GP64()
	MOVQ(i, idxB)
	ADDQ(offset, idxB)
	VMOVDQU8(Mem{Base: base, Index: idxB, Scale: 1}, chunkB)

	k1 := K()
	k2 := K()
	VPCMPEQB(firstVec, chunkA, k1)
	VPCMPEQB(lastVec, chunkB, k2)
	KANDQ(k1, k2, k1)

	mask := GP64()
	KMOVQ(k1, mask)
	TESTQ(mask, mask)
	JZ(LabelRef("next"))

	bitPos := GP64()
	TZCNTQ(mask, bitPos)
	ADDQ(i, bitPos)
	Store(bitPos, ReturnIndex(0))
	RET()

	Label("next")
	ADDQ(Imm(64), i)
	JMP(LabelRef("loop"))

	Label("done_notfound")
	Store(notFound, ReturnIndex(0))
	RET()

	Generate()
}
