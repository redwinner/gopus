package celt

// Port of celt/tests/test_unit_rotation.c: exp_rotation with dir=+1 must not
// preserve the signal (SNR0 <= 20 dB) while the inverse rotation must restore
// it to high accuracy (SNR >= 60 dB).

import (
	"math"
	"math/rand"
	"testing"
)

func TestUnitRotation(t *testing.T) {
	cases := []struct{ n, k int }{{15, 3}, {23, 5}, {50, 3}, {80, 1}}
	rng := rand.New(rand.NewSource(1))
	for _, c := range cases {
		x0 := make([]float32, c.n)
		x1 := make([]float32, c.n)
		for i := 0; i < c.n; i++ {
			// C: rand()%16777215-8388608
			x0[i] = float32(rng.Intn(16777215) - 8388608)
			x1[i] = x0[i]
		}
		expRotation(x1, c.n, 1, 1, c.k, spreadNormal)
		snr0 := rotationSNR(x0, x1)
		expRotation(x1, c.n, -1, 1, c.k, spreadNormal)
		snr := rotationSNR(x0, x1)
		t.Logf("size %d (%d pulses): snr=%.3f dB, snr0=%.3f dB", c.n, c.k, snr, snr0)
		if snr < 60 {
			t.Errorf("size=%d K=%d: inverse rotation SNR %.3f dB < 60 dB", c.n, c.k, snr)
		}
		if snr0 > 20 {
			t.Errorf("size=%d K=%d: forward rotation SNR %.3f dB > 20 dB (rotation should not be an identity)", c.n, c.k, snr0)
		}
	}
}

// rotationSNR returns 20*log10(ener/err) between the original and the
// (rotated) signal, mirroring the metric used by the C test.
func rotationSNR(x0, x1 []float32) float64 {
	var err, ener float64
	for i := range x0 {
		d := float64(x0[i]) - float64(x1[i])
		err += d * d
		ener += float64(x0[i]) * float64(x0[i])
	}
	if err == 0 {
		return math.Inf(1)
	}
	return 20 * math.Log10(ener/err)
}
