package celt

import "fmt"

// Port of celt/mdct.c for the floating-point build, non-custom, non-PFA
// configuration. clt_mdct_init/clear are CUSTOM_MODES-only and are not
// ported; static modes carry their own mdct_lookup state.

// mdctLookup mirrors mdct_lookup.
type mdctLookup struct {
	n        int
	maxshift int
	kfft     [4]*kissFftState
	trig     []float32
}

// cltMdctForward mirrors clt_mdct_forward_c (float build; trashes in).
func cltMdctForward(l *mdctLookup, in []float32, out []float32, window []float32, overlap, shift, stride int) {
	N := l.n
	trig := l.trig
	for i := 0; i < shift; i++ {
		N >>= 1
		trig = trig[N:]
	}
	N2 := N >> 1
	N4 := N >> 2

	st := l.kfft[shift]
	scale := st.scale

	f := make([]float32, N2)
	f2 := make([]kissFftCpx, N4)

	// Window, shuffle, fold: blocks [a, b, c, d].
	{
		xp1 := overlap >> 1
		xp2 := N2 - 1 + overlap>>1
		yp := 0
		wp1 := overlap >> 1
		wp2 := overlap>>1 - 1
		for i := 0; i < (overlap+3)>>2; i++ {
			// Real part arranged as -d-cR, Imag part arranged as -b+aR.
			// mulF32Celt blocks FMA contraction: the reference build uses
			// -ffp-contract=off.
			f[yp] = mulF32Celt(in[xp1+N2], window[wp2]) + mulF32Celt(in[xp2], window[wp1])
			f[yp+1] = mulF32Celt(in[xp1], window[wp1]) - mulF32Celt(in[xp2-N2], window[wp2])
			yp += 2
			xp1 += 2
			xp2 -= 2
			wp1 += 2
			wp2 -= 2
		}
		wp1 = 0
		wp2 = overlap - 1
		for ; yp < (N4-((overlap+3)>>2))*2; yp += 2 {
			// Real part arranged as a-bR, Imag part arranged as -c-dR.
			f[yp] = in[xp2]
			f[yp+1] = in[xp1]
			xp1 += 2
			xp2 -= 2
		}
		for ; yp < N4*2; yp += 2 {
			f[yp] = -mulF32Celt(in[xp1-N2], window[wp1]) + mulF32Celt(in[xp2], window[wp2])
			f[yp+1] = mulF32Celt(in[xp1], window[wp2]) + mulF32Celt(in[xp2+N2], window[wp1])
			xp1 += 2
			xp2 -= 2
			wp1 += 2
			wp2 -= 2
		}
	}

	// Pre-rotation.
	{
		yp := 0
		for i := 0; i < N4; i++ {
			t0 := trig[2*i]   // -sin
			t1 := trig[2*i+1] // cos
			re := f[yp]
			im := f[yp+1]
			yr := mulF32Celt(re, t1) - mulF32Celt(im, t0)
			yi := mulF32Celt(im, t1) + mulF32Celt(re, t0)
			f2[st.bitrev[i]] = kissFftCpx{r: yr * scale, i: yi * scale}
			yp += 2
		}
	}

	// N/4 complex FFT (in place).
	opusFftImpl(st, f2)

	// Post-rotate.
	{
		yp1 := 0
		yp2 := stride * (N2 - 1)
		for i := 0; i < N4; i++ {
			t0 := trig[2*i]
			t1 := trig[2*i+1]
			yr := mulF32Celt(f2[i].i, t0) - mulF32Celt(f2[i].r, t1)
			yi := mulF32Celt(f2[i].r, t0) + mulF32Celt(f2[i].i, t1)
			out[yp1] = yr
			out[yp2] = yi
			yp1 += 2 * stride
			yp2 -= 2 * stride
		}
	}
}

// cltMdctBackward mirrors clt_mdct_backward_c (float build, non-PFA).
func cltMdctBackward(l *mdctLookup, in []float32, out []float32, window []float32, overlap, shift, stride int) {
	N := l.n
	trig := l.trig
	for i := 0; i < shift; i++ {
		N >>= 1
		trig = trig[N:]
	}
	N2 := N >> 1
	N4 := N >> 2

	// Pre-rotate, storing in bit-reversed order.
	{
		xp1 := 0
		xp2 := stride * (N2 - 1)
		yp := overlap >> 1
		bitrev := l.kfft[shift].bitrev
		for i := 0; i < N4; i++ {
			rev := int(bitrev[i])
			x1 := in[xp1]
			x2 := in[xp2]
			yr := x2*trig[2*i+1] + x1*trig[2*i]
			yi := x1*trig[2*i+1] - x2*trig[2*i]
			if debugCelt != 0 && i < 20 {
				println("DBG pri=", i, " x1=", x1, " x2=", x2, " t0=", trig[2*i], " t1=", trig[2*i+1], " yr=", yr, " yi=", yi, " rev=", rev)
			}
			out[yp+2*rev+1] = yr
			out[yp+2*rev] = yi
			xp1 += 2 * stride
			xp2 -= 2 * stride
		}
	}
	if debugCelt != 0 {
		println("DBG mdct params: shift=", shift, " stride=", stride, " N=", N, " N2=", N2, " N4=", N4, " overlap=", overlap)
		s := "DBG prerot:"
		for i := 0; i < 16; i++ {
			s += " " + fmt.Sprint(out[(overlap>>1)+i])
		}
		println(s)
	}
	if debugCelt != 0 {
		s := "DBG bitrev:"
		for i := 0; i < 16; i++ {
			s += " " + fmt.Sprint(l.kfft[shift].bitrev[i])
		}
		println(s)
		s = "DBG bitrev2:"
		for i := 16; i < 40; i++ {
			s += " " + fmt.Sprint(l.kfft[shift].bitrev[i])
		}
		println(s)
		s = "DBG trig:"
		for i := 0; i < 16; i++ {
			s += " " + fmt.Sprint(trig[i])
		}
		println(s)
		s = "DBG trig2:"
		for i := 16; i < 48; i++ {
			s += " " + fmt.Sprint(trig[i])
		}
		println(s)
		s = "DBG freqhi:"
		for i := 440; i < 480; i++ {
			s += " " + fmt.Sprint(in[i])
		}
		println(s)
		s = "DBG freqtail:"
		for i := 600; i < 840; i++ {
			s += " " + fmt.Sprint(in[i])
		}
		println(s)
	}

	// FFT (in-place, on the complex view of out[overlap/2 ..], N4 complex
	// samples = N2 floats; the pre-rotation already stored the input in
	// bit-reversed order).
	fftStart := overlap >> 1
	fftBuf := make([]kissFftCpx, N4)
	for i := 0; i < N4; i++ {
		fftBuf[i].r = out[fftStart+2*i]
		fftBuf[i].i = out[fftStart+2*i+1]
	}
	opusFftImpl(l.kfft[shift], fftBuf)
	for i := 0; i < N4; i++ {
		out[fftStart+2*i] = fftBuf[i].r
		out[fftStart+2*i+1] = fftBuf[i].i
	}
	if debugCelt != 0 {
		s := "DBG fftout:"
		for i := 0; i < 16; i++ {
			s += " " + fmt.Sprint(out[fftStart+i])
		}
		println(s)
	}

	// Post-rotate and de-shuffle from both ends at once.
	{
		yp0 := fftStart
		yp1 := fftStart + N2 - 2
		for i := 0; i < (N4+1)>>1; i++ {
			var yr, yi float32
			// We swap real and imag because we're using an FFT instead of an IFFT.
			re := out[yp0+1]
			im := out[yp0]
			t0 := trig[2*i]   // -sin
			t1 := trig[2*i+1] // cos
			yr = re*t1 + im*t0
			yi = re*t0 - im*t1

			re = out[yp1+1]
			im = out[yp1]
			out[yp0] = yr
			out[yp1+1] = yi

			t0 = trig[2*(N4-i-1)]
			t1 = trig[2*(N4-i-1)+1]
			yr = re*t1 + im*t0
			yi = re*t0 - im*t1
			out[yp1] = yr
			out[yp0+1] = yi
			yp0 += 2
			yp1 -= 2
		}
	}

	// Mirror on both sides for TDAC.
	{
		if debugCelt != 0 {
			s := "DBG premirror:"
			for i := 0; i < 16; i++ {
				s += " " + fmt.Sprint(out[i])
			}
			println(s)
		}
		xp1 := overlap - 1
		yp1 := 0
		for i := 0; i < overlap/2; i++ {
			x1 := out[xp1]
			x2 := out[yp1]
			out[yp1] = x2*window[overlap-1-i] - x1*window[i]
			out[xp1] = x2*window[i] + x1*window[overlap-1-i]
			yp1++
			xp1--
		}
		if debugCelt != 0 {
			s := "DBG postmirror:"
			for i := 0; i < 16; i++ {
				s += " " + fmt.Sprint(out[i])
			}
			println(s)
		}
	}
}
