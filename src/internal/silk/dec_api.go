// Mirrors silk/dec_API.c (decoder super struct and silk_Decode).
package silk

import "github.com/redwinner/gopus/internal/celt"

// SILK error codes (silk/errors.h, decoder subset).
const (
	NoError                        = 0
	ErrDecInvalidSamplingFrequency = -200
	ErrDecPayloadTooLarge          = -201
	ErrDecPayloadError             = -202
	ErrDecInvalidFrameSize         = -203
)

// lostFlag values for Decoder.Decode (silk/control.h).
const (
	FlagDecodeNormal = 0
	FlagPacketLost   = 1
	FlagDecodeLBRR   = 2
)

// DecControl mirrors the used fields of silk_DecControlStruct.
type DecControl struct {
	NChannelsAPI       int
	NChannelsInternal  int
	APISampleRate      int32
	InternalSampleRate int32
	PayloadSizeMs      int
	PrevPitchLag       int
}

// Decoder mirrors silk_decoder.
type Decoder struct {
	channelState         [decoderNumChannels]decoderState
	sStereo              stereoDecState
	nChannelsAPI         int
	nChannelsInternal    int
	prevDecodeOnlyMiddle int
}

// NewDecoder mirrors silk_InitDecoder on a fresh decoder.
func NewDecoder() *Decoder {
	d := new(Decoder)
	for n := 0; n < decoderNumChannels; n++ {
		initDecoder(&d.channelState[n])
	}
	return d
}

// Reset mirrors silk_ResetDecoder for all channels.
func (d *Decoder) Reset() {
	for n := 0; n < decoderNumChannels; n++ {
		resetDecoder(&d.channelState[n])
	}
	d.sStereo = stereoDecState{}
	d.prevDecodeOnlyMiddle = 0
}

// Decode mirrors silk_Decode. Decoding LBRR data for FEC (FlagDecodeLBRR) is
// out of scope, but the control flow is kept. It returns a SILK error code
// (0 on success).
func (d *Decoder) Decode(ctl *DecControl, lostFlag int, newPacketFlag int,
	rc *celt.RangeDecoder, samplesOut []int16, nSamplesOut *int32) int {

	ret := NoError
	decodeOnlyMiddle := 0
	var nSamplesOutDec int
	var msPredQ13 [2]int32
	cs := &d.channelState

	if newPacketFlag != 0 {
		for n := 0; n < ctl.NChannelsInternal; n++ {
			cs[n].nFramesDecoded = 0
		}
	}

	// Mono -> stereo transition in bitstream: init state of second channel.
	if ctl.NChannelsInternal > d.nChannelsInternal {
		initDecoder(&cs[1])
	}

	stereoToMono := ctl.NChannelsInternal == 1 && d.nChannelsInternal == 2 &&
		ctl.InternalSampleRate == int32(1000*cs[0].fsKHz)

	if cs[0].nFramesDecoded == 0 {
		for n := 0; n < ctl.NChannelsInternal; n++ {
			switch ctl.PayloadSizeMs {
			case 0, 10:
				cs[n].nFramesPerPacket = 1
				cs[n].nbSubfr = 2
			case 20:
				cs[n].nFramesPerPacket = 1
				cs[n].nbSubfr = 4
			case 40:
				cs[n].nFramesPerPacket = 2
				cs[n].nbSubfr = 4
			case 60:
				cs[n].nFramesPerPacket = 3
				cs[n].nbSubfr = 4
			default:
				return ErrDecInvalidFrameSize
			}
			fsKHzDec := int((ctl.InternalSampleRate >> 10) + 1)
			if fsKHzDec != 8 && fsKHzDec != 12 && fsKHzDec != 16 {
				return ErrDecInvalidSamplingFrequency
			}
			ret += decoderSetFs(&cs[n], fsKHzDec, ctl.APISampleRate)
		}
	}

	if ctl.NChannelsAPI == 2 && ctl.NChannelsInternal == 2 &&
		(d.nChannelsAPI == 1 || d.nChannelsInternal == 1) {
		d.sStereo.predPrevQ13 = [2]int16{}
		d.sStereo.sSide = [2]int16{}
		cs[1].resampler = cs[0].resampler
	}
	d.nChannelsAPI = ctl.NChannelsAPI
	d.nChannelsInternal = ctl.NChannelsInternal

	if ctl.APISampleRate > int32(maxAPIFsKHz*1000) || ctl.APISampleRate < 8000 {
		return ErrDecInvalidSamplingFrequency
	}

	if lostFlag != FlagPacketLost && cs[0].nFramesDecoded == 0 {
		// First decoder call for this payload: decode VAD flags and LBRR flag.
		for n := 0; n < ctl.NChannelsInternal; n++ {
			for i := 0; i < cs[n].nFramesPerPacket; i++ {
				cs[n].vadFlags[i] = rc.DecBitLogp(1)
			}
			cs[n].lbrrFlag = rc.DecBitLogp(1)
		}
		// Decode LBRR flags.
		for n := 0; n < ctl.NChannelsInternal; n++ {
			cs[n].lbrrFlags = [maxFramesPerPacket]int{}
			if cs[n].lbrrFlag != 0 {
				if cs[n].nFramesPerPacket == 1 {
					cs[n].lbrrFlags[0] = 1
				} else {
					sym := rc.DecIcdf(lbrrFlagsICDFPtr[cs[n].nFramesPerPacket-2], 8) + 1
					for i := 0; i < cs[n].nFramesPerPacket; i++ {
						cs[n].lbrrFlags[i] = (sym >> uint(i)) & 1
					}
				}
			}
		}

		if lostFlag == FlagDecodeNormal {
			// Regular decoding: skip all LBRR data.
			var pulses [maxFrameLength]int16
			for i := 0; i < cs[0].nFramesPerPacket; i++ {
				for n := 0; n < ctl.NChannelsInternal; n++ {
					if cs[n].lbrrFlags[i] == 0 {
						continue
					}
					if ctl.NChannelsInternal == 2 && n == 0 {
						stereoDecodePred(rc, msPredQ13[:])
						if cs[1].lbrrFlags[i] == 0 {
							decodeOnlyMiddle = stereoDecodeMidOnly(rc)
						}
					}
					condCoding := codeIndependently
					if i > 0 && cs[n].lbrrFlags[i-1] != 0 {
						condCoding = codeConditionally
					}
					decodeIndices(&cs[n], rc, i, 1, condCoding)
					decodePulses(rc, pulses[:], int(cs[n].indices.SignalType),
						int(cs[n].indices.QuantOffsetType), cs[n].frameLength)
				}
			}
		}
	}

	// Get MS predictor index.
	if ctl.NChannelsInternal == 2 {
		if lostFlag == FlagDecodeNormal ||
			(lostFlag == FlagDecodeLBRR && cs[0].lbrrFlags[cs[0].nFramesDecoded] == 1) {
			stereoDecodePred(rc, msPredQ13[:])
			// For LBRR data, decode the mid-only flag only if the side channel's LBRR flag is false.
			if (lostFlag == FlagDecodeNormal && cs[1].vadFlags[cs[0].nFramesDecoded] == 0) ||
				(lostFlag == FlagDecodeLBRR && cs[1].lbrrFlags[cs[0].nFramesDecoded] == 0) {
				decodeOnlyMiddle = stereoDecodeMidOnly(rc)
			} else {
				decodeOnlyMiddle = 0
			}
		} else {
			for n := 0; n < 2; n++ {
				msPredQ13[n] = int32(d.sStereo.predPrevQ13[n])
			}
		}
	}

	// Reset side channel decoder prediction memory for first frame with side coding.
	if ctl.NChannelsInternal == 2 && decodeOnlyMiddle == 0 && d.prevDecodeOnlyMiddle == 1 {
		cs[1].outBuf = [maxFrameLength + 2*maxSubFrameLength]int16{}
		cs[1].sLPCQ14Buf = [maxLPCOrder]int32{}
		cs[1].lagPrev = 100
		cs[1].lastGainIndex = 10
		cs[1].prevSignalType = typeNoVoiceActivity
		cs[1].firstFrameAfterReset = 1
	}

	chStride := cs[0].frameLength + 2
	storage := make([]int16, ctl.NChannelsInternal*chStride)
	var tmp [2][]int16
	tmp[0] = storage
	tmp[1] = storage[chStride:]

	var hasSide bool
	if lostFlag == FlagDecodeNormal {
		hasSide = decodeOnlyMiddle == 0
	} else {
		hasSide = d.prevDecodeOnlyMiddle == 0 ||
			(ctl.NChannelsInternal == 2 && lostFlag == FlagDecodeLBRR &&
				cs[1].lbrrFlags[cs[1].nFramesDecoded] == 1)
	}

	// Call decoder for one frame.
	for n := 0; n < ctl.NChannelsInternal; n++ {
		if n == 0 || hasSide {
			frameIndex := cs[0].nFramesDecoded - n
			var condCoding int
			if frameIndex <= 0 {
				condCoding = codeIndependently
			} else if lostFlag == FlagDecodeLBRR {
				if cs[n].lbrrFlags[frameIndex-1] != 0 {
					condCoding = codeConditionally
				} else {
					condCoding = codeIndependently
				}
			} else if n > 0 && d.prevDecodeOnlyMiddle != 0 {
				// A side frame was skipped in this packet; LTP state is well-defined.
				condCoding = codeIndependentlyNoLTPScl
			} else {
				condCoding = codeConditionally
			}
			ret += decodeFrame(&cs[n], rc, tmp[n][2:], &nSamplesOutDec, lostFlag, condCoding)
		} else {
			for i := 2; i < 2+nSamplesOutDec; i++ {
				tmp[n][i] = 0
			}
		}
		cs[n].nFramesDecoded++
	}

	if ctl.NChannelsAPI == 2 && ctl.NChannelsInternal == 2 {
		// Convert mid/side to left/right.
		stereoMSToLR(&d.sStereo, tmp[0], tmp[1], msPredQ13[:], cs[0].fsKHz, nSamplesOutDec)
	} else {
		// Buffering.
		tmp[0][0], tmp[0][1] = d.sStereo.sMid[0], d.sStereo.sMid[1]
		d.sStereo.sMid[0], d.sStereo.sMid[1] = tmp[0][nSamplesOutDec], tmp[0][nSamplesOutDec+1]
	}

	// Number of output samples.
	*nSamplesOut = (int32(nSamplesOutDec) * ctl.APISampleRate) / smulbb(int32(cs[0].fsKHz), 1000)
	nOut := int(*nSamplesOut)
	resampleOut := make([]int16, nOut)

	nCh := minInt(ctl.NChannelsAPI, ctl.NChannelsInternal)
	for n := 0; n < nCh; n++ {
		ret += resampler(&cs[n].resampler, resampleOut, tmp[n][1:], int32(nSamplesOutDec))

		// Interleave if stereo output and stereo stream.
		if ctl.NChannelsAPI == 2 {
			for i := 0; i < nOut; i++ {
				samplesOut[n+2*i] = resampleOut[i]
			}
		} else {
			copy(samplesOut[:nOut], resampleOut)
		}
	}

	// Create two channel output from mono stream.
	if ctl.NChannelsAPI == 2 && ctl.NChannelsInternal == 1 {
		if stereoToMono {
			// Resample right channel for newly collapsed stereo, in case we
			// weren't doing collapsing when switching to mono.
			ret += resampler(&cs[1].resampler, resampleOut, tmp[0][1:], int32(nSamplesOutDec))
			for i := 0; i < nOut; i++ {
				samplesOut[1+2*i] = resampleOut[i]
			}
		} else {
			for i := 0; i < nOut; i++ {
				samplesOut[1+2*i] = samplesOut[2*i]
			}
		}
	}

	// Export pitch lag, measured at 48 kHz sampling rate.
	if cs[0].prevSignalType == typeVoiced {
		multTab := [3]int{6, 4, 3}
		ctl.PrevPitchLag = cs[0].lagPrev * multTab[(cs[0].fsKHz-8)>>2]
	} else {
		ctl.PrevPitchLag = 0
	}

	if lostFlag == FlagPacketLost {
		// On packet loss, remove the gain clamping to prevent the energy
		// "bouncing back" if packets are lost while the energy is falling.
		for i := 0; i < d.nChannelsInternal; i++ {
			cs[i].lastGainIndex = 10
		}
	} else {
		d.prevDecodeOnlyMiddle = decodeOnlyMiddle
	}
	return ret
}
