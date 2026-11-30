package celt

// Type aliases and constants mirroring celt/arch.h and celt/float_cast.h for
// the floating-point build of libopus (the reference configuration where
// opus_val* are float). All the C fixed-point macros collapse to plain float
// arithmetic in this build, which keeps the port direct and bit-exact with
// the C reference.

import (
	"math"
	"math/bits"
)

// opus_val16/32/64 are the sample/value types of the CELT and SILK codecs in
// the float build.
type (
	Val16 float32
	Val32 float32
	Val64 float32
)

// celt_sig, celt_norm, celt_ener, celt_glog, celt_coef and opus_res are the
// CELT working types (all float32 in the float build).
type (
	Sig   float32
	Norm  float32
	Ener  float32
	Glog  float32
	Coef  float32
	Res   float32
	Q16   int16 // SILK Q16 type is integer regardless of build
	OpusI int32 // opus_int
	OpusU uint32
)

// Constants from arch.h for the floating-point build.
const (
	// CELT_SIG_SCALE scales normalized samples to the internal CELT
	// resolution (+/-32768 in float builds).
	CELT_SIG_SCALE = 32768.0
	// Q15One mirrors Q15_ONE.
	Q15One = Val16(1.0)
	// Q31One mirrors Q31ONE.
	Q31One = Val32(1.0)
	// CoefOne mirrors COEF_ONE.
	CoefOne = Coef(1.0)
	// NormScaling mirrors NORM_SCALING.
	NormScaling = 1.0
	// Epsilon mirrors EPSILON.
	Epsilon = 1e-15
	// VerySmall mirrors VERY_SMALL.
	VerySmall = 1e-30
	// VeryLarge16 mirrors VERY_LARGE16.
	VeryLarge16 = 1e15
	// MaxEncodingDepth mirrors MAX_ENCODING_DEPTH.
	MaxEncodingDepth = 24
)

// celtIsnan mirrors celt_isnan (IEEE NaN test).
func celtIsnan(x float32) bool { return x != x }

// float2int mirrors float2int/lrintf: round-to-nearest (ties to even)
// float32 -> int32, matching the C reference built with the SSE/NEON
// conversion instructions (cvtss2si / vcvtns).
func float2int(x float32) int32 {
	// NaN/out-of-range values should not occur on the decode paths; fall
	// back to the Go conversion (truncation) to stay safe.
	if x != x || x >= 2147483648 || x < -2147483648 {
		return int32(x)
	}
	// math.RoundToEven over the exact float64 value of x implements
	// round-half-to-even for all finite values within int32 range.
	return int32(math.RoundToEven(float64(x)))
}

// FLOAT2INT16 mirrors FLOAT2INT16: scale, clamp, round-to-nearest.
func FLOAT2INT16(x float32) int16 {
	x = x * CELT_SIG_SCALE
	x = fmax32(x, -32768)
	x = fmin32(x, 32767)
	return int16(float2int(x))
}

// FLOAT2INT24 mirrors FLOAT2INT24.
func FLOAT2INT24(x float32) int32 {
	x = x * (CELT_SIG_SCALE * 256.0)
	x = fmax32(x, -16777216)
	x = fmin32(x, 16777216)
	return float2int(x)
}

// celtIlog2 mirrors celt_ilog2: floor(log2(x)) for x>0.
func celtIlog2(x int32) int {
	if x <= 0 {
		return 0
	}
	return bits.Len32(uint32(x)) - 1
}

// fmin32 / fmax32 mirror FMIN/FMAX.
func fmin32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func fmax32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// Math helpers ported from the arch.h macros (float build). They are kept as
// functions so that later fixed-point support can be added without touching
// call sites.

// Mul16_16 implements MULT16_16.
func Mul16_16(a, b Val16) Val32 { return Val32(a) * Val32(b) }

// Mac16_16 implements MAC16_16(c,a,b) = c + a*b.
func Mac16_16(c Val32, a, b Val16) Val32 { return c + Val32(a)*Val32(b) }

// Shr32 implements SHR32(a,shift) (division by a power of two).
func Shr32(a Val32, shift int) Val32 { return a / Val32(uint32(1)<<uint(shift)) }

// isqrt32 mirrors isqrt32 from mathops.c: floor(sqrt(x)) for x>0.
func isqrt32(val uint32) uint32 {
	var g, b uint32
	bshift := (bits.Len32(val) - 1) >> 1
	b = 1 << bshift
	for {
		t := ((g << 1) + b) << bshift
		if t <= val {
			g += b
			val -= t
		}
		b >>= 1
		bshift--
		if bshift < 0 {
			break
		}
	}
	return g
}
