// Mirrors silk/decoder_set_fs.c.
package silk

// decoderSetFs mirrors silk_decoder_set_fs.
func decoderSetFs(s *decoderState, fsKHz int, fsAPIHz int32) int {
	ret := 0

	if !(fsKHz == 8 || fsKHz == 12 || fsKHz == 16) {
		panic("silk: decoderSetFs: unsupported internal sampling rate")
	}
	if !(s.nbSubfr == maxNbSubfr || s.nbSubfr == maxNbSubfr/2) {
		panic("silk: decoderSetFs: invalid nbSubfr")
	}

	// New (sub)frame length
	s.subfrLength = int(smulbb(subFrameLengthMs, int32(fsKHz)))
	frameLength := int(smulbb(int32(s.nbSubfr), int32(s.subfrLength)))

	// Initialize resampler when switching internal or external sampling frequency
	if s.fsKHz != fsKHz || s.fsAPIHz != fsAPIHz {
		ret += resamplerInit(&s.resampler, smulbb(int32(fsKHz), 1000), fsAPIHz, 0)
		s.fsAPIHz = fsAPIHz
	}

	if s.fsKHz != fsKHz || frameLength != s.frameLength {
		if fsKHz == 8 {
			if s.nbSubfr == maxNbSubfr {
				s.pitchContourICDF = pitchContourNBICDF[:]
			} else {
				s.pitchContourICDF = pitchContour10MsNBICDF[:]
			}
		} else {
			if s.nbSubfr == maxNbSubfr {
				s.pitchContourICDF = pitchContourICDF[:]
			} else {
				s.pitchContourICDF = pitchContour10MsICDF[:]
			}
		}
		if s.fsKHz != fsKHz {
			s.ltpMemLength = int(smulbb(ltpMemLengthMs, int32(fsKHz)))
			if fsKHz == 8 || fsKHz == 12 {
				s.lpcOrder = minLPCOrder
				s.psNLSFCB = &nlsfCBNBMB
			} else {
				s.lpcOrder = maxLPCOrder
				s.psNLSFCB = &nlsfCBWB
			}
			switch fsKHz {
			case 16:
				s.pitchLagLowBitsICDF = uniform8ICDF[:]
			case 12:
				s.pitchLagLowBitsICDF = uniform6ICDF[:]
			case 8:
				s.pitchLagLowBitsICDF = uniform4ICDF[:]
			}
			s.firstFrameAfterReset = 1
			s.lagPrev = 100
			s.lastGainIndex = 10
			s.prevSignalType = typeNoVoiceActivity
			s.outBuf = [len(s.outBuf)]int16{}
			s.sLPCQ14Buf = [maxLPCOrder]int32{}
		}

		s.fsKHz = fsKHz
		s.frameLength = frameLength
	}

	// Check that settings are valid
	if !(s.frameLength > 0 && s.frameLength <= maxFrameLength) {
		panic("silk: decoderSetFs: invalid frame length")
	}

	return ret
}
