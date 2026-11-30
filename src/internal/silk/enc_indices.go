// Mirrors silk/encode_indices.c.
package silk

import "github.com/redwinner/gopus/internal/celt"

// encodeIndices encodes side-information parameters to the payload.
//
// psEncC is the SILK encoder state (see enc_structs.go); the fields accessed
// here mirror silk_encoder_state: indices, indicesLBRR, nbSubfr, psNLSFCB,
// predictLPCOrder, fsKHz, ecPrevSignalType, ecPrevLagIndex,
// pitchLagLowBitsICDF, pitchContourICDF.
func encodeIndices(psEncC *encoderState, rc *celt.RangeEncoder, frameIndex, encodeLBRR, condCoding int) {
	var ecIx [maxLPCOrder]int16
	var predQ8 [maxLPCOrder]uint8

	// psIndices = &psEncC->indices or &psEncC->indices_LBRR[FrameIndex]
	var psIndices *SideInfoIndices
	if encodeLBRR != 0 {
		psIndices = &psEncC.indicesLBRR[frameIndex]
	} else {
		psIndices = &psEncC.indices
	}

	// Encode signal type and quantizer offset
	typeOffset := 2*int(psIndices.SignalType) + int(psIndices.QuantOffsetType)
	if encodeLBRR != 0 || typeOffset >= 2 {
		rc.EncIcdf(typeOffset-2, typeOffsetVADICDF[:], 8)
	} else {
		rc.EncIcdf(typeOffset, typeOffsetNoVADICDF[:], 8)
	}

	// Encode gains
	if condCoding == codeConditionally {
		rc.EncIcdf(int(psIndices.GainsIndices[0]), deltaGainICDF[:], 8)
	} else {
		rc.EncIcdf(int(psIndices.GainsIndices[0])>>3, gainICDF[psIndices.SignalType][:], 8)
		rc.EncIcdf(int(psIndices.GainsIndices[0])&7, uniform8ICDF[:], 8)
	}
	for i := 1; i < psEncC.nbSubfr; i++ {
		rc.EncIcdf(int(psIndices.GainsIndices[i]), deltaGainICDF[:], 8)
	}

	// Encode NLSFs
	cb := psEncC.psNLSFCB
	rc.EncIcdf(int(psIndices.NLSFIndices[0]),
		cb.CB1ICDF[(int(psIndices.SignalType)>>1)*int(cb.NVectors):], 8)
	nlsfUnpack(ecIx[:], predQ8[:], cb, int(psIndices.NLSFIndices[0]))
	for i := 0; i < int(cb.Order); i++ {
		if psIndices.NLSFIndices[i+1] >= nlsfQuantMaxAmpl {
			rc.EncIcdf(2*nlsfQuantMaxAmpl, cb.ECICDF[ecIx[i]:], 8)
			rc.EncIcdf(int(psIndices.NLSFIndices[i+1])-nlsfQuantMaxAmpl, nlsfEXTICDF[:], 8)
		} else if psIndices.NLSFIndices[i+1] <= -nlsfQuantMaxAmpl {
			rc.EncIcdf(0, cb.ECICDF[ecIx[i]:], 8)
			rc.EncIcdf(-int(psIndices.NLSFIndices[i+1])-nlsfQuantMaxAmpl, nlsfEXTICDF[:], 8)
		} else {
			rc.EncIcdf(int(psIndices.NLSFIndices[i+1])+nlsfQuantMaxAmpl, cb.ECICDF[ecIx[i]:], 8)
		}
	}

	// Encode NLSF interpolation factor
	if psEncC.nbSubfr == maxNbSubfr {
		rc.EncIcdf(int(psIndices.NLSFInterpCoefQ2), nlsfInterpolationFactorICDF[:], 8)
	}

	if psIndices.SignalType == typeVoiced {
		// Encode pitch lags
		encodeAbsoluteLagIndex := 1
		if condCoding == codeConditionally && psEncC.ecPrevSignalType == typeVoiced {
			deltaLagIndex := int(psIndices.LagIndex) - int(psEncC.ecPrevLagIndex)
			if deltaLagIndex < -8 || deltaLagIndex > 11 {
				deltaLagIndex = 0
			} else {
				deltaLagIndex += 9
				encodeAbsoluteLagIndex = 0
			}
			rc.EncIcdf(deltaLagIndex, pitchDeltaICDF[:], 8)
		}
		if encodeAbsoluteLagIndex != 0 {
			pitchHighBits := int(psIndices.LagIndex) / (psEncC.fsKHz >> 1)
			pitchLowBits := int32(psIndices.LagIndex) - smulbb(int32(pitchHighBits), int32(psEncC.fsKHz>>1))
			rc.EncIcdf(pitchHighBits, pitchLagICDF[:], 8)
			rc.EncIcdf(int(pitchLowBits), psEncC.pitchLagLowBitsICDF, 8)
		}
		psEncC.ecPrevLagIndex = psIndices.LagIndex

		// Contour index
		rc.EncIcdf(int(psIndices.ContourIndex), psEncC.pitchContourICDF, 8)

		// Encode LTP gains
		rc.EncIcdf(int(psIndices.PERIndex), ltpPerIndexICDF[:], 8)
		for k := 0; k < psEncC.nbSubfr; k++ {
			rc.EncIcdf(int(psIndices.LTPIndex[k]), ltpGainICDFPtrs[psIndices.PERIndex][:], 8)
		}

		// Encode LTP scaling
		if condCoding == codeIndependently {
			rc.EncIcdf(int(psIndices.LTPScaleIndex), ltPscaleICDF[:], 8)
		}
	}
	psEncC.ecPrevSignalType = int(psIndices.SignalType)

	// Encode seed
	rc.EncIcdf(int(psIndices.Seed), uniform4ICDF[:], 8)
}
