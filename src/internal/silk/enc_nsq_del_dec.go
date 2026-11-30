// Mirrors silk/NSQ_del_dec.c (the integer delayed-decision noise shaping
// quantizer the float build compiles as silk_NSQ_del_dec.c).
package silk

// DECISION_DELAY from silk/define.h.
const decisionDelayMax = 40

// nsqDelDecStruct mirrors NSQ_del_dec_struct.
type nsqDelDecStruct struct {
	sLPCQ14   [maxSubFrameLength + nsqLPCBufLength]int32
	randState [decisionDelayMax]int32
	qQ10      [decisionDelayMax]int32
	xqQ14     [decisionDelayMax]int32
	predQ15   [decisionDelayMax]int32
	shapeQ14  [decisionDelayMax]int32
	sAR2Q14   [maxShapeLPCOrder]int32
	lfARQ14   int32
	diffQ14   int32
	seed      int32
	seedInit  int32
	rdQ10     int32
}

// copyFrom mirrors
//
//	silk_memcpy( ( (opus_int32 *)&psDelDec[ dst ] ) + i,
//	             ( (opus_int32 *)&psDelDec[ src ] ) + i,
//	             sizeof( NSQ_del_dec_struct ) - i * sizeof( opus_int32) )
//
// all members are opus_int32 and sLPC_Q14 is the first member, so the byte
// copy starts at sLPCQ14[i] and runs through the end of the struct.
func (d *nsqDelDecStruct) copyFrom(src *nsqDelDecStruct, i int) {
	copy(d.sLPCQ14[i:], src.sLPCQ14[i:])
	d.randState = src.randState
	d.qQ10 = src.qQ10
	d.xqQ14 = src.xqQ14
	d.predQ15 = src.predQ15
	d.shapeQ14 = src.shapeQ14
	d.sAR2Q14 = src.sAR2Q14
	d.lfARQ14 = src.lfARQ14
	d.diffQ14 = src.diffQ14
	d.seed = src.seed
	d.seedInit = src.seedInit
	d.rdQ10 = src.rdQ10
}

// nsqSampleStruct mirrors NSQ_sample_struct.
type nsqSampleStruct struct {
	qQ10       int32
	rdQ10      int32
	xqQ14      int32
	lfARQ14    int32
	diffQ14    int32
	sLTPShpQ14 int32
	lpcExcQ14  int32
}

// nsqSamplePair mirrors NSQ_sample_pair.
type nsqSamplePair [2]nsqSampleStruct

// nsqDelDec mirrors silk_NSQ_del_dec_c (silk_NSQ_del_dec in the C build).
func nsqDelDec(psEncC *encoderState, sq *nsqState, psIndices *SideInfoIndices, x16 []int16,
	pulses []int8, predCoefQ12 []int16, ltpCoefQ14 []int16, arQ13 []int16,
	harmShapeGainQ14 []int, tiltQ14 []int, lfShpQ14 []int32, gainsQ16 []int32,
	pitchL []int, lambdaQ10 int, ltpScaleQ14 int) {

	// Set unvoiced lag to the previous one, overwrite later for voiced
	lag := sq.lagPrev

	// Initialize delayed decision states
	psDelDec := make([]nsqDelDecStruct, psEncC.nStatesDelayedDecision)
	for k := 0; k < psEncC.nStatesDelayedDecision; k++ {
		psDD := &psDelDec[k]
		psDD.seed = int32((k + int(psIndices.Seed)) & 3)
		psDD.seedInit = psDD.seed
		psDD.rdQ10 = 0
		psDD.lfARQ14 = sq.sLFARShpQ14
		psDD.diffQ14 = sq.sDiffShpQ14
		psDD.shapeQ14[0] = sq.sLTPShpQ14[psEncC.ltpMemLength-1]
		copy(psDD.sLPCQ14[:nsqLPCBufLength], sq.sLPCQ14[:nsqLPCBufLength])
		copy(psDD.sAR2Q14[:], sq.sAR2Q14[:])
	}

	offsetQ10 := int32(quantizationOffsetsQ10[psIndices.SignalType>>1][psIndices.QuantOffsetType])
	smplBufIdx := 0 // index of oldest samples

	decisionDelay := minInt(decisionDelayMax, psEncC.subfrLength)

	// For voiced frames limit the decision delay to lower than the pitch lag
	if int(psIndices.SignalType) == typeVoiced {
		for k := 0; k < psEncC.nbSubfr; k++ {
			decisionDelay = minInt(decisionDelay, pitchL[k]-ltpOrder/2-1)
		}
	} else {
		if lag > 0 {
			decisionDelay = minInt(decisionDelay, lag-ltpOrder/2-1)
		}
	}

	lsfInterpolationFlag := 1
	if psIndices.NLSFInterpCoefQ2 == 4 {
		lsfInterpolationFlag = 0
	}

	sLTPQ15 := make([]int32, psEncC.ltpMemLength+psEncC.frameLength)
	sLTP := make([]int16, psEncC.ltpMemLength+psEncC.frameLength)
	xScQ10 := make([]int32, psEncC.subfrLength)
	delayedGainQ10 := make([]int32, decisionDelayMax)

	// Set up pointers to start of sub frame
	pxqIdx := psEncC.ltpMemLength
	sq.sLTPShpBufIdx = psEncC.ltpMemLength
	sq.sLTPBufIdx = psEncC.ltpMemLength
	subfr := 0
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
				if k == 2 {
					// RESET DELAYED DECISIONS
					// Find winner
					rdminQ10 := psDelDec[0].rdQ10
					winnerInd := 0
					for i := 1; i < psEncC.nStatesDelayedDecision; i++ {
						if psDelDec[i].rdQ10 < rdminQ10 {
							rdminQ10 = psDelDec[i].rdQ10
							winnerInd = i
						}
					}
					for i := 0; i < psEncC.nStatesDelayedDecision; i++ {
						if i != winnerInd {
							psDelDec[i].rdQ10 += int32Max >> 4
						}
					}

					// Copy final part of signals from winner state to output and long-term filter states
					psDD := &psDelDec[winnerInd]
					lastSmpleIdx := smplBufIdx + decisionDelay
					pulsesIdx := k * psEncC.subfrLength
					for i := 0; i < decisionDelay; i++ {
						lastSmpleIdx = (lastSmpleIdx - 1) % decisionDelayMax
						if lastSmpleIdx < 0 {
							lastSmpleIdx += decisionDelayMax
						}
						pulses[pulsesIdx+i-decisionDelay] = int8(rshiftRound(psDD.qQ10[lastSmpleIdx], 10))
						sq.xq[pxqIdx+i-decisionDelay] = int16(sat16(rshiftRound(
							smulww(psDD.xqQ14[lastSmpleIdx], gainsQ16[1]), 14)))
						sq.sLTPShpQ14[sq.sLTPShpBufIdx-decisionDelay+i] = psDD.shapeQ14[lastSmpleIdx]
					}

					subfr = 0
				}

				// Rewhiten with new A coefs
				startIdx := psEncC.ltpMemLength - lag - psEncC.predictLPCOrder - ltpOrder/2
				if startIdx <= 0 {
					panic("silk: nsqDelDec: invalid start_idx")
				}

				lpcAnalysisFilter(sLTP[startIdx:], sq.xq[startIdx+k*psEncC.subfrLength:],
					aQ12, psEncC.ltpMemLength-startIdx, psEncC.predictLPCOrder)

				sq.sLTPBufIdx = psEncC.ltpMemLength
				sq.rewhiteFlag = 1
			}
		}

		nsqDelDecScaleStates(psEncC, sq, psDelDec, x16[k*psEncC.subfrLength:], xScQ10, sLTP, sLTPQ15, k,
			psEncC.nStatesDelayedDecision, ltpScaleQ14, gainsQ16, pitchL, int(psIndices.SignalType),
			decisionDelay)

		noiseShapeQuantizerDelDec(sq, psDelDec, int(psIndices.SignalType), xScQ10, pulses,
			k*psEncC.subfrLength, sq.xq[:], pxqIdx, sLTPQ15, delayedGainQ10, aQ12, bQ14, arShpQ13, lag,
			harmShapeFIRPackedQ14, tiltQ14[k], lfShpQ14[k], gainsQ16[k], lambdaQ10, offsetQ10,
			psEncC.subfrLength, subfr, psEncC.shapingLPCOrder, psEncC.predictLPCOrder,
			psEncC.warpingQ16, psEncC.nStatesDelayedDecision, &smplBufIdx, decisionDelay)

		subfr++
		pxqIdx += psEncC.subfrLength
	}

	// Find winner
	rdminQ10 := psDelDec[0].rdQ10
	winnerInd := 0
	for k := 1; k < psEncC.nStatesDelayedDecision; k++ {
		if psDelDec[k].rdQ10 < rdminQ10 {
			rdminQ10 = psDelDec[k].rdQ10
			winnerInd = k
		}
	}

	// Copy final part of signals from winner state to output and long-term filter states
	psDD := &psDelDec[winnerInd]
	psIndices.Seed = int8(psDD.seedInit)
	lastSmpleIdx := smplBufIdx + decisionDelay
	gainQ10 := gainsQ16[psEncC.nbSubfr-1] >> 6
	pulsesIdx := psEncC.frameLength
	for i := 0; i < decisionDelay; i++ {
		lastSmpleIdx = (lastSmpleIdx - 1) % decisionDelayMax
		if lastSmpleIdx < 0 {
			lastSmpleIdx += decisionDelayMax
		}

		pulses[pulsesIdx+i-decisionDelay] = int8(rshiftRound(psDD.qQ10[lastSmpleIdx], 10))
		sq.xq[pxqIdx+i-decisionDelay] = int16(sat16(rshiftRound(
			smulww(psDD.xqQ14[lastSmpleIdx], gainQ10), 8)))
		sq.sLTPShpQ14[sq.sLTPShpBufIdx-decisionDelay+i] = psDD.shapeQ14[lastSmpleIdx]
	}
	copy(sq.sLPCQ14[:nsqLPCBufLength],
		psDD.sLPCQ14[psEncC.subfrLength:psEncC.subfrLength+nsqLPCBufLength])
	copy(sq.sAR2Q14[:], psDD.sAR2Q14[:])

	// Update states
	sq.sLFARShpQ14 = psDD.lfARQ14
	sq.sDiffShpQ14 = psDD.diffQ14
	sq.lagPrev = pitchL[psEncC.nbSubfr-1]

	// Save quantized speech signal
	copy(sq.xq[:psEncC.ltpMemLength], sq.xq[psEncC.frameLength:psEncC.frameLength+psEncC.ltpMemLength])
	copy(sq.sLTPShpQ14[:psEncC.ltpMemLength],
		sq.sLTPShpQ14[psEncC.frameLength:psEncC.frameLength+psEncC.ltpMemLength])
}

// noiseShapeQuantizerDelDec mirrors silk_noise_shape_quantizer_del_dec
// (silk/NSQ_del_dec.c). pulses and xq are indexed through their C base
// pointers (pulsesIx / xqIx), which allows the negative offsets the delayed
// decision output uses.
func noiseShapeQuantizerDelDec(sq *nsqState, psDelDec []nsqDelDecStruct, signalType int, xQ10 []int32,
	pulses []int8, pulsesIx int, xq []int16, xqIx int, sLTPQ15 []int32, delayedGainQ10 []int32,
	aQ12 []int16, bQ14 []int16, arShpQ13 []int16, lag int, harmShapeFIRPackedQ14 int32,
	tiltQ14 int, lfShpQ14 int32, gainQ16 int32, lambdaQ10 int, offsetQ10 int32, length int,
	subfr int, shapingLPCOrder int, predictLPCOrder int, warpingQ16 int, nStatesDelayedDecision int,
	smplBufIdx *int, decisionDelay int) {

	psSampleState := make([]nsqSamplePair, nStatesDelayedDecision)

	shpLagPtr := sq.sLTPShpBufIdx - lag + harmShapeFIRTaps/2
	predLagPtr := sq.sLTPBufIdx - lag + ltpOrder/2
	gainQ10 := gainQ16 >> 6

	for i := 0; i < length; i++ {
		// Perform common calculations used in all states

		// Long-term prediction
		var ltpPredQ14 int32
		if signalType == typeVoiced {
			// Unrolled loop
			// Avoids introducing a bias because silk_SMLAWB() always rounds to -inf
			ltpPredQ14 = 2
			ltpPredQ14 = smlawb(ltpPredQ14, sLTPQ15[predLagPtr], int32(bQ14[0]))
			ltpPredQ14 = smlawb(ltpPredQ14, sLTPQ15[predLagPtr-1], int32(bQ14[1]))
			ltpPredQ14 = smlawb(ltpPredQ14, sLTPQ15[predLagPtr-2], int32(bQ14[2]))
			ltpPredQ14 = smlawb(ltpPredQ14, sLTPQ15[predLagPtr-3], int32(bQ14[3]))
			ltpPredQ14 = smlawb(ltpPredQ14, sLTPQ15[predLagPtr-4], int32(bQ14[4]))
			ltpPredQ14 = lshift32(ltpPredQ14, 1) // Q13 -> Q14
			predLagPtr++
		} else {
			ltpPredQ14 = 0
		}

		// Long-term shaping
		var nLTPQ14 int32
		if lag > 0 {
			// Symmetric, packed FIR coefficients
			nLTPQ14 = smulwb(addSat32(sq.sLTPShpQ14[shpLagPtr], sq.sLTPShpQ14[shpLagPtr-2]), harmShapeFIRPackedQ14)
			nLTPQ14 = smlawt(nLTPQ14, sq.sLTPShpQ14[shpLagPtr-1], harmShapeFIRPackedQ14)
			nLTPQ14 = ltpPredQ14 - lshift32(nLTPQ14, 2) // Q12 -> Q14
			shpLagPtr++
		} else {
			nLTPQ14 = 0
		}

		for k := 0; k < nStatesDelayedDecision; k++ {
			// Delayed decision state
			psDD := &psDelDec[k]

			// Sample state
			psSS := &psSampleState[k]

			// Generate dither
			psDD.seed = silkRand(psDD.seed)

			// Pointer used in short term prediction and shaping
			psLPCQ14 := nsqLPCBufLength - 1 + i
			// Short-term prediction
			lpcPredQ14 := noiseShapeQuantizerShortPrediction(psDD.sLPCQ14[:], psLPCQ14, aQ12, predictLPCOrder)
			lpcPredQ14 = lshift32(lpcPredQ14, 4) // Q10 -> Q14

			// Noise shape feedback
			// Output of lowpass section
			tmp2 := smlawb(psDD.diffQ14, psDD.sAR2Q14[0], int32(warpingQ16))
			// Output of allpass section
			tmp1 := smlawb(psDD.sAR2Q14[0], sub32Ovflw(psDD.sAR2Q14[1], tmp2), int32(warpingQ16))
			psDD.sAR2Q14[0] = tmp2
			nARQ14 := int32(shapingLPCOrder >> 1)
			nARQ14 = smlawb(nARQ14, tmp2, int32(arShpQ13[0]))
			// Loop over allpass sections
			for j := 2; j < shapingLPCOrder; j += 2 {
				// Output of allpass section
				tmp2 = smlawb(psDD.sAR2Q14[j-1], sub32Ovflw(psDD.sAR2Q14[j+0], tmp1), int32(warpingQ16))
				psDD.sAR2Q14[j-1] = tmp1
				nARQ14 = smlawb(nARQ14, tmp1, int32(arShpQ13[j-1]))
				// Output of allpass section
				tmp1 = smlawb(psDD.sAR2Q14[j+0], sub32Ovflw(psDD.sAR2Q14[j+1], tmp2), int32(warpingQ16))
				psDD.sAR2Q14[j+0] = tmp2
				nARQ14 = smlawb(nARQ14, tmp2, int32(arShpQ13[j]))
			}
			psDD.sAR2Q14[shapingLPCOrder-1] = tmp1
			nARQ14 = smlawb(nARQ14, tmp1, int32(arShpQ13[shapingLPCOrder-1]))

			nARQ14 = lshift32(nARQ14, 1) // Q11 -> Q12
			nARQ14 = smlawb(nARQ14, psDD.lfARQ14, int32(tiltQ14)) // Q12
			nARQ14 = lshift32(nARQ14, 2)                          // Q12 -> Q14

			nLFQ14 := smulwb(psDD.shapeQ14[*smplBufIdx], lfShpQ14) // Q12
			nLFQ14 = smlawt(nLFQ14, psDD.lfARQ14, lfShpQ14)        // Q12
			nLFQ14 = lshift32(nLFQ14, 2)                           // Q12 -> Q14

			// Input minus prediction plus noise feedback
			// r = x[ i ] - LTP_pred - LPC_pred + n_AR + n_Tilt + n_LF + n_LTP
			tmp1 = addSat32(nARQ14, nLFQ14)               // Q14
			tmp2 = add32Ovflw(nLTPQ14, lpcPredQ14)        // Q13
			tmp1 = subSat32(tmp2, tmp1)                   // Q13
			tmp1 = rshiftRound(tmp1, 4)                   // Q10

			rQ10 := xQ10[i] - tmp1 // residual error Q10

			// Flip sign depending on dither
			if psDD.seed < 0 {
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
			var q2Q10, rd1Q10, rd2Q10 int32
			if q1Q0 > 0 {
				q1Q10 = lshift32(q1Q0, 10) - quantLevelAdjustQ10
				q1Q10 = q1Q10 + offsetQ10
				q2Q10 = q1Q10 + 1024
				rd1Q10 = smulbb(q1Q10, int32(lambdaQ10))
				rd2Q10 = smulbb(q2Q10, int32(lambdaQ10))
			} else if q1Q0 == 0 {
				q1Q10 = offsetQ10
				q2Q10 = q1Q10 + 1024 - quantLevelAdjustQ10
				rd1Q10 = smulbb(q1Q10, int32(lambdaQ10))
				rd2Q10 = smulbb(q2Q10, int32(lambdaQ10))
			} else if q1Q0 == -1 {
				q2Q10 = offsetQ10
				q1Q10 = q2Q10 - (1024 - quantLevelAdjustQ10)
				rd1Q10 = smulbb(-q1Q10, int32(lambdaQ10))
				rd2Q10 = smulbb(q2Q10, int32(lambdaQ10))
			} else { // q1_Q0 < -1
				q1Q10 = lshift32(q1Q0, 10) + quantLevelAdjustQ10
				q1Q10 = q1Q10 + offsetQ10
				q2Q10 = q1Q10 + 1024
				rd1Q10 = smulbb(-q1Q10, int32(lambdaQ10))
				rd2Q10 = smulbb(-q2Q10, int32(lambdaQ10))
			}
			rrQ10 := rQ10 - q1Q10
			rd1Q10 = smlabb(rd1Q10, rrQ10, rrQ10) >> 10
			rrQ10 = rQ10 - q2Q10
			rd2Q10 = smlabb(rd2Q10, rrQ10, rrQ10) >> 10

			if rd1Q10 < rd2Q10 {
				psSS[0].rdQ10 = psDD.rdQ10 + rd1Q10
				psSS[1].rdQ10 = psDD.rdQ10 + rd2Q10
				psSS[0].qQ10 = q1Q10
				psSS[1].qQ10 = q2Q10
			} else {
				psSS[0].rdQ10 = psDD.rdQ10 + rd2Q10
				psSS[1].rdQ10 = psDD.rdQ10 + rd1Q10
				psSS[0].qQ10 = q2Q10
				psSS[1].qQ10 = q1Q10
			}

			// Update states for best quantization
			nsqDelDecUpdateSampleState(&psSS[0], psDD.seed, ltpPredQ14, lpcPredQ14, xQ10[i], nARQ14, nLFQ14)

			// Update states for second best quantization
			nsqDelDecUpdateSampleState(&psSS[1], psDD.seed, ltpPredQ14, lpcPredQ14, xQ10[i], nARQ14, nLFQ14)
		}

		*smplBufIdx = (*smplBufIdx - 1) % decisionDelayMax
		if *smplBufIdx < 0 {
			*smplBufIdx += decisionDelayMax
		}
		lastSmpleIdx := (*smplBufIdx + decisionDelay) % decisionDelayMax

		// Find winner
		rdminQ10 := psSampleState[0][0].rdQ10
		winnerInd := 0
		for k := 1; k < nStatesDelayedDecision; k++ {
			if psSampleState[k][0].rdQ10 < rdminQ10 {
				rdminQ10 = psSampleState[k][0].rdQ10
				winnerInd = k
			}
		}

		// Increase RD values of expired states
		winnerRandState := psDelDec[winnerInd].randState[lastSmpleIdx]
		for k := 0; k < nStatesDelayedDecision; k++ {
			if psDelDec[k].randState[lastSmpleIdx] != winnerRandState {
				psSampleState[k][0].rdQ10 += int32Max >> 4
				psSampleState[k][1].rdQ10 += int32Max >> 4
			}
		}

		// Find worst in first set and best in second set
		rdmaxQ10 := psSampleState[0][0].rdQ10
		rdminQ10 = psSampleState[0][1].rdQ10
		rdmaxInd := 0
		rdminInd := 0
		for k := 1; k < nStatesDelayedDecision; k++ {
			// find worst in first set
			if psSampleState[k][0].rdQ10 > rdmaxQ10 {
				rdmaxQ10 = psSampleState[k][0].rdQ10
				rdmaxInd = k
			}
			// find best in second set
			if psSampleState[k][1].rdQ10 < rdminQ10 {
				rdminQ10 = psSampleState[k][1].rdQ10
				rdminInd = k
			}
		}

		// Replace a state if best from second set outperforms worst in first set
		if rdminQ10 < rdmaxQ10 {
			psDelDec[rdmaxInd].copyFrom(&psDelDec[rdminInd], i)
			psSampleState[rdmaxInd][0] = psSampleState[rdminInd][1]
		}

		// Write samples from winner to output and long-term filter states
		psDD := &psDelDec[winnerInd]
		if subfr > 0 || i >= decisionDelay {
			pulses[pulsesIx+i-decisionDelay] = int8(rshiftRound(psDD.qQ10[lastSmpleIdx], 10))
			xq[xqIx+i-decisionDelay] = int16(sat16(rshiftRound(
				smulww(psDD.xqQ14[lastSmpleIdx], delayedGainQ10[lastSmpleIdx]), 8)))
			sq.sLTPShpQ14[sq.sLTPShpBufIdx-decisionDelay] = psDD.shapeQ14[lastSmpleIdx]
			sLTPQ15[sq.sLTPBufIdx-decisionDelay] = psDD.predQ15[lastSmpleIdx]
		}
		sq.sLTPShpBufIdx++
		sq.sLTPBufIdx++

		// Update states
		for k := 0; k < nStatesDelayedDecision; k++ {
			psDD := &psDelDec[k]
			psSS := &psSampleState[k][0]
			psDD.lfARQ14 = psSS.lfARQ14
			psDD.diffQ14 = psSS.diffQ14
			psDD.sLPCQ14[nsqLPCBufLength+i] = psSS.xqQ14
			psDD.xqQ14[*smplBufIdx] = psSS.xqQ14
			psDD.qQ10[*smplBufIdx] = psSS.qQ10
			psDD.predQ15[*smplBufIdx] = lshift32(psSS.lpcExcQ14, 1)
			psDD.shapeQ14[*smplBufIdx] = psSS.sLTPShpQ14
			psDD.seed = add32Ovflw(psDD.seed, rshiftRound(psSS.qQ10, 10))
			psDD.randState[*smplBufIdx] = psDD.seed
			psDD.rdQ10 = psSS.rdQ10
		}
		delayedGainQ10[*smplBufIdx] = gainQ10
	}
	// Update LPC states
	for k := 0; k < nStatesDelayedDecision; k++ {
		psDD := &psDelDec[k]
		copy(psDD.sLPCQ14[:nsqLPCBufLength], psDD.sLPCQ14[length:length+nsqLPCBufLength])
	}
}

// nsqDelDecUpdateSampleState mirrors the "Update states for best/second best
// quantization" blocks of silk_noise_shape_quantizer_del_dec.
func nsqDelDecUpdateSampleState(psSS *nsqSampleStruct, seed int32, ltpPredQ14, lpcPredQ14,
	xQ10i, nARQ14, nLFQ14 int32) {

	// Quantized excitation
	excQ14 := lshift32(psSS.qQ10, 4)
	if seed < 0 {
		excQ14 = -excQ14
	}

	// Add predictions
	lpcExcQ14 := excQ14 + ltpPredQ14
	xqQ14 := add32Ovflw(lpcExcQ14, lpcPredQ14)

	// Update states
	psSS.diffQ14 = sub32Ovflw(xqQ14, lshift32(xQ10i, 4))
	sLFARShpQ14 := sub32Ovflw(psSS.diffQ14, nARQ14)
	psSS.sLTPShpQ14 = subSat32(sLFARShpQ14, nLFQ14)
	psSS.lfARQ14 = sLFARShpQ14
	psSS.lpcExcQ14 = lpcExcQ14
	psSS.xqQ14 = xqQ14
}

// nsqDelDecScaleStates mirrors silk_nsq_del_dec_scale_states (silk/NSQ_del_dec.c).
func nsqDelDecScaleStates(psEncC *encoderState, sq *nsqState, psDelDec []nsqDelDecStruct, x16 []int16,
	xScQ10 []int32, sLTP []int16, sLTPQ15 []int32, subfr int, nStatesDelayedDecision int,
	ltpScaleQ14 int, gainsQ16 []int32, pitchL []int, signalType int, decisionDelay int) {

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
			for i := sq.sLTPBufIdx - lag - ltpOrder/2; i < sq.sLTPBufIdx-decisionDelay; i++ {
				sLTPQ15[i] = smulww(gainAdjQ16, sLTPQ15[i])
			}
		}

		for k := 0; k < nStatesDelayedDecision; k++ {
			psDD := &psDelDec[k]

			// Scale scalar states
			psDD.lfARQ14 = smulww(gainAdjQ16, psDD.lfARQ14)
			psDD.diffQ14 = smulww(gainAdjQ16, psDD.diffQ14)

			// Scale short-term prediction and shaping states
			for i := 0; i < nsqLPCBufLength; i++ {
				psDD.sLPCQ14[i] = smulww(gainAdjQ16, psDD.sLPCQ14[i])
			}
			for i := 0; i < maxShapeLPCOrder; i++ {
				psDD.sAR2Q14[i] = smulww(gainAdjQ16, psDD.sAR2Q14[i])
			}
			for i := 0; i < decisionDelayMax; i++ {
				psDD.predQ15[i] = smulww(gainAdjQ16, psDD.predQ15[i])
				psDD.shapeQ14[i] = smulww(gainAdjQ16, psDD.shapeQ14[i])
			}
		}

		// Save inverse gain
		sq.prevGainQ16 = gainsQ16[subfr]
	}
}
