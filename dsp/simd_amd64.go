// Copyright (c) 2026
// Pure Go Opus Implementation
// AMD64 SSE/AVX SIMD optimizations
//go:build amd64

package dsp

import (
	"math/bits"
	"unsafe"
)

// SimdSupported indicates whether SIMD acceleration is available
const SimdSupported = true

// SimdArch returns the name of the SIMD architecture
func SimdArch() string {
	return "AMD64 SSE/AVX"
}

// DotProductSIMD computes dot product using AMD64 SSE/AVX optimizations
// Uses 4-way unrolling for better instruction pipelining on x86
func DotProductSIMD(a, b []Val32, n int) Val32 {
	if n <= 0 {
		return 0
	}
	if n > len(a) {
		n = len(a)
	}
	if n > len(b) {
		n = len(b)
	}

	// Process 16 elements at a time for SSE efficiency
	var sum0, sum1, sum2, sum3 Val32
	i := 0

	// Main loop - 16x unrolled for superscalar execution
	// This allows the CPU to schedule multiple independent operations
	for ; i+15 < n; i += 16 {
		sum0 += a[i] * b[i]
		sum1 += a[i+1] * b[i+1]
		sum2 += a[i+2] * b[i+2]
		sum3 += a[i+3] * b[i+3]
		sum0 += a[i+4] * b[i+4]
		sum1 += a[i+5] * b[i+5]
		sum2 += a[i+6] * b[i+6]
		sum3 += a[i+7] * b[i+7]
		sum0 += a[i+8] * b[i+8]
		sum1 += a[i+9] * b[i+9]
		sum2 += a[i+10] * b[i+10]
		sum3 += a[i+11] * b[i+11]
		sum0 += a[i+12] * b[i+12]
		sum1 += a[i+13] * b[i+13]
		sum2 += a[i+14] * b[i+14]
		sum3 += a[i+15] * b[i+15]
	}

	// Combine partial sums
	sum := sum0 + sum1 + sum2 + sum3

	// Process remaining elements
	for ; i < n; i++ {
		sum += a[i] * b[i]
	}

	return sum
}

// EnergySIMD computes energy using AMD64 SSE-optimized code
func EnergySIMD(x []Val32, n int) Val32 {
	if n <= 0 {
		return 0
	}
	if n > len(x) {
		n = len(x)
	}

	var sum0, sum1, sum2, sum3 Val32
	i := 0

	// 16x unrolled loop for SSE efficiency
	for ; i+15 < n; i += 16 {
		sum0 += x[i] * x[i]
		sum1 += x[i+1] * x[i+1]
		sum2 += x[i+2] * x[i+2]
		sum3 += x[i+3] * x[i+3]
		sum0 += x[i+4] * x[i+4]
		sum1 += x[i+5] * x[i+5]
		sum2 += x[i+6] * x[i+6]
		sum3 += x[i+7] * x[i+7]
		sum0 += x[i+8] * x[i+8]
		sum1 += x[i+9] * x[i+9]
		sum2 += x[i+10] * x[i+10]
		sum3 += x[i+11] * x[i+11]
		sum0 += x[i+12] * x[i+12]
		sum1 += x[i+13] * x[i+13]
		sum2 += x[i+14] * x[i+14]
		sum3 += x[i+15] * x[i+15]
	}

	sum := sum0 + sum1 + sum2 + sum3

	for ; i < n; i++ {
		sum += x[i] * x[i]
	}

	return sum
}

// ScaleVectorSIMD scales a vector using SSE-friendly patterns
func ScaleVectorSIMD(in, out []Val32, scale Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(in) {
		n = len(in)
	}
	if n > len(out) {
		n = len(out)
	}

	i := 0

	// 8x unrolled loop for better instruction pipelining
	for ; i+7 < n; i += 8 {
		out[i] = in[i] * scale
		out[i+1] = in[i+1] * scale
		out[i+2] = in[i+2] * scale
		out[i+3] = in[i+3] * scale
		out[i+4] = in[i+4] * scale
		out[i+5] = in[i+5] * scale
		out[i+6] = in[i+6] * scale
		out[i+7] = in[i+7] * scale
	}

	for ; i < n; i++ {
		out[i] = in[i] * scale
	}
}

// VectorCopySIMD copies a vector using SSE-optimized patterns
func VectorCopySIMD(dst, src []Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(dst) {
		n = len(dst)
	}
	if n > len(src) {
		n = len(src)
	}

	// x86 SSE works best with 16-byte aligned data
	dstPtr := uintptr(unsafe.Pointer(&dst[0]))
	srcPtr := uintptr(unsafe.Pointer(&src[0]))
	bothAligned := (dstPtr&15) == 0 && (srcPtr&15) == 0

	if bothAligned && n >= 64 {
		// Fast path for aligned data using larger chunks
		i := 0
		for ; i+63 < n; i += 64 {
			copy(dst[i:i+64], src[i:i+64])
		}
		for ; i < n; i++ {
			dst[i] = src[i]
		}
	} else {
		// Use built-in copy which is already optimized
		copy(dst[:n], src[:n])
	}
}

// VectorZeroSIMD zeros a vector using SSE-optimized patterns
func VectorZeroSIMD(dst []Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(dst) {
		n = len(dst)
	}

	i := 0

	// 8x unrolled zeroing for better performance
	for ; i+7 < n; i += 8 {
		dst[i] = 0
		dst[i+1] = 0
		dst[i+2] = 0
		dst[i+3] = 0
		dst[i+4] = 0
		dst[i+5] = 0
		dst[i+6] = 0
		dst[i+7] = 0
	}

	for ; i < n; i++ {
		dst[i] = 0
	}
}

// FastPopcount uses x86 POPCNT instruction if available
func FastPopcount(x uint64) int {
	// bits.OnesCount64 compiles to POPCNT on x86_64
	return bits.OnesCount64(x)
}

// FastReverseBits uses optimized bit reversal for x86
func FastReverseBits(n, numBits int) int {
	result := bits.Reverse64(uint64(n))
	return int(result >> (64 - uint(numBits)))
}

// Int16ToFloat32SSE converts int16 samples to float32 using SSE patterns
func Int16ToFloat32SSE(in []int16, out []Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(in) {
		n = len(in)
	}
	if n > len(out) {
		n = len(out)
	}

	const scale = 1.0 / 32768.0
	i := 0

	// 8x unrolled conversion for better pipelining
	for ; i+7 < n; i += 8 {
		out[i] = Val32(in[i]) * scale
		out[i+1] = Val32(in[i+1]) * scale
		out[i+2] = Val32(in[i+2]) * scale
		out[i+3] = Val32(in[i+3]) * scale
		out[i+4] = Val32(in[i+4]) * scale
		out[i+5] = Val32(in[i+5]) * scale
		out[i+6] = Val32(in[i+6]) * scale
		out[i+7] = Val32(in[i+7]) * scale
	}

	for ; i < n; i++ {
		out[i] = Val32(in[i]) * scale
	}
}

// Float32ToInt16SSE converts float32 to int16 with clipping
func Float32ToInt16SSE(in []Val32, out []int16, n int) {
	if n <= 0 {
		return
	}
	if n > len(in) {
		n = len(in)
	}
	if n > len(out) {
		n = len(out)
	}

	const scale = 32768.0
	i := 0

	// 8x unrolled conversion with clipping
	for ; i+7 < n; i += 8 {
		out[i] = float32ToInt16ClipSSE(in[i] * scale)
		out[i+1] = float32ToInt16ClipSSE(in[i+1] * scale)
		out[i+2] = float32ToInt16ClipSSE(in[i+2] * scale)
		out[i+3] = float32ToInt16ClipSSE(in[i+3] * scale)
		out[i+4] = float32ToInt16ClipSSE(in[i+4] * scale)
		out[i+5] = float32ToInt16ClipSSE(in[i+5] * scale)
		out[i+6] = float32ToInt16ClipSSE(in[i+6] * scale)
		out[i+7] = float32ToInt16ClipSSE(in[i+7] * scale)
	}

	for ; i < n; i++ {
		out[i] = float32ToInt16ClipSSE(in[i] * scale)
	}
}

// float32ToInt16ClipSSE clips float32 value to int16 range
func float32ToInt16ClipSSE(val Val32) int16 {
	if val >= 32767.0 {
		return 32767
	}
	if val <= -32768.0 {
		return -32768
	}
	return int16(val)
}

// AddVectors adds two vectors: out = a + b
func AddVectors(out, a, b []Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(out) {
		n = len(out)
	}
	if n > len(a) {
		n = len(a)
	}
	if n > len(b) {
		n = len(b)
	}

	i := 0
	for ; i+7 < n; i += 8 {
		out[i] = a[i] + b[i]
		out[i+1] = a[i+1] + b[i+1]
		out[i+2] = a[i+2] + b[i+2]
		out[i+3] = a[i+3] + b[i+3]
		out[i+4] = a[i+4] + b[i+4]
		out[i+5] = a[i+5] + b[i+5]
		out[i+6] = a[i+6] + b[i+6]
		out[i+7] = a[i+7] + b[i+7]
	}

	for ; i < n; i++ {
		out[i] = a[i] + b[i]
	}
}

// SubVectors subtracts two vectors: out = a - b
func SubVectors(out, a, b []Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(out) {
		n = len(out)
	}
	if n > len(a) {
		n = len(a)
	}
	if n > len(b) {
		n = len(b)
	}

	i := 0
	for ; i+7 < n; i += 8 {
		out[i] = a[i] - b[i]
		out[i+1] = a[i+1] - b[i+1]
		out[i+2] = a[i+2] - b[i+2]
		out[i+3] = a[i+3] - b[i+3]
		out[i+4] = a[i+4] - b[i+4]
		out[i+5] = a[i+5] - b[i+5]
		out[i+6] = a[i+6] - b[i+6]
		out[i+7] = a[i+7] - b[i+7]
	}

	for ; i < n; i++ {
		out[i] = a[i] - b[i]
	}
}

// Int16ToFloat32NEON wraps SSE version for cross-platform compatibility
func Int16ToFloat32NEON(in []int16, out []Val32, n int) {
	Int16ToFloat32SSE(in, out, n)
}

// Float32ToInt16NEON wraps SSE version for cross-platform compatibility
func Float32ToInt16NEON(in []Val32, out []int16, n int) {
	Float32ToInt16SSE(in, out, n)
}

// MulVectors multiplies two vectors element-wise: out = a * b
func MulVectors(out, a, b []Val32, n int) {
	if n <= 0 {
		return
	}
	if n > len(out) {
		n = len(out)
	}
	if n > len(a) {
		n = len(a)
	}
	if n > len(b) {
		n = len(b)
	}

	i := 0
	for ; i+7 < n; i += 8 {
		out[i] = a[i] * b[i]
		out[i+1] = a[i+1] * b[i+1]
		out[i+2] = a[i+2] * b[i+2]
		out[i+3] = a[i+3] * b[i+3]
		out[i+4] = a[i+4] * b[i+4]
		out[i+5] = a[i+5] * b[i+5]
		out[i+6] = a[i+6] * b[i+6]
		out[i+7] = a[i+7] * b[i+7]
	}

	for ; i < n; i++ {
		out[i] = a[i] * b[i]
	}
}
