// Mirrors silk/NSQ.c (the integer noise shaping quantizer the float build
// compiles as silk_NSQ.c: only the C path is used, no SSE4.1 override).
package silk

// NSQ_LPC_BUF_LENGTH from silk/define.h.
const nsqLPCBufLength = maxLPCOrder

// HARM_SHAPE_FIR_TAPS from silk/define.h.
const harmShapeFIRTaps = 3

// noiseShapeQuantizerShortPrediction mirrors
// silk_noise_shape_quantizer_short_prediction_c (silk/NSQ.h): buf32 points at
// sLPC_Q14[idx] and the taps walk backwards from it.
func noiseShapeQuantizerShortPrediction(buf32 []int32, idx int, coef16 []int16, order int) int32 {
	out := int32(order >> 1)
	out = smlawb(out, buf32[idx], int32(coef16[0]))
	out = smlawb(out, buf32[idx-1], int32(coef16[1]))
	out = smlawb(out, buf32[idx-2], int32(coef16[2]))
	out = smlawb(out, buf32[idx-3], int32(coef16[3]))
	out = smlawb(out, buf32[idx-4], int32(coef16[4]))
	out = smlawb(out, buf32[idx-5], int32(coef16[5]))
	out = smlawb(out, buf32[idx-6], int32(coef16[6]))
	out = smlawb(out, buf32[idx-7], int32(coef16[7]))
	out = smlawb(out, buf32[idx-8], int32(coef16[8]))
	out = smlawb(out, buf32[idx-9], int32(coef16[9]))
	if order == 16 {
		out = smlawb(out, buf32[idx-10], int32(coef16[10]))
		out = smlawb(out, buf32[idx-11], int32(coef16[11]))
		out = smlawb(out, buf32[idx-12], int32(coef16[12]))
		out = smlawb(out, buf32[idx-13], int32(coef16[13]))
		out = smlawb(out, buf32[idx-14], int32(coef16[14]))
		out = smlawb(out, buf32[idx-15], int32(coef16[15]))
	}
	return out
}

// nsqNoiseShapeFeedbackLoop mirrors silk_NSQ_noise_shape_feedback_loop_c
// (silk/NSQ.h). data0 is NSQ->sDiff_shp_Q14 (read only), data1 is
// NSQ->sAR2_Q14 (updated in place).
func nsqNoiseShapeFeedbackLoop(data0 *int32, data1 []int32, coef []int16, order int) int32 {
	tmp2 := *data0
	tmp1 := data1[0]
	data1[0] = tmp2

	out := int32(order >> 1)
	out = smlawb(out, tmp2, int32(coef[0]))

	for j := 2; j < order; j += 2 {
		tmp2 = data1[j-1]
		data1[j-1] = tmp1
		out = smlawb(out, tmp1, int32(coef[j-1]))
		tmp1 = data1[j]
		data1[j] = tmp2
		out = smlawb(out, tmp2, int32(coef[j]))
	}
	data1[order-1] = tmp1
	out = smlawb(out, tmp1, int32(coef[order-1]))
	// Q11 -> Q12
	return lshift32(out, 1)
}

// nsq mirrors silk_NSQ_c (silk_NSQ in the C build).
//
//	predCoefQ12  2 * MAX_LPC_ORDER interleaved coefficients
//	ltpCoefQ14   LTP_ORDER * nb_subfr
//	arQ13        MAX_SHAPE_LPC_ORDER * nb_subfr
//	pulses       frame_length entries
func nsq(psEncC *encoderState, sq *nsqState, psIndices *SideInfoIndices, x16 []int16, pulses []int8,
	predCoefQ12 []int16, ltpCoefQ14 []int16, arQ13 []int16,
	harmShapeGainQ14 []int, tiltQ14 []int, lfShpQ14 []int32, gainsQ16 []int32,
	pitchL []int, lambdaQ10 int, ltpScaleQ14 int) {

	sq.randSeed = int32(psIndices.Seed)

	// Set unvoiced lag to the previous one, overwrite later for voiced
	lag := sq.lagPrev

	offsetQ10 := int32(quantizationOffsetsQ10[psIndices.SignalType>>1][psIndices.QuantOffsetType])

	lsfInterpolationFlag := 1
	if psIndices.NLSFInterpCoefQ2 == 4 {
		lsfInterpolationFlag = 0
	}

	sLTPQ15 := make([]int32, psEncC.ltpMemLength+psEncC.frameLength)
	sLTP := make([]int16, psEncC.ltpMemLength+psEncC.frameLength)
	xScQ10 := make([]int32, psEncC.subfrLength)

	// Set up pointers to start of sub frame
	sq.sLTPShpBufIdx = psEncC.ltpMemLength
	sq.sLTPBufIdx = psEncC.ltpMemLength
	pxqIdx := psEncC.ltpMemLength

	for k := 0; k < psEncC.nbSubfr; k++ {
		aQ12 := predCoefQ12[((k>>1)|(1-lsfInterpolationFlag))*maxLPCOrder:]
		bQ14 := ltpCoefQ14[k*ltpOrder:]
		arShpQ13 := arQ13[k*maxShapeLPCOrder:]

		// Noise shape parameters
		harmShapeFIRPackedQ14 := int32(harmShapeGainQ14[k]>>2) | lshift32(int32(harmShapeGainQ14[k]>>1), 16)

		sq.rewhiteFlag = 0
		if int(psIndices.SignalType) == typeVoiced {
			// Voiced
			lag = pitchL[k]

			// Re-whitening
			if k&(3-(lsfInterpolationFlag<<1)) == 0 {
				// Rewhiten with new A coefs
				startIdx := psEncC.ltpMemLength - lag - psEncC.predictLPCOrder - ltpOrder/2
				if startIdx <= 0 {
					panic("silk: nsq: invalid start_idx")
				}

				lpcAnalysisFilter(sLTP[startIdx:], sq.xq[startIdx+k*psEncC.subfrLength:],
					aQ12, psEncC.ltpMemLength-startIdx, psEncC.predictLPCOrder)

				sq.rewhiteFlag = 1
				sq.sLTPBufIdx = psEncC.ltpMemLength
			}
		}

		nsqScaleStates(psEncC, sq, x16[k*psEncC.subfrLength:], xScQ10, sLTP, sLTPQ15, k,
			ltpScaleQ14, gainsQ16, pitchL, int(psIndices.SignalType))

		noiseShapeQuantizer(sq, int(psIndices.SignalType), xScQ10, pulses[k*psEncC.subfrLength:],
			sq.xq[pxqIdx:], sLTPQ15, aQ12, bQ14, arShpQ13, lag, harmShapeFIRPackedQ14, tiltQ14[k],
			lfShpQ14[k], gainsQ16[k], lambdaQ10, offsetQ10, psEncC.subfrLength,
			psEncC.shapingLPCOrder, psEncC.predictLPCOrder)

		pxqIdx += psEncC.subfrLength
	}

	// Update lagPrev for next frame
	sq.lagPrev = pitchL[psEncC.nbSubfr-1]

	// Save quantized speech and noise shaping signals
	copy(sq.xq[:psEncC.ltpMemLength], sq.xq[psEncC.frameLength:psEncC.frameLength+psEncC.ltpMemLength])
	copy(sq.sLTPShpQ14[:psEncC.ltpMemLength],
		sq.sLTPShpQ14[psEncC.frameLength:psEncC.frameLength+psEncC.ltpMemLength])
}

// noiseShapeQuantizer mirrors silk_noise_shape_quantizer (silk/NSQ.c).
func noiseShapeQuantizer(sq *nsqState, signalType int, xScQ10 []int32, pulses []int8, xq []int16,
	sLTPQ15 []int32, aQ12 []int16, bQ14 []int16, arShpQ13 []int16, lag int,
	harmShapeFIRPackedQ14 int32, tiltQ14 int, lfShpQ14 int32, gainQ16 int32, lambdaQ10 int,
	offsetQ10 int32, length int, shapingLPCOrder int, predictLPCOrder int) {

	shpLagPtr := sq.sLTPShpBufIdx - lag + harmShapeFIRTaps/2
	predLagPtr := sq.sLTPBufIdx - lag + ltpOrder/2
	gainQ10 := gainQ16 >> 6

	// Set up short term AR state
	psLPCQ14 := nsqLPCBufLength - 1

	for i := 0; i < length; i++ {
		// Generate dither
		sq.randSeed = silkRand(sq.randSeed)

		// Short-term prediction
		lpcPredQ10 := noiseShapeQuantizerShortPrediction(sq.sLPCQ14[:], psLPCQ14, aQ12, predictLPCOrder)

		// Long-term prediction
		var ltpPredQ13 int32
		if signalType == typeVoiced {
			// Unrolled loop
			// Avoids introducing a bias because silk_SMLAWB() always rounds to -inf
			ltpPredQ13 = 2
			ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[predLagPtr], int32(bQ14[0]))
			ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[predLagPtr-1], int32(bQ14[1]))
			ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[predLagPtr-2], int32(bQ14[2]))
			ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[predLagPtr-3], int32(bQ14[3]))
			ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[predLagPtr-4], int32(bQ14[4]))
			predLagPtr++
		} else {
			ltpPredQ13 = 0
		}

		// Noise shape feedback
		nARQ12 := nsqNoiseShapeFeedbackLoop(&sq.sDiffShpQ14, sq.sAR2Q14[:], arShpQ13, shapingLPCOrder)

		nARQ12 = smlawb(nARQ12, sq.sLFARShpQ14, int32(tiltQ14))

		nLFQ12 := smulwb(sq.sLTPShpQ14[sq.sLTPShpBufIdx-1], lfShpQ14)
		nLFQ12 = smlawt(nLFQ12, sq.sLFARShpQ14, lfShpQ14)

		// Combine prediction and noise shaping signals
		tmp1 := sub32Ovflw(lshift32(lpcPredQ10, 2), nARQ12) // Q12
		tmp1 = sub32Ovflw(tmp1, nLFQ12)                     // Q12
		if lag > 0 {
			// Symmetric, packed FIR coefficients
			nLTPQ13 := smulwb(addSat32(sq.sLTPShpQ14[shpLagPtr], sq.sLTPShpQ14[shpLagPtr-2]), harmShapeFIRPackedQ14)
			nLTPQ13 = smlawt(nLTPQ13, sq.sLTPShpQ14[shpLagPtr-1], harmShapeFIRPackedQ14)
			nLTPQ13 = lshift32(nLTPQ13, 1)
			shpLagPtr++

			tmp2 := ltpPredQ13 - nLTPQ13                                  // Q13
			tmp1 = add32Ovflw(tmp2, lshift32(tmp1, 1))                   // Q13
			tmp1 = rshiftRound(tmp1, 3)                                  // Q10
		} else {
			tmp1 = rshiftRound(tmp1, 2) // Q10
		}

		rQ10 := xScQ10[i] - tmp1 // residual error Q10

		// Flip sign depending on dither
		if sq.randSeed < 0 {
			rQ10 = -rQ10
		}
		rQ10 = limit32(rQ10, -(31 << 10), 30<<10)

		// Find two quantization level candidates and measure their rate-distortion
		q1Q10 := rQ10 - offsetQ10
		q1Q0 := q1Q10 >> 10
		if lambdaQ10 > 2048 {
			// For aggressive RDO, the bias becomes more than one pulse.
			rdoOffset := int32(lambdaQ10/2 - 512)
			if q1Q10 > rdoOffset {
				q1Q0 = (q1Q10 - rdoOffset) >> 10
			} else if q1Q10 < -rdoOffset {
				q1Q0 = (q1Q10 + rdoOffset) >> 10
			} else if q1Q10 < 0 {
				q1Q0 = -1
			} else {
				q1Q0 = 0
			}
		}
		var q2Q10, rd1Q20, rd2Q20 int32
		if q1Q0 > 0 {
			q1Q10 = lshift32(q1Q0, 10) - quantLevelAdjustQ10
			q1Q10 = q1Q10 + offsetQ10
			q2Q10 = q1Q10 + 1024
			rd1Q20 = smulbb(q1Q10, int32(lambdaQ10))
			rd2Q20 = smulbb(q2Q10, int32(lambdaQ10))
		} else if q1Q0 == 0 {
			q1Q10 = offsetQ10
			q2Q10 = q1Q10 + 1024 - quantLevelAdjustQ10
			rd1Q20 = smulbb(q1Q10, int32(lambdaQ10))
			rd2Q20 = smulbb(q2Q10, int32(lambdaQ10))
		} else if q1Q0 == -1 {
			q2Q10 = offsetQ10
			q1Q10 = q2Q10 - (1024 - quantLevelAdjustQ10)
			rd1Q20 = smulbb(-q1Q10, int32(lambdaQ10))
			rd2Q20 = smulbb(q2Q10, int32(lambdaQ10))
		} else { // q1_Q0 < -1
			q1Q10 = lshift32(q1Q0, 10) + quantLevelAdjustQ10
			q1Q10 = q1Q10 + offsetQ10
			q2Q10 = q1Q10 + 1024
			rd1Q20 = smulbb(-q1Q10, int32(lambdaQ10))
			rd2Q20 = smulbb(-q2Q10, int32(lambdaQ10))
		}
		rrQ10 := rQ10 - q1Q10
		rd1Q20 = smlabb(rd1Q20, rrQ10, rrQ10)
		rrQ10 = rQ10 - q2Q10
		rd2Q20 = smlabb(rd2Q20, rrQ10, rrQ10)

		if rd2Q20 < rd1Q20 {
			q1Q10 = q2Q10
		}

		pulses[i] = int8(rshiftRound(q1Q10, 10))

		// Excitation
		excQ14 := lshift32(q1Q10, 4)
		if sq.randSeed < 0 {
			excQ14 = -excQ14
		}

		// Add predictions
		lpcExcQ14 := excQ14 + lshift32(ltpPredQ13, 1)
		xqQ14 := add32Ovflw(lpcExcQ14, lshift32(lpcPredQ10, 4))

		// Scale XQ back to normal level before saving
		xq[i] = int16(sat16(rshiftRound(smulww(xqQ14, gainQ10), 8)))

		// Update states
		psLPCQ14++
		sq.sLPCQ14[psLPCQ14] = xqQ14
		sq.sDiffShpQ14 = sub32Ovflw(xqQ14, lshift32(xScQ10[i], 4))
		sLFARShpQ14 := sub32Ovflw(sq.sDiffShpQ14, lshift32(nARQ12, 2))
		sq.sLFARShpQ14 = sLFARShpQ14

		sq.sLTPShpQ14[sq.sLTPShpBufIdx] = sub32Ovflw(sLFARShpQ14, lshift32(nLFQ12, 2))
		sLTPQ15[sq.sLTPBufIdx] = lshift32(lpcExcQ14, 1)
		sq.sLTPShpBufIdx++
		sq.sLTPBufIdx++

		// Make dither dependent on quantized signal
		sq.randSeed = add32Ovflw(sq.randSeed, int32(pulses[i]))
	}

	// Update LPC synth buffer
	copy(sq.sLPCQ14[:nsqLPCBufLength], sq.sLPCQ14[length:length+nsqLPCBufLength])
}

// nsqScaleStates mirrors silk_nsq_scale_states (silk/NSQ.c).
func nsqScaleStates(psEncC *encoderState, sq *nsqState, x16 []int16, xScQ10 []int32, sLTP []int16,
	sLTPQ15 []int32, subfr int, ltpScaleQ14 int, gainsQ16 []int32, pitchL []int, signalType int) {

	lag := pitchL[subfr]
	invGainQ31 := inverse32varQ(max32(gainsQ16[subfr], 1), 47)

	// Scale input
	invGainQ26 := rshiftRound(invGainQ31, 5)
	for i := 0; i < psEncC.subfrLength; i++ {
		xScQ10[i] = smulww(int32(x16[i]), invGainQ26)
	}

	// After rewhitening the LTP state is un-scaled, so scale with inv_gain_Q16
	if sq.rewhiteFlag != 0 {
		if subfr == 0 {
			// Do LTP downscaling
			invGainQ31 = lshift32(smulwb(invGainQ31, int32(ltpScaleQ14)), 2)
		}
		for i := sq.sLTPBufIdx - lag - ltpOrder/2; i < sq.sLTPBufIdx; i++ {
			sLTPQ15[i] = smulwb(invGainQ31, int32(sLTP[i]))
		}
	}

	// Adjust for changing gain
	if gainsQ16[subfr] != sq.prevGainQ16 {
		gainAdjQ16 := div32varQ(sq.prevGainQ16, gainsQ16[subfr], 16)

		// Scale long-term shaping state
		for i := sq.sLTPShpBufIdx - psEncC.ltpMemLength; i < sq.sLTPShpBufIdx; i++ {
			sq.sLTPShpQ14[i] = smulww(gainAdjQ16, sq.sLTPShpQ14[i])
		}

		// Scale long-term prediction state
		if signalType == typeVoiced && sq.rewhiteFlag == 0 {
			for i := sq.sLTPBufIdx - lag - ltpOrder/2; i < sq.sLTPBufIdx; i++ {
				sLTPQ15[i] = smulww(gainAdjQ16, sLTPQ15[i])
			}
		}

		sq.sLFARShpQ14 = smulww(gainAdjQ16, sq.sLFARShpQ14)
		sq.sDiffShpQ14 = smulww(gainAdjQ16, sq.sDiffShpQ14)

		// Scale short-term prediction and shaping states
		for i := 0; i < nsqLPCBufLength; i++ {
			sq.sLPCQ14[i] = smulww(gainAdjQ16, sq.sLPCQ14[i])
		}
		for i := 0; i < maxShapeLPCOrder; i++ {
			sq.sAR2Q14[i] = smulww(gainAdjQ16, sq.sAR2Q14[i])
		}

		// Save inverse gain
		sq.prevGainQ16 = gainsQ16[subfr]
	}
}
