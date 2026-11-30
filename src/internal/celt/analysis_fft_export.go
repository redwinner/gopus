package celt

// The tonality analysis (src/analysis.c) runs a 480-point FFT with the static
// mode's first kiss FFT state (celt_mode->mdct.kfft[0]). These helpers expose
// that transform so the top-level opus package can drive the analysis without
// reaching into the mode.

// Cpx is a complex float32 sample, mirroring kiss_fft_cpx.
type Cpx struct {
	R, I float32
}

// AnalysisFft mirrors opus_fft with the analysis FFT state (nfft 480). in and
// out must hold 480 samples.
func AnalysisFft(in, out []Cpx) {
	var fin, fout [480]kissFftCpx
	for i := 0; i < 480; i++ {
		fin[i] = kissFftCpx{r: in[i].R, i: in[i].I}
	}
	opusFftC(fftState48000_960_0, fin[:], fout[:])
	for i := 0; i < 480; i++ {
		out[i] = Cpx{R: fout[i].r, I: fout[i].i}
	}
}
