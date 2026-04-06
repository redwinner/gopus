// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Fixed-point autocorrelation

package silk

import "math"

// silk_autocorr_FIX computes autocorrelation for fixed-point
// results: output correlation values (Q31)
// scale: output scaling factor
// input: input signal (Q15)
// inputSize: length of input
// correlationCount: number of correlations to compute
func silk_autocorr_FIX(results []int32, scale *int, input []int16, inputSize, correlationCount int) {
	// Limit correlation count
	corrCount := inputSize
	if corrCount > correlationCount {
		corrCount = correlationCount
	}

	// Compute correlations using fixed-point arithmetic
	// For each lag k: r[k] = sum(x[i] * x[i+k])
	for lag := 0; lag < corrCount; lag++ {
		var sum int64
		for i := 0; i < inputSize-lag; i++ {
			sum += int64(input[i]) * int64(input[i+lag])
		}
		results[lag] = int32(sum)
	}

	// Normalize to Q31
	// Find the maximum value to determine scaling
	*scale = 0
	if corrCount > 0 {
		maxVal := int32(0)
		for i := 0; i < corrCount; i++ {
			val := results[i]
			if val < 0 {
				val = -val
			}
			if val > maxVal {
				maxVal = val
			}
		}

		// Calculate required right shift to fit in Q31
		if maxVal > 0 {
			msb := 0
			for msb < 31 {
				if (maxVal >> uint(msb)) != 0 {
					break
				}
				msb++
			}
			*scale = 31 - msb
			if *scale > 0 {
				// Shift right to normalize
				for i := 0; i < corrCount; i++ {
					results[i] = silk_RSHIFT(results[i], *scale)
				}
			}
		}
	}
}

// silk_autocorr_FLP computes autocorrelation for floating-point
// corr: output correlation values
// input: input signal (float32)
// len: length of input
// order: correlation order
func silk_autocorr_FLP(corr []float32, input []float32, length, order int) {
	for lag := 0; lag <= order; lag++ {
		var sum float32
		for i := 0; i < length-lag; i++ {
			sum += input[i] * input[i+lag]
		}
		corr[lag] = sum
	}
}

// silk_warped_autocorrelation_FIX computes warped autocorrelation for fixed-point
func silk_warped_autocorrelation_FIX(corr []int32, scale *int, input []int16, warpingQ16, length, order int) {
	// Warped autocorrelation uses all-pass filter to warp the frequency axis
	// This is more complex and requires the warping coefficient

	// Initialize
	for i := 0; i <= order; i++ {
		corr[i] = 0
	}

	// Simple implementation: use regular autocorrelation with warping
	// The warping is applied via an all-pass filter
	warping := float64(warpingQ16) / 65536.0

	// Apply all-pass filtering and compute autocorrelation
	allPass := make([]float64, length)
	allPass[0] = float64(input[0])
	for i := 1; i < length; i++ {
		allPass[i] = warping*float64(input[i]) + float64(input[i-1]) - warping*allPass[i-1]
	}

	// Compute autocorrelation on warped signal
	for lag := 0; lag <= order; lag++ {
		var sum float64
		for i := 0; i < length-lag; i++ {
			sum += allPass[i] * allPass[i+lag]
		}
		corr[lag] = int32(sum)
	}

	// Normalize
	*scale = 0
	maxVal := int32(0)
	for i := 0; i <= order; i++ {
		val := corr[i]
		if val < 0 {
			val = -val
		}
		if val > maxVal {
			maxVal = val
		}
	}

	if maxVal > 0 {
		msb := 0
		for msb < 31 {
			if (int64(maxVal) >> uint(msb)) != 0 {
				break
			}
			msb++
		}
		*scale = 31 - msb
		if *scale > 0 {
			for i := 0; i <= order; i++ {
				corr[i] = silk_RSHIFT(corr[i], *scale)
			}
		}
	}
}

// silk_warped_autocorrelation_FLP computes warped autocorrelation for floating-point
func silk_warped_autocorrelation_FLP(corr []float32, input []float32, warping float32, length, order int) {
	// Apply all-pass warping filter
	warped := make([]float32, length)
	warped[0] = input[0]
	for i := 1; i < length; i++ {
		warped[i] = warping*input[i] + input[i-1] - warping*warped[i-1]
	}

	// Compute autocorrelation
	for lag := 0; lag <= order; lag++ {
		var sum float32
		for i := 0; i < length-lag; i++ {
			sum += warped[i] * warped[i+lag]
		}
		corr[lag] = sum
	}
}

// silk_apply_sine_window_FLP applies sine window to signal
func silk_apply_sine_window_FLP(pxWin, px []float32, winType, length int) {
	// winType: 1 = sine window from 0 to pi/2, 2 = from pi/2 to pi
	for i := 0; i < length; i++ {
		var angle float32
		if winType == 1 {
			angle = float32(i) * 3.14159265 / (2 * float32(length))
		} else {
			angle = 3.14159265/2 + float32(i)*3.14159265/(2*float32(length))
		}
		pxWin[i] = px[i] * float32(math.Sin(float64(angle)))
	}
}