// Mirrors silk/decode_parameters.c.
package silk

// ltpVQPtrsQ7 mirrors silk_LTP_vq_ptrs_Q7 (tables_LTP.c).
var ltpVQPtrsQ7 = [nbLTPCbks][]int8{
	ltpGainVq0[:],
	ltpGainVq1[:],
	ltpGainVq2[:],
}

// decodeParameters decodes parameters from the payload indices.
func decodeParameters(s *decoderState, ctrl *decoderControl, condCoding int) {
	var pNLSFQ15, pNLSF0Q15 [maxLPCOrder]int16

	// Dequant gains
	cond := 0
	if condCoding == codeConditionally {
		cond = 1
	}
	gainsDequant(ctrl.gainsQ16[:], s.indices.GainsIndices[:], &s.lastGainIndex, cond, s.nbSubfr)

	// Decode NLSFs
	nlsfDecode(pNLSFQ15[:], s.indices.NLSFIndices[:], s.psNLSFCB)

	// Convert NLSF parameters to AR prediction filter coefficients
	nlsf2A(ctrl.predCoefQ12[1][:], pNLSFQ15[:], s.lpcOrder)

	// If just reset, e.g., because internal Fs changed, do not allow interpolation
	if s.firstFrameAfterReset == 1 {
		s.indices.NLSFInterpCoefQ2 = 4
	}

	if s.indices.NLSFInterpCoefQ2 < 4 {
		// Interpolated NLSF0 from the previous NLSF1 and the current NLSF1
		for i := 0; i < s.lpcOrder; i++ {
			d := int32(pNLSFQ15[i]) - int32(s.prevNLSFQ15[i])
			pNLSF0Q15[i] = int16(int32(s.prevNLSFQ15[i]) + (int32(s.indices.NLSFInterpCoefQ2)*d)>>2)
		}
		nlsf2A(ctrl.predCoefQ12[0][:], pNLSF0Q15[:], s.lpcOrder)
	} else {
		// Copy LPC coefficients for first half from second half
		copy(ctrl.predCoefQ12[0][:s.lpcOrder], ctrl.predCoefQ12[1][:s.lpcOrder])
	}

	copy(s.prevNLSFQ15[:s.lpcOrder], pNLSFQ15[:s.lpcOrder])

	// After a packet loss do BWE of LPC coefs
	if s.lossCnt != 0 {
		bwexpander(ctrl.predCoefQ12[0][:], s.lpcOrder, bweAfterLossQ16)
		bwexpander(ctrl.predCoefQ12[1][:], s.lpcOrder, bweAfterLossQ16)
	}

	if s.indices.SignalType == typeVoiced {
		// Decode pitch lags
		decodePitch(s.indices.LagIndex, s.indices.ContourIndex, ctrl.pitchL[:], s.fsKHz, s.nbSubfr)

		// Decode LTP codebook indices
		cbk := ltpVQPtrsQ7[s.indices.PERIndex]
		for k := 0; k < s.nbSubfr; k++ {
			ix := int(s.indices.LTPIndex[k])
			for i := 0; i < ltpOrder; i++ {
				ctrl.ltpCoefQ14[k*ltpOrder+i] = int16(int32(cbk[ix*ltpOrder+i]) << 7)
			}
		}

		// Decode LTP scaling
		ctrl.ltpScaleQ14 = int(ltpScalesTableQ14[s.indices.LTPScaleIndex])
	} else {
		for i := 0; i < s.nbSubfr; i++ {
			ctrl.pitchL[i] = 0
		}
		for i := 0; i < ltpOrder*s.nbSubfr; i++ {
			ctrl.ltpCoefQ14[i] = 0
		}
		s.indices.PERIndex = 0
		ctrl.ltpScaleQ14 = 0
	}
}
