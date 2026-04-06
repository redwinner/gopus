// Copyright (c) 2026
// Pure Go Opus Implementation
// FFT and MDCT transforms

package dsp

import (
	"math"
)

// Complex represents a complex number
type Complex struct {
	Real, Imag Val32
}

// FFT represents an FFT context
type FFT struct {
	N       int       // FFT size
	Bits    int       // log2(N)
	Twiddle []Complex // Twiddle factors
}

// NewFFT creates a new FFT context
// n must be a power of 2
func NewFFT(n int) *FFT {
	if !IsPowerOf2(n) {
		return nil
	}

	bits := 0
	for (1 << bits) < n {
		bits++
	}

	fft := &FFT{
		N:       n,
		Bits:    bits,
		Twiddle: make([]Complex, n/2),
	}

	// Precompute twiddle factors
	for i := 0; i < n/2; i++ {
		angle := -2 * math.Pi * float64(i) / float64(n)
		fft.Twiddle[i] = Complex{
			Real: Val32(math.Cos(angle)),
			Imag: Val32(math.Sin(angle)),
		}
	}

	return fft
}

// Forward performs forward FFT (in-place)
func (f *FFT) Forward(x []Complex) {
	if len(x) < f.N {
		return
	}

	// Bit-reverse permutation
	for i := 0; i < f.N; i++ {
		j := BitReverse(i, f.Bits)
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}

	// Cooley-Tukey FFT
	for stage := 1; stage <= f.Bits; stage++ {
		m := 1 << stage
		halfM := m >> 1
		twiddleStep := f.N >> stage

		for k := 0; k < f.N; k += m {
			for j := 0; j < halfM; j++ {
				twiddle := f.Twiddle[j*twiddleStep]
				t := Complex{
					Real: x[k+j+halfM].Real*twiddle.Real - x[k+j+halfM].Imag*twiddle.Imag,
					Imag: x[k+j+halfM].Real*twiddle.Imag + x[k+j+halfM].Imag*twiddle.Real,
				}
				x[k+j+halfM] = Complex{
					Real: x[k+j].Real - t.Real,
					Imag: x[k+j].Imag - t.Imag,
				}
				x[k+j] = Complex{
					Real: x[k+j].Real + t.Real,
					Imag: x[k+j].Imag + t.Imag,
				}
			}
		}
	}
}

// Inverse performs inverse FFT (in-place, not normalized)
func (f *FFT) Inverse(x []Complex) {
	if len(x) < f.N {
		return
	}

	// Conjugate
	for i := 0; i < f.N; i++ {
		x[i].Imag = -x[i].Imag
	}

	// Forward FFT
	f.Forward(x)

	// Conjugate and scale
	nf := Val32(f.N)
	for i := 0; i < f.N; i++ {
		x[i].Real = x[i].Real / nf
		x[i].Imag = -x[i].Imag / nf
	}
}

// KISSFFT is a simplified FFT implementation (Keep It Simple, Stupid)
type KISSFFT struct {
	N          int
	Factors    []int
	Twiddles   []Complex
	BitRev     []int
}

// NewKISSFFT creates a new KISS FFT context
func NewKISSFFT(n int) *KISSFFT {
	if n <= 0 {
		return nil
	}

	kfft := &KISSFFT{
		N:        n,
		Factors:  make([]int, 0, 32),
		Twiddles: make([]Complex, n),
		BitRev:   make([]int, n),
	}

	// Factorize n
	p := 2
	rem := n
	for rem > 1 {
		for rem%p != 0 {
			if p == 2 {
				p = 3
			} else {
				p += 2
			}
		}
		for rem%p == 0 {
			kfft.Factors = append(kfft.Factors, p)
			rem /= p
		}
	}

	// Precompute twiddles
	for i := 0; i < n; i++ {
		angle := -2 * math.Pi * float64(i) / float64(n)
		kfft.Twiddles[i] = Complex{
			Real: Val32(math.Cos(angle)),
			Imag: Val32(math.Sin(angle)),
		}
	}

	// Precompute bit reversal for power-of-2 sizes
	if IsPowerOf2(n) {
		bits := 0
		for (1 << bits) < n {
			bits++
		}
		for i := 0; i < n; i++ {
			kfft.BitRev[i] = BitReverse(i, bits)
		}
	}

	return kfft
}

// Forward performs forward KISS FFT
func (k *KISSFFT) Forward(in, out []Complex) {
	if len(in) < k.N || len(out) < k.N {
		return
	}

	// Copy input
	copy(out, in[:k.N])

	// Simple DFT for small sizes or non-power-of-2
	if k.N <= 4 || !IsPowerOf2(k.N) {
		k.dft(out)
		return
	}

	// Bit-reverse permutation
	for i := 0; i < k.N; i++ {
		j := k.BitRev[i]
		if i < j {
			out[i], out[j] = out[j], out[i]
		}
	}

	// Radix-2 FFT
	bits := 0
	for (1 << bits) < k.N {
		bits++
	}

	for stage := 1; stage <= bits; stage++ {
		m := 1 << stage
		halfM := m >> 1
		twiddleStep := k.N >> stage

		for i := 0; i < k.N; i += m {
			for j := 0; j < halfM; j++ {
				twiddle := k.Twiddles[j*twiddleStep]
				t := Complex{
					Real: out[i+j+halfM].Real*twiddle.Real - out[i+j+halfM].Imag*twiddle.Imag,
					Imag: out[i+j+halfM].Real*twiddle.Imag + out[i+j+halfM].Imag*twiddle.Real,
				}
				out[i+j+halfM] = Complex{
					Real: out[i+j].Real - t.Real,
					Imag: out[i+j].Imag - t.Imag,
				}
				out[i+j] = Complex{
					Real: out[i+j].Real + t.Real,
					Imag: out[i+j].Imag + t.Imag,
				}
			}
		}
	}
}

// dft performs direct DFT (for small sizes)
func (k *KISSFFT) dft(x []Complex) {
	n := k.N
	tmp := make([]Complex, n)
	copy(tmp, x[:n])

	for i := 0; i < n; i++ {
		x[i] = Complex{Real: 0, Imag: 0}
		for j := 0; j < n; j++ {
			idx := (i * j) % n
			twiddle := k.Twiddles[idx]
			x[i].Real += tmp[j].Real*twiddle.Real - tmp[j].Imag*twiddle.Imag
			x[i].Imag += tmp[j].Real*twiddle.Imag + tmp[j].Imag*twiddle.Real
		}
	}
}

// Inverse performs inverse KISS FFT
func (k *KISSFFT) Inverse(in, out []Complex) {
	if len(in) < k.N || len(out) < k.N {
		return
	}

	// Conjugate input
	for i := 0; i < k.N; i++ {
		out[i] = Complex{Real: in[i].Real, Imag: -in[i].Imag}
	}

	// Forward FFT
	tmp := make([]Complex, k.N)
	k.Forward(out, tmp)

	// Conjugate and scale
	nf := Val32(k.N)
	for i := 0; i < k.N; i++ {
		out[i] = Complex{
			Real: tmp[i].Real / nf,
			Imag: -tmp[i].Imag / nf,
		}
	}
}

// MDCT represents a Modified Discrete Cosine Transform context
type MDCT struct {
	N      int       // MDCT size (must be power of 2)
	N2     int       // N/2
	N4     int       // N/4
	Cos    []Val32   // Cosine table
	Sin    []Val32   // Sine table
	FFT    *FFT      // FFT context
	Window []Val32   // Window function
}

// NewMDCT creates a new MDCT context
// n must be a power of 2 (typically 128, 256, 512, etc.)
func NewMDCT(n int) *MDCT {
	if !IsPowerOf2(n) || n < 4 {
		return nil
	}

	mdct := &MDCT{
		N:      n,
		N2:     n / 2,
		N4:     n / 4,
		Cos:    make([]Val32, n),
		Sin:    make([]Val32, n),
		FFT:    NewFFT(n / 4),
		Window: make([]Val32, n),
	}

	// Precompute cosine and sine tables
	for i := 0; i < n; i++ {
		angle := math.Pi * float64(2*i+1+n) / float64(4*n)
		mdct.Cos[i] = Val32(math.Cos(angle))
		mdct.Sin[i] = Val32(math.Sin(angle))
	}

	// Create sine window (common choice for MDCT)
	for i := 0; i < n; i++ {
		mdct.Window[i] = Val32(math.Sin(math.Pi * (float64(i) + 0.5) / float64(n)))
	}

	return mdct
}

// Forward performs forward MDCT
// Input: 2*N samples (overlapping blocks)
// Output: N samples
func (m *MDCT) Forward(in, out []Val32) {
	if len(in) < 2*m.N || len(out) < m.N {
		return
	}

	// Apply window
	windowed := make([]Val32, 2*m.N)
	for i := 0; i < 2*m.N; i++ {
		windowed[i] = in[i] * m.Window[i]
	}

	// Pre-twiddle
	u := make([]Complex, m.N2)
	for i := 0; i < m.N4; i++ {
		u[i].Real = windowed[m.N2+2*i]
		u[i].Imag = windowed[m.N2-1-2*i]
		u[i+m.N4].Real = -windowed[2*i]
		u[i+m.N4].Imag = windowed[m.N-1-2*i]
	}

	// FFT
	m.FFT.Forward(u)

	// Post-twiddle
	for i := 0; i < m.N2; i++ {
		out[i] = u[i].Real*m.Cos[i] + u[i].Imag*m.Sin[i]
	}
}

// Inverse performs inverse MDCT (IMDCT)
// Input: N samples
// Output: 2*N samples (50% overlap-add for perfect reconstruction)
func (m *MDCT) Inverse(in, out []Val32) {
	if len(in) < m.N || len(out) < 2*m.N {
		return
	}

	// Pre-twiddle
	u := make([]Complex, m.N2)
	for i := 0; i < m.N2; i++ {
		u[i].Real = in[i] * m.Cos[i]
		u[i].Imag = in[i] * m.Sin[i]
	}

	// Inverse FFT
	m.FFT.Inverse(u)

	// Post-twiddle and output
	for i := 0; i < m.N4; i++ {
		out[2*i] = u[i+m.N4].Real
		out[m.N-1-2*i] = u[i+m.N4].Imag
		out[m.N+2*i] = -u[i].Real
		out[2*m.N-1-2*i] = u[i].Imag
	}

	// Apply window
	for i := 0; i < 2*m.N; i++ {
		out[i] *= m.Window[i]
	}
}

// RealFFT performs FFT on real-valued data
// Uses the packing trick to compute N-point FFT of real data using N/2-point complex FFT
func RealFFT(in []Val32, out []Complex, n int) {
	if n <= 0 || !IsPowerOf2(n) {
		return
	}

	n2 := n / 2
	fft := NewFFT(n2)
	if fft == nil {
		return
	}

	// Pack real input into complex
	packed := make([]Complex, n2)
	for i := 0; i < n2; i++ {
		packed[i].Real = in[2*i]
		packed[i].Imag = in[2*i+1]
	}

	// FFT
	fft.Forward(packed)

	// Unpack using symmetry properties
	out[0].Real = packed[0].Real + packed[0].Imag
	out[0].Imag = 0
	out[n2].Real = packed[0].Real - packed[0].Imag
	out[n2].Imag = 0

	for i := 1; i < n2; i++ {
		// X[k] = 0.5 * (Z[k] + Z*[N/2-k]) - 0.5j * (Z[k] - Z*[N/2-k]) * exp(-2*pi*i*k/N)
		j := n2 - i

		reSum := packed[i].Real + packed[j].Real
		imSum := packed[i].Imag + packed[j].Imag
		reDiff := packed[i].Real - packed[j].Real
		imDiff := packed[i].Imag - packed[j].Imag

		angle := -math.Pi * float64(i) / float64(n2)
		cos := Val32(math.Cos(angle))
		sin := Val32(math.Sin(angle))

		out[i].Real = 0.5 * (reSum + imDiff*cos - reDiff*sin)
		out[i].Imag = 0.5 * (imSum - reDiff*cos - imDiff*sin)
		out[n-i].Real = out[i].Real
		out[n-i].Imag = -out[i].Imag
	}
}

// RealIFFT performs inverse FFT to produce real-valued data
func RealIFFT(in []Complex, out []Val32, n int) {
	if n <= 0 || !IsPowerOf2(n) {
		return
	}

	n2 := n / 2
	fft := NewFFT(n2)
	if fft == nil {
		return
	}

	// Pack complex input
	packed := make([]Complex, n2)
	packed[0].Real = in[0].Real + in[n2].Real
	packed[0].Imag = in[0].Real - in[n2].Real

	for i := 1; i < n2; i++ {
		angle := -math.Pi * float64(i) / float64(n2)
		cos := Val32(math.Cos(angle))
		sin := Val32(math.Sin(angle))

		reSum := in[i].Real + in[n-i].Real
		imSum := in[i].Imag - in[n-i].Imag
		reDiff := in[i].Real - in[n-i].Real
		imDiff := in[i].Imag + in[n-i].Imag

		packed[i].Real = reSum - imDiff*cos - reDiff*sin
		packed[i].Imag = imSum + reDiff*cos - imDiff*sin
	}

	// Inverse FFT
	fft.Inverse(packed)

	// Unpack
	scale := Val32(n2)
	for i := 0; i < n2; i++ {
		out[2*i] = packed[i].Real * scale
		out[2*i+1] = packed[i].Imag * scale
	}
}
