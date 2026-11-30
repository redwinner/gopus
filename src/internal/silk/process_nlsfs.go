// Mirrors silk/process_NLSFs.c.
package silk

// processNLSFs mirrors silk_process_NLSFs: limits, stabilizes, converts and
// quantizes the NLSFs, writing the LPC coefficients for both frame halves.
func processNLSFs(psEncC *encoderState, predCoefQ12 *[2][maxLPCOrder]int16,
	pNLSFQ15 []int16, prevNLSFqQ15 []int16) {
	var (
		iSQrQ15       int16
		pNLSF0TempQ15 [maxLPCOrder]int16
		pNLSFWQW      [maxLPCOrder]int16
		pNLSFW0TempQW [maxLPCOrder]int16
		doInterpolate int
		i             int
	)

	order := psEncC.predictLPCOrder

	// Calculate mu values.
	// NLSF_mu = 0.003 - 0.0015 * psEnc->speech_activity;
	NLSFmuQ20 := smlawb(silkFixConst(0.003, 20), silkFixConst(-0.001, 28), int32(psEncC.speechActivityQ8))
	if psEncC.nbSubfr == 2 {
		// Multiply by 1.5 for 10 ms packets.
		NLSFmuQ20 = addRshift32(NLSFmuQ20, NLSFmuQ20, 1)
	}

	// Calculate NLSF weights.
	nlsfVQWeightsLaroia(pNLSFWQW[:], pNLSFQ15, order)

	// Update NLSF weights for interpolated NLSFs.
	doInterpolate = 0
	if psEncC.useInterpolatedNLSFs == 1 && psEncC.indices.NLSFInterpCoefQ2 < 4 {
		doInterpolate = 1
	}

	if doInterpolate != 0 {
		// Calculate the interpolated NLSF vector for the first half.
		interpolate(pNLSF0TempQ15[:], prevNLSFqQ15, pNLSFQ15, int(psEncC.indices.NLSFInterpCoefQ2), order)

		// Calculate first half NLSF weights for the interpolated NLSFs.
		nlsfVQWeightsLaroia(pNLSFW0TempQW[:], pNLSF0TempQ15[:], order)

		// Update NLSF weights with contribution from first half.
		iSQrQ15 = int16(smulbb(int32(psEncC.indices.NLSFInterpCoefQ2), int32(psEncC.indices.NLSFInterpCoefQ2)) << 11)
		for i = 0; i < order; i++ {
			pNLSFWQW[i] = int16((int32(pNLSFWQW[i]) >> 1) + (smulbb(int32(pNLSFW0TempQW[i]), int32(iSQrQ15)) >> 16))
		}
	}

	nlsfEncode(psEncC.indices.NLSFIndices[:], pNLSFQ15, psEncC.psNLSFCB, pNLSFWQW[:],
		int(NLSFmuQ20), psEncC.nlsfMSVQSurvivors, int(psEncC.indices.SignalType))

	// Convert quantized NLSFs back to LPC coefficients.
	nlsf2A(predCoefQ12[1][:], pNLSFQ15, order)

	if doInterpolate != 0 {
		// Calculate the interpolated, quantized LSF vector for the first half.
		interpolate(pNLSF0TempQ15[:], prevNLSFqQ15, pNLSFQ15, int(psEncC.indices.NLSFInterpCoefQ2), order)

		// Convert back to LPC coefficients.
		nlsf2A(predCoefQ12[0][:], pNLSF0TempQ15[:], order)
	} else {
		// Copy LPC coefficients for first half from second half.
		copy(predCoefQ12[0][:order], predCoefQ12[1][:order])
	}
}
