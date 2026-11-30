package celt

import "fmt"

// Port of celt/kiss_fft.c for the floating-point build, compiled without
// CUSTOM_MODES and without ENABLE_PFA (the reference configuration). In this
// configuration all twiddle/bitrev/factor tables come from the pre-built
// static modes, so only the butterfly stages and the forward/inverse entry
// points are needed.

// kissFftCpx is a complex sample (kiss_fft_cpx).
type kissFftCpx struct {
	r float32
	i float32
}

// kissTwiddleCpx is a complex twiddle factor (kiss_twiddle_cpx).
type kissTwiddleCpx struct {
	r float32
	i float32
}

// maxFFTFactors mirrors MAXFACTORS.
const maxFFTFactors = 8

// kissFftState mirrors struct kiss_fft_state for the float build.
type kissFftState struct {
	nfft     int
	scale    float32
	shift    int
	factors  [2 * maxFFTFactors]int16
	bitrev   []int16
	twiddles []kissTwiddleCpx
}

// kfBfly2 is the radix-2 butterfly. With CUSTOM_MODES disabled, m==4 (the
// radix-2 stage immediately follows a radix-4 stage).
func kfBfly2(fout []kissFftCpx, m, N int) {
	_ = m
	tw := float32(0.7071067812) // QCONST32(0.7071067812f, COEF_SHIFT-1)
	for i := 0; i < N; i++ {
		f2 := 4
		var t kissFftCpx
		t = fout[f2]
		fout[f2].r = fout[0].r - t.r
		fout[f2].i = fout[0].i - t.i
		fout[0].r += t.r
		fout[0].i += t.i

		t.r = mulF32Celt(fout[5].r+fout[5].i, tw)
		t.i = mulF32Celt(fout[5].i-fout[5].r, tw)
		fout[5].r = fout[1].r - t.r
		fout[5].i = fout[1].i - t.i
		fout[1].r += t.r
		fout[1].i += t.i

		t.r = fout[6].i
		t.i = -fout[6].r
		fout[6].r = fout[2].r - t.r
		fout[6].i = fout[2].i - t.i
		fout[2].r += t.r
		fout[2].i += t.i

		t.r = mulF32Celt(fout[7].i-fout[7].r, tw)
		t.i = mulF32Celt(-(fout[7].i + fout[7].r), tw)
		fout[7].r = fout[3].r - t.r
		fout[7].i = fout[3].i - t.i
		fout[3].r += t.r
		fout[3].i += t.i

		fout = fout[8:]
	}
}

// kfBfly4 is the radix-4 butterfly.
func kfBfly4(fout []kissFftCpx, fstride int, st *kissFftState, m, N, mm int) {
	if m == 1 {
		// Degenerate case where all the twiddles are 1.
		for i := 0; i < N; i++ {
			s0r := fout[0].r - fout[2].r
			s0i := fout[0].i - fout[2].i
			fout[0].r += fout[2].r
			fout[0].i += fout[2].i

			s1r := fout[1].r + fout[3].r
			s1i := fout[1].i + fout[3].i

			fout[2].r = fout[0].r - s1r
			fout[2].i = fout[0].i - s1i
			fout[0].r += s1r
			fout[0].i += s1i

			s1r = fout[1].r - fout[3].r
			s1i = fout[1].i - fout[3].i

			fout[1].r = s0r + s1i
			fout[1].i = s0i - s1r
			fout[3].r = s0r - s1i
			fout[3].i = s0i + s1r
			fout = fout[4:]
		}
		return
	}
	m2 := 2 * m
	m3 := 3 * m
	foutBeg := fout
	for i := 0; i < N; i++ {
		fout = foutBeg[i*mm:]
		tw1 := 0
		tw2 := 0
		tw3 := 0
		for j := 0; j < m; j++ {
			s0 := cMul(fout[m], st.twiddles[tw1])
			s1 := cMul(fout[m2], st.twiddles[tw2])
			s2 := cMul(fout[m3], st.twiddles[tw3])

			s5r := fout[0].r - s1.r
			s5i := fout[0].i - s1.i
			fout[0].r += s1.r
			fout[0].i += s1.i

			s3r := s0.r + s2.r
			s3i := s0.i + s2.i
			s4r := s0.r - s2.r
			s4i := s0.i - s2.i

			fout[m2].r = fout[0].r - s3r
			fout[m2].i = fout[0].i - s3i
			tw1 += fstride
			tw2 += fstride * 2
			tw3 += fstride * 3
			fout[0].r += s3r
			fout[0].i += s3i

			fout[m].r = s5r + s4i
			fout[m].i = s5i - s4r
			fout[m3].r = s5r - s4i
			fout[m3].i = s5i + s4r
			fout = fout[1:]
		}
	}
}

// cMul computes m = a * b (C_MUL in the float build), where a is a sample
// and b is a twiddle factor.
func cMul(a kissFftCpx, b kissTwiddleCpx) kissFftCpx {
	// mulF32Celt keeps the products from being contracted into FMAs; the C
	// reference is built with -ffp-contract=off.
	return kissFftCpx{
		r: mulF32Celt(a.r, b.r) - mulF32Celt(a.i, b.i),
		i: mulF32Celt(a.r, b.i) + mulF32Celt(a.i, b.r),
	}
}

// kfBfly3 is the radix-3 butterfly.
func kfBfly3(fout []kissFftCpx, fstride int, st *kissFftState, m, N, mm int) {
	m2 := 2 * m
	epi3 := st.twiddles[fstride*m]
	foutBeg := fout
	for i := 0; i < N; i++ {
		fout = foutBeg[i*mm:]
		tw1 := 0
		tw2 := 0
		k := m
		for {
			s1 := cMul(fout[m], st.twiddles[tw1])
			s2 := cMul(fout[m2], st.twiddles[tw2])

			s3r := s1.r + s2.r
			s3i := s1.i + s2.i
			s0r := s1.r - s2.r
			s0i := s1.i - s2.i
			tw1 += fstride
			tw2 += fstride * 2

			fout[m].r = fout[0].r - mulF32Celt(0.5, s3r)
			fout[m].i = fout[0].i - mulF32Celt(0.5, s3i)

			// C_MULBYSCALAR(scratch[0], epi3.i)
			s0r = mulF32Celt(s0r, epi3.i)
			s0i = mulF32Celt(s0i, epi3.i)

			fout[0].r += s3r
			fout[0].i += s3i

			fout[m2].r = fout[m].r + s0i
			fout[m2].i = fout[m].i - s0r

			fout[m].r = fout[m].r - s0i
			fout[m].i = fout[m].i + s0r

			fout = fout[1:]
			k--
			if k == 0 {
				break
			}
		}
	}
}

// kfBfly5 is the radix-5 butterfly.
func kfBfly5(fout []kissFftCpx, fstride int, st *kissFftState, m, N, mm int) {
	ya := st.twiddles[fstride*m]
	yb := st.twiddles[fstride*2*m]
	foutBeg := fout
	for i := 0; i < N; i++ {
		fout = foutBeg[i*mm:]
		for u := 0; u < m; u++ {
			s0 := fout[0]
			s1 := cMul(fout[m], st.twiddles[u*fstride])
			s2 := cMul(fout[2*m], st.twiddles[2*u*fstride])
			s3 := cMul(fout[3*m], st.twiddles[3*u*fstride])
			s4 := cMul(fout[4*m], st.twiddles[4*u*fstride])

			s7r := s1.r + s4.r
			s7i := s1.i + s4.i
			s10r := s1.r - s4.r
			s10i := s1.i - s4.i
			s8r := s2.r + s3.r
			s8i := s2.i + s3.i
			s9r := s2.r - s3.r
			s9i := s2.i - s3.i

			fout[0].r += s7r + s8r
			fout[0].i += s7i + s8i

			// C groups the two products first: s0 + (p1 + p2).
			s5r := s0.r + (mulF32Celt(s7r, ya.r) + mulF32Celt(s8r, yb.r))
			s5i := s0.i + (mulF32Celt(s7i, ya.r) + mulF32Celt(s8i, yb.r))

			s6r := mulF32Celt(s10i, ya.i) + mulF32Celt(s9i, yb.i)
			s6i := -(mulF32Celt(s10r, ya.i) + mulF32Celt(s9r, yb.i))

			fout[m].r = s5r - s6r
			fout[m].i = s5i - s6i
			fout[4*m].r = s5r + s6r
			fout[4*m].i = s5i + s6i

			s11r := s0.r + (mulF32Celt(s7r, yb.r) + mulF32Celt(s8r, ya.r))
			s11i := s0.i + (mulF32Celt(s7i, yb.r) + mulF32Celt(s8i, ya.r))

			s12r := mulF32Celt(s9i, ya.i) - mulF32Celt(s10i, yb.i)
			s12i := mulF32Celt(s10r, yb.i) - mulF32Celt(s9r, ya.i)

			fout[2*m].r = s11r + s12r
			fout[2*m].i = s11i + s12i
			fout[3*m].r = s11r - s12r
			fout[3*m].i = s11i - s12i

			fout = fout[1:]
		}
	}
}

// opusFftImpl mirrors opus_fft_impl (float build; fft_downshift is a no-op).
func opusFftImpl(st *kissFftState, fout []kissFftCpx) {
	var fstride [maxFFTFactors + 1]int
	shift := st.shift
	if shift < 0 {
		shift = 0
	}
	fstride[0] = 1
	L := 0
	m := 0
	for {
		p := int(st.factors[2*L])
		m = int(st.factors[2*L+1])
		fstride[L+1] = fstride[L] * p
		L++
		if m == 1 {
			break
		}
	}
	m = int(st.factors[2*L-1])
	if debugCelt != 0 {
		s := "DBG fft nfft=" + fmt.Sprint(st.nfft) + " shift=" + fmt.Sprint(st.shift) + " factors:"
		for di := 0; di < 2*L; di++ {
			s += " " + fmt.Sprint(int(st.factors[di]))
		}
		println(s)
		s = "DBG fft tw:"
		for di := 0; di < 8; di++ {
			s += " " + fmt.Sprint(st.twiddles[di].r) + "," + fmt.Sprint(st.twiddles[di].i)
		}
		println(s)
	}
	for i := L - 1; i >= 0; i-- {
		var m2 int
		if i != 0 {
			m2 = int(st.factors[2*i-1])
		} else {
			m2 = 1
		}
		switch int(st.factors[2*i]) {
		case 2:
			kfBfly2(fout, m, fstride[i])
		case 4:
			kfBfly4(fout, fstride[i]<<shift, st, m, fstride[i], m2)
		case 3:
			kfBfly3(fout, fstride[i]<<shift, st, m, fstride[i], m2)
		case 5:
			kfBfly5(fout, fstride[i]<<shift, st, m, fstride[i], m2)
		}
		m = m2
	}
}

// opusFftC mirrors opus_fft_c for the non-PFA path.
func opusFftC(st *kissFftState, fin []kissFftCpx, fout []kissFftCpx) {
	scale := st.scale
	for i := 0; i < st.nfft; i++ {
		x := fin[i]
		fout[st.bitrev[i]].r = x.r * scale
		fout[st.bitrev[i]].i = x.i * scale
	}
	opusFftImpl(st, fout)
}

// opusIfftC mirrors opus_ifft_c for the non-PFA path.
func opusIfftC(st *kissFftState, fin []kissFftCpx, fout []kissFftCpx) {
	for i := 0; i < st.nfft; i++ {
		fout[st.bitrev[i]] = fin[i]
	}
	for i := 0; i < st.nfft; i++ {
		fout[i].i = -fout[i].i
	}
	opusFftImpl(st, fout)
	for i := 0; i < st.nfft; i++ {
		fout[i].i = -fout[i].i
	}
}
