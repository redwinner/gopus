// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Fixed-point arithmetic operations

package silk

import "math"

// silk_SATAdd saturating addition
func silk_SATAdd(a, b int32) int32 {
	sum := int64(a) + int64(b)
	if sum > math.MaxInt32 {
		return math.MaxInt32
	}
	if sum < math.MinInt32 {
		return math.MinInt32
	}
	return int32(sum)
}

// silk_SATSub saturating subtraction
func silk_SATSub(a, b int32) int32 {
	diff := int64(a) - int64(b)
	if diff > math.MaxInt32 {
		return math.MaxInt32
	}
	if diff < math.MinInt32 {
		return math.MinInt32
	}
	return int32(diff)
}

// silk_SATMul saturating multiplication (32-bit * 32-bit -> 32-bit)
func silk_SATMul(a, b int32) int32 {
	prod := int64(a) * int64(b)
	// Shift right to get Q31 result from Q31 * Q31
	prod >>= 31
	if prod > math.MaxInt32 {
		return math.MaxInt32
	}
	if prod < math.MinInt32 {
		return math.MinInt32
	}
	return int32(prod)
}

// silk_SATMulInt16 saturating multiplication (int16 * int16 -> int32)
func silk_SATMulInt16(a, b int16) int32 {
	prod := int32(a) * int32(b)
	return prod
}

// silk_SHR signed right shift
func silk_SHR(a int32, shift int) int32 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		return silk_SHL(a, -shift)
	}
	// Arithmetic right shift for signed integers
	if a >= 0 {
		return a >> shift
	}
	// For negative numbers, add (1 << shift) - 1 before shifting to implement rounding
	return (a + (1<<shift) - 1) >> shift
}

// silk_SHL signed left shift
func silk_SHL(a int32, shift int) int32 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		return silk_SHR(a, -shift)
	}
	// Check for overflow
	if shift >= 31 {
		if a == 0 {
			return 0
		}
		// Saturate based on sign
		if a > 0 {
			return math.MaxInt32
		}
		return math.MinInt32
	}
	result := a << shift
	// Check if overflow occurred (sign changed)
	if (a > 0 && result < 0) || (a < 0 && result > 0) {
		if a > 0 {
			return math.MaxInt32
		}
		return math.MinInt32
	}
	return result
}

// silk_RSHIFT round-to-nearest signed right shift
func silk_RSHIFT(a int32, shift int) int32 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		return silk_SHL(a, -shift)
	}
	// Add offset for rounding
	if a >= 0 {
		return (a + (1 << (shift - 1))) >> shift
	}
	// For negative numbers
	return -((-a + (1 << (shift - 1))) >> shift)
}

// silk_LSHIFT signed left shift (same as SHL)
func silk_LSHIFT(a int32, shift int) int32 {
	return silk_SHL(a, shift)
}

// silk_abs_int32 absolute value
func silk_abs_int32(a int32) int32 {
	if a < 0 {
		return -a
	}
	return a
}

// silk_min_int32 minimum of two int32
func silk_min_int32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// silk_max_int32 maximum of two int32
func silk_max_int32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// silk_SATAdd_int16 saturating addition for int16
func silk_SATAdd_int16(a, b int16) int16 {
	sum := int32(a) + int32(b)
	if sum > 32767 {
		return 32767
	}
	if sum < -32768 {
		return -32768
	}
	return int16(sum)
}

// silk_SATSub_int16 saturating subtraction for int16
func silk_SATSub_int16(a, b int16) int16 {
	diff := int32(a) - int32(b)
	if diff > 32767 {
		return 32767
	}
	if diff < -32768 {
		return -32768
	}
	return int16(diff)
}

// silk_LSHIFT_int16 left shift for int16
func silk_LSHIFT_int16(a int16, shift int) int16 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		// Right shift with rounding
		if shift == -1 {
			if a >= 0 {
				return (a + 1) >> 1
			}
			return -((-a + 1) >> 1)
		}
		return silk_RSHIFT_int16(a, -shift)
	}
	// Left shift
	val := int32(a) << shift
	if val > 32767 {
		return 32767
	}
	if val < -32768 {
		return -32768
	}
	return int16(val)
}

// silk_RSHIFT_int16 right shift with rounding for int16
func silk_RSHIFT_int16(a int16, shift int) int16 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		return silk_LSHIFT_int16(a, -shift)
	}
	if a >= 0 {
		return (a + (1 << (shift - 1))) >> shift
	}
	return -((-a + (1 << (shift - 1))) >> shift)
}

// silk_SHR_int16 signed right shift for int16
func silk_SHR_int16(a int16, shift int) int16 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		return silk_LSHIFT_int16(a, -shift)
	}
	if a >= 0 {
		return a >> shift
	}
	return -((-a + (1<<shift) - 1) >> shift)
}

// silk_NORM_SQRT normalize and sqrt (for Q31)
func silk_NORM_SQRT(x int32) int32 {
	if x <= 0 {
		return 0
	}
	// Find leading one position
	msb := 31
	for msb > 0 {
		if (x >> (msb - 1)) != 0 {
			break
		}
		msb--
	}
	// Shift to make it Q30
	x = x << (30 - msb)
	// Use math.Sqrt approximation
	res := float64(x) / float64(1<<30)
	res = math.Sqrt(res)
	return int32(res * float64(1<<15))
}

// silk_DIV32 divide two int32 values
func silk_DIV32(a, b int32) int32 {
	if b == 0 {
		return math.MaxInt32
	}
	return a / b
}

// silk_DIV32_16 divide int32 by int16
func silk_DIV32_16(a int32, b int16) int16 {
	if b == 0 {
		return 32767
	}
	return int16(a / int32(b))
}

// silk_RSHIFT_ROUND right shift with rounding
func silk_RSHIFT_ROUND(a int64, shift int) int64 {
	if shift == 0 {
		return a
	}
	if shift < 0 {
		return a << (-shift)
	}
	// Add rounding offset
	roundVal := int64(1) << (shift - 1)
	if a >= 0 {
		return (a + roundVal) >> shift
	}
	return -((-a + roundVal) >> shift)
}