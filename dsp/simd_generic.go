// Copyright (c) 2026
// Pure Go Opus Implementation
// Generic SIMD operations (fallback for unsupported architectures)
//go:build !arm && !arm64 && !amd64 && !xtensa && !mips && !mipsle && !mips64 && !mips64le

package dsp

// SimdSupported indicates whether SIMD acceleration is available
const SimdSupported = false

// SimdArch returns the name of the SIMD architecture
func SimdArch() string {
	return "generic"
}

// DotProductSIMD computes dot product using SIMD if available
// Falls back to generic implementation
func DotProductSIMD(a, b []Val32, n int) Val32 {
	return DotProduct(a, b, n)
}

// EnergySIMD computes energy (sum of squares) using SIMD
func EnergySIMD(x []Val32, n int) Val32 {
	return Energy(x, n)
}

// ScaleVectorSIMD scales a vector using SIMD
func ScaleVectorSIMD(in, out []Val32, scale Val32, n int) {
	ScaleVector(in, out, scale, n)
}

// VectorCopySIMD copies a vector using SIMD
func VectorCopySIMD(dst, src []Val32, n int) {
	VectorCopy(dst, src, n)
}

// VectorZeroSIMD zeros a vector using SIMD
func VectorZeroSIMD(dst []Val32, n int) {
	VectorZero(dst, n)
}

// Int16ToFloat32NEON is not available on generic platforms
func Int16ToFloat32NEON(in []int16, out []Val32, n int) {
	Int2Float(in, out, n)
}

// Float32ToInt16NEON is not available on generic platforms
func Float32ToInt16NEON(in []Val32, out []int16, n int) {
	Float2Int(in, out, n)
}

// Int16ToFloat32SSE is not available on generic platforms
func Int16ToFloat32SSE(in []int16, out []Val32, n int) {
	Int2Float(in, out, n)
}

// Float32ToInt16SSE is not available on generic platforms
func Float32ToInt16SSE(in []Val32, out []int16, n int) {
	Float2Int(in, out, n)
}
