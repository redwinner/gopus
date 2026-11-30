package celt

// Port of the numeric tables in celt/tests/test_unit_mathops.c for the
// floating-point build: testdiv, testsqrt, testlog2, testexp2, testexp2log2,
// test_cos and test_atan2. Loop bounds, step sizes and tolerances are copied
// from the C test verbatim so the sampled points match.

import (
	"math"
	"testing"
)

// TestUnitDiv mirrors testdiv: celt_rcp(i)*i must be within 2.5e-4 of 1.
func TestUnitDiv(t *testing.T) {
	for i := int32(1); i <= 327670; i++ {
		val := celtRcp(float32(i))
		prod := float64(val) * float64(i)
		if math.Abs(prod-1) > .00025 {
			t.Fatalf("div failed: 1/%d=%v (product = %f)", i, val, prod)
		}
	}
}

// TestUnitSqrt mirrors testsqrt.
func TestUnitSqrt(t *testing.T) {
	for i := int32(1); i <= 1000000000; i++ {
		val := celtSqrt(float32(i))
		ref := math.Sqrt(float64(i))
		ratio := float64(val) / ref
		if math.Abs(ratio-1) > .0005 && math.Abs(float64(val)-ref) > 2 {
			t.Fatalf("sqrt failed: sqrt(%d)=%v (ratio = %f)", i, val, ratio)
		}
		i += i >> 10
	}
}

// TestUnitLog2 mirrors testlog2.
func TestUnitLog2(t *testing.T) {
	const threshold float32 = 2.2e-06
	var maxErr float32
	for x := float32(0.001); x < 1677700.0; x += x / 8.0 {
		ref := float32(1.442695040888963387 * math.Log(float64(x)))
		err := absF32(ref - celtLog2(x))
		if err > maxErr {
			maxErr = err
		}
		if err > threshold {
			t.Fatalf("celt_log2 failed: err=%g > %g (x = %f)", err, threshold, x)
		}
	}
	t.Logf("celt_log2 max_error: %g", maxErr)
}

// TestUnitExp2 mirrors testexp2.
func TestUnitExp2(t *testing.T) {
	const threshold float32 = 2.3e-07
	var maxErr float32
	for x := float32(-11.0); x < 24.0; x += 0.0007 {
		ref := float32(1.442695040888963387 * math.Log(float64(celtExp2(x))))
		err := absF32(x - ref)
		if err > maxErr {
			maxErr = err
		}
		if err > threshold {
			t.Fatalf("celt_exp2 failed: err=%g > %g (x = %f)", err, threshold, x)
		}
	}
	t.Logf("celt_exp2 max_error: %g", maxErr)
}

// TestUnitExp2Log2 mirrors testexp2log2.
func TestUnitExp2Log2(t *testing.T) {
	const threshold float32 = 2.0e-06
	var maxErr float32
	for x := float32(-11.0); x < 24.0; x += 0.0007 {
		err := absF32(x - celtLog2(celtExp2(x)))
		if err > maxErr {
			maxErr = err
		}
		if err > threshold {
			t.Fatalf("celt_log2/celt_exp2 failed: err=%g > %g (x = %f)", err, threshold, x)
		}
	}
	t.Logf("celt_exp2, celt_log2 max_error: %g", maxErr)
}

// TestUnitCosNorm2 mirrors test_cos.
func TestUnitCosNorm2(t *testing.T) {
	const (
		threshold float32 = 6.0e-07
		pi        = 3.14159265358979323846
	)
	var maxErr float32
	for x := float32(-4.0); x < 4.0; x += 0.0007 {
		ref := float32(math.Cos(float64(0.5*pi) * float64(x)))
		err := absF32(ref - celtCosNorm2(x))
		if err > maxErr {
			maxErr = err
		}
		if err > threshold {
			t.Fatalf("celt_cos_norm2 failed: err=%g > %g (x = %f)", err, threshold, x)
		}
	}
	t.Logf("celt_cos_norm2 max_error: %g", maxErr)
}

// TestUnitAtan2pNorm mirrors test_atan2.
func TestUnitAtan2pNorm(t *testing.T) {
	const threshold float32 = 1.5e-07
	var maxErr float32
	for x := float32(0.0); x < 1.0; x += 0.007 {
		for y := float32(0.0); y < 1.0; y += 0.007 {
			if x == 0 && y == 0 {
				// atan2(0,0) is undefined behavior.
				continue
			}
			ref := float32(0.636619772367581 * math.Atan2(float64(y), float64(x)))
			err := absF32(ref - celtAtan2pNorm(y, x))
			if err > maxErr {
				maxErr = err
			}
			if err > threshold {
				t.Fatalf("celt_atan2p_norm failed: err=%g > %g (x = %f, y = %f)", err, threshold, x, y)
			}
		}
	}
	t.Logf("celt_atan2p_norm max_error: %g", maxErr)
}

// absF32 (defined in mathops.go) is the float32 version of fabs used by the
// tolerance comparisons above.
