// Ported from silk/PLC.c and silk/PLC.h (deep-PLC / neural branches disabled).

package silk

const (
	plcNbAtt                  = 2
	plcBweCoefQ16             = 64881 // SILK_FIX_CONST(0.99, 16)
	plcVPitchGainStartMinQ14  = 11469
	plcVPitchGainStartMaxQ14  = 15565
	plcMaxPitchLagMs          = 18
	plcRandBufSize            = 128
	plcRandBufMask            = plcRandBufSize - 1
	plcLog2InvLPCGainHighThrs = 3
	plcLog2InvLPCGainLowThrs  = 8
	plcPitchDriftFacQ16       = 655
)

var (
	harmAttQ15            = [plcNbAtt]int32{32440, 31130}
	plcRandAttenuateVQ15  = [plcNbAtt]int32{31130, 26214}
	plcRandAttenuateUVQ15 = [plcNbAtt]int32{32440, 29491}
)

// plcReset mirrors silk_PLC_Reset.
func plcReset(s *decoderState) {
	s.sPLC.pitchLQ8 = lshift32(int32(s.frameLength), 8-1)
	s.sPLC.prevGainQ16[0] = 1 << 16
	s.sPLC.prevGainQ16[1] = 1 << 16
	s.sPLC.subfrLength = 20
	s.sPLC.nbSubfr = 2
}

// plc mirrors silk_PLC (PLC control function).
func plc(s *decoderState, ctrl *decoderControl, frame []int16, lostFlag int) {
	if s.fsKHz != s.sPLC.fsKHz {
		plcReset(s)
		s.sPLC.fsKHz = s.fsKHz
	}

	if lostFlag != 0 {
		// Generate Signal
		plcConceal(s, ctrl, frame)
		s.lossCnt++
	} else {
		// Update state
		plcUpdate(s, ctrl)
	}
}

// plcUpdate mirrors silk_PLC_update.
func plcUpdate(s *decoderState, ctrl *decoderControl) {
	psPLC := &s.sPLC

	// Update parameters used in case of packet loss
	s.prevSignalType = int(s.indices.SignalType)
	ltpGainQ14 := int32(0)
	if int(s.indices.SignalType) == typeVoiced {
		// Find the parameters for the last subframe which contains a pitch pulse
		for j := 0; j*s.subfrLength < ctrl.pitchL[s.nbSubfr-1]; j++ {
			if j == s.nbSubfr {
				break
			}
			tempLTPGainQ14 := int32(0)
			for i := 0; i < ltpOrder; i++ {
				tempLTPGainQ14 += int32(ctrl.ltpCoefQ14[(s.nbSubfr-1-j)*ltpOrder+i])
			}
			if tempLTPGainQ14 > ltpGainQ14 {
				ltpGainQ14 = tempLTPGainQ14
				off := (s.nbSubfr - 1 - j) * ltpOrder
				copy(psPLC.ltpCoefQ14[:], ctrl.ltpCoefQ14[off:off+ltpOrder])

				psPLC.pitchLQ8 = lshift32(int32(ctrl.pitchL[s.nbSubfr-1-j]), 8)
			}
		}

		psPLC.ltpCoefQ14 = [ltpOrder]int16{}
		psPLC.ltpCoefQ14[ltpOrder/2] = int16(ltpGainQ14)

		// Limit LT coefs
		if ltpGainQ14 < plcVPitchGainStartMinQ14 {
			tmp := lshift32(plcVPitchGainStartMinQ14, 10)
			scaleQ10 := tmp / max32(ltpGainQ14, 1)
			for i := 0; i < ltpOrder; i++ {
				psPLC.ltpCoefQ14[i] = int16(smulbb(int32(psPLC.ltpCoefQ14[i]), scaleQ10) >> 10)
			}
		} else if ltpGainQ14 > plcVPitchGainStartMaxQ14 {
			tmp := lshift32(plcVPitchGainStartMaxQ14, 14)
			scaleQ14 := tmp / max32(ltpGainQ14, 1)
			for i := 0; i < ltpOrder; i++ {
				psPLC.ltpCoefQ14[i] = int16(smulbb(int32(psPLC.ltpCoefQ14[i]), scaleQ14) >> 14)
			}
		}
	} else {
		psPLC.pitchLQ8 = lshift32(smulbb(int32(s.fsKHz), 18), 8)
		psPLC.ltpCoefQ14 = [ltpOrder]int16{}
	}

	// Save LPC coefficients
	copy(psPLC.prevLPCQ12[:s.lpcOrder], ctrl.predCoefQ12[1][:s.lpcOrder])
	psPLC.prevLTPScaleQ14 = int16(ctrl.ltpScaleQ14)

	// Save last two gains
	psPLC.prevGainQ16[0] = ctrl.gainsQ16[s.nbSubfr-2]
	psPLC.prevGainQ16[1] = ctrl.gainsQ16[s.nbSubfr-1]

	psPLC.subfrLength = s.subfrLength
	psPLC.nbSubfr = s.nbSubfr
}

// plcEnergy mirrors silk_PLC_energy.
func plcEnergy(excQ14 []int32, prevGainQ10 *[2]int32, subfrLength, nbSubfr int) (energy1 int32, shift1 int, energy2 int32, shift2 int) {
	var excBufArr [2 * maxSubFrameLength]int16
	excBuf := excBufArr[:2*subfrLength]
	// Find random noise component: scale previous excitation signal
	for k := 0; k < 2; k++ {
		for i := 0; i < subfrLength; i++ {
			excBuf[k*subfrLength+i] = int16(sat16(smulww(excQ14[i+(k+nbSubfr-2)*subfrLength], prevGainQ10[k]) >> 8))
		}
	}
	// Find the subframe with lowest energy of the last two and use that as random noise generator
	energy1, shift1 = sumSqrShift(excBuf[:subfrLength], subfrLength)
	energy2, shift2 = sumSqrShift(excBuf[subfrLength:], subfrLength)
	return
}

// plcConceal mirrors silk_PLC_conceal.
func plcConceal(s *decoderState, ctrl *decoderControl, frame []int16) {
	var aQ12 [maxLPCOrder]int16
	var sLTP [ltpMemLengthMs * maxFsKHz]int16
	var sLTPQ14 [ltpMemLengthMs*maxFsKHz + maxFrameLength]int32
	psPLC := &s.sPLC
	var prevGainQ10 [2]int32

	prevGainQ10[0] = psPLC.prevGainQ16[0] >> 6
	prevGainQ10[1] = psPLC.prevGainQ16[1] >> 6

	if s.firstFrameAfterReset != 0 {
		psPLC.prevLPCQ12 = [maxLPCOrder]int16{}
	}

	energy1, shift1, energy2, shift2 := plcEnergy(s.excQ14[:], &prevGainQ10, s.subfrLength, s.nbSubfr)

	var randPtr []int32
	if (energy1 >> uint(shift2)) < (energy2 >> uint(shift1)) {
		// First sub-frame has lowest energy
		randPtr = s.excQ14[maxInt(0, (psPLC.nbSubfr-1)*psPLC.subfrLength-plcRandBufSize):]
	} else {
		// Second sub-frame has lowest energy
		randPtr = s.excQ14[maxInt(0, psPLC.nbSubfr*psPLC.subfrLength-plcRandBufSize):]
	}

	// Set up Gain to random noise component
	bQ14 := &psPLC.ltpCoefQ14
	randScaleQ14 := psPLC.randScaleQ14

	// Set up attenuation gains
	att := minInt(plcNbAtt-1, s.lossCnt)
	harmGainQ15 := harmAttQ15[att]
	var randGainQ15 int32
	if s.prevSignalType == typeVoiced {
		randGainQ15 = plcRandAttenuateVQ15[att]
	} else {
		randGainQ15 = plcRandAttenuateUVQ15[att]
	}

	// LPC concealment. Apply BWE to previous LPC
	bwexpander(psPLC.prevLPCQ12[:], s.lpcOrder, plcBweCoefQ16)

	// Preload LPC coefficients
	copy(aQ12[:s.lpcOrder], psPLC.prevLPCQ12[:s.lpcOrder])

	// First Lost frame
	if s.lossCnt == 0 {
		randScaleQ14 = 1 << 14

		// Reduce random noise Gain for voiced frames
		if s.prevSignalType == typeVoiced {
			for i := 0; i < ltpOrder; i++ {
				randScaleQ14 -= bQ14[i]
			}
			if randScaleQ14 < 3277 {
				randScaleQ14 = 3277 // 0.2
			}
			randScaleQ14 = int16(smulbb(int32(randScaleQ14), int32(psPLC.prevLTPScaleQ14)) >> 14)
		} else {
			// Reduce random noise for unvoiced frames with high LPC gain
			invGainQ30 := lpcInversePredGain(psPLC.prevLPCQ12[:], s.lpcOrder)

			downScaleQ30 := min32((int32(1)<<30)>>plcLog2InvLPCGainHighThrs, invGainQ30)
			downScaleQ30 = max32((int32(1)<<30)>>plcLog2InvLPCGainLowThrs, downScaleQ30)
			downScaleQ30 = lshift32(downScaleQ30, plcLog2InvLPCGainHighThrs)

			randGainQ15 = smulwb(downScaleQ30, randGainQ15) >> 14
		}
	}

	randSeed := psPLC.randSeed
	lag := int(rshiftRound(psPLC.pitchLQ8, 8))
	sLTPBufIdx := s.ltpMemLength

	// Rewhiten LTP state
	idx := s.ltpMemLength - lag - s.lpcOrder - ltpOrder/2
	lpcAnalysisFilter(sLTP[idx:], s.outBuf[idx:], aQ12[:], s.ltpMemLength-idx, s.lpcOrder)
	// Scale LTP state
	invGainQ30 := inverse32varQ(psPLC.prevGainQ16[1], 46)
	invGainQ30 = min32(invGainQ30, int32Max>>1)
	for i := idx + s.lpcOrder; i < s.ltpMemLength; i++ {
		sLTPQ14[i] = smulwb(invGainQ30, int32(sLTP[i]))
	}

	// LTP synthesis filtering
	for k := 0; k < s.nbSubfr; k++ {
		// Set up pointer
		predLag := sLTPBufIdx - lag + ltpOrder/2
		for i := 0; i < s.subfrLength; i++ {
			// Unrolled loop. Avoids introducing a bias because smlawb() always rounds to -inf
			ltpPredQ12 := int32(2)
			ltpPredQ12 = smlawb(ltpPredQ12, sLTPQ14[predLag], int32(bQ14[0]))
			ltpPredQ12 = smlawb(ltpPredQ12, sLTPQ14[predLag-1], int32(bQ14[1]))
			ltpPredQ12 = smlawb(ltpPredQ12, sLTPQ14[predLag-2], int32(bQ14[2]))
			ltpPredQ12 = smlawb(ltpPredQ12, sLTPQ14[predLag-3], int32(bQ14[3]))
			ltpPredQ12 = smlawb(ltpPredQ12, sLTPQ14[predLag-4], int32(bQ14[4]))
			predLag++

			// Generate LPC excitation
			randSeed = silkRand(randSeed)
			idx = int((randSeed >> 25) & plcRandBufMask)
			sLTPQ14[sLTPBufIdx] = lshift32(smlawb(ltpPredQ12, randPtr[idx], int32(randScaleQ14)), 2)
			sLTPBufIdx++
		}

		// Gradually reduce LTP gain
		for j := 0; j < ltpOrder; j++ {
			bQ14[j] = int16(smulbb(harmGainQ15, int32(bQ14[j])) >> 15)
		}
		// Gradually reduce excitation gain
		randScaleQ14 = int16(smulbb(int32(randScaleQ14), randGainQ15) >> 15)

		// Slowly increase pitch lag
		psPLC.pitchLQ8 = smlawb(psPLC.pitchLQ8, psPLC.pitchLQ8, plcPitchDriftFacQ16)
		psPLC.pitchLQ8 = min32(psPLC.pitchLQ8, lshift32(smulbb(plcMaxPitchLagMs, int32(s.fsKHz)), 8))
		lag = int(rshiftRound(psPLC.pitchLQ8, 8))
	}

	// LPC synthesis filtering
	sLPC := sLTPQ14[s.ltpMemLength-maxLPCOrder:]

	// Copy LPC state
	copy(sLPC[:maxLPCOrder], s.sLPCQ14Buf[:])

	for i := 0; i < s.frameLength; i++ {
		// Avoids introducing a bias because smlawb() always rounds to -inf
		lpcPredQ10 := int32(s.lpcOrder >> 1)
		for j := 0; j < s.lpcOrder; j++ {
			lpcPredQ10 = smlawb(lpcPredQ10, sLPC[maxLPCOrder+i-j-1], int32(aQ12[j]))
		}

		// Add prediction to LPC excitation
		sLPC[maxLPCOrder+i] = addSat32(sLPC[maxLPCOrder+i], lshiftSat32(lpcPredQ10, 4))

		// Scale with Gain
		frame[i] = int16(sat16(sat16(rshiftRound(smulww(sLPC[maxLPCOrder+i], prevGainQ10[1]), 8))))
	}

	// Save LPC state
	copy(s.sLPCQ14Buf[:], sLPC[s.frameLength:s.frameLength+maxLPCOrder])

	// Update states
	psPLC.randSeed = randSeed
	psPLC.randScaleQ14 = randScaleQ14
	for i := 0; i < maxNbSubfr; i++ {
		ctrl.pitchL[i] = lag
	}
}

// plcGlueFrames mirrors silk_PLC_glue_frames: glues concealed frames with new
// good received frames.
func plcGlueFrames(s *decoderState, frame []int16, length int) {
	psPLC := &s.sPLC

	if s.lossCnt != 0 {
		// Calculate energy in concealed residual
		psPLC.concEnergy, psPLC.concEnergyShift = sumSqrShift(frame, length)

		psPLC.lastFrameLost = 1
	} else {
		if psPLC.lastFrameLost != 0 {
			// Calculate residual in decoded signal if last frame was lost
			energy, energyShift := sumSqrShift(frame, length)

			// Normalize energies
			if energyShift > psPLC.concEnergyShift {
				psPLC.concEnergy >>= uint(energyShift - psPLC.concEnergyShift)
			} else if energyShift < psPLC.concEnergyShift {
				energy >>= uint(psPLC.concEnergyShift - energyShift)
			}

			// Fade in the energy difference
			if energy > psPLC.concEnergy {
				lz := clz32(psPLC.concEnergy) - 1
				psPLC.concEnergy = lshift32(psPLC.concEnergy, uint(lz))
				energy >>= uint(max32(24-lz, 0))

				fracQ24 := psPLC.concEnergy / max32(energy, 1)

				gainQ16 := lshift32(sqrtApprox(fracQ24), 4)
				slopeQ16 := ((int32(1) << 16) - gainQ16) / int32(length)
				// Make slope 4x steeper to avoid missing onsets after DTX
				slopeQ16 = lshift32(slopeQ16, 2)

				for i := 0; i < length; i++ {
					frame[i] = int16(smulwb(gainQ16, int32(frame[i])))
					gainQ16 += slopeQ16
					if gainQ16 > int32(1)<<16 {
						break
					}
				}
			}
		}
		psPLC.lastFrameLost = 0
	}
}
