// Mirrors silk/decode_indices.c.
package silk

import "github.com/redwinner/gopus/internal/celt"

// decodeIndices decodes side-information parameters from the payload.
func decodeIndices(s *decoderState, rc *celt.RangeDecoder, frameIndex int, decodeLBRR int, condCoding int) {
	var ecIx [maxLPCOrder]int16
	var predQ8 [maxLPCOrder]uint8

	// Decode signal type and quantizer offset
	var ix int
	if decodeLBRR != 0 || s.vadFlags[frameIndex] != 0 {
		ix = rc.DecIcdf(typeOffsetVADICDF[:], 8) + 2
	} else {
		ix = rc.DecIcdf(typeOffsetNoVADICDF[:], 8)
	}
	s.indices.SignalType = int8(ix >> 1)
	s.indices.QuantOffsetType = int8(ix & 1)

	// Decode gains
	if condCoding == codeConditionally {
		s.indices.GainsIndices[0] = int8(rc.DecIcdf(deltaGainICDF[:], 8))
	} else {
		s.indices.GainsIndices[0] = int8(rc.DecIcdf(gainICDF[s.indices.SignalType][:], 8) << 3)
		s.indices.GainsIndices[0] += int8(rc.DecIcdf(uniform8ICDF[:], 8))
	}
	for i := 1; i < s.nbSubfr; i++ {
		s.indices.GainsIndices[i] = int8(rc.DecIcdf(deltaGainICDF[:], 8))
	}

	// Decode LSF indices
	cb := s.psNLSFCB
	s.indices.NLSFIndices[0] = int8(rc.DecIcdf(cb.CB1ICDF[(int(s.indices.SignalType)>>1)*int(cb.NVectors):], 8))
	nlsfUnpack(ecIx[:], predQ8[:], cb, int(s.indices.NLSFIndices[0]))
	for i := 0; i < int(cb.Order); i++ {
		ix = rc.DecIcdf(cb.ECICDF[ecIx[i]:], 8)
		if ix == 0 {
			ix -= rc.DecIcdf(nlsfEXTICDF[:], 8)
		} else if ix == 2*nlsfQuantMaxAmpl {
			ix += rc.DecIcdf(nlsfEXTICDF[:], 8)
		}
		s.indices.NLSFIndices[i+1] = int8(ix - nlsfQuantMaxAmpl)
	}

	// Decode LSF interpolation factor
	if s.nbSubfr == maxNbSubfr {
		s.indices.NLSFInterpCoefQ2 = int8(rc.DecIcdf(nlsfInterpolationFactorICDF[:], 8))
	} else {
		s.indices.NLSFInterpCoefQ2 = 4
	}

	if s.indices.SignalType == typeVoiced {
		// Decode pitch lags
		decodeAbsoluteLagIndex := true
		if condCoding == codeConditionally && s.ecPrevSignalType == typeVoiced {
			deltaLagIndex := int16(rc.DecIcdf(pitchDeltaICDF[:], 8))
			if deltaLagIndex > 0 {
				deltaLagIndex -= 9
				s.indices.LagIndex = s.ecPrevLagIndex + deltaLagIndex
				decodeAbsoluteLagIndex = false
			}
		}
		if decodeAbsoluteLagIndex {
			s.indices.LagIndex = int16(rc.DecIcdf(pitchLagICDF[:], 8)) * int16(s.fsKHz>>1)
			s.indices.LagIndex += int16(rc.DecIcdf(s.pitchLagLowBitsICDF, 8))
		}
		s.ecPrevLagIndex = s.indices.LagIndex

		// Contour index
		s.indices.ContourIndex = int8(rc.DecIcdf(s.pitchContourICDF, 8))

		// LTP gains
		s.indices.PERIndex = int8(rc.DecIcdf(ltpPerIndexICDF[:], 8))
		for k := 0; k < s.nbSubfr; k++ {
			s.indices.LTPIndex[k] = int8(rc.DecIcdf(ltpGainICDFPtrs[s.indices.PERIndex][:], 8))
		}

		// LTP scaling
		if condCoding == codeIndependently {
			s.indices.LTPScaleIndex = int8(rc.DecIcdf(ltPscaleICDF[:], 8))
		} else {
			s.indices.LTPScaleIndex = 0
		}
	}
	s.ecPrevSignalType = int(s.indices.SignalType)

	// Decode seed
	s.indices.Seed = int8(rc.DecIcdf(uniform4ICDF[:], 8))
}
