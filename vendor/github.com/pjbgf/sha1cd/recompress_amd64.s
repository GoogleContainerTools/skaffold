//go:build !noasm && gc && amd64

#include "textflag.h"

// func recompressSHANI(m1, dm *[80]uint32, from uint32, at, h *[5]uint32) bool
// Requires: SHA, SSE2, SSE4.1
//
// recompressSHANI reports whether the partner block m1 XOR dm, whose state
// before step from (60 or 64) is at, reaches the chaining value h from some
// input chaining value. That is the question hasCollided answers, asked
// forwards because the SHA instructions only go that way: out from at to step
// 80 gives the input value the partner would need, h minus that state, and in
// from that value must arrive back at at. The steps in between are a
// bijection, so the two questions have the same answer.
TEXT ·recompressSHANI(SB), NOSPLIT, $0-41
	MOVQ m1+0(FP), SI
	MOVQ dm+8(FP), DI
	MOVL from+16(FP), CX
	MOVQ at+24(FP), R8
	MOVQ h+32(FP), R10
	CMPL CX, $60
	JEQ  from60
	JMP  from64

from60:
	// Out from the partner's state at step 60 to step 80.
	MOVOU (R8), X0
	PSHUFD $0x1b, X0, X0
	MOVL 16(R8), R9
	PXOR X5, X5
	PINSRD $3, R9, X5

	// Rounds 60-63
	MOVOU 240(SI), X1
	MOVOU 240(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	PADDD X1, X5
	MOVO X0, X6
	SHA1RNDS4 $3, X5, X0

	// Rounds 64-67
	MOVOU 256(SI), X1
	MOVOU 256(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $3, X6, X0

	// Rounds 68-71
	MOVOU 272(SI), X1
	MOVOU 272(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $3, X5, X0

	// Rounds 72-75
	MOVOU 288(SI), X1
	MOVOU 288(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $3, X6, X0

	// Rounds 76-79
	MOVOU 304(SI), X1
	MOVOU 304(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $3, X5, X0

	PXOR X2, X2
	SHA1NEXTE X2, X6
	// The chaining value an attack would have to start from is the
	// output minus the state at step 80.
	MOVOU (R10), X3
	PSHUFD $0x1b, X3, X3
	PSUBL X0, X3
	PEXTRD $3, X6, R9
	MOVL 16(R10), R11
	SUBL R9, R11

	// In from that value to step 60, which must arrive at the same state.
	MOVO X3, X0
	PXOR X5, X5
	PINSRD $3, R11, X5

	// Rounds 0-3
	MOVOU 0(SI), X1
	MOVOU 0(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	PADDD X1, X5
	MOVO X0, X6
	SHA1RNDS4 $0, X5, X0

	// Rounds 4-7
	MOVOU 16(SI), X1
	MOVOU 16(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $0, X6, X0

	// Rounds 8-11
	MOVOU 32(SI), X1
	MOVOU 32(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $0, X5, X0

	// Rounds 12-15
	MOVOU 48(SI), X1
	MOVOU 48(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $0, X6, X0

	// Rounds 16-19
	MOVOU 64(SI), X1
	MOVOU 64(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $0, X5, X0

	// Rounds 20-23
	MOVOU 80(SI), X1
	MOVOU 80(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $1, X6, X0

	// Rounds 24-27
	MOVOU 96(SI), X1
	MOVOU 96(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $1, X5, X0

	// Rounds 28-31
	MOVOU 112(SI), X1
	MOVOU 112(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $1, X6, X0

	// Rounds 32-35
	MOVOU 128(SI), X1
	MOVOU 128(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $1, X5, X0

	// Rounds 36-39
	MOVOU 144(SI), X1
	MOVOU 144(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $1, X6, X0

	// Rounds 40-43
	MOVOU 160(SI), X1
	MOVOU 160(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $2, X5, X0

	// Rounds 44-47
	MOVOU 176(SI), X1
	MOVOU 176(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $2, X6, X0

	// Rounds 48-51
	MOVOU 192(SI), X1
	MOVOU 192(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $2, X5, X0

	// Rounds 52-55
	MOVOU 208(SI), X1
	MOVOU 208(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $2, X6, X0

	// Rounds 56-59
	MOVOU 224(SI), X1
	MOVOU 224(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $2, X5, X0

	PXOR X2, X2
	SHA1NEXTE X2, X6
	PEXTRD $3, X6, R9
	JMP compare

from64:
	// Out from the partner's state at step 64 to step 80.
	MOVOU (R8), X0
	PSHUFD $0x1b, X0, X0
	MOVL 16(R8), R9
	PXOR X5, X5
	PINSRD $3, R9, X5

	// Rounds 64-67
	MOVOU 256(SI), X1
	MOVOU 256(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	PADDD X1, X5
	MOVO X0, X6
	SHA1RNDS4 $3, X5, X0

	// Rounds 68-71
	MOVOU 272(SI), X1
	MOVOU 272(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $3, X6, X0

	// Rounds 72-75
	MOVOU 288(SI), X1
	MOVOU 288(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $3, X5, X0

	// Rounds 76-79
	MOVOU 304(SI), X1
	MOVOU 304(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $3, X6, X0

	PXOR X2, X2
	SHA1NEXTE X2, X5
	// The chaining value an attack would have to start from is the
	// output minus the state at step 80.
	MOVOU (R10), X3
	PSHUFD $0x1b, X3, X3
	PSUBL X0, X3
	PEXTRD $3, X5, R9
	MOVL 16(R10), R11
	SUBL R9, R11

	// In from that value to step 64, which must arrive at the same state.
	MOVO X3, X0
	PXOR X5, X5
	PINSRD $3, R11, X5

	// Rounds 0-3
	MOVOU 0(SI), X1
	MOVOU 0(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	PADDD X1, X5
	MOVO X0, X6
	SHA1RNDS4 $0, X5, X0

	// Rounds 4-7
	MOVOU 16(SI), X1
	MOVOU 16(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $0, X6, X0

	// Rounds 8-11
	MOVOU 32(SI), X1
	MOVOU 32(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $0, X5, X0

	// Rounds 12-15
	MOVOU 48(SI), X1
	MOVOU 48(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $0, X6, X0

	// Rounds 16-19
	MOVOU 64(SI), X1
	MOVOU 64(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $0, X5, X0

	// Rounds 20-23
	MOVOU 80(SI), X1
	MOVOU 80(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $1, X6, X0

	// Rounds 24-27
	MOVOU 96(SI), X1
	MOVOU 96(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $1, X5, X0

	// Rounds 28-31
	MOVOU 112(SI), X1
	MOVOU 112(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $1, X6, X0

	// Rounds 32-35
	MOVOU 128(SI), X1
	MOVOU 128(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $1, X5, X0

	// Rounds 36-39
	MOVOU 144(SI), X1
	MOVOU 144(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $1, X6, X0

	// Rounds 40-43
	MOVOU 160(SI), X1
	MOVOU 160(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $2, X5, X0

	// Rounds 44-47
	MOVOU 176(SI), X1
	MOVOU 176(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $2, X6, X0

	// Rounds 48-51
	MOVOU 192(SI), X1
	MOVOU 192(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $2, X5, X0

	// Rounds 52-55
	MOVOU 208(SI), X1
	MOVOU 208(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $2, X6, X0

	// Rounds 56-59
	MOVOU 224(SI), X1
	MOVOU 224(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X5
	MOVO X0, X6
	SHA1RNDS4 $2, X5, X0

	// Rounds 60-63
	MOVOU 240(SI), X1
	MOVOU 240(DI), X2
	PXOR X2, X1
	PSHUFD $0x1b, X1, X1
	SHA1NEXTE X1, X6
	MOVO X0, X5
	SHA1RNDS4 $3, X6, X0

	PXOR X2, X2
	SHA1NEXTE X2, X5
	PEXTRD $3, X5, R9
	JMP compare

compare:
	// X0 holds A to D and R9 holds E of the state reached.
	MOVOU (R8), X3
	PSHUFD $0x1b, X3, X3
	PCMPEQL X0, X3
	PMOVMSKB X3, AX
	XORL $0xffff, AX
	MOVL 16(R8), R11
	XORL R9, R11
	ORL R11, AX
	SETEQ ret+40(FP)
	RET
