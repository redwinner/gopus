package opus

// Port of opus_decode_frame / opus_decode_native (src/opus_decoder.c, float
// build). PCM is carried as float32 in [-1, 1) like the C opus_res type.

import (
	"github.com/redwinner/gopus/internal/celt"
)

func i2f(x int16) float32 { return float32(x) * (1.0 / 32768.0) }

// decodeFrame mirrors opus_decode_frame. data is the frame payload (TOC
// stripped) or nil for PLC; pcm receives frameSize*channels samples.
func (d *Decoder) decodeFrame(data []byte, pcm []float32, frameSize int, decodeFEC bool) (int, error) {
	ch := d.ch
	f20 := d.Fs / 50
	f10 := f20 >> 1
	f5 := f10 >> 1
	f2_5 := f5 >> 1
	if frameSize < f2_5 {
		return 0, ErrBufferTooSmall
	}
	if m := d.Fs / 25 * 3; frameSize > m {
		frameSize = m
	}
	length := len(data)
	if length <= 1 {
		data = nil
		if d.st.frameSize < frameSize {
			frameSize = d.st.frameSize
		}
	}

	var mode, audiosize int
	var bandwidth Bandwidth
	var dec *celt.RangeDecoder
	if data != nil {
		audiosize = d.st.frameSize
		mode = d.mode
		bandwidth = d.st.bandwidth
		dec = celt.NewRangeDecoder(data)
	} else {
		audiosize = frameSize
		mode = d.prevMode
		if d.prevRedundancy {
			mode = opusModeCeltOnly
		}
		if mode == 0 {
			for i := 0; i < audiosize*ch; i++ {
				pcm[i] = 0
			}
			return audiosize, nil
		}
		if audiosize > f20 {
			for rem := audiosize; rem > 0; {
				ret, err := d.decodeFrame(nil, pcm, min(rem, f20), false)
				if err != nil {
					return 0, err
				}
				pcm = pcm[ret*ch:]
				rem -= ret
			}
			return frameSize, nil
		} else if audiosize < f20 {
			if audiosize > f10 {
				audiosize = f10
			} else if mode != opusModeSilkOnly && audiosize > f5 && audiosize < f10 {
				audiosize = f5
			}
		}
	}

	celtAccum := mode != opusModeCeltOnly

	transition := false
	var pcmTransition []float32
	if data != nil && d.prevMode > 0 &&
		((mode == opusModeCeltOnly && d.prevMode != opusModeCeltOnly && !d.prevRedundancy) ||
			(mode != opusModeCeltOnly && d.prevMode == opusModeCeltOnly)) {
		transition = true
	}
	if transition && mode == opusModeCeltOnly {
		pcmTransition = make([]float32, f5*ch)
		if _, err := d.decodeFrame(nil, pcmTransition, min(f5, audiosize), false); err != nil {
			return 0, err
		}
	}
	if audiosize > frameSize {
		return 0, ErrBadArg
	}
	frameSize = audiosize

	// SILK processing.
	if mode != opusModeCeltOnly {
		pcmSize := frameSize
		if pcmSize < f10 {
			pcmSize = f10
		}
		silkPCM := make([]int16, pcmSize*ch)
		if d.prevMode == opusModeCeltOnly {
			d.silkDec.Reset()
		}
		ctl := &d.silkCtl
		ctl.PayloadSizeMs = max(10, 1000*audiosize/d.Fs)
		ctl.NChannelsAPI = ch
		ctl.APISampleRate = int32(d.Fs)
		if data != nil {
			ctl.NChannelsInternal = d.streamChannels
			if mode == opusModeSilkOnly {
				switch bandwidth {
				case BandwidthNarrowband:
					ctl.InternalSampleRate = 8000
				case BandwidthMediumband:
					ctl.InternalSampleRate = 12000
				default:
					ctl.InternalSampleRate = 16000
				}
			} else {
				ctl.InternalSampleRate = 16000
			}
		}
		lostFlag := 0
		if data == nil {
			lostFlag = 1
		} else if decodeFEC {
			lostFlag = 2
		}
		rc := dec
		if rc == nil {
			rc = &celt.RangeDecoder{}
		}
		ptr := 0
		for decoded := 0; decoded < frameSize; {
			var n int32
			ret := d.silkDec.Decode(ctl, lostFlag, b2i(decoded == 0), rc, silkPCM[ptr:], &n)
			if ret != 0 {
				if lostFlag != 0 {
					n = int32(frameSize - decoded)
					for i := 0; i < int(n)*ch; i++ {
						silkPCM[ptr+i] = 0
					}
				} else {
					return 0, ErrInternalError
				}
			}
			ptr += int(n) * ch
			decoded += int(n)
		}
		for i := 0; i < frameSize*ch; i++ {
			pcm[i] = i2f(silkPCM[i])
		}
	}

	// Redundancy detection.
	startBand := 0
	redundancy := false
	celtToSilk := false
	redundancyBytes := 0
	if !decodeFEC && mode != opusModeCeltOnly && data != nil {
		extra := 0
		if mode == opusModeHybrid {
			extra = 20
		}
		if dec.Tell()+17+extra <= 8*length {
			if mode == opusModeHybrid {
				redundancy = dec.DecBitLogp(12) != 0
			} else {
				redundancy = true
			}
			if redundancy {
				celtToSilk = dec.DecBitLogp(1) != 0
				if mode == opusModeHybrid {
					redundancyBytes = int(dec.DecUint(256)) + 2
				} else {
					redundancyBytes = length - ((dec.Tell() + 7) >> 3)
				}
				length -= redundancyBytes
				if length*8 < dec.Tell() {
					length = 0
					redundancyBytes = 0
					redundancy = false
				}
				dec.ShrinkStorage(redundancyBytes)
			}
		}
	}
	if mode != opusModeCeltOnly {
		startBand = 17
	}
	if data != nil && mode == opusModeHybrid {
	}
	if redundancy {
		transition = false
	}
	if transition && mode != opusModeCeltOnly {
		pcmTransition = make([]float32, f5*ch)
		if _, err := d.decodeFrame(nil, pcmTransition, min(f5, audiosize), false); err != nil {
			return 0, err
		}
	}

	if bandwidth != 0 {
		endBand := 21
		switch bandwidth {
		case BandwidthNarrowband:
			endBand = 13
		case BandwidthMediumband, BandwidthWideband:
			endBand = 17
		case BandwidthSuperWideband:
			endBand = 19
		}
		d.celtDec.SetEndBand(endBand)
	}
	d.celtDec.SetChannels(d.streamChannels)

	var redundantAudio []float32
	if redundancy {
		redundantAudio = make([]float32, f5*ch)
	}
	var redundantRng uint32
	if redundancy && celtToSilk {
		d.celtDec.SetStartBand(0)
		d.celtDec.DecodeFrame(data[length:length+redundancyBytes], redundantAudio, f5, nil, false)
		redundantRng = d.celtDec.RNG()
	}
	d.celtDec.SetStartBand(startBand)

	if mode != opusModeSilkOnly {
		celtFrameSize := min(f20, frameSize)
		if mode != d.prevMode && d.prevMode > 0 && !d.prevRedundancy {
			d.celtDec.Reset()
		}
		var cdata []byte
		if data != nil && !decodeFEC {
			cdata = data[:length]
		}
		ret := d.celtDec.DecodeFrame(cdata, pcm[:celtFrameSize*ch], celtFrameSize, dec, celtAccum)
		if ret < 0 {
			return 0, celtError(ret)
		}
		d.st.finalRange = d.celtDec.RNG()
	} else {
		if d.prevMode == opusModeHybrid && !(redundancy && celtToSilk && d.prevRedundancy) {
			d.celtDec.SetStartBand(0)
			d.celtDec.DecodeFrame([]byte{0xFF, 0xFF}, pcm[:f2_5*ch], f2_5, nil, celtAccum)
		}
		if data != nil {
			d.st.finalRange = dec.Rng()
		} else {
			d.st.finalRange = 0
		}
	}
	window := d.celtDec.Window()

	if redundancy && !celtToSilk {
		d.celtDec.Reset()
		d.celtDec.SetStartBand(0)
		d.celtDec.DecodeFrame(data[length:length+redundancyBytes], redundantAudio, f5, nil, false)
		redundantRng = d.celtDec.RNG()
		smoothFade(pcm[ch*(frameSize-f2_5):], redundantAudio[ch*f2_5:], pcm[ch*(frameSize-f2_5):],
			f2_5, ch, window, d.Fs)
	}
	if redundancy && celtToSilk && (d.prevMode != opusModeSilkOnly || d.prevRedundancy) {
		for c := 0; c < ch; c++ {
			for i := 0; i < f2_5; i++ {
				pcm[ch*i+c] = redundantAudio[ch*i+c]
			}
		}
		smoothFade(redundantAudio[ch*f2_5:], pcm[ch*f2_5:], pcm[ch*f2_5:], f2_5, ch, window, d.Fs)
	}
	if transition {
		if audiosize >= f5 {
			copy(pcm[:ch*f2_5], pcmTransition[:ch*f2_5])
			smoothFade(pcmTransition[ch*f2_5:], pcm[ch*f2_5:], pcm[ch*f2_5:], f2_5, ch, window, d.Fs)
		} else {
			smoothFade(pcmTransition, pcm, pcm, f2_5, ch, window, d.Fs)
		}
	}

	if d.gain != 0 {
		applyDecodeGain(pcm, frameSize*ch, d.gain)
	}

	if length <= 1 {
		d.st.finalRange = 0
	} else {
		d.st.finalRange ^= redundantRng
	}
	d.prevMode = mode
	d.prevRedundancy = redundancy && !celtToSilk
	return audiosize, nil
}

// decodeNative mirrors opus_decode_native (non-self-delimited). It returns
// the decoded PCM (n*channels float samples).
func (d *Decoder) decodeNative(packet []byte, frameSize int, decodeFEC bool, softClipOn bool) ([]float32, int, error) {
	ch := d.ch
	if (decodeFEC || len(packet) == 0) && frameSize%(d.Fs/400) != 0 {
		return nil, 0, ErrBadArg
	}
	pcm := make([]float32, frameSize*ch)
	n, err := d.decodeNativeInto(packet, pcm, frameSize, decodeFEC, softClipOn)
	if err != nil {
		return nil, 0, err
	}
	return pcm[:n*ch], n, nil
}

func (d *Decoder) decodeNativeInto(packet []byte, pcm []float32, frameSize int, decodeFEC bool, softClipOn bool) (int, error) {
	n, _, err := d.decodeNativeSelfDelimited(packet, pcm, frameSize, decodeFEC, softClipOn, false)
	return n, err
}

// decodeNativeSelfDelimited mirrors opus_decode_native with the self_delimited
// flag. In multistream mode a packet holds several streams back to back, so the
// parse consumes only the current stream's bytes and reports how many were used.
func (d *Decoder) decodeNativeSelfDelimited(packet []byte, pcm []float32, frameSize int,
	decodeFEC, softClipOn, selfDelimited bool) (int, int, error) {
	ch := d.ch
	if len(packet) == 0 {
		count := 0
		for count < frameSize {
			ret, err := d.decodeFrame(nil, pcm[count*ch:], frameSize-count, false)
			if err != nil {
				return 0, 0, err
			}
			count += ret
		}
		d.st.lastPacketDuration = count
		return count, 0, nil
	}
	pmode := packetGetMode(packet)
	pbw, _ := PacketGetBandwidth(packet)
	pframe := packetGetSamplesPerFrame(packet, d.Fs)
	pch, _ := PacketGetNbChannels(packet)
	_, frames, _, _, packetOffset, count, err := packetParse(packet, selfDelimited)
	if err != nil {
		return 0, 0, err
	}
	if decodeFEC {
		if frameSize < pframe || pmode == opusModeCeltOnly || d.mode == opusModeCeltOnly {
			n, _, err := d.decodeNativeSelfDelimited(nil, pcm, frameSize, false, softClipOn, false)
			return n, packetOffset, err
		}
		durationCopy := d.st.lastPacketDuration
		if frameSize-pframe != 0 {
			if _, _, err := d.decodeNativeSelfDelimited(nil, pcm, frameSize-pframe, false, softClipOn, false); err != nil {
				d.st.lastPacketDuration = durationCopy
				return 0, 0, err
			}
		}
		d.mode = pmode
		d.st.bandwidth = pbw
		d.st.frameSize = pframe
		d.streamChannels = pch
		if _, err := d.decodeFrame(frames[0], pcm[ch*(frameSize-pframe):], pframe, true); err != nil {
			return 0, 0, err
		}
		d.st.lastPacketDuration = frameSize
		return frameSize, packetOffset, nil
	}
	if count*pframe > frameSize {
		return 0, 0, ErrBufferTooSmall
	}
	d.mode = pmode
	d.st.bandwidth = pbw
	d.st.frameSize = pframe
	d.streamChannels = pch
	nb := 0
	for i := 0; i < count; i++ {
		ret, err := d.decodeFrame(frames[i], pcm[nb*ch:], frameSize-nb, false)
		if err != nil {
			return 0, 0, err
		}
		nb += ret
	}
	d.st.lastPacketDuration = nb
	if softClipOn {
		softClip(pcm, nb, ch, d.softclipMem[:])
	} else {
		d.softclipMem = [2]float32{}
	}
	return nb, packetOffset, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
