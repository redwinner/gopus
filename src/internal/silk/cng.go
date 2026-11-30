// Ported from silk/CNG.c.

package silk

// cngExc mirrors silk_CNG_exc: generates the excitation for CNG LPC synthesis.
func cngExc(excQ14 []int32, excBufQ14 []int32, length int, randSeed *int32) {
	excMask := int32(cngBufMaskMax)
	for excMask > int32(length) {
		excMask >>= 1
	}

	seed := *randSeed
	for i := 0; i < length; i++ {
		seed = silkRand(seed)
		idx := (seed >> 24) & excMask
		excQ14[i] = excBufQ14[idx]
	}
	*randSeed = seed
}

// cngReset mirrors silk_CNG_Reset.
func cngReset(s *decoderState) {
	nlsfStepQ15 := int32(int16Max) / int32(s.lpcOrder+1)
	nlsfAccQ15 := int32(0)
	for i := 0; i < s.lpcOrder; i++ {
		nlsfAccQ15 += nlsfStepQ15
		s.sCNG.cngSmthNLSFQ15[i] = int16(nlsfAccQ15)
	}
	s.sCNG.cngSmthGainQ16 = 0
	s.sCNG.randSeed = 3176576
}

// cng mirrors silk_CNG: updates the CNG estimate and applies the CNG when a
// packet was lost.
func cng(s *decoderState, ctrl *decoderControl, frame []int16, length int) {
	psCNG := &s.sCNG

	if s.fsKHz != psCNG.fsKHz {
		// Reset state
		cngReset(s)
		psCNG.fsKHz = s.fsKHz
	}
	if s.lossCnt == 0 && s.prevSignalType == typeNoVoiceActivity {
		// Update CNG parameters

		// Smoothing of LSF's
		for i := 0; i < s.lpcOrder; i++ {
			psCNG.cngSmthNLSFQ15[i] += int16(smulwb(int32(s.prevNLSFQ15[i])-int32(psCNG.cngSmthNLSFQ15[i]), cngNLSFSmthQ16))
		}
		// Find the subframe with the highest gain
		maxGainQ16 := int32(0)
		subfr := 0
		for i := 0; i < s.nbSubfr; i++ {
			if ctrl.gainsQ16[i] > maxGainQ16 {
				maxGainQ16 = ctrl.gainsQ16[i]
				subfr = i
			}
		}
		// Update CNG excitation buffer with excitation from this subframe
		copy(psCNG.cngExcBufQ14[s.subfrLength:], psCNG.cngExcBufQ14[:(s.nbSubfr-1)*s.subfrLength])
		copy(psCNG.cngExcBufQ14[:s.subfrLength], s.excQ14[subfr*s.subfrLength:(subfr+1)*s.subfrLength])

		// Smooth gains
		for i := 0; i < s.nbSubfr; i++ {
			psCNG.cngSmthGainQ16 += smulwb(ctrl.gainsQ16[i]-psCNG.cngSmthGainQ16, cngGainSmthQ16)
			// If the smoothed gain is 3 dB greater than this subframe's gain,
			// use this subframe's gain to adapt faster.
			if smulww(psCNG.cngSmthGainQ16, cngGainSmthThresholdQ16) > ctrl.gainsQ16[i] {
				psCNG.cngSmthGainQ16 = ctrl.gainsQ16[i]
			}
		}
	}

	// Add CNG when packet is lost or during DTX
	if s.lossCnt != 0 {
		cngApply(s, frame, length)
	} else {
		for i := 0; i < s.lpcOrder; i++ {
			psCNG.cngSynthState[i] = 0
		}
	}
}

// cngApply generates the CNG signal for a lost frame and adds it to frame.
func cngApply(s *decoderState, frame []int16, length int) {
	psCNG := &s.sCNG
	var sigBuf [maxFrameLength + maxLPCOrder]int32
	var cngSigQ14 []int32
	if length+maxLPCOrder <= len(sigBuf) {
		cngSigQ14 = sigBuf[:length+maxLPCOrder]
	} else {
		cngSigQ14 = make([]int32, length+maxLPCOrder)
	}
	var aQ12 [maxLPCOrder]int16

	// Generate CNG excitation
	gainQ16 := smulww(int32(s.sPLC.randScaleQ14), s.sPLC.prevGainQ16[1])
	if gainQ16 >= (1<<21) || psCNG.cngSmthGainQ16 > (1<<23) {
		gainQ16 = smultt(gainQ16, gainQ16)
		gainQ16 = smultt(psCNG.cngSmthGainQ16, psCNG.cngSmthGainQ16) - lshift32(gainQ16, 5)
		gainQ16 = lshift32(sqrtApprox(gainQ16), 16)
	} else {
		gainQ16 = smulww(gainQ16, gainQ16)
		gainQ16 = smulww(psCNG.cngSmthGainQ16, psCNG.cngSmthGainQ16) - lshift32(gainQ16, 5)
		gainQ16 = lshift32(sqrtApprox(gainQ16), 8)
	}
	gainQ10 := gainQ16 >> 6

	cngExc(cngSigQ14[maxLPCOrder:], psCNG.cngExcBufQ14[:], length, &psCNG.randSeed)

	// Convert CNG NLSF to filter representation
	nlsf2A(aQ12[:], psCNG.cngSmthNLSFQ15[:], s.lpcOrder)

	// Generate CNG signal, by synthesis filtering
	copy(cngSigQ14[:maxLPCOrder], psCNG.cngSynthState[:])
	for i := 0; i < length; i++ {
		// Avoids introducing a bias because smlawb() always rounds to -inf
		lpcPredQ10 := int32(s.lpcOrder >> 1)
		for j := 0; j < s.lpcOrder; j++ {
			lpcPredQ10 = smlawb(lpcPredQ10, cngSigQ14[maxLPCOrder+i-1-j], int32(aQ12[j]))
		}

		// Update states
		cngSigQ14[maxLPCOrder+i] = addSat32(cngSigQ14[maxLPCOrder+i], lshiftSat32(lpcPredQ10, 4))

		// Scale with Gain and add to input signal
		frame[i] = addSat16(frame[i], int16(sat16(rshiftRound(smulww(cngSigQ14[maxLPCOrder+i], gainQ10), 8))))
	}
	copy(psCNG.cngSynthState[:], cngSigQ14[length:length+maxLPCOrder])
}
