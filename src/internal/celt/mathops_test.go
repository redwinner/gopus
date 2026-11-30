package celt

// Port of the floating-point-build subset of celt/tests/test_unit_mathops.c:
// testbitexactcos, testbitexactlog2tan, testcelt_float2int16 and
// testopus_limit2_checkwithin1. The remaining mathops tests (div/sqrt/log2/
// exp2/atan2 tables) need Go counterparts that are not ported yet and stay in
// the gated inventory.

import (
	"math"
	"testing"
)

// TestUnitBitexactCos mirrors testbitexactcos.
func TestUnitBitexactCos(t *testing.T) {
	var chk, maxD, minD int32
	last := int32(32767)
	minD = 32767
	for i := 64; i <= 16320; i++ {
		q := int32(bitexactCos(i))
		chk ^= q * int32(i)
		d := last - q
		if d > maxD {
			maxD = d
		}
		if d < minD {
			minD = d
		}
		last = q
	}
	if chk != 89408644 {
		t.Errorf("checksum = %d, want 89408644", chk)
	}
	if maxD != 5 {
		t.Errorf("max delta = %d, want 5", maxD)
	}
	if minD != 0 {
		t.Errorf("min delta = %d, want 0", minD)
	}
	if got := bitexactCos(64); got != 32767 {
		t.Errorf("bitexactCos(64) = %d, want 32767", got)
	}
	if got := bitexactCos(16320); got != 200 {
		t.Errorf("bitexactCos(16320) = %d, want 200", got)
	}
	if got := bitexactCos(8192); got != 23171 {
		t.Errorf("bitexactCos(8192) = %d, want 23171", got)
	}
}

// TestUnitBitexactLog2Tan mirrors testbitexactlog2tan.
func TestUnitBitexactLog2Tan(t *testing.T) {
	var chk, maxD int32
	minD := int32(15059)
	last := int32(15059)
	for i := 64; i < 8193; i++ {
		mid := int32(bitexactCos(i))
		side := int32(bitexactCos(16384 - i))
		q := int32(bitexactLog2tan(int(mid), int(side)))
		chk ^= q * int32(i)
		d := last - q
		if int(q) != -bitexactLog2tan(int(side), int(mid)) {
			t.Fatalf("bitexact_log2tan not antisymmetric at i=%d", i)
		}
		if d > maxD {
			maxD = d
		}
		if d < minD {
			minD = d
		}
		last = q
	}
	if chk != 15821257 {
		t.Errorf("checksum = %d, want 15821257", chk)
	}
	if maxD != 61 {
		t.Errorf("max delta = %d, want 61", maxD)
	}
	if minD != -2 {
		t.Errorf("min delta = %d, want -2", minD)
	}
	if got := bitexactLog2tan(32767, 200); got != 15059 {
		t.Errorf("bitexactLog2tan(32767,200) = %d, want 15059", got)
	}
	if got := bitexactLog2tan(30274, 12540); got != 2611 {
		t.Errorf("bitexactLog2tan(30274,12540) = %d, want 2611", got)
	}
	if got := bitexactLog2tan(23171, 23171); got != 0 {
		t.Errorf("bitexactLog2tan(23171,23171) = %d, want 0", got)
	}
}

// TestUnitFloat2Int16 mirrors testcelt_float2int16: values are given in the
// normalized (+/-1) domain and must be scaled, clamped to [-32768, 32767] and
// rounded half to even.
func TestUnitFloat2Int16(t *testing.T) {
	// Boundary values from the C test, in the integer domain.
	boundaries := []float32{
		77777, 33000, 32768, 32767.4, 32766.6,
		.501, .499, 0,
		-.499, -.501,
		-32767.6, -32768.4, -32769, -33000, -77777,
	}
	const scale = 1.0 / 32768.0
	in := make([]float32, 0, len(boundaries)+2080)
	expected := make([]int16, 0, len(boundaries)+2080)
	for _, b := range boundaries {
		in = append(in, b*scale)
		expected = append(expected, expectInt16(b))
	}
	// Sweep the whole int16 range with fractional offsets, as the C test does.
	for c := 0; c < 2080; c++ {
		v := float32(c*7) + 0.5
		if c&1 != 0 {
			v += 0.1
		} else {
			v -= 0.1
		}
		if c&2 == 0 {
			v = -v
		}
		in = append(in, v*scale)
		expected = append(expected, expectInt16(v))
	}

	got := celtFloat2int16(in)
	if len(got) != len(expected) {
		t.Fatalf("length = %d, want %d", len(got), len(expected))
	}
	for i := range got {
		if got[i] != expected[i] {
			t.Fatalf("index %d: celt_float2int16(%v) = %d, want %d", i, in[i], got[i], expected[i])
		}
	}
}

// expectInt16 is the reference conversion used by the C test: scale by 32768,
// clamp to the int16 range, then round half to even (lrintf semantics).
func expectInt16(v float32) int16 {
	x := float64(v)
	if x > 32767 {
		x = 32767
	}
	if x < -32768 {
		x = -32768
	}
	return int16(math.RoundToEven(x))
}

// TestUnitLimit2Checkwithin1 mirrors testopus_limit2_checkwithin1.
func TestUnitLimit2Checkwithin1(t *testing.T) {
	const bufSize = 37
	pattern := make([]float32, bufSize)
	for i := range pattern {
		if i%2 != 0 {
			pattern[i] = -1
		} else {
			pattern[i] = 1
		}
	}

	// 1) All values already within [-1, 1]: nothing must be modified.
	buf := append([]float32(nil), pattern...)
	opusLimit2Checkwithin1(buf)
	for i := range buf {
		if buf[i] != pattern[i] {
			t.Fatalf("case1 index %d modified (%v != %v)", i, buf[i], pattern[i])
		}
	}

	// 2) One value outside [-1, 1] but inside [-2, 2]: unchanged, returns 0.
	for i := 0; i < bufSize; i++ {
		replace := pattern[i] * 1.001
		buf = append([]float32(nil), pattern...)
		buf[i] = replace
		if ret := opusLimit2Checkwithin1(buf); ret != 0 {
			t.Fatalf("case2 index %d: return %d, want 0", i, ret)
		}
		if buf[i] != replace {
			t.Fatalf("case2 index %d: value changed %v != %v", i, buf[i], replace)
		}
		buf[i] = pattern[i]
		for j := range buf {
			if buf[j] != pattern[j] {
				t.Fatalf("case2 index %d: unrelated value %d changed", i, j)
			}
		}
	}

	// 3) One value outside [-2, 2]: hard clipped to +/-2, returns 0.
	for i := 0; i < bufSize; i++ {
		replace := pattern[i] * 2.1
		buf = append([]float32(nil), pattern...)
		buf[i] = replace
		if ret := opusLimit2Checkwithin1(buf); ret != 0 {
			t.Fatalf("case3 index %d: return %d, want 0", i, ret)
		}
		want := float32(-2)
		if replace > 0 {
			want = 2
		}
		if buf[i] != want {
			t.Fatalf("case3 index %d: value %v, want %v", i, buf[i], want)
		}
		buf[i] = pattern[i]
		for j := range buf {
			if buf[j] != pattern[j] {
				t.Fatalf("case3 index %d: unrelated value %d changed", i, j)
			}
		}
	}
}
