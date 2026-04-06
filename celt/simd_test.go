// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT SIMD operations tests

package celt

import (
	"math"
	"testing"
)

// TestSIMDArch tests architecture detection
func TestSIMDArch(t *testing.T) {
	arch := SimdArch()
	t.Logf("CELT SIMD Architecture: %s", arch)
	t.Logf("SIMD Supported: %v", SimdSupported)

	// Verify we have a valid architecture name
	if arch == "" {
		t.Error("SimdArch returned empty string")
	}
}

// TestComputeBandEnergy tests SIMD-accelerated band energy computation
func TestComputeBandEnergy(t *testing.T) {
	// Create test bands
	bands := []BandInfo{
		{StartBin: 0, EndBin: 4, NLines: 4},
		{StartBin: 4, EndBin: 8, NLines: 4},
		{StartBin: 8, EndBin: 16, NLines: 8},
	}

	// Create test frequency data (2 channels, 16 bins)
	freq := make([]float32, 32) // 16 bins * 2 channels
	for i := range freq {
		freq[i] = float32(i) / 10.0
	}

	energies := make([]float32, 6) // 3 bands * 2 channels

	// Compute band energies
	ComputeBandEnergy(freq, bands, energies, 3, 2)

	// Verify energies are positive
	for i, e := range energies {
		if e < 0 {
			t.Errorf("Energy at index %d is negative: %f", i, e)
		}
	}

	// Compare with generic implementation
	energiesGeneric := make([]float32, 6)
	computeBandEnergyGeneric(freq, bands, energiesGeneric, 3, 2)

	for i := range energies {
		diff := abs(energies[i] - energiesGeneric[i])
		if diff > 0.001 {
			t.Errorf("Energy mismatch at index %d: SIMD=%f, Generic=%f, diff=%f",
				i, energies[i], energiesGeneric[i], diff)
		}
	}
}

// TestApplyWindow tests SIMD-accelerated window application
func TestApplyWindow(t *testing.T) {
	n := 256
	in := make([]float32, n)
	window := make([]float32, n)
	out := make([]float32, n)
	outGeneric := make([]float32, n)

	// Initialize test data
	for i := 0; i < n; i++ {
		in[i] = float32(i) / 100.0
		window[i] = float32(math.Sin(math.Pi * float64(i) / float64(n)))
	}

	// Apply window using SIMD
	ApplyWindow(out, in, window, n)

	// Apply window using generic
	applyWindowGeneric(outGeneric, in, window, n)

	// Compare results
	for i := 0; i < n; i++ {
		diff := abs(out[i] - outGeneric[i])
		if diff > 0.0001 {
			t.Errorf("Window mismatch at %d: SIMD=%f, Generic=%f, diff=%f",
				i, out[i], outGeneric[i], diff)
			break
		}
	}
}

// TestVectorMultiply tests SIMD vector multiplication
func TestVectorMultiply(t *testing.T) {
	n := 256
	a := make([]float32, n)
	b := make([]float32, n)
	out := make([]float32, n)
	outGeneric := make([]float32, n)

	// Initialize
	for i := 0; i < n; i++ {
		a[i] = float32(i) / 100.0
		b[i] = float32(n-i) / 100.0
	}

	// SIMD multiply
	VectorMultiply(out, a, b, n)

	// Generic multiply
	vectorMultiplyGeneric(outGeneric, a, b, n)

	// Compare
	for i := 0; i < n; i++ {
		diff := abs(out[i] - outGeneric[i])
		if diff > 0.0001 {
			t.Errorf("Multiply mismatch at %d: SIMD=%f, Generic=%f",
				i, out[i], outGeneric[i])
			break
		}
	}
}

// TestVectorMultiplyAdd tests SIMD multiply-add
func TestVectorMultiplyAdd(t *testing.T) {
	n := 256
	a := make([]float32, n)
	b := make([]float32, n)
	out := make([]float32, n)
	outGeneric := make([]float32, n)

	// Initialize
	for i := 0; i < n; i++ {
		a[i] = float32(i) / 100.0
		b[i] = float32(n-i) / 100.0
		out[i] = float32(i) / 50.0
		outGeneric[i] = out[i]
	}

	// SIMD multiply-add
	VectorMultiplyAdd(out, a, b, n)

	// Generic multiply-add
	vectorMultiplyAddGeneric(outGeneric, a, b, n)

	// Compare
	for i := 0; i < n; i++ {
		diff := abs(out[i] - outGeneric[i])
		if diff > 0.0001 {
			t.Errorf("MultiplyAdd mismatch at %d: SIMD=%f, Generic=%f",
				i, out[i], outGeneric[i])
			break
		}
	}
}

// BenchmarkComputeBandEnergy benchmarks band energy computation
func BenchmarkComputeBandEnergy(b *testing.B) {
	bands := []BandInfo{
		{StartBin: 0, EndBin: 4, NLines: 4},
		{StartBin: 4, EndBin: 8, NLines: 4},
		{StartBin: 8, EndBin: 16, NLines: 8},
		{StartBin: 16, EndBin: 32, NLines: 16},
		{StartBin: 32, EndBin: 64, NLines: 32},
	}

	freq := make([]float32, 128) // 64 bins * 2 channels
	for i := range freq {
		freq[i] = float32(i) / 100.0
	}

	energies := make([]float32, 10) // 5 bands * 2 channels

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ComputeBandEnergy(freq, bands, energies, 5, 2)
	}
}

// BenchmarkApplyWindow benchmarks window application
func BenchmarkApplyWindow(b *testing.B) {
	n := 480 // Typical frame size
	in := make([]float32, n)
	window := make([]float32, n)
	out := make([]float32, n)

	for i := 0; i < n; i++ {
		in[i] = float32(i) / 1000.0
		window[i] = float32(math.Sin(math.Pi * float64(i) / float64(n)))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ApplyWindow(out, in, window, n)
	}
}

// BenchmarkVectorMultiply benchmarks vector multiplication
func BenchmarkVectorMultiply(b *testing.B) {
	n := 512
	a := make([]float32, n)
	c := make([]float32, n)
	out := make([]float32, n)

	for i := 0; i < n; i++ {
		a[i] = float32(i) / 1000.0
		c[i] = float32(n-i) / 1000.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		VectorMultiply(out, a, c, n)
	}
}

// abs returns absolute value for float32
func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}
