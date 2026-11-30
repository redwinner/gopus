package celt

// Port of celt/mathops.c for the floating-point build. The fixed-point
// routines in that file are not compiled in this build; only the common and
// float-API pieces are ported here.
//
// The scalar helpers below mirror the non-FIXED_POINT macros / static inlines
// of celt/mathops.h so that the numeric unit tests (formerly
// test_unit_mathops.c) can run against them.

import "math"

// celtSqrt mirrors `#define celt_sqrt(x) ((float)sqrt(x))`.
func celtSqrt(x float32) float32 { return float32(math.Sqrt(float64(x))) }

// celtRsqrt mirrors `#define celt_rsqrt(x) (1.f/celt_sqrt(x))`.
func celtRsqrt(x float32) float32 { return 1 / celtSqrt(x) }

// celtRcp mirrors `#define celt_rcp(x) (1.f/(x))`.
func celtRcp(x float32) float32 { return 1 / x }

// celtDiv mirrors `#define celt_div(a,b) ((a)/(b))`.
func celtDiv(a, b float32) float32 { return a / b }

// absF32 mirrors `#define ABS32(x) ((float)fabs(x))` in the float build.
func absF32(x float32) float32 { return float32(math.Abs(float64(x))) }

// celtExp2 mirrors `#define celt_exp2(x) ((float)exp(0.6931471805599453094*(x)))`.
func celtExp2(x float32) float32 {
	return float32(math.Exp(0.6931471805599453094 * float64(x)))
}

// Remez coefficients from celt/mathops.h (float literals kept verbatim).
const (
	atan2TwoOverPi float32 = 0.636619772367581

	atan2CoeffA03 float32 = -3.3331659436225891113281250000e-01
	atan2CoeffA05 float32 = 1.99627041816711425781250000000e-01
	atan2CoeffA07 float32 = -1.3976582884788513183593750000e-01
	atan2CoeffA09 float32 = 9.79423448443412780761718750000e-02
	atan2CoeffA11 float32 = -5.7773590087890625000000000000e-02
	atan2CoeffA13 float32 = 2.30401363223791122436523437500e-02
	atan2CoeffA15 float32 = -4.3554059229791164398193359375e-03

	cosCoeffA0 float32 = 9.999999403953552246093750000000e-01
	cosCoeffA2 float32 = -1.233698248863220214843750000000000
	cosCoeffA4 float32 = 2.536507546901702880859375000000e-01
	cosCoeffA6 float32 = -2.08106283098459243774414062500e-02
	cosCoeffA8 float32 = 8.581906440667808055877685546875e-04
)

// celtAtanNorm mirrors celt_atan_norm: Remez order-15 approximation of
// atan(x) scaled by 2/pi, evaluated with odd powers only.
func celtAtanNorm(x float32) float32 {
	// mulF32Celt keeps the Horner steps from being contracted into FMAs, which
	// the -ffp-contract=off reference does not do.
	xSq := mulF32Celt(x, x)
	p := atan2CoeffA15
	p = atan2CoeffA13 + mulF32Celt(xSq, p)
	p = atan2CoeffA11 + mulF32Celt(xSq, p)
	p = atan2CoeffA09 + mulF32Celt(xSq, p)
	p = atan2CoeffA07 + mulF32Celt(xSq, p)
	p = atan2CoeffA05 + mulF32Celt(xSq, p)
	p = atan2CoeffA03 + mulF32Celt(xSq, p)
	t := mulF32Celt(mulF32Celt(x, xSq), p)
	return mulF32Celt(atan2TwoOverPi, x+t)
}

// celtAtan2pNorm mirrors celt_atan2p_norm: 2/pi*atan2(y,x) for x,y >= 0.
func celtAtan2pNorm(y, x float32) float32 {
	// For very small values the answer does not matter.
	if mulF32Celt(x, x)+mulF32Celt(y, y) < 1e-18 {
		return 0
	}
	if y < x {
		return celtAtanNorm(y / x)
	}
	return 1 - celtAtanNorm(x/y)
}

// celtCosNorm2 mirrors celt_cos_norm2: estimate of cos(pi/2*x) using only
// even-powered polynomial terms.
func celtCosNorm2(x float32) float32 {
	// Restrict x to [-1, 3].
	x -= 4 * float32(math.Floor(float64(0.25*(x+1))))
	// Negative sign for [1, 3].
	outputSign := float32(1)
	if x > 1 {
		outputSign = -1
	}
	// Restrict to [-1, 1].
	if x > 1 {
		x -= 2
	}
	xNormSq := mulF32Celt(x, x)
	p := cosCoeffA8
	p = cosCoeffA6 + mulF32Celt(xNormSq, p)
	p = cosCoeffA4 + mulF32Celt(xNormSq, p)
	p = cosCoeffA2 + mulF32Celt(xNormSq, p)
	p = cosCoeffA0 + mulF32Celt(xNormSq, p)
	return outputSign * p
}

// celtFloat2int16 converts normalized float samples to 16-bit integers,
// mirroring celt_float2int16_c.
func celtFloat2int16(in []float32) []int16 {
	out := make([]int16, len(in))
	for i, v := range in {
		out[i] = FLOAT2INT16(v)
	}
	return out
}

// opusLimit2Checkwithin1 clips samples to [-2, 2], mirroring
// opus_limit2_checkwithin1_c. The C reference always returns 0 (no fast hint)
// in its generic implementation.
func opusLimit2Checkwithin1(samples []float32) int {
	for i, v := range samples {
		clipped := fmax32(v, -2.0)
		clipped = fmin32(clipped, 2.0)
		samples[i] = clipped
	}
	return 0
}
