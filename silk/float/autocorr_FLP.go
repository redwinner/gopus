// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Floating-point autocorrelation

package silk

import "math"

// silk_autocorr_FLP computes autocorrelation for floating-point
// corr: output correlation values
// input: input signal (float32)
// length: length of input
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

// silk_warped_autocorrelation_FLP computes warped autocorrelation for floating-point
// corr: output correlation values (length order+1)
// input: input signal
// warping: warping coefficient (0 to 1)
// length: input length
// order: correlation order (must be even)
func silk_warped_autocorrelation_FLP(corr []float32, input []float32, warping float32, length, order int) {
	// Apply all-pass warping filter
	warped := make([]float32, length)
	warped[0] = input[0]
	for i := 1; i < length; i++ {
		warped[i] = warping*input[i] + input[i-1] - warping*warped[i-1]
	}

	// Compute autocorrelation on warped signal
	for lag := 0; lag <= order; lag++ {
		var sum float32
		for i := 0; i < length-lag; i++ {
			sum += warped[i] * warped[i+lag]
		}
		corr[lag] = sum
	}
}

// silk_apply_sine_window_FLP applies sine window to signal
// pxWin: output windowed signal
// px: input signal
// winType: window type (1 = 0 to pi/2, 2 = pi/2 to pi)
// length: window length
func silk_apply_sine_window_FLP(pxWin, px []float32, winType, length int) {
	for i := 0; i < length; i++ {
		var angle float32
		if winType == 1 {
			angle = float32(i) * float32(math.Pi) / (2 * float32(length))
		} else {
			angle = float32(math.Pi)/2 + float32(i)*float32(math.Pi)/(2*float32(length))
		}
		pxWin[i] = px[i] * float32(math.Sin(float64(angle)))
	}
}

// silk_schur_FLP computes Schur recursion for floating-point
// Returns residual energy
// rc: reflection coefficients output
// c: correlations input [order+1]
// order: prediction order
func silk_schur_FLP(rc []float32, c []float32, order int) float32 {
	// Work arrays
	C := make([][2]float32, order+1)
	for i := 0; i <= order; i++ {
		C[i][0] = c[i]
		C[i][1] = c[i]
	}

	// Schur recursion
	k := 0
	for ; k < order; k++ {
		// Check stability
		if fabs_float(C[k+1][0]) >= C[0][1] {
			break
		}

		// Reflection coefficient
		denom := C[0][1]
		if denom == 0 {
			denom = 1
		}
		rc[k] = -C[k+1][0] / denom

		// Update correlations
		for n := 0; n < order-k; n++ {
			Ctmp1 := C[n+k+1][0]
			Ctmp2 := C[n][1]
			C[n+k+1][0] = Ctmp1 + rc[k]*Ctmp2
			C[n][1] = Ctmp2 + rc[k]*Ctmp1
		}
	}

	// Zero remaining
	for ; k < order; k++ {
		rc[k] = 0
	}

	// Residual energy
	if C[0][1] < 1 {
		return 1
	}
	return C[0][1]
}

// fabs_float absolute value for float32
func fabs_float(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}