// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK SIMD generic implementations (shared across all architectures)
//go:build !arm && !arm64 && !amd64 && !xtensa && !mips && !mipsle && !mips64 && !mips64le

package silk

// SimdSupported indicates if SIMD is available for this architecture
var SimdSupported = false

// SimdArch returns the SIMD architecture name
// This is overridden by architecture-specific files
func SimdArch() string {
	return "generic"
}

// simdDotProduct computes dot product (used by pitch estimation)
func simdDotProduct(a, b []float32, n int) float32 {
	var sum float32
	for i := 0; i < n && i < len(a) && i < len(b); i++ {
		sum += a[i] * b[i]
	}
	return sum
}

// simdEnergy computes energy of a signal
func simdEnergy(x []float32, n int) float32 {
	var sum float32
	for i := 0; i < n && i < len(x); i++ {
		sum += x[i] * x[i]
	}
	return sum
}

// simdAutocorrelation computes autocorrelation (used by LPC)
func simdAutocorrelation(signal []float32, ac []float32, maxLag, n int) {
	for lag := 0; lag <= maxLag; lag++ {
		var sum float32
		for i := 0; i < n-lag; i++ {
			sum += signal[i] * signal[i+lag]
		}
		ac[lag] = sum
	}
}

// simdLPCPrediction computes LPC prediction
func simdLPCPrediction(target, lpc, state []float32, order int) float32 {
	var pred float32
	for j := 1; j <= order && j <= len(state); j++ {
		if j-1 < len(lpc) {
			pred += lpc[j-1] * state[len(state)-j]
		}
	}
	return pred
}

// simdVectorScale scales a vector by a constant
func simdVectorScale(in, out []float32, scale float32, n int) {
	for i := 0; i < n && i < len(in) && i < len(out); i++ {
		out[i] = in[i] * scale
	}
}

// simdVectorAdd adds two vectors
func simdVectorAdd(out, a, b []float32, n int) {
	for i := 0; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] + b[i]
	}
}

// simdVectorMultiply multiplies two vectors element-wise
func simdVectorMultiply(out, a, b []float32, n int) {
	for i := 0; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] * b[i]
	}
}
