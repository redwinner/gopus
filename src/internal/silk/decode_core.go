// Mirrors silk/decode_core.c.
package silk

// decodeCore performs the inverse NSQ operation (LTP + LPC synthesis).
func decodeCore(s *decoderState, ctrl *decoderControl, xq []int16, pulses []int16) {
	var (
		sLTP     [ltpMemLengthMs * maxFsKHz]int16
		sLTPQ15  [ltpMemLengthMs*maxFsKHz + maxFrameLength]int32
		resQ14   [maxSubFrameLength]int32
		sLPCQ14  [maxSubFrameLength + maxLPCOrder]int32
		aQ12Tmp  [maxLPCOrder]int16
		lag      int
		startIdx int
	)

	offsetQ10 := int32(quantizationOffsetsQ10[s.indices.SignalType>>1][s.indices.QuantOffsetType])

	nlsfInterpolationFlag := s.indices.NLSFInterpCoefQ2 < 1<<2

	// Decode excitation
	randSeed := int32(s.indices.Seed)
	for i := 0; i < s.frameLength; i++ {
		randSeed = silkRand(randSeed)
		e := int32(pulses[i]) << 14
		if e > 0 {
			e -= quantLevelAdjustQ10 << 4
		} else if e < 0 {
			e += quantLevelAdjustQ10 << 4
		}
		e += offsetQ10 << 4
		if randSeed < 0 {
			e = -e
		}
		s.excQ14[i] = e

		randSeed = add32Ovflw(randSeed, int32(pulses[i]))
	}

	// Copy LPC state
	copy(sLPCQ14[:maxLPCOrder], s.sLPCQ14Buf[:])

	pexcOff := 0
	pxqOff := 0
	sLTPBufIdx := s.ltpMemLength
	// Loop over subframes
	for k := 0; k < s.nbSubfr; k++ {
		aQ12 := ctrl.predCoefQ12[k>>1][:]

		// Preload LPC coefficients
		copy(aQ12Tmp[:s.lpcOrder], aQ12[:s.lpcOrder])
		bQ14 := ctrl.ltpCoefQ14[k*ltpOrder : (k+1)*ltpOrder]
		signalType := int(s.indices.SignalType)

		gainQ10 := ctrl.gainsQ16[k] >> 6
		invGainQ31 := inverse32varQ(ctrl.gainsQ16[k], 47)

		// Calculate gain adjustment factor
		var gainAdjQ16 int32
		if ctrl.gainsQ16[k] != s.prevGainQ16 {
			gainAdjQ16 = div32varQ(s.prevGainQ16, ctrl.gainsQ16[k], 16)

			// Scale short term state
			for i := 0; i < maxLPCOrder; i++ {
				sLPCQ14[i] = smulww(gainAdjQ16, sLPCQ14[i])
			}
		} else {
			gainAdjQ16 = 1 << 16
		}

		// Save inv_gain
		s.prevGainQ16 = ctrl.gainsQ16[k]

		// Avoid abrupt transition from voiced PLC to unvoiced normal decoding
		if s.lossCnt != 0 && s.prevSignalType == typeVoiced &&
			s.indices.SignalType != typeVoiced && k < maxNbSubfr/2 {
			for i := 0; i < ltpOrder; i++ {
				bQ14[i] = 0
			}
			bQ14[ltpOrder/2] = 4096 // SILK_FIX_CONST(0.25, 14)

			signalType = typeVoiced
			ctrl.pitchL[k] = s.lagPrev
		}

		if signalType == typeVoiced {
			// Voiced
			lag = ctrl.pitchL[k]

			// Re-whitening
			if k == 0 || (k == 2 && nlsfInterpolationFlag) {
				// Rewhiten with new A coefs
				startIdx = s.ltpMemLength - lag - s.lpcOrder - ltpOrder/2
				if startIdx <= 0 {
					panic("silk: decodeCore: invalid start_idx")
				}

				if k == 2 {
					copy(s.outBuf[s.ltpMemLength:s.ltpMemLength+2*s.subfrLength], xq[:2*s.subfrLength])
				}

				lpcAnalysisFilter(sLTP[startIdx:], s.outBuf[startIdx+k*s.subfrLength:],
					aQ12, s.ltpMemLength-startIdx, s.lpcOrder)

				// After rewhitening the LTP state is unscaled
				if k == 0 {
					// Do LTP downscaling to reduce inter-packet dependency
					invGainQ31 = lshift32(smulwb(invGainQ31, int32(ctrl.ltpScaleQ14)), 2)
				}
				for i := 0; i < lag+ltpOrder/2; i++ {
					sLTPQ15[sLTPBufIdx-i-1] = smulwb(invGainQ31, int32(sLTP[s.ltpMemLength-i-1]))
				}
			} else {
				// Update LTP state when gain changes
				if gainAdjQ16 != 1<<16 {
					for i := 0; i < lag+ltpOrder/2; i++ {
						sLTPQ15[sLTPBufIdx-i-1] = smulww(gainAdjQ16, sLTPQ15[sLTPBufIdx-i-1])
					}
				}
			}
		}

		// Long-term prediction
		var presQ14 []int32
		if signalType == typeVoiced {
			// Index into sLTPQ15 (pred_lag_ptr)
			p := sLTPBufIdx - lag + ltpOrder/2
			presQ14 = resQ14[:s.subfrLength]
			for i := 0; i < s.subfrLength; i++ {
				// Avoids introducing a bias because smlawb() always rounds to -inf
				ltpPredQ13 := int32(2)
				ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[p], int32(bQ14[0]))
				ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[p-1], int32(bQ14[1]))
				ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[p-2], int32(bQ14[2]))
				ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[p-3], int32(bQ14[3]))
				ltpPredQ13 = smlawb(ltpPredQ13, sLTPQ15[p-4], int32(bQ14[4]))
				p++

				// Generate LPC excitation
				presQ14[i] = s.excQ14[pexcOff+i] + lshift32(ltpPredQ13, 1)

				// Update states
				sLTPQ15[sLTPBufIdx] = lshift32(presQ14[i], 1)
				sLTPBufIdx++
			}
		} else {
			presQ14 = s.excQ14[pexcOff : pexcOff+s.subfrLength]
		}

		for i := 0; i < s.subfrLength; i++ {
			// Short-term prediction
			// Avoids introducing a bias because smlawb() always rounds to -inf
			lpcPredQ10 := int32(s.lpcOrder >> 1)
			for j := 0; j < s.lpcOrder; j++ {
				lpcPredQ10 = smlawb(lpcPredQ10, sLPCQ14[maxLPCOrder+i-1-j], int32(aQ12Tmp[j]))
			}

			// Add prediction to LPC excitation
			sLPCQ14[maxLPCOrder+i] = addSat32(presQ14[i], lshiftSat32(lpcPredQ10, 4))

			// Scale with gain
			xq[pxqOff+i] = int16(sat16(rshiftRound(smulww(sLPCQ14[maxLPCOrder+i], gainQ10), 8)))
		}

		// Update LPC filter state
		copy(sLPCQ14[:maxLPCOrder], sLPCQ14[s.subfrLength:s.subfrLength+maxLPCOrder])
		pexcOff += s.subfrLength
		pxqOff += s.subfrLength
	}

	// Save LPC state
	copy(s.sLPCQ14Buf[:], sLPCQ14[:maxLPCOrder])
}
