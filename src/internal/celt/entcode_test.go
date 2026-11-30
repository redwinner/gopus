package celt

import (
	"fmt"
	"math/rand"
	"testing"
)

// These tests mirror celt/tests/test_unit_entropy.c from the reference
// implementation. The exact byte expectations (192 / 63) are golden values
// produced by the C reference coder. Like the C test, the decoder is
// initialized with the full write buffer rather than a shrunk slice.

func TestEntropyUintRoundTrip(t *testing.T) {
	buf := make([]byte, 1<<20) // ~5.8M bits of entropy need ~730KB
	var enc ecEnc
	enc.ecEncInit(buf)
	for ft := 2; ft < 1024; ft++ {
		for i := 0; i < ft; i++ {
			enc.ecEncUint(uint32(i), uint32(ft))
		}
	}
	// Raw bit values.
	for ftb := 1; ftb < 16; ftb++ {
		for i := 0; i < (1 << ftb); i++ {
			nbits := enc.ecTell()
			enc.ecEncBits(uint32(i), uint(ftb))
			if got := enc.ecTell() - nbits; got != ftb {
				t.Fatalf("used %d bits to encode %d bits directly", got, ftb)
			}
		}
	}
	nbits := enc.ecTellFrac()
	enc.ecEncDone()
	if enc.error != 0 {
		t.Fatalf("encoder error = %d", enc.error)
	}

	var dec ecDec
	dec.ecDecInit(buf)
	for ft := 2; ft < 1024; ft++ {
		for i := 0; i < ft; i++ {
			if sym := dec.ecDecUint(uint32(ft)); sym != uint32(i) {
				t.Fatalf("decoded %d instead of %d with ft=%d", sym, i, ft)
			}
		}
	}
	for ftb := 1; ftb < 16; ftb++ {
		for i := 0; i < (1 << ftb); i++ {
			if sym := dec.ecDecBits(uint(ftb)); sym != uint32(i) {
				t.Fatalf("decoded bits %d instead of %d with ftb=%d", sym, i, ftb)
			}
		}
	}
	nbits2 := dec.ecTellFrac()
	if dec.error != 0 {
		t.Fatalf("decoder error = %d", dec.error)
	}
	if nbits != nbits2 {
		t.Fatalf("reported bits used was %d, should be %d", nbits2, nbits)
	}
}

// TestEntropyPatchInitialBits covers the two exact-byte golden cases and the
// error cases from test_unit_entropy.c.
func TestEntropyPatchInitialBits(t *testing.T) {
	buf := make([]byte, 64)
	var enc ecEnc

	// Case 1: patches the first bits, expect one byte 0xC0 (192).
	enc.ecEncInit(buf)
	enc.ecEncBitLogp(0, 1)
	enc.ecEncBitLogp(0, 1)
	enc.ecEncBitLogp(0, 1)
	enc.ecEncBitLogp(0, 1)
	enc.ecEncBitLogp(0, 2)
	enc.ecEncPatchInitialBits(3, 2)
	if enc.error != 0 {
		t.Fatalf("patch_initial_bits(3,2) failed")
	}
	enc.ecEncPatchInitialBits(0, 5)
	if enc.error == 0 {
		t.Fatalf("patch_initial_bits(0,5) should have failed")
	}
	enc.ecEncDone()
	if enc.ecRangeBytes() != 1 || buf[0] != 192 {
		t.Fatalf("got %d when expecting 192 for patch_initial_bits", buf[0])
	}

	// Case 2: expect two bytes, first byte 0x3F (63).
	enc.ecEncInit(buf)
	enc.ecEncBitLogp(0, 1)
	enc.ecEncBitLogp(0, 1)
	enc.ecEncBitLogp(1, 6)
	enc.ecEncBitLogp(0, 2)
	enc.ecEncPatchInitialBits(0, 2)
	if enc.error != 0 {
		t.Fatalf("patch_initial_bits(0,2) failed")
	}
	enc.ecEncDone()
	if enc.ecRangeBytes() != 2 || buf[0] != 63 {
		t.Fatalf("got %d when expecting 63 for patch_initial_bits", buf[0])
	}

	// Raw bits overfill must fail.
	enc.ecEncInit(buf[:2])
	enc.ecEncBitLogp(0, 2)
	for i := 0; i < 48; i++ {
		enc.ecEncBits(0, 1)
	}
	enc.ecEncDone()
	if enc.error == 0 {
		t.Fatalf("raw bits overfill didn't fail when it should have")
	}

	// 17 raw bits in two bytes must fail.
	enc.ecEncInit(buf[:2])
	for i := 0; i < 17; i++ {
		enc.ecEncBits(0, 1)
	}
	enc.ecEncDone()
	if enc.error == 0 {
		t.Fatalf("17 raw bits encoded in two bytes")
	}
}

// TestEntropyRandomStreams mirrors the randomized uint round-trip loop in
// test_unit_entropy.c, using a deterministic seed.
func TestEntropyRandomStreams(t *testing.T) {
	rng := rand.New(rand.NewSource(12345))
	buf := make([]byte, 10000)
	for iter := 0; iter < 2000; iter++ {
		ft := uint32(rng.Intn(1024) + 10)
		sz := rng.Intn(64)
		data := make([]uint32, sz)
		tell := make([]uint32, sz+1)
		var enc ecEnc
		enc.ecEncInit(buf)
		zeros := rng.Intn(13) == 0
		tell[0] = enc.ecTellFrac()
		for j := 0; j < sz; j++ {
			if zeros {
				data[j] = 0
			} else {
				data[j] = uint32(rng.Intn(int(ft)))
			}
			enc.ecEncUint(data[j], ft)
			tell[j+1] = enc.ecTellFrac()
		}
		if rng.Intn(2) == 0 {
			for enc.ecTell()%8 != 0 {
				enc.ecEncUint(uint32(rng.Intn(2)), 2)
			}
		}
		enc.ecEncDone()
		if enc.error != 0 {
			t.Fatalf("encoder error in iter %d", iter)
		}

		var dec ecDec
		dec.ecDecInit(buf)
		if dec.ecTellFrac() != tell[0] {
			t.Fatalf("tell mismatch at symbol 0 in iter %d", iter)
		}
		for j := 0; j < sz; j++ {
			sym := dec.ecDecUint(ft)
			if sym != data[j] {
				t.Fatalf("decoded %d instead of %d with ft=%d at %d/%d (iter %d)",
					sym, data[j], ft, j, sz, iter)
			}
			if dec.ecTellFrac() != tell[j+1] {
				t.Fatalf("tell mismatch at symbol %d in iter %d", j+1, iter)
			}
		}
		if dec.error != 0 {
			t.Fatalf("decoder error in iter %d", iter)
		}
	}
}

// TestEntropyEncodeDecodeCompatibility mirrors the second randomized loop of
// test_unit_entropy.c: encode with any of encode/encode_bin/bit_logp/icdf and
// decode with any of decode/update, decode_bin, bit_logp, icdf.
func TestEntropyEncodeDecodeCompatibility(t *testing.T) {
	rng := rand.New(rand.NewSource(9999))
	buf := make([]byte, 10000)
	icdf := []byte{1, 0}
	for iter := 0; iter < 2000; iter++ {
		sz := rng.Intn(64)
		data := make([]uint32, sz)
		logp1 := make([]uint32, sz)
		encMethod := make([]int, sz)
		tell := make([]uint32, sz+1)
		var enc ecEnc
		enc.ecEncInit(buf)
		tell[0] = enc.ecTellFrac()
		for j := 0; j < sz; j++ {
			data[j] = uint32(rng.Intn(2))
			logp1[j] = uint32(rng.Intn(15) + 1)
			encMethod[j] = rng.Intn(4)
			switch encMethod[j] {
			case 0:
				fl, fh, ft := symInterval(data[j], logp1[j])
				enc.ecEncode(fl, fh, ft)
			case 1:
				fl, fh := symIntervalBin(data[j], logp1[j])
				enc.ecEncodeBin(fl, fh, logp1[j])
			case 2:
				enc.ecEncBitLogp(int(data[j]), logp1[j])
			case 3:
				enc.ecEncIcdf(int(data[j]), icdf, logp1[j])
			}
			tell[j+1] = enc.ecTellFrac()
		}
		enc.ecEncDone()
		if enc.error != 0 {
			t.Fatalf("encoder error in iter %d", iter)
		}

		var dec ecDec
		dec.ecDecInit(buf)
		if dec.ecTellFrac() != tell[0] {
			t.Fatalf("tell mismatch at symbol 0 in iter %d", iter)
		}
		for j := 0; j < sz; j++ {
			decMethod := rng.Intn(4)
			var sym uint32
			switch decMethod {
			case 0:
				fs := dec.ecDecode(1 << logp1[j])
				sym = boolToUint32(fs >= (1<<logp1[j])-1)
				fl, fh, ft := symInterval(sym, logp1[j])
				dec.ecDecUpdate(fl, fh, ft)
			case 1:
				fs := dec.ecDecodeBin(logp1[j])
				sym = boolToUint32(fs >= (1<<logp1[j])-1)
				fl, fh := symIntervalBin(sym, logp1[j])
				dec.ecDecUpdate(fl, fh, 1<<logp1[j])
			case 2:
				sym = uint32(dec.ecDecBitLogp(logp1[j]))
			case 3:
				sym = uint32(dec.ecDecIcdf(icdf, logp1[j]))
			}
			if sym != data[j] {
				t.Fatalf("decoded %d instead of %d with logp1=%d at %d/%d (iter %d, enc method %d, dec method %d)",
					sym, data[j], logp1[j], j, sz, iter, encMethod[j], decMethod)
			}
			if dec.ecTellFrac() != tell[j+1] {
				t.Fatalf("tell mismatch at symbol %d in iter %d", j+1, iter)
			}
		}
		if dec.error != 0 {
			t.Fatalf("decoder error in iter %d", iter)
		}
	}
}

// symInterval returns the (fl, fh, ft) used by the reference for a binary
// symbol with logp1 bits.
func symInterval(sym, logp1 uint32) (fl, fh, ft uint32) {
	ft = 1 << logp1
	fl = 0
	fh = ft - 1
	if sym != 0 {
		fl = ft - 1
		fh = ft
	}
	return
}

// symIntervalBin returns the (fl, fh) used by ec_encode_bin.
func symIntervalBin(sym, logp1 uint32) (fl, fh uint32) {
	ft := uint32(1) << logp1
	fl = 0
	fh = ft - 1
	if sym != 0 {
		fl = ft - 1
		fh = ft
	}
	return
}

func boolToUint32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func TestEntropyFreshState(t *testing.T) {
	// A freshly initialized encoder claims to have used 1 bit; see the
	// comment in entcode.c.
	var enc ecEnc
	enc.ecEncInit(make([]byte, 64))
	if tell := enc.ecTell(); tell != 1 {
		t.Errorf("fresh ecTell = %d, want 1", tell)
	}
	if tell := enc.ecTellFrac(); tell != 1<<bitres {
		t.Errorf("fresh ecTellFrac = %d, want %d", tell, 1<<bitres)
	}
}

// TestEntropyGoldenBytes pins the exact encoder output bytes for a fixed
// symbol sequence. The expected bytes were produced by the C reference coder
// (celt/entenc.c).
func TestEntropyGoldenBytes(t *testing.T) {
	buf := make([]byte, 256)
	var enc ecEnc
	enc.ecEncInit(buf)
	enc.ecEncUint(123, 1000)
	enc.ecEncUint(999, 1000)
	enc.ecEncBitLogp(1, 3)
	icdf := []byte{0x10, 0x0c, 0x08, 0x04, 0x00}
	enc.ecEncIcdf(1, icdf, 4)
	enc.ecEncBits(0xAB, 8)
	enc.ecEncBits(0x5, 3)
	enc.ecEncDone()
	if enc.error != 0 {
		t.Fatalf("encoder error = %d", enc.error)
	}
	if enc.offs != 3 || enc.endOffs != 1 {
		t.Fatalf("offs=%d endOffs=%d, want 3/1", enc.offs, enc.endOffs)
	}
	want := "1fbe58bf"
	got := make([]byte, 0, int(enc.offs+enc.endOffs))
	got = append(got, buf[:enc.offs]...)
	for i := 0; i < int(enc.endOffs); i++ {
		got = append(got, buf[len(buf)-1-i])
	}
	if fmt.Sprintf("%x", got) != want {
		t.Fatalf("encoded bytes = %x, want %s", got, want)
	}
}
