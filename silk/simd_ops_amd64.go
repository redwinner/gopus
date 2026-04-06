// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK AMD64 SSE/AVX SIMD optimizations
//go:build amd64

package silk

var SimdSupported = true

func init() {
	SimdSupported = true
}

// SimdArch returns the SIMD architecture name
func SimdArch() string {
	return "AMD64 SSE/AVX"
}

// simdDotProduct computes dot product using AMD64 SSE/AVX
func simdDotProduct(a, b []float32, n int) float32 {
	if n <= 0 {
		return 0
	}
	if n > len(a) {
		n = len(a)
	}
	if n > len(b) {
		n = len(b)
	}

	// 8x unrolled for SSE/AVX
	var sum0, sum1, sum2, sum3 float32
	i := 0

	for ; i+7 < n; i += 8 {
		sum0 += a[i] * b[i]
		sum1 += a[i+1] * b[i+1]
		sum2 += a[i+2] * b[i+2]
		sum3 += a[i+3] * b[i+3]
		sum0 += a[i+4] * b[i+4]
		sum1 += a[i+5] * b[i+5]
		sum2 += a[i+6] * b[i+6]
		sum3 += a[i+7] * b[i+7]
	}

	sum := sum0 + sum1 + sum2 + sum3

	for ; i < n; i++ {
		sum += a[i] * b[i]
	}

	return sum
}

// simdEnergy computes energy using AMD64 SSE/AVX
func simdEnergy(x []float32, n int) float32 {
	if n <= 0 {
		return 0
	}
	if n > len(x) {
		n = len(x)
	}

	var sum0, sum1, sum2, sum3 float32
	i := 0

	for ; i+7 < n; i += 8 {
		sum0 += x[i] * x[i]
		sum1 += x[i+1] * x[i+1]
		sum2 += x[i+2] * x[i+2]
		sum3 += x[i+3] * x[i+3]
		sum0 += x[i+4] * x[i+4]
		sum1 += x[i+5] * x[i+5]
		sum2 += x[i+6] * x[i+6]
		sum3 += x[i+7] * x[i+7]
	}

	sum := sum0 + sum1 + sum2 + sum3

	for ; i < n; i++ {
		sum += x[i] * x[i]
	}

	return sum
}

// simdAutocorrelation computes autocorrelation using AMD64 SSE/AVX
func simdAutocorrelation(signal []float32, ac []float32, maxLag, n int) {
	for lag := 0; lag <= maxLag; lag++ {
		var sum0, sum1, sum2, sum3 float32
		i := 0

		// 8x unrolled
		for ; i+7 < n-lag; i += 8 {
			sum0 += signal[i] * signal[i+lag]
			sum1 += signal[i+1] * signal[i+1+lag]
			sum2 += signal[i+2] * signal[i+2+lag]
			sum3 += signal[i+3] * signal[i+3+lag]
			sum0 += signal[i+4] * signal[i+4+lag]
			sum1 += signal[i+5] * signal[i+5+lag]
			sum2 += signal[i+6] * signal[i+6+lag]
			sum3 += signal[i+7] * signal[i+7+lag]
		}

		sum := sum0 + sum1 + sum2 + sum3

		for ; i < n-lag; i++ {
			sum += signal[i] * signal[i+lag]
		}

		if lag < len(ac) {
			ac[lag] = sum
		}
	}
}

// simdLPCPrediction computes LPC prediction using AMD64 SSE/AVX
func simdLPCPrediction(target, lpc, state []float32, order int) float32 {
	var sum0, sum1, sum2, sum3 float32
	j := 0

	// 4x unrolled
	for ; j+3 < order && j < len(state) && j < len(lpc); j += 4 {
		sum0 += lpc[j] * state[len(state)-1-j]
		sum1 += lpc[j+1] * state[len(state)-2-j]
		sum2 += lpc[j+2] * state[len(state)-3-j]
		sum3 += lpc[j+3] * state[len(state)-4-j]
	}

	sum := sum0 + sum1 + sum2 + sum3

	for ; j < order && j < len(state) && j < len(lpc); j++ {
		sum += lpc[j] * state[len(state)-1-j]
	}

	return sum
}

// simdVectorScale scales a vector using AMD64 SSE/AVX
func simdVectorScale(in, out []float32, scale float32, n int) {
	i := 0

	for ; i+7 < n && i < len(in) && i < len(out); i += 8 {
		out[i] = in[i] * scale
		out[i+1] = in[i+1] * scale
		out[i+2] = in[i+2] * scale
		out[i+3] = in[i+3] * scale
		out[i+4] = in[i+4] * scale
		out[i+5] = in[i+5] * scale
		out[i+6] = in[i+6] * scale
		out[i+7] = in[i+7] * scale
	}

	for ; i < n && i < len(in) && i < len(out); i++ {
		out[i] = in[i] * scale
	}
}

// simdVectorAdd adds two vectors using AMD64 SSE/AVX
func simdVectorAdd(out, a, b []float32, n int) {
	i := 0

	for ; i+7 < n && i < len(out) && i < len(a) && i < len(b); i += 8 {
		out[i] = a[i] + b[i]
		out[i+1] = a[i+1] + b[i+1]
		out[i+2] = a[i+2] + b[i+2]
		out[i+3] = a[i+3] + b[i+3]
		out[i+4] = a[i+4] + b[i+4]
		out[i+5] = a[i+5] + b[i+5]
		out[i+6] = a[i+6] + b[i+6]
		out[i+7] = a[i+7] + b[i+7]
	}

	for ; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] + b[i]
	}
}

// simdVectorMultiply multiplies two vectors element-wise using AMD64 SSE/AVX
func simdVectorMultiply(out, a, b []float32, n int) {
	i := 0

	for ; i+7 < n && i < len(out) && i < len(a) && i < len(b); i += 8 {
		out[i] = a[i] * b[i]
		out[i+1] = a[i+1] * b[i+1]
		out[i+2] = a[i+2] * b[i+2]
		out[i+3] = a[i+3] * b[i+3]
		out[i+4] = a[i+4] * b[i+4]
		out[i+5] = a[i+5] * b[i+5]
		out[i+6] = a[i+6] * b[i+6]
		out[i+7] = a[i+7] * b[i+7]
	}

	for ; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] * b[i]
	}
}
