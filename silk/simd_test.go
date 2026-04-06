// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK SIMD tests

package silk

import (
	"testing"
)

// TestSIMDArch tests architecture detection
func TestSIMDArch(t *testing.T) {
	arch := SimdArch()
	t.Logf("SILK SIMD Architecture: %s", arch)
	t.Logf("SIMD Supported: %v", SimdSupported)

	if arch == "" {
		t.Error("SimdArch returned empty string")
	}
}

// TestSIMDDotProduct tests SIMD dot product
func TestSIMDDotProduct(t *testing.T) {
	a := []float32{1, 2, 3, 4, 5, 6, 7, 8}
	b := []float32{8, 7, 6, 5, 4, 3, 2, 1}

	result := simdDotProduct(a, b, len(a))

	// Expected: 1*8 + 2*7 + 3*6 + 4*5 + 5*4 + 6*3 + 7*2 + 8*1 = 8+14+18+20+20+18+14+8 = 120
	expected := float32(120)

	if result != expected {
		t.Errorf("DotProduct mismatch: got %f, expected %f", result, expected)
	}
}

// TestSIMDEnergy tests SIMD energy computation
func TestSIMDEnergy(t *testing.T) {
	x := []float32{1, 2, 3, 4}

	result := simdEnergy(x, len(x))

	// Expected: 1 + 4 + 9 + 16 = 30
	expected := float32(30)

	if result != expected {
		t.Errorf("Energy mismatch: got %f, expected %f", result, expected)
	}
}

// TestSIMDAutocorrelation tests SIMD autocorrelation
func TestSIMDAutocorrelation(t *testing.T) {
	signal := []float32{1, 2, 3, 4, 5, 6, 7, 8}
	maxLag := 3
	ac := make([]float32, maxLag+1)

	simdAutocorrelation(signal, ac, maxLag, len(signal))

	// Lag 0: sum of squares = 1+4+9+16+25+36+49+64 = 204
	if ac[0] != 204 {
		t.Errorf("AC[0] mismatch: got %f, expected 204", ac[0])
	}

	// Other lags should be non-zero
	for i := 1; i <= maxLag; i++ {
		if ac[i] == 0 {
			t.Errorf("AC[%d] is zero", i)
		}
	}
}

// TestSIMDVectorScale tests SIMD vector scaling
func TestSIMDVectorScale(t *testing.T) {
	in := []float32{1, 2, 3, 4, 5, 6, 7, 8}
	out := make([]float32, len(in))
	scale := float32(2.0)

	simdVectorScale(in, out, scale, len(in))

	for i := range in {
		expected := in[i] * scale
		if out[i] != expected {
			t.Errorf("Scale mismatch at %d: got %f, expected %f", i, out[i], expected)
		}
	}
}

// TestSIMDVectorAdd tests SIMD vector addition
func TestSIMDVectorAdd(t *testing.T) {
	a := []float32{1, 2, 3, 4, 5, 6, 7, 8}
	b := []float32{8, 7, 6, 5, 4, 3, 2, 1}
	out := make([]float32, len(a))

	simdVectorAdd(out, a, b, len(a))

	for i := range a {
		expected := a[i] + b[i]
		if out[i] != expected {
			t.Errorf("Add mismatch at %d: got %f, expected %f", i, out[i], expected)
		}
	}
}

// TestSIMDVectorMultiply tests SIMD vector multiplication
func TestSIMDVectorMultiply(t *testing.T) {
	a := []float32{1, 2, 3, 4, 5, 6, 7, 8}
	b := []float32{2, 2, 2, 2, 2, 2, 2, 2}
	out := make([]float32, len(a))

	simdVectorMultiply(out, a, b, len(a))

	for i := range a {
		expected := a[i] * b[i]
		if out[i] != expected {
			t.Errorf("Multiply mismatch at %d: got %f, expected %f", i, out[i], expected)
		}
	}
}

// BenchmarkSIMDDotProduct benchmarks SIMD dot product
func BenchmarkSIMDDotProduct(b *testing.B) {
	n := 256
	a := make([]float32, n)
	c := make([]float32, n)
	for i := 0; i < n; i++ {
		a[i] = float32(i) / 100.0
		c[i] = float32(n-i) / 100.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		simdDotProduct(a, c, n)
	}
}

// BenchmarkSIMDEnergy benchmarks SIMD energy computation
func BenchmarkSIMDEnergy(b *testing.B) {
	n := 256
	x := make([]float32, n)
	for i := 0; i < n; i++ {
		x[i] = float32(i) / 100.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		simdEnergy(x, n)
	}
}

// BenchmarkSIMDAutocorrelation benchmarks SIMD autocorrelation
func BenchmarkSIMDAutocorrelation(b *testing.B) {
	n := 256
	maxLag := 16
	signal := make([]float32, n)
	ac := make([]float32, maxLag+1)
	for i := 0; i < n; i++ {
		signal[i] = float32(i) / 100.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		simdAutocorrelation(signal, ac, maxLag, n)
	}
}
