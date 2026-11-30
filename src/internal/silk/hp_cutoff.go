// Port of opus_encoder.c's hp_cutoff and its float-build silk_biquad_res, which
// the top-level encoder uses instead of dc_reject for OPUS_APPLICATION_VOIP.

package silk

// Variable high-pass tuning constants from silk/tuning_parameters.h.
const (
	// VariableHPMinCutoffHz mirrors VARIABLE_HP_MIN_CUTOFF_HZ.
	VariableHPMinCutoffHz = 60
	// VariableHPSmthCoef2Q16 mirrors SILK_FIX_CONST(VARIABLE_HP_SMTH_COEF2, 16).
	VariableHPSmthCoef2Q16 = 983
)

// verySmall mirrors VERY_SMALL (celt/arch.h) used by silk_biquad_res.
const verySmall float32 = 1e-30

// VariableHPSmth1Q15 returns the encoder's VARIABLE_HP smoothing state, which
// the top-level encoder feeds into its own cutoff smoother.
func (e *Encoder) VariableHPSmth1Q15() int32 {
	return e.stateFxx[0].sCmn.variableHPSmth1Q15
}

// Lin2Log mirrors silk_lin2log.
func Lin2Log(inLin int32) int32 { return lin2log(inLin) }

// Log2Lin mirrors silk_log2lin.
func Log2Lin(inLogQ7 int32) int32 { return log2lin(inLogQ7) }

// SmLawb mirrors silk_SMLAWB.
func SmLawb(a, b, c int32) int32 { return smlawb(a, b, c) }

// HPCutoff mirrors hp_cutoff: a second-order ARMA high-pass whose cutoff is
// derived from a Q19 frequency. hpMem holds two floats per channel.
func HPCutoff(in []float32, cutoffHz int32, out []float32, hpMem *[4]float32, length, channels int, Fs int32) {
	var bQ28 [3]int32
	var aQ28 [2]int32
	fcQ19 := div32_16(smulbb(silkFixConst(1.5*3.14159/1000, 19), cutoffHz), Fs/1000)
	rQ28 := silkFixConst(1.0, 28) - silkFixConst(0.92, 9)*fcQ19

	// b = r * [1; -2; 1]; a = [1; -2*r*(1 - 0.5*Fc^2); r^2].
	bQ28[0] = rQ28
	bQ28[1] = lshift32(-rQ28, 1)
	bQ28[2] = rQ28

	rQ22 := rQ28 >> 6
	aQ28[0] = smulww(rQ22, smulww(fcQ19, fcQ19)-silkFixConst(2.0, 22))
	aQ28[1] = smulww(rQ22, rQ22)

	biquadRes(in, bQ28[:], aQ28[:], hpMem[0:2], out, length, channels)
	if channels == 2 {
		biquadRes(in[1:], bQ28[:], aQ28[:], hpMem[2:4], out[1:], length, channels)
	}
}

// biquadRes mirrors the float build's silk_biquad_res (direct form II
// transposed, two state values per channel).
func biquadRes(in []float32, bQ28, aQ28 []int32, s []float32, out []float32, length, stride int) {
	var a [2]float32
	var b [3]float32
	a[0] = float32(aQ28[0]) * (1.0 / (1 << 28))
	a[1] = float32(aQ28[1]) * (1.0 / (1 << 28))
	b[0] = float32(bQ28[0]) * (1.0 / (1 << 28))
	b[1] = float32(bQ28[1]) * (1.0 / (1 << 28))
	b[2] = float32(bQ28[2]) * (1.0 / (1 << 28))

	for k := 0; k < length; k++ {
		inval := in[k*stride]
		vout := s[0] + mulF32(b[0], inval)
		s[0] = s[1] - mulF32(vout, a[0]) + mulF32(b[1], inval)
		s[1] = -mulF32(vout, a[1]) + mulF32(b[2], inval) + verySmall
		out[k*stride] = vout
	}
}
