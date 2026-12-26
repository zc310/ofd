//go:build !purego

#include "textflag.h"

// 每行至少 128 字节。将所有像素按位与，最后只检查 alpha；
// 末组从行尾倒推，允许和前一组重叠，不读取步长中的填充字节。
TEXT ·opaqueRows(SB), NOSPLIT, $0-33
	MOVQ src+0(FP), SI
	MOVQ width+8(FP), DX
	SUBQ $128, DX
	MOVQ stride+16(FP), BX
	MOVQ height+24(FP), CX
	VPCMPEQD Y4, Y4, Y4
	VPSLLD $24, Y4, Y4
row:
	VPCMPEQD Y0, Y0, Y0
	VMOVDQA Y0, Y1
	VMOVDQA Y0, Y2
	VMOVDQA Y0, Y3
	XORQ AX, AX
block:
	VPAND (SI)(AX*1), Y0, Y0
	VPAND 32(SI)(AX*1), Y1, Y1
	VPAND 64(SI)(AX*1), Y2, Y2
	VPAND 96(SI)(AX*1), Y3, Y3
	CMPQ AX, DX
	JE check
	ADDQ $128, AX
	CMPQ AX, DX
	CMOVQHI DX, AX
	JMP block
check:
	VPAND Y1, Y0, Y0
	VPAND Y3, Y2, Y2
	VPAND Y2, Y0, Y0
	VPTEST Y4, Y0
	JNC transparent
	ADDQ BX, SI
	DECQ CX
	JNZ row
	MOVB $1, ret+32(FP)
	VZEROUPPER
	RET
transparent:
	MOVB $0, ret+32(FP)
	VZEROUPPER
	RET

DATA rgbMask<>+0(SB)/8, $0x0908060504020100
DATA rgbMask<>+8(SB)/8, $0xffffffff0e0d0c0a
GLOBL rgbMask<>(SB), RODATA|NOPTR, $16

// 每组四个不透明像素压成十二字节，末次多写的四字节落在行尾预留区。
TEXT ·packRGB(SB), NOSPLIT, $0-24
	MOVQ dst+0(FP), DI
	MOVQ src+8(FP), SI
	MOVQ pixels+16(FP), CX
	MOVOU rgbMask<>(SB), X1
pack:
	MOVOU (SI), X0
	PSHUFB X1, X0
	MOVOU X0, (DI)
	ADDQ $16, SI
	ADDQ $12, DI
	SUBQ $4, CX
	JNZ pack
	RET

DATA tail<>+0(SB)/8, $-1
DATA tail<>+8(SB)/8, $-1
DATA tail<>+16(SB)/8, $-1
DATA tail<>+24(SB)/8, $-1
GLOBL tail<>(SB), RODATA|NOPTR, $64

// 残差按有符号字节取绝对值，尾部屏蔽后分四组累加。
#define SCORE(value, sum) \
	VPABSB value, Y15; \
	VPAND Y6, Y15, Y15; \
	VPSADBW Y5, Y15, Y15; \
	VPADDQ Y15, sum, sum

#define TOTAL(y, x, offset) \
	VEXTRACTI128 $1, y, X8; \
	VPADDQ X8, x, X8; \
	VPSRLDQ $8, X8, X9; \
	VPADDQ X9, X8, X8; \
	VMOVQ X8, offset(DI)

TEXT ·scorePNG(SB), NOSPLIT, $0-72
	MOVQ cur+0(FP), SI
	MOVQ prev+8(FP), DX
	MOVQ sub+16(FP), R8
	MOVQ up+24(FP), R9
	MOVQ avg+32(FP), R10
	MOVQ paeth+40(FP), R11
	MOVQ n+48(FP), CX
	MOVQ scores+64(FP), DI
	MOVQ SI, R12
	MOVQ DX, R13
	SUBQ bpp+56(FP), R12
	SUBQ bpp+56(FP), R13
	XORQ AX, AX
	VPXOR Y0, Y0, Y0
	VPXOR Y1, Y1, Y1
	VPXOR Y2, Y2, Y2
	VPXOR Y3, Y3, Y3
	VPXOR Y4, Y4, Y4
	VPXOR Y5, Y5, Y5
	VPCMPEQB Y6, Y6, Y6
loop:
	CMPQ CX, $32
	JGE full
	LEAQ tail<>+32(SB), BX
	SUBQ CX, BX
	VMOVDQU (BX), Y6
full:
	VMOVDQU (SI)(AX*1), Y7
	VMOVDQU (R12)(AX*1), Y8  // a 左
	VMOVDQU (DX)(AX*1), Y9    // b 上
	VMOVDQU (R13)(AX*1), Y10 // c 左上
	SCORE(Y7, Y0)
	VPSUBB Y8, Y7, Y11
	VMOVDQU Y11, (R8)(AX*1)
	SCORE(Y11, Y1)
	VPSUBB Y9, Y7, Y11
	VMOVDQU Y11, (R9)(AX*1)
	SCORE(Y11, Y2)
	// floor((a+b)/2) = a+b-ceil((a+b)/2)，字节回绕相消。
	VPAVGB Y9, Y8, Y11
	VPADDB Y9, Y8, Y12
	VPSUBB Y11, Y12, Y11
	VPSUBB Y11, Y7, Y11
	VMOVDQU Y11, (R10)(AX*1)
	SCORE(Y11, Y3)

	// Paeth 距离为 |b-c|、|a-c|、|(a-c)+(b-c)|。
	// 最后一项大于 255 时不会胜出，可将正负部分分别饱和后求差。
	VPSUBUSB Y10, Y9, Y11
	VPSUBUSB Y9, Y10, Y12
	VPSUBUSB Y10, Y8, Y13
	VPSUBUSB Y8, Y10, Y14
	VPADDUSB Y11, Y13, Y15
	VPOR Y12, Y11, Y11
	VPOR Y14, Y13, Y13
	VPADDUSB Y12, Y14, Y14
	VPSUBUSB Y14, Y15, Y12
	VPSUBUSB Y15, Y14, Y14
	VPOR Y14, Y12, Y12
	VPMINUB Y11, Y13, Y14
	VPMINUB Y12, Y14, Y14
	VPCMPEQB Y14, Y13, Y13
	VPCMPEQB Y14, Y11, Y11
	VPBLENDVB Y13, Y9, Y10, Y10
	VPBLENDVB Y11, Y8, Y10, Y10
	VPSUBB Y10, Y7, Y10
	VMOVDQU Y10, (R11)(AX*1)
	SCORE(Y10, Y4)
	ADDQ $32, AX
	SUBQ $32, CX
	JG loop
	TOTAL(Y0, X0, 0)
	TOTAL(Y1, X1, 8)
	TOTAL(Y2, X2, 16)
	TOTAL(Y3, X3, 24)
	TOTAL(Y4, X4, 32)
	VZEROUPPER
	RET
