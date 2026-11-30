package celt

// Port of celt/tests/test_unit_laplace.c: round-trip ec_laplace_encode /
// ec_laplace_decode over 10000 (value, decay) pairs. The C test seeds the first
// three pairs with fixed values and fills the rest from rand(); here a fixed
// PRNG seed is used instead — the property under test is that the coder is
// invertible for any input, so reproducing the C rand() sequence is not needed.

import (
	"math/rand"
	"testing"
)

func TestUnitLaplaceRoundTrip(t *testing.T) {
	const (
		dataSize = 40000
		nValues  = 10000
	)
	val := make([]int, nValues)
	decay := make([]int, nValues)

	// Fixed cases from the C test.
	val[0], decay[0] = 3, 6000
	val[1], decay[1] = 0, 5800
	val[2], decay[2] = -1, 5600

	rng := rand.New(rand.NewSource(1))
	for i := 3; i < nValues; i++ {
		val[i] = rng.Intn(15) - 7        // rand()%15-7
		decay[i] = rng.Intn(11000) + 5000 // rand()%11000+5000
	}

	buf := make([]byte, dataSize)
	var enc ecEnc
	enc.ecEncInit(buf)
	for i := 0; i < nValues; i++ {
		v := val[i]
		ecLaplaceEncode(&enc, &v, ecLaplaceGetStartFreq(decay[i]), decay[i])
	}
	enc.ecEncDone()
	if enc.error != 0 {
		t.Fatalf("encoder error = %d", enc.error)
	}

	var dec ecDec
	dec.ecDecInit(buf)
	for i := 0; i < nValues; i++ {
		got := ecLaplaceDecode(&dec, ecLaplaceGetStartFreq(decay[i]), decay[i])
		if got != val[i] {
			t.Fatalf("index %d: decoded %d instead of %d (decay=%d)", i, got, val[i], decay[i])
		}
	}
}
