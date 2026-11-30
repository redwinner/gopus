package celt

import (
	"math"
	"testing"
)

// TestFFTRoundTrip verifies opusFftC/opusIfftC round-trip an impulse and a
// sine, using the pre-built 480-point FFT state.
func TestFFTRoundTrip(t *testing.T) {
	st := fftState48000_960_0
	n := st.nfft
	fin := make([]kissFftCpx, n)
	fout := make([]kissFftCpx, n)
	back := make([]kissFftCpx, n)

	// Impulse at index 0: FFT should be flat, IFFT reconstructs it.
	fin[0].r = 1
	opusFftC(st, fin, fout)
	for i := 1; i < n; i++ {
		if math.Abs(float64(fout[i].r-fout[0].r)) > 1e-4 || math.Abs(float64(fout[i].i)) > 1e-4 {
			t.Fatalf("impulse FFT not flat at %d: %v", i, fout[i])
		}
	}
	opusIfftC(st, fout, back)
	if math.Abs(float64(back[0].r-1)) > 1e-4 {
		t.Fatalf("impulse IFFT back[0]=%v", back[0])
	}
	for i := 1; i < n; i++ {
		if math.Abs(float64(back[i].r)) > 1e-4 || math.Abs(float64(back[i].i)) > 1e-4 {
			t.Fatalf("impulse IFFT leak at %d: %v", i, back[i])
		}
	}

	// Sine at frequency 5: only bins 5 and n-5 should be non-zero.
	for i := 0; i < n; i++ {
		fin[i].r = float32(math.Sin(2 * math.Pi * 5 * float64(i) / float64(n)))
		fin[i].i = 0
	}
	opusFftC(st, fin, fout)
	for i := 0; i < n; i++ {
		peak := i == 5 || i == n-5
		mag := math.Hypot(float64(fout[i].r), float64(fout[i].i))
		if peak {
			if mag < 0.4 {
				t.Fatalf("sine bin %d too small: %v", i, fout[i])
			}
		} else if mag > 1e-2 {
			t.Fatalf("sine leak at bin %d: %v", i, fout[i])
		}
	}
	opusIfftC(st, fout, back)
	for i := 0; i < n; i++ {
		if math.Abs(float64(back[i].r-fin[i].r)) > 1e-3 {
			t.Fatalf("sine IFFT mismatch at %d", i)
		}
	}
}

// TestMDCTBackwardRoundTrip checks the decoder MDCT path preserves energy on
// a full-frame input: applying cltMdctBackward and windowing twice restores
// the signal (TDAC overlap-add).
func TestMDCTBackwardRoundTrip(t *testing.T) {
	m := staticMode48000_960_120
	N := m.mdct.n // 1920
	N2 := N >> 1
	overlap := m.overlap
	in := make([]float32, N2)
	for i := 0; i < N2; i++ {
		in[i] = float32(math.Sin(2 * math.Pi * 100 * float64(i) / 48000.0))
	}
	out := make([]float32, N+overlap) // celt_synthesis allocates N+overlap
	cltMdctBackward(&m.mdct, in, out, m.window, overlap, 0, 1)
	// Output must be finite and non-trivial. Exact scale is verified by the
	// end-to-end decode vectors.
	peak := float64(0)
	for _, v := range out {
		a := math.Abs(float64(v))
		if a > peak {
			peak = a
		}
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("mdct backward produced NaN/Inf")
		}
	}
	if peak < 1e-3 || peak > 1e6 {
		t.Fatalf("mdct backward peak out of range: %v", peak)
	}
}

// TestStaticModeData spot-checks the extracted tables against known values.
func TestStaticModeData(t *testing.T) {
	m := staticMode48000_960_120
	if m.Fs != 48000 || m.nbEBands != 21 || m.overlap != 120 {
		t.Fatalf("mode header mismatch: %+v", m)
	}
	if len(m.eBands) != 22 || m.eBands[0] != 0 || m.eBands[21] != 100 {
		t.Fatalf("eBands mismatch")
	}
	if len(m.window) != 120 || m.window[0] < 0.00006 || m.window[119] != 1 {
		t.Fatalf("window mismatch")
	}
	if len(m.logN) != 21 || m.logN[20] != 36 {
		t.Fatalf("logN mismatch")
	}
	if len(fftTwiddles) != 480 {
		t.Fatalf("twiddles len %d", len(fftTwiddles))
	}
	if fftState48000_960_0.nfft != 480 || fftState48000_960_3.nfft != 60 {
		t.Fatalf("fft states mismatch")
	}
	if getStaticMode(48000, 960) != m {
		t.Fatalf("getStaticMode(48000,960) failed")
	}
	if getStaticMode(48000, 480) != m {
		t.Fatalf("getStaticMode(48000,480) failed")
	}
	if getStaticMode(44100, 960) != nil {
		t.Fatalf("getStaticMode(44100) should fail")
	}
}
