// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Fixed-point modified Burg algorithm

package silk

// silk_burg_modified_FIX computes modified Burg algorithm for fixed-point
// res_nrg: residual energy output
// res_nrg_Q: residual energy Q value output
// A_Q16: prediction coefficients output (length order)
// x: input signal
// minInvGain_Q30: inverse of max prediction gain (Q30)
// subfr_length: subframe length
// nb_subfr: number of subframes
// D: order
func silk_burg_modified_FIX(res_nrg *int32, res_nrg_Q *int, A_Q16 []int32, x []int16, minInvGain_Q30 int32, subfr_length, nb_subfr, D int) {

	const (
		QA              = 25
		N_BITS_HEAD_ROOM = 3
		MIN_RSHIFTS     = -16
		MAX_RSHIFTS     = 32 - QA
		FIND_LPC_COND_FAC = 0.5e-3
	)

	// Compute C0 (energy)
	var C0 int64
	for i := 0; i < subfr_length*nb_subfr; i++ {
		C0 += int64(x[i]) * int64(x[i])
	}

	// Calculate shift
	lz := silk_CLZ64(C0)
	rshifts := 32 + 1 + N_BITS_HEAD_ROOM - lz
	if rshifts > MAX_RSHIFTS {
		rshifts = MAX_RSHIFTS
	}
	if rshifts < MIN_RSHIFTS {
		rshifts = MIN_RSHIFTS
	}

	var C0_val int32
	if rshifts > 0 {
		C0_val = int32(silk_RSHIFT64(C0, rshifts))
	} else {
		C0_val = int32(silk_LSHIFT64(C0, -rshifts))
	}

	// Add regularization
	cond := int32(float64(C0_val) * FIND_LPC_COND_FAC)
	C0_val = C0_val + cond + 1

	// Compute first row of correlation matrix
	C_first_row := make([]int32, D)
	if rshifts > 0 {
		for s := 0; s < nb_subfr; s++ {
			x_ptr := x[s*subfr_length:]
			for n := 1; n <= D; n++ {
				var sum int64
				for i := 0; i < subfr_length-n; i++ {
					sum += int64(x_ptr[i]) * int64(x_ptr[i+n])
				}
				C_first_row[n-1] += int32(silk_RSHIFT64(sum, rshifts))
			}
		}
	}

	// Initialize CAf and CAb
	CAf := make([]int32, D+1)
	CAb := make([]int32, D+1)
	CAf[0] = C0_val
	CAb[0] = C0_val

	// Initialize A coefficients
	for i := 0; i < D; i++ {
		A_Q16[i] = 0
	}

	// Burg recursion
	for n := 0; n < D; n++ {
		// Compute numerator
		var num int64
		for s := 0; s < nb_subfr; s++ {
			x_ptr := x[s*subfr_length:]
			for i := n+1; i < subfr_length; i++ {
				num += int64(x_ptr[i]) * int64(x_ptr[i-n-1])
			}
		}

		if rshifts > 0 {
			num = silk_RSHIFT64(num, rshifts)
		}

		// Denominator
		denom := CAf[n] + CAb[n]
		if denom <= 0 {
			denom = 1
		}

		// Reflection coefficient (Q31)
		rc_Q31 := -silk_DIV32(int32(num), denom)

		// Check for instability - skip if unstable
		if silk_abs_int32(rc_Q31) >= int32(1)<<30 {
			break
		}

		// Update A coefficients
		for k := 0; k <= n; k++ {
			tmp1 := A_Q16[k]
			tmp2 := A_Q16[n-k]
			A_Q16[k] = tmp1 + silk_SMMUL(rc_Q31, tmp2)
		}

		// Update CAf and CAb
		for k := 0; k <= n; k++ {
			CAf[k+1] += silk_SMMUL(rc_Q31, CAb[n-k])
			CAb[k+1] += silk_SMMUL(rc_Q31, CAf[n-k])
		}

		// Check if we've reached the minimum inverse gain
		norm_A := A_Q16[0]
		if n > 0 {
			for k := 1; k <= n; k++ {
				if silk_abs_int32(A_Q16[k]) > norm_A {
					norm_A = silk_abs_int32(A_Q16[k])
				}
			}
		}

		// Check against minInvGain_Q30 - skip if exceeded
		if norm_A > 0 && int64(norm_A)*int64(minInvGain_Q30) >= int64(1)<<36 {
			break
		}
	}

	// Compute residual energy
	nrg := CAf[0]
	if nrg <= 0 {
		nrg = 1
	}

	*res_nrg = nrg
	*res_nrg_Q = -rshifts
}

// silk_SMMUL signed multiply with 32-bit result
func silk_SMMUL(a, b int32) int32 {
	return int32((int64(a) * int64(b)) >> 32)
}

// silk_RSHIFT64 64-bit right shift
func silk_RSHIFT64(a int64, shift int) int64 {
	if shift == 0 {
		return a
	}
	if shift > 0 {
		return a >> shift
	}
	return a << (-shift)
}

// silk_LSHIFT64 64-bit left shift
func silk_LSHIFT64(a int64, shift int) int64 {
	if shift == 0 {
		return a
	}
	if shift > 0 {
		return a << shift
	}
	return a >> (-shift)
}

// silk_CLZ64 count leading zeros in 64-bit
func silk_CLZ64(x int64) int {
	if x == 0 {
		return 64
	}
	count := 0
	if x&0xFFFFFFFF == 0 {
		count += 32
		x <<= 32
	}
	if x&0xFFFF == 0 {
		count += 16
		x <<= 16
	}
	if x&0xFF == 0 {
		count += 8
		x <<= 8
	}
	if x&0xF == 0 {
		count += 4
		x <<= 4
	}
	if x&0x3 == 0 {
		count += 2
		x <<= 2
	}
	if x&0x1 == 0 {
		count++
	}
	return count
}

// silk_inner_prod16 computes inner product of two int16 vectors
func silk_inner_prod16(a, b []int16, len int) int64 {
	var sum int64
	for i := 0; i < len; i++ {
		sum += int64(a[i]) * int64(b[i])
	}
	return sum
}