// Copyright (c) 2026
// Pure Go Opus Implementation
// SIMD acceleration tests and benchmarks

package dsp

import (
	"fmt"
	"math"
	"testing"
)

// TestSIMDOperations tests SIMD operations for correctness
func TestSIMDOperations(t *testing.T) {
	// Test on a reasonable size vector
	n := 1024
	a := make([]Val32, n)
	b := make([]Val32, n)

	// Initialize test data
	for i := 0; i < n; i++ {
		a[i] = Val32(i) / 1000.0
		b[i] = Val32(n-i) / 1000.0
	}

	t.Run("DotProduct", func(t *testing.T) {
		// Compute with generic implementation
		generic := DotProduct(a, b, n)

		// Compute with SIMD implementation
		simd := DotProductSIMD(a, b, n)

		// Compare (allow small floating point differences)
		diff := Abs(generic - simd)
		if diff > 0.001 {
			t.Errorf("DotProduct mismatch: generic=%v, simd=%v, diff=%v", generic, simd, diff)
		}
	})

	t.Run("Energy", func(t *testing.T) {
		generic := Energy(a, n)
		simd := EnergySIMD(a, n)

		diff := Abs(generic - simd)
		if diff > 0.001 {
			t.Errorf("Energy mismatch: generic=%v, simd=%v, diff=%v", generic, simd, diff)
		}
	})

	t.Run("ScaleVector", func(t *testing.T) {
		outGeneric := make([]Val32, n)
		outSIMD := make([]Val32, n)
		scale := Val32(2.5)

		ScaleVector(a, outGeneric, scale, n)
		ScaleVectorSIMD(a, outSIMD, scale, n)

		for i := 0; i < n; i++ {
			diff := Abs(outGeneric[i] - outSIMD[i])
			if diff > 0.0001 {
				t.Errorf("ScaleVector mismatch at %d: generic=%v, simd=%v", i, outGeneric[i], outSIMD[i])
				break
			}
		}
	})

	t.Run("VectorCopy", func(t *testing.T) {
		dstGeneric := make([]Val32, n)
		dstSIMD := make([]Val32, n)

		VectorCopy(dstGeneric, a, n)
		VectorCopySIMD(dstSIMD, a, n)

		for i := 0; i < n; i++ {
			if dstGeneric[i] != dstSIMD[i] {
				t.Errorf("VectorCopy mismatch at %d: generic=%v, simd=%v", i, dstGeneric[i], dstSIMD[i])
				break
			}
		}
	})

	t.Run("VectorZero", func(t *testing.T) {
		dstGeneric := make([]Val32, n)
		dstSIMD := make([]Val32, n)

		// Fill with non-zero values first
		for i := range dstGeneric {
			dstGeneric[i] = 1.0
			dstSIMD[i] = 1.0
		}

		VectorZero(dstGeneric, n)
		VectorZeroSIMD(dstSIMD, n)

		for i := 0; i < n; i++ {
			if dstGeneric[i] != dstSIMD[i] {
				t.Errorf("VectorZero mismatch at %d: generic=%v, simd=%v", i, dstGeneric[i], dstSIMD[i])
				break
			}
		}
	})
}

// BenchmarkDotProduct compares generic vs SIMD dot product
func BenchmarkDotProductGeneric(b *testing.B) {
	n := 1024
	a := make([]Val32, n)
	c := make([]Val32, n)
	for i := 0; i < n; i++ {
		a[i] = Val32(i) / 1000.0
		c[i] = Val32(n-i) / 1000.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DotProduct(a, c, n)
	}
}

func BenchmarkDotProductSIMD(b *testing.B) {
	n := 1024
	a := make([]Val32, n)
	c := make([]Val32, n)
	for i := 0; i < n; i++ {
		a[i] = Val32(i) / 1000.0
		c[i] = Val32(n-i) / 1000.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		DotProductSIMD(a, c, n)
	}
}

// BenchmarkEnergy compares generic vs SIMD energy
func BenchmarkEnergyGeneric(b *testing.B) {
	n := 1024
	x := make([]Val32, n)
	for i := 0; i < n; i++ {
		x[i] = Val32(i) / 1000.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Energy(x, n)
	}
}

func BenchmarkEnergySIMD(b *testing.B) {
	n := 1024
	x := make([]Val32, n)
	for i := 0; i < n; i++ {
		x[i] = Val32(i) / 1000.0
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		EnergySIMD(x, n)
	}
}

// BenchmarkScaleVector compares generic vs SIMD scaling
func BenchmarkScaleVectorGeneric(b *testing.B) {
	n := 1024
	in := make([]Val32, n)
	out := make([]Val32, n)
	for i := 0; i < n; i++ {
		in[i] = Val32(i) / 1000.0
	}
	scale := Val32(2.5)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ScaleVector(in, out, scale, n)
	}
}

func BenchmarkScaleVectorSIMD(b *testing.B) {
	n := 1024
	in := make([]Val32, n)
	out := make([]Val32, n)
	for i := 0; i < n; i++ {
		in[i] = Val32(i) / 1000.0
	}
	scale := Val32(2.5)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ScaleVectorSIMD(in, out, scale, n)
	}
}

// TestSIMDSupport tests SIMD support detection
func TestSIMDSupport(t *testing.T) {
	arch := SimdArch()
	t.Logf("SIMD Architecture: %s", arch)
	t.Logf("SIMD Supported: %v", SimdSupported)

	// Test UseSIMD function
	UseSIMD(true)
	t.Log("SIMD enabled")

	UseSIMD(false)
	t.Log("SIMD disabled")

	// Re-enable for other tests
	UseSIMD(true)
}

// TestFastPopcount tests the accelerated popcount
func TestFastPopcount(t *testing.T) {
	tests := []struct {
		input    uint64
		expected int
	}{
		{0, 0},
		{1, 1},
		{0xFF, 8},
		{0xFFFFFFFF, 32},
		{0xFFFFFFFFFFFFFFFF, 64},
		{0xAAAAAAAAAAAAAAAA, 32},
		{0x5555555555555555, 32},
	}

	for _, tc := range tests {
		result := FastPopcount(tc.input)
		if result != tc.expected {
			t.Errorf("FastPopcount(0x%X) = %d, expected %d", tc.input, result, tc.expected)
		}
	}
}

// TestFastReverseBits tests accelerated bit reversal
func TestFastReverseBits(t *testing.T) {
	tests := []struct {
		n        int
		bits     int
		expected int
	}{
		{0, 4, 0},
		{1, 4, 8},   // 0001 -> 1000
		{2, 4, 4},   // 0010 -> 0100
		{4, 4, 2},   // 0100 -> 0010
		{8, 4, 1},   // 1000 -> 0001
		{0xF, 4, 15}, // 1111 -> 1111
	}

	for _, tc := range tests {
		result := FastReverseBits(tc.n, tc.bits)
		if result != tc.expected {
			t.Errorf("FastReverseBits(%d, %d) = %d, expected %d", tc.n, tc.bits, result, tc.expected)
		}
	}
}

// BenchmarkFastPopcount compares popcount implementations
func BenchmarkFastPopcount(b *testing.B) {
	values := []uint64{0, 0xFF, 0xFFFF, 0xFFFFFFFF, 0xFFFFFFFFFFFFFFFF}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, v := range values {
			FastPopcount(v)
		}
	}
}

// BenchmarkFastReverseBits compares bit reversal implementations
func BenchmarkFastReverseBits(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for n := 0; n < 256; n++ {
			FastReverseBits(n, 8)
		}
	}
}

// BenchmarkMDCT compares MDCT performance
func BenchmarkMDCT(b *testing.B) {
	sizes := []int{128, 256, 512}
	for _, size := range sizes {
		b.Run(fmt.Sprintf("Size%d", size), func(b *testing.B) {
			mdct := NewMDCT(size)
			if mdct == nil {
				b.Skip("MDCT not available")
				return
			}
			in := make([]Val32, 2*size)
			out := make([]Val32, size)
			for i := range in {
				in[i] = Val32(math.Sin(float64(i) * 0.1))
			}

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				mdct.Forward(in, out)
			}
		})
	}
}
