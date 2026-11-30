// Mirrors silk/float/find_LTP_FLP.c, silk/float/LTP_scale_ctrl_FLP.c,
// silk/float/find_LPC_FLP.c, silk/float/find_pred_coefs_FLP.c,
// silk/float/residual_energy_FLP.c and the float wrappers of
// silk/float/wrappers_FLP.c used by them.
package silk

import "math"

// findLTPFLP mirrors silk_find_LTP_FLP: computes the weighted correlation
// matrix and vector used for LTP gain quantization. r is the residual buffer and
// rOff the index of its first frame sample (the C r_ptr), so that the negative
// offsets the C code takes stay inside the caller's buffer.
func findLTPFLP(xx []float32, xX []float32, r []float32, rOff int, lag []int, subfrLength, nbSubfr int) {
	xXPtr := 0
	xxPtr := 0
	rPtr := rOff
	for k := 0; k < nbSubfr; k++ {
		lagPtr := rPtr - (lag[k] + ltpOrder/2)
		corrMatrixFLP(r[lagPtr:], subfrLength, ltpOrder, xx[xxPtr:])
		corrVectorFLP(r[lagPtr:], r[rPtr:], subfrLength, ltpOrder, xX[xXPtr:])

		xxVal := float32(energyFLP(r[rPtr:], subfrLength+ltpOrder))
		xxBuf := xx[xxPtr:]
		temp := 1.0 / maxFloat32(xxVal, ltpCorrInvMax*0.5*(xxBuf[0]+xxBuf[24])+1.0)
		scaleVectorFLP(xxBuf, temp, ltpOrder*ltpOrder)
		scaleVectorFLP(xX[xXPtr:], temp, ltpOrder)

		rPtr += subfrLength
		xxPtr += ltpOrder * ltpOrder
		xXPtr += ltpOrder
	}
}

// quantLTPGainsFLP mirrors silk_quant_LTP_gains_FLP: converts the float
// correlations to Q17, quantizes with the integer VQ and converts back to Q14.
func quantLTPGainsFLP(b []float32, cbkIndex []int8, periodicityIndex *int8, sumLogGainQ7 *int32,
	predGainDB *float32, xx, xX []float32, subfrLen, nbSubfr int) {
	var (
		bQ14   [maxNbSubfr * ltpOrder]int16
		xxQ17  [maxNbSubfr * ltpOrder * ltpOrder]int32
		xXQ17  [maxNbSubfr * ltpOrder]int32
		predQ7 int
	)

	for i := 0; i < nbSubfr*ltpOrder*ltpOrder; i++ {
		xxQ17[i] = silkFloat2Int(xx[i] * 131072.0)
	}
	for i := 0; i < nbSubfr*ltpOrder; i++ {
		xXQ17[i] = silkFloat2Int(xX[i] * 131072.0)
	}

	quantLTPGains(bQ14[:], cbkIndex, periodicityIndex, sumLogGainQ7, &predQ7,
		xxQ17[:nbSubfr*ltpOrder*ltpOrder], xXQ17[:nbSubfr*ltpOrder], subfrLen, nbSubfr)

	for i := 0; i < nbSubfr*ltpOrder; i++ {
		b[i] = float32(bQ14[i]) / float32(1<<14)
	}
	*predGainDB = float32(predQ7) * (1.0 / 128.0)
}

// ltpScaleCtrlFLP mirrors silk_LTP_scale_ctrl_FLP: controls LTP scaling based
// on packet loss and signal-to-noise ratio.
func ltpScaleCtrlFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP, condCoding int) {
	sCmn := &psEnc.sCmn

	if condCoding == codeIndependently {
		// Only scale if first frame in packet.
		roundLoss := int32(sCmn.packetLossPerc * sCmn.nFramesPerPacket)
		if sCmn.lbrrFlag != 0 {
			// LBRR reduces the effective loss. In practice, it does not square
			// the loss because losses aren't independent, but that still seems
			// to work best. We also never go below 2%.
			roundLoss = 2 + smulbb(roundLoss, roundLoss)/100
		}
		predLossQ7 := smulbb(int32(psEncCtrl.ltpRedCodGain), roundLoss)
		snrDBQ7 := int32(sCmn.snrDBQ7)
		sCmn.indices.LTPScaleIndex = 0
		if predLossQ7 > log2lin(2900-snrDBQ7) {
			sCmn.indices.LTPScaleIndex = 1
		}
		if predLossQ7 > log2lin(3900-snrDBQ7) {
			sCmn.indices.LTPScaleIndex++
		}
	} else {
		// Default is minimum scaling.
		sCmn.indices.LTPScaleIndex = 0
	}

	psEncCtrl.ltpScale = float32(ltpScalesTableQ14[sCmn.indices.LTPScaleIndex]) / 16384.0
}

// a2nlsfFLP mirrors silk_A2NLSF_FLP: float AR coefficients to NLSFs via the
// integer A2NLSF.
func a2nlsfFLP(nlsfQ15 []int16, pAR []float32, lpcOrder int) {
	var aFixQ16 [maxLPCOrder]int32
	for i := 0; i < lpcOrder; i++ {
		aFixQ16[i] = silkFloat2Int(pAR[i] * 65536.0)
	}
	a2nlsf(nlsfQ15, aFixQ16[:lpcOrder], lpcOrder)
}

// nlsf2aFLP mirrors silk_NLSF2A_FLP: NLSFs to float AR coefficients.
func nlsf2aFLP(pAR []float32, nlsfQ15 []int16, lpcOrder int) {
	var aFixQ12 [maxLPCOrder]int16
	nlsf2A(aFixQ12[:], nlsfQ15, lpcOrder)
	for i := 0; i < lpcOrder; i++ {
		pAR[i] = float32(aFixQ12[i]) * (1.0 / 4096.0)
	}
}

// findLPCFLP mirrors silk_find_LPC_FLP: LPC analysis with optional NLSF
// interpolation search.
func findLPCFLP(psEncC *encoderState, nlsfQ15 []int16, x []float32, minInvGain float32) {
	var a, aTmp [maxLPCOrder]float32
	var nlsf0Q15 [maxLPCOrder]int16
	var lpcRes [maxFrameLength + maxNbSubfr*maxLPCOrder]float32

	subfrLength := psEncC.subfrLength + psEncC.predictLPCOrder

	// Default: No interpolation.
	psEncC.indices.NLSFInterpCoefQ2 = 4

	// Burg AR analysis for the full frame.
	resNrg := burgModifiedFLP(a[:], x, minInvGain, subfrLength, psEncC.nbSubfr, psEncC.predictLPCOrder)

	if psEncC.useInterpolatedNLSFs != 0 && psEncC.firstFrameAfterReset == 0 && psEncC.nbSubfr == maxNbSubfr {
		// Optimal solution for last 10 ms; subtract residual energy here, as
		// that's easier than adding it to the residual energy of the first 10 ms
		// in each iteration of the search below.
		halfOff := (maxNbSubfr / 2) * subfrLength
		resNrg -= burgModifiedFLP(aTmp[:], x[halfOff:], minInvGain, subfrLength, maxNbSubfr/2, psEncC.predictLPCOrder)

		// Convert to NLSFs.
		a2nlsfFLP(nlsfQ15, aTmp[:], psEncC.predictLPCOrder)

		order := psEncC.predictLPCOrder

		// Search over interpolation indices to find the one with lowest residual
		// energy.
		resNrg2nd := float32(math.MaxFloat32)
		for k := 3; k >= 0; k-- {
			// Interpolate NLSFs for first half.
			interpolate(nlsf0Q15[:], psEncC.prevNLSFqQ15[:], nlsfQ15, k, order)

			// Convert to LPC for residual energy evaluation.
			nlsf2aFLP(aTmp[:], nlsf0Q15[:], order)

			// Calculate residual energy with LSF interpolation.
			lpcAnalysisFilterFLP(lpcRes[:], aTmp[:], x, 2*subfrLength, order)
			resNrgInterp := float32(energyFLP(lpcRes[order:], subfrLength-order) +
				energyFLP(lpcRes[order+subfrLength:], subfrLength-order))

			// Determine whether current interpolated NLSFs are best so far.
			if resNrgInterp < resNrg {
				// Interpolation has lower residual energy.
				resNrg = resNrgInterp
				psEncC.indices.NLSFInterpCoefQ2 = int8(k)
			} else if resNrgInterp > resNrg2nd {
				// No reason to continue iterating - residual energies will
				// continue to climb.
				break
			}
			resNrg2nd = resNrgInterp
		}
	}

	if psEncC.indices.NLSFInterpCoefQ2 == 4 {
		// NLSF interpolation is currently inactive, calculate NLSFs from full
		// frame AR coefficients.
		a2nlsfFLP(nlsfQ15, a[:], psEncC.predictLPCOrder)
	}
}

// processNLSFsFLP mirrors silk_process_NLSFs_FLP.
func processNLSFsFLP(psEncC *encoderState, predCoef *[2][maxLPCOrder]float32,
	nlsfQ15 []int16, prevNLSFqQ15 []int16) {
	var predCoefQ12 [2][maxLPCOrder]int16

	processNLSFs(psEncC, &predCoefQ12, nlsfQ15, prevNLSFqQ15)

	for j := 0; j < 2; j++ {
		for i := 0; i < psEncC.predictLPCOrder; i++ {
			predCoef[j][i] = float32(predCoefQ12[j][i]) * (1.0 / 4096.0)
		}
	}
}

// residualEnergyFLP mirrors silk_residual_energy_FLP: residual energies of the
// input subframes for the two frame halves.
func residualEnergyFLP(nrgs []float32, x []float32, a [2][]float32, gains []float32,
	subfrLength, nbSubfr, lpcOrder int) {
	var lpcRes [maxFrameLength + maxNbSubfr*maxLPCOrder]float32

	shift := lpcOrder + subfrLength

	// Filter input to create the LPC residual for each frame half, and measure
	// subframe energies.
	lpcAnalysisFilterFLP(lpcRes[:], a[0], x, 2*shift, lpcOrder)
	lpcResPtr := lpcOrder
	nrgs[0] = float32(float64(gains[0]*gains[0]) * energyFLP(lpcRes[lpcResPtr:], subfrLength))
	nrgs[1] = float32(float64(gains[1]*gains[1]) * energyFLP(lpcRes[lpcResPtr+shift:], subfrLength))

	if nbSubfr == maxNbSubfr {
		lpcAnalysisFilterFLP(lpcRes[:], a[1], x[2*shift:], 2*shift, lpcOrder)
		nrgs[2] = float32(float64(gains[2]*gains[2]) * energyFLP(lpcRes[lpcResPtr:], subfrLength))
		nrgs[3] = float32(float64(gains[3]*gains[3]) * energyFLP(lpcRes[lpcResPtr+shift:], subfrLength))
	}
}

// findPredCoefsFLP mirrors silk_find_pred_coefs_FLP: finds the LPC and LTP
// coefficients. resPitch is the res_pitch buffer (frame start at
// ltpMemLength); the speech signal is psEnc.xBuf, whose frame start is also
// ltpMemLength (the C x_frame pointer).
func findPredCoefsFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP,
	resPitch []float32, condCoding int) {
	sCmn := &psEnc.sCmn
	x := psEnc.xBuf[:]
	xOff := sCmn.ltpMemLength

	var (
		xxLtp    [maxNbSubfr * ltpOrder * ltpOrder]float32
		xXLtp    [maxNbSubfr * ltpOrder]float32
		invGains [maxNbSubfr]float32
		// Set to NLSF_Q15 to zero so we don't copy junk to the state.
		nlsfQ15  [maxLPCOrder]int16
		lpcInPre [maxNbSubfr*maxLPCOrder + maxFrameLength]float32
	)

	// Weighting for weighted least squares.
	for i := 0; i < sCmn.nbSubfr; i++ {
		invGains[i] = 1.0 / psEncCtrl.gains[i]
	}

	xPreOff := -sCmn.predictLPCOrder

	if sCmn.indices.SignalType == typeVoiced {
		// VOICED
		// LTP analysis.
		findLTPFLP(xxLtp[:], xXLtp[:], resPitch, sCmn.ltpMemLength, psEncCtrl.pitchL[:], sCmn.subfrLength, sCmn.nbSubfr)

		// Quantize LTP gain parameters.
		var ltpRedCodGain float32
		quantLTPGainsFLP(psEncCtrl.ltpCoef[:], sCmn.indices.LTPIndex[:], &sCmn.indices.PERIndex,
			&sCmn.sumLogGainQ7, &ltpRedCodGain, xxLtp[:], xXLtp[:], sCmn.subfrLength, sCmn.nbSubfr)
		psEncCtrl.ltpRedCodGain = ltpRedCodGain

		// Control LTP scaling.
		ltpScaleCtrlFLP(psEnc, psEncCtrl, condCoding)

		// Create LTP residual.
		ltpAnalysisFilterFLP(lpcInPre[:], x, xOff, psEncCtrl.ltpCoef[:], psEncCtrl.pitchL[:],
			invGains[:], sCmn.subfrLength, sCmn.nbSubfr, sCmn.predictLPCOrder)
	} else {
		// UNVOICED
		// Create signal with prepended subframes, scaled by inverse gains.
		xPtr := xOff + xPreOff
		xPrePtr := 0
		for i := 0; i < sCmn.nbSubfr; i++ {
			n := sCmn.subfrLength + sCmn.predictLPCOrder
			scaleCopyVectorFLP(lpcInPre[xPrePtr:], x[xPtr:], invGains[i], n)
			xPrePtr += n
			xPtr += sCmn.subfrLength
		}
		for i := range psEncCtrl.ltpCoef {
			psEncCtrl.ltpCoef[i] = 0
		}
		psEncCtrl.ltpRedCodGain = 0
		sCmn.sumLogGainQ7 = 0
	}

	// Limit on total predictive coding gain.
	var minInvGain float32
	if sCmn.firstFrameAfterReset != 0 {
		minInvGain = 1.0 / maxPredictionPowerGainAfterReset
	} else {
		minInvGain = float32(math.Pow(2, float64(psEncCtrl.ltpRedCodGain/3))) / maxPredictionPowerGain
		minInvGain /= 0.25 + 0.75*psEncCtrl.codingQuality
	}

	// LPC_in_pre contains the LTP-filtered input for voiced, and the unfiltered
	// input for unvoiced.
	findLPCFLP(sCmn, nlsfQ15[:], lpcInPre[:], minInvGain)

	// Quantize LSFs.
	processNLSFsFLP(sCmn, &psEncCtrl.predCoef, nlsfQ15[:], sCmn.prevNLSFqQ15[:])

	// Calculate residual energy using quantized LPC coefficients.
	residualEnergyFLP(psEncCtrl.resNrg[:], lpcInPre[:],
		[2][]float32{psEncCtrl.predCoef[0][:], psEncCtrl.predCoef[1][:]},
		psEncCtrl.gains[:], sCmn.subfrLength, sCmn.nbSubfr, sCmn.predictLPCOrder)

	// Copy to prediction struct for use in next frame for interpolation.
	copy(sCmn.prevNLSFqQ15[:], nlsfQ15[:])
}
