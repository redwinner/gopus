// Package silk is a pure-Go port of the libopus 1.6.1 SILK decoder.
//
// The SILK decoder is integer arithmetic even in the float build of libopus,
// so every helper here reproduces the C macros with exact int32/int64
// semantics (including two's-complement wrap-around).
package silk

import "math/bits"

const (
	int32Max = 0x7FFFFFFF
	int32Min = -0x80000000
	int16Max = 0x7FFF
	int16Min = -0x8000

	randMultiplier = 196314165
	randIncrement  = 907633515
)

// smulwb mirrors silk_SMULWB: (a32 * (int16)b32) >> 16.
func smulwb(a, b int32) int32 { return int32((int64(a) * int64(int16(b))) >> 16) }

// smlawb mirrors silk_SMLAWB: a32 + ((b32 * (int16)c32) >> 16).
func smlawb(a, b, c int32) int32 { return int32(int64(a) + ((int64(b) * int64(int16(c))) >> 16)) }

// smulwt mirrors silk_SMULWT: (a32 * (b32 >> 16)) >> 16.
func smulwt(a, b int32) int32 { return int32((int64(a) * int64(b>>16)) >> 16) }

// smlawt mirrors silk_SMLAWT: a32 + ((b32 * (c32 >> 16)) >> 16).
func smlawt(a, b, c int32) int32 { return int32(int64(a) + ((int64(b) * int64(c>>16)) >> 16)) }

// smulbb mirrors silk_SMULBB.
func smulbb(a, b int32) int32 { return int32(int16(a)) * int32(int16(b)) }

// smlabb mirrors silk_SMLABB.
func smlabb(a, b, c int32) int32 { return a + int32(int16(b))*int32(int16(c)) }

// smulbt mirrors silk_SMULBT.
func smulbt(a, b int32) int32 { return int32(int16(a)) * (b >> 16) }

// smlabt mirrors silk_SMLABT.
func smlabt(a, b, c int32) int32 { return a + int32(int16(b))*(c>>16) }

// smultt mirrors silk_SMULTT.
func smultt(a, b int32) int32 { return (a >> 16) * (b >> 16) }

// smlatt mirrors silk_SMLATT.
func smlatt(a, b, c int32) int32 { return a + (b>>16)*(c>>16) }

// smull mirrors silk_SMULL.
func smull(a, b int32) int64 { return int64(a) * int64(b) }

// smlal mirrors silk_SMLAL.
func smlal(a int64, b, c int32) int64 { return a + int64(b)*int64(c) }

// smlalbb mirrors silk_SMLALBB.
func smlalbb(a int64, b, c int16) int64 { return a + int64(int32(b)*int32(c)) }

// smulww mirrors silk_SMULWW: (a32 * b32) >> 16.
func smulww(a, b int32) int32 { return int32((int64(a) * int64(b)) >> 16) }

// smlaww mirrors silk_SMLAWW: a32 + ((b32 * c32) >> 16).
func smlaww(a, b, c int32) int32 { return int32(int64(a) + ((int64(b) * int64(c)) >> 16)) }

// smmul mirrors silk_SMMUL: (a32 * b32) >> 32.
func smmul(a, b int32) int32 { return int32((int64(a) * int64(b)) >> 32) }

// mla mirrors silk_MLA (wrapping).
func mla(a, b, c int32) int32 { return a + b*c }

// mlaOvflw mirrors silk_MLA_ovflw.
func mlaOvflw(a, b, c int32) int32 { return int32(uint32(a) + uint32(b)*uint32(c)) }

// add32Ovflw / sub32Ovflw mirror silk_ADD32_ovflw / silk_SUB32_ovflw.
func add32Ovflw(a, b int32) int32 { return int32(uint32(a) + uint32(b)) }
func sub32Ovflw(a, b int32) int32 { return int32(uint32(a) - uint32(b)) }

// smlabbOvflw mirrors silk_SMLABB_ovflw.
func smlabbOvflw(a, b, c int32) int32 {
	return add32Ovflw(a, int32(int16(b))*int32(int16(c)))
}

// addSat32 mirrors silk_ADD_SAT32.
func addSat32(a, b int32) int32 {
	s := int64(a) + int64(b)
	if s > int32Max {
		return int32Max
	}
	if s < int32Min {
		return int32Min
	}
	return int32(s)
}

// subSat32 mirrors silk_SUB_SAT32.
func subSat32(a, b int32) int32 {
	s := int64(a) - int64(b)
	if s > int32Max {
		return int32Max
	}
	if s < int32Min {
		return int32Min
	}
	return int32(s)
}

// addSat16 mirrors silk_ADD_SAT16.
func addSat16(a, b int16) int16 { return int16(sat16(int32(a) + int32(b))) }

// subSat16 mirrors silk_SUB_SAT16.
func subSat16(a, b int16) int16 { return int16(sat16(int32(a) - int32(b))) }

// sat16 mirrors silk_SAT16.
func sat16(a int32) int32 {
	if a > int16Max {
		return int16Max
	}
	if a < int16Min {
		return int16Min
	}
	return a
}

// satFrom64 clamps an int64 to the int16 range (used by SAT16 on wide values).
func sat16From64(a int64) int32 {
	if a > int16Max {
		return int16Max
	}
	if a < int16Min {
		return int16Min
	}
	return int32(a)
}

// lshift32 mirrors silk_LSHIFT32 (wrapping).
func lshift32(a int32, s uint) int32 { return int32(uint32(a) << s) }

// lshiftSat32 mirrors silk_LSHIFT_SAT32.
func lshiftSat32(a int32, s uint) int32 {
	return lshift32(limit32(a, int32Min>>s, int32Max>>s), s)
}

// rshiftRound mirrors silk_RSHIFT_ROUND for int32.
func rshiftRound(a int32, s uint) int32 {
	if s == 1 {
		return (a >> 1) + (a & 1)
	}
	return ((a >> (s - 1)) + 1) >> 1
}

// rshiftRound64 mirrors silk_RSHIFT_ROUND64.
func rshiftRound64(a int64, s uint) int64 {
	if s == 1 {
		return (a >> 1) + (a & 1)
	}
	return ((a >> (s - 1)) + 1) >> 1
}

// limit32 mirrors silk_LIMIT (limits may be given in either order).
func limit32(a, l1, l2 int32) int32 {
	if l1 > l2 {
		if a > l1 {
			return l1
		}
		if a < l2 {
			return l2
		}
		return a
	}
	if a > l2 {
		return l2
	}
	if a < l1 {
		return l1
	}
	return a
}

// minInt / maxInt helpers.
func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// div32_16 mirrors silk_DIV32_16: (opus_int32)((a32) / (b16)).
func div32_16(a32, b16 int32) int32 { return a32 / b16 }

// div32 mirrors silk_DIV32: (opus_int32)((a32) / (b32)).
func div32(a32, b32 int32) int32 { return a32 / b32 }

// subLshift32 mirrors silk_SUB_LSHIFT32: a32 - (b32 << shift).
func subLshift32(a32, b32 int32, shift uint) int32 { return a32 - lshift32(b32, shift) }

// subRshift32 mirrors silk_SUB_RSHIFT32: a32 - (b32 >> shift).
func subRshift32(a32, b32 int32, shift uint) int32 { return a32 - (b32 >> shift) }

// addRshift32 mirrors silk_ADD_RSHIFT: a32 + (b32 >> shift).
func addRshift32(a32, b32 int32, shift uint) int32 { return a32 + (b32 >> shift) }

// insertionSortIncreasing mirrors silk_insertion_sort_increasing: sorts the
// first K positions of a in increasing order (keeping idx in sync) and then
// makes sure they really are the K smallest of the whole vector.
func insertionSortIncreasing(a []int32, idx []int, L, K int) {
	for i := 0; i < K; i++ {
		idx[i] = i
	}
	for i := 1; i < K; i++ {
		value := a[i]
		j := i - 1
		for ; j >= 0 && value < a[j]; j-- {
			a[j+1] = a[j]
			idx[j+1] = idx[j]
		}
		a[j+1] = value
		idx[j+1] = i
	}
	for i := K; i < L; i++ {
		value := a[i]
		if value < a[K-1] {
			j := K - 2
			for ; j >= 0 && value < a[j]; j-- {
				a[j+1] = a[j]
				idx[j+1] = idx[j]
			}
			a[j+1] = value
			idx[j+1] = i
		}
	}
}

// absInt mirrors silk_abs for opus_int (int, as used by the encoder).
func absInt(a int) int {
	if a > 0 {
		return a
	}
	return -a
}

// abs32 mirrors silk_abs for int32 (INT32_MIN stays negative, as in C).
func abs32(a int32) int32 {
	if a > 0 {
		return a
	}
	return -a
}

// absInt32 mirrors silk_abs_int32.
func absInt32(a int32) int32 { return (a ^ (a >> 31)) - (a >> 31) }

// sign mirrors silk_sign.
func sign(a int32) int32 {
	if a > 0 {
		return 1
	}
	if a < 0 {
		return -1
	}
	return 0
}

// clz32 mirrors silk_CLZ32.
func clz32(a int32) int32 { return int32(bits.LeadingZeros32(uint32(a))) }

// clz16 mirrors silk_CLZ16.
func clz16(a int16) int32 {
	return int32(bits.LeadingZeros32(uint32(int32(a)<<16 | 0x8000)))
}

// clz64 mirrors silk_CLZ64.
func clz64(a int64) int32 {
	hi := int32(a >> 32)
	if hi == 0 {
		return 32 + clz32(int32(a))
	}
	return clz32(hi)
}

// ror32 mirrors silk_ROR32.
func ror32(a int32, rot int32) int32 {
	x := uint32(a)
	if rot == 0 {
		return a
	}
	if rot < 0 {
		m := uint(-rot)
		return int32((x << m) | (x >> (32 - m)))
	}
	m := uint(rot)
	return int32((x << (32 - m)) | (x >> m))
}

// silkRand mirrors silk_RAND.
func silkRand(seed int32) int32 { return mlaOvflw(randIncrement, seed, randMultiplier) }

// clzFrac mirrors silk_CLZ_FRAC.
func clzFrac(in int32) (lz, fracQ7 int32) {
	lz = clz32(in)
	fracQ7 = ror32(in, 24-lz) & 0x7f
	return
}

// sqrtApprox mirrors silk_SQRT_APPROX.
func sqrtApprox(x int32) int32 {
	if x <= 0 {
		return 0
	}
	lz, frac := clzFrac(x)
	var y int32
	if lz&1 != 0 {
		y = 32768
	} else {
		y = 46214
	}
	y >>= uint(lz >> 1)
	return smlawb(y, y, smulbb(213, frac))
}

// div32varQ mirrors silk_DIV32_varQ.
func div32varQ(a32, b32 int32, qres int32) int32 {
	aHead := clz32(abs32(a32)) - 1
	a32nrm := lshift32(a32, uint(aHead))
	bHead := clz32(abs32(b32)) - 1
	b32nrm := lshift32(b32, uint(bHead))
	b32inv := (int32Max >> 2) / (b32nrm >> 16)
	result := smulwb(a32nrm, b32inv)
	a32nrm = sub32Ovflw(a32nrm, lshift32(smmul(b32nrm, result), 3))
	result = smlawb(result, a32nrm, b32inv)
	lshift := 29 + aHead - bHead - qres
	if lshift < 0 {
		return lshiftSat32(result, uint(-lshift))
	}
	if lshift < 32 {
		return result >> uint(lshift)
	}
	return 0
}

// inverse32varQ mirrors silk_INVERSE32_varQ.
func inverse32varQ(b32 int32, qres int32) int32 {
	bHead := clz32(abs32(b32)) - 1
	b32nrm := lshift32(b32, uint(bHead))
	b32inv := (int32Max >> 2) / (b32nrm >> 16)
	result := lshift32(b32inv, 16)
	err := lshift32((int32(1)<<29)-smulwb(b32nrm, b32inv), 3)
	result = smlaww(result, err, b32inv)
	lshift := 61 - bHead - qres
	if lshift <= 0 {
		return lshiftSat32(result, uint(-lshift))
	}
	if lshift < 32 {
		return result >> uint(lshift)
	}
	return 0
}
