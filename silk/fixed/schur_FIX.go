// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Fixed-point Schur recursion

package silk

// silk_schur_FIX computes Schur recursion for fixed-point
// Returns residual energy
// rc_Q15: reflection coefficients output (Q15)
// c: correlations input [order+1]
// order: prediction order
func silk_schur_FIX(rc_Q15 []int16, c []int32, order int) int32 {
	// Work array
	C := make([][2]int32, order+1)

	// Find leading zeros in c[0] to determine scaling
	lz := silk_CLZ32(c[0])

	// Copy and scale correlations to Q30
	k := 0
	if lz < 2 {
		// Shift right by 1
		for ; k <= order; k++ {
			C[k][0] = silk_RSHIFT(c[k], 1)
			C[k][1] = C[k][0]
		}
	} else if lz > 2 {
		// Shift left by lz-2
		lz -= 2
		for ; k <= order; k++ {
			C[k][0] = silk_LSHIFT(c[k], lz)
			C[k][1] = C[k][0]
		}
	} else {
		// No shift needed
		for ; k <= order; k++ {
			C[k][0] = c[k]
			C[k][1] = c[k]
		}
	}

	// Schur recursion
	k = 0
	for ; k < order; k++ {
		// Check stability: if |C[k+1][0]| >= C[0][1], stop
		if silk_abs_int32(C[k+1][0]) >= C[0][1] {
			// 0.99 in Q15 = 0.99 * 32768 = 32440
			if C[k+1][0] > 0 {
				rc_Q15[k] = -32440 // -0.99 in Q15
			} else {
				rc_Q15[k] = 32440 // 0.99 in Q15
			}
			k++
			break
		}

		// Compute reflection coefficient: rc = -C[k+1][0] / C[0][1]
		denom := silk_max_int32(silk_RSHIFT(C[0][1], 15), 1)
		rc_tmp := -silk_DIV32_16(C[k+1][0], int16(silk_max_int32(denom, 1)))

		// Clip to Q15
		if rc_tmp > 32767 {
			rc_tmp = 32767
		}
		if rc_tmp < -32768 {
			rc_tmp = -32768
		}

		rc_Q15[k] = int16(rc_tmp)

		// Update correlations
		rc_tmp32 := int32(rc_tmp)
		for n := 0; n < order-k; n++ {
			Ctmp1 := C[n+k+1][0]
			Ctmp2 := C[n][1]
			C[n+k+1][0] = silk_SMLAWB(Ctmp1, silk_LSHIFT(Ctmp2, 1), rc_tmp32)
			C[n][1] = silk_SMLAWB(Ctmp2, silk_LSHIFT(Ctmp1, 1), rc_tmp32)
		}
	}

	// Set remaining rc to zero
	for ; k < order; k++ {
		rc_Q15[k] = 0
	}

	// Return residual energy
	return silk_max_int32(1, C[0][1])
}

// silk_CLZ32 counts leading zeros in a 32-bit integer
func silk_CLZ32(x int32) int {
	if x == 0 {
		return 32
	}
	count := 0
	// Use shift operations to avoid constant overflow
	if x>>16 == 0 {
		count += 16
		x <<= 16
	}
	if x>>24 == 0 {
		count += 8
		x <<= 8
	}
	if x>>28 == 0 {
		count += 4
		x <<= 4
	}
	if x>>30 == 0 {
		count += 2
		x <<= 2
	}
	if x>>31 == 0 {
		count++
	}
	return count
}

// silk_SMLAWB multiply-accumulate with word boundary
func silk_SMLAWB(a, b, c int32) int32 {
	// (a + (b * c) >> 16)
	prod := int64(b) * int64(c)
	prod >>= 16
	return a + int32(prod)
}

// silk_max_32 returns maximum of two int32
func silk_max_32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// silk_schur64_FIX computes Schur recursion with 64-bit precision
func silk_schur64_FIX(rc_Q15 []int16, c []int32, order int) int64 {
	// Similar to schur but using 64-bit for more precision
	C := make([][2]int64, order+1)

	// Scale correlations to Q31
	lz := silk_CLZ32(c[0])
	scale := 31 - lz
	if scale > 0 {
		for i := 0; i <= order; i++ {
			C[i][0] = int64(c[i]) << scale
			C[i][1] = C[i][0]
		}
	} else if scale < 0 {
		scale = -scale
		for i := 0; i <= order; i++ {
			C[i][0] = int64(c[i]) >> scale
			C[i][1] = C[i][0]
		}
	} else {
		for i := 0; i <= order; i++ {
			C[i][0] = int64(c[i])
			C[i][1] = C[i][0]
		}
	}

	// Schur recursion with 64-bit
	k := 0
	for ; k < order; k++ {
		if silk_abs_int64(C[k+1][0]) >= C[0][1] {
			break
		}

		// Compute reflection coefficient
		denom := C[0][1]
		if denom == 0 {
			denom = 1
		}
		rc_tmp := -silk_DIV64_32(C[k+1][0], denom)

		// Clip to Q15
		if rc_tmp > 32767 {
			rc_tmp = 32767
		}
		if rc_tmp < -32768 {
			rc_tmp = -32768
		}
		rc_Q15[k] = int16(rc_tmp)

		// Update correlations
		for n := 0; n < order-k; n++ {
			Ctmp1 := C[n+k+1][0]
			Ctmp2 := C[n][1]
			C[n+k+1][0] = Ctmp1 + (Ctmp2*rc_tmp)>>15
			C[n][1] = Ctmp2 + (Ctmp1*rc_tmp)>>15
		}
	}

	for ; k < order; k++ {
		rc_Q15[k] = 0
	}

	return silk_max_int64(1, C[0][1])
}

// silk_abs_int64 absolute value for int64
func silk_abs_int64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// silk_max_int64 maximum of two int64
func silk_max_int64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// silk_DIV64_32 64-bit divided by 32-bit
func silk_DIV64_32(a int64, b int64) int64 {
	if b == 0 {
		return 0
	}
	return a / b
}