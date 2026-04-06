// Copyright (c) 2026
// Pure Go Opus Implementation
// Mathematical operations and utilities with SIMD support

package dsp

import (
	"math"
)

// SIMD function pointers - initialized to generic implementations
// These will be replaced with SIMD versions on supported architectures
var (
	// dotProductFunc points to the best dot product implementation
	dotProductFunc func(a, b []Val32, n int) Val32
	// energyFunc points to the best energy implementation
	energyFunc func(x []Val32, n int) Val32
	// scaleVectorFunc points to the best scale vector implementation
	scaleVectorFunc func(in, out []Val32, scale Val32, n int)
	// vectorCopyFunc points to the best vector copy implementation
	vectorCopyFunc func(dst, src []Val32, n int)
	// vectorZeroFunc points to the best vector zero implementation
	vectorZeroFunc func(dst []Val32, n int)
	// int2FloatFunc points to the best int16 to float32 conversion
	int2FloatFunc func(in []int16, out []Val32, n int)
	// float2IntFunc points to the best float32 to int16 conversion
	float2IntFunc func(in []Val32, out []int16, n int)
)

func init() {
	// Initialize function pointers to generic implementations
	dotProductFunc = DotProduct
	energyFunc = Energy
	scaleVectorFunc = ScaleVector
	vectorCopyFunc = VectorCopy
	vectorZeroFunc = VectorZero
	int2FloatFunc = Int2Float
	float2IntFunc = Float2Int
}

// UseSIMD enables SIMD implementations if available
func UseSIMD(use bool) {
	if use && SimdSupported {
		dotProductFunc = DotProductSIMD
		energyFunc = EnergySIMD
		scaleVectorFunc = ScaleVectorSIMD
		vectorCopyFunc = VectorCopySIMD
		vectorZeroFunc = VectorZeroSIMD
		// Use architecture-specific conversion functions
		if SimdArch() == "ARM64 NEON" {
			int2FloatFunc = Int16ToFloat32NEON
			float2IntFunc = Float32ToInt16NEON
		} else if SimdArch() == "AMD64 SSE/AVX" {
			int2FloatFunc = Int16ToFloat32SSE
			float2IntFunc = Float32ToInt16SSE
		}
	} else {
		// Fall back to generic implementations
		dotProductFunc = DotProduct
		energyFunc = Energy
		scaleVectorFunc = ScaleVector
		vectorCopyFunc = VectorCopy
		vectorZeroFunc = VectorZero
		int2FloatFunc = Int2Float
		float2IntFunc = Float2Int
	}
}

// DotProductFast uses the best available implementation
func DotProductFast(a, b []Val32, n int) Val32 {
	return dotProductFunc(a, b, n)
}

// EnergyFast uses the best available implementation
func EnergyFast(x []Val32, n int) Val32 {
	return energyFunc(x, n)
}

// ScaleVectorFast uses the best available implementation
func ScaleVectorFast(in, out []Val32, scale Val32, n int) {
	scaleVectorFunc(in, out, scale, n)
}

// VectorCopyFast uses the best available implementation
func VectorCopyFast(dst, src []Val32, n int) {
	vectorCopyFunc(dst, src, n)
}

// VectorZeroFast uses the best available implementation
func VectorZeroFast(dst []Val32, n int) {
	vectorZeroFunc(dst, n)
}

// Int2FloatFast uses the best available implementation
func Int2FloatFast(in []int16, out []Val32, n int) {
	int2FloatFunc(in, out, n)
}

// Float2IntFast uses the best available implementation
func Float2IntFast(in []Val32, out []int16, n int) {
	float2IntFunc(in, out, n)
}

// Val16 is a 16-bit floating point sample
type Val16 = float32

// Val32 is a 32-bit floating point value
type Val32 = float32

// Int16 represents int16 type
type Int16 = int16

// Int32 represents int32 type
type Int32 = int32

// Abs returns absolute value for float32
func Abs(x Val32) Val32 {
	if x < 0 {
		return -x
	}
	return x
}

// Abs16 returns absolute value for int16
func Abs16(x int16) int16 {
	if x < 0 {
		return -x
	}
	return x
}

// Abs32 returns absolute value for int32
func Abs32(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}

// Max returns maximum of two values
func Max(a, b Val32) Val32 {
	if a > b {
		return a
	}
	return b
}

// Min returns minimum of two values
func Min(a, b Val32) Val32 {
	if a < b {
		return a
	}
	return b
}

// Max16 returns maximum of two int16
func Max16(a, b int16) int16 {
	if a > b {
		return a
	}
	return b
}

// Min16 returns minimum of two int16
func Min16(a, b int16) int16 {
	if a < b {
		return a
	}
	return b
}

// Max32 returns maximum of two int32
func Max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// Min32 returns minimum of two int32
func Min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// Clip16 clips a float value in [-1, 1] range to int16
func Clip16(val Val32) int16 {
	if val >= 1.0 {
		return 32767
	}
	if val <= -1.0 {
		return -32768
	}
	return int16(val * 32768.0)
}

// Clip16Float clips a float32 to [-1, 1] range
func Clip16Float(val Val32) Val32 {
	if val > 1.0 {
		return 1.0
	}
	if val < -1.0 {
		return -1.0
	}
	return val
}

// Sat16 saturates a value to 16-bit range
func Sat16(val int32) int16 {
	if val > 32767 {
		return 32767
	}
	if val < -32768 {
		return -32768
	}
	return int16(val)
}

// Sat32 saturates a value to prevent overflow
func Sat32(val int64) int32 {
	if val > int64(math.MaxInt32) {
		return math.MaxInt32
	}
	if val < int64(math.MinInt32) {
		return math.MinInt32
	}
	return int32(val)
}

// Sqrt approximates square root
func Sqrt(x Val32) Val32 {
	return Val32(math.Sqrt(float64(x)))
}

// Log approximates natural log
func Log(x Val32) Val32 {
	return Val32(math.Log(float64(x)))
}

// Log10 approximates base-10 log
func Log10(x Val32) Val32 {
	return Val32(math.Log10(float64(x)))
}

// Exp approximates e^x
func Exp(x Val32) Val32 {
	return Val32(math.Exp(float64(x)))
}

// Pow approximates x^y
func Pow(x, y Val32) Val32 {
	return Val32(math.Pow(float64(x), float64(y)))
}

// Cos approximates cosine
func Cos(x Val32) Val32 {
	return Val32(math.Cos(float64(x)))
}

// Sin approximates sine
func Sin(x Val32) Val32 {
	return Val32(math.Sin(float64(x)))
}

// Atan2 approximates arctangent of y/x
func Atan2(y, x Val32) Val32 {
	return Val32(math.Atan2(float64(y), float64(x)))
}

// Floor returns the greatest integer value less than or equal to x
func Floor(x Val32) Val32 {
	return Val32(math.Floor(float64(x)))
}

// Ceil returns the least integer value greater than or equal to x
func Ceil(x Val32) Val32 {
	return Val32(math.Ceil(float64(x)))
}

// Round returns the nearest integer value
func Round(x Val32) Val32 {
	return Val32(math.Round(float64(x)))
}

// Int2Float converts int16 samples to float32
func Int2Float(in []int16, out []Val32, n int) {
	for i := 0; i < n && i < len(in) && i < len(out); i++ {
		out[i] = Val32(in[i]) / 32768.0
	}
}

// Float2Int converts float32 samples in [-1, 1] range to int16 with clipping
func Float2Int(in []Val32, out []int16, n int) {
	for i := 0; i < n && i < len(in) && i < len(out); i++ {
		out[i] = Clip16(in[i])
	}
}

// ScaleVector scales a vector by a constant
func ScaleVector(in, out []Val32, scale Val32, n int) {
	for i := 0; i < n && i < len(in) && i < len(out); i++ {
		out[i] = in[i] * scale
	}
}

// DotProduct computes dot product of two vectors
func DotProduct(a, b []Val32, n int) Val32 {
	var sum Val32
	for i := 0; i < n && i < len(a) && i < len(b); i++ {
		sum += a[i] * b[i]
	}
	return sum
}

// VectorCopy copies a vector
func VectorCopy(dst, src []Val32, n int) {
	for i := 0; i < n && i < len(dst) && i < len(src); i++ {
		dst[i] = src[i]
	}
}

// VectorSet sets all elements to a value
func VectorSet(dst []Val32, val Val32, n int) {
	for i := 0; i < n && i < len(dst); i++ {
		dst[i] = val
	}
}

// VectorZero zeros a vector
func VectorZero(dst []Val32, n int) {
	for i := 0; i < n && i < len(dst); i++ {
		dst[i] = 0
	}
}

// Energy computes the energy of a signal (sum of squares)
func Energy(x []Val32, n int) Val32 {
	var sum Val32
	for i := 0; i < n && i < len(x); i++ {
		sum += x[i] * x[i]
	}
	return sum
}

// RMS computes root mean square of a signal
func RMS(x []Val32, n int) Val32 {
	return Sqrt(Energy(x, n) / Val32(n))
}

// DBToLinear converts dB to linear scale
func DBToLinear(db Val32) Val32 {
	return Pow(10, db/20)
}

// LinearToDB converts linear to dB scale
func LinearToDB(linear Val32) Val32 {
	if linear <= 0 {
		return -100
	}
	return 20 * Log10(linear)
}

// Normalize normalizes a signal to have unit energy
func Normalize(x []Val32, n int) Val32 {
	e := Energy(x, n)
	if e > 0 {
		norm := Sqrt(e)
		for i := 0; i < n && i < len(x); i++ {
			x[i] /= norm
		}
		return norm
	}
	return 0
}

// Cmul returns complex multiplication: (a+bi)*(c+di) = (ac-bd)+(ad+bc)i
func Cmul(ar, ai, br, bi Val32) (cr, ci Val32) {
	cr = ar*br - ai*bi
	ci = ar*bi + ai*br
	return
}

// BitReverse reverses the bits of n (for FFT)
func BitReverse(n, bits int) int {
	var result int
	for i := 0; i < bits; i++ {
		result = (result << 1) | (n & 1)
		n >>= 1
	}
	return result
}

// NextPowerOf2 returns the next power of 2 >= n
func NextPowerOf2(n int) int {
	if n <= 1 {
		return 1
	}
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

// IsPowerOf2 checks if n is a power of 2
func IsPowerOf2(n int) bool {
	return n > 0 && (n&(n-1)) == 0
}

// Sign returns the sign of x (-1, 0, or 1)
func Sign(x Val32) int {
	if x < 0 {
		return -1
	}
	if x > 0 {
		return 1
	}
	return 0
}

// SignInt returns the sign of an int
func SignInt(x int) int {
	if x < 0 {
		return -1
	}
	if x > 0 {
		return 1
	}
	return 0
}
