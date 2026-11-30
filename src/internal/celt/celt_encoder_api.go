// Exported wrapper around the CELT-only encoder for the top-level opus
// encoder (src/opus_encoder.c). Mirrors the celt_encoder_ctl surface that
// opus_encode_native uses, plus the frame entry point.

package celt

// CeltEncoder is a CELT-only encoder state.
type CeltEncoder struct {
	st celtEncoder
}

// NewCeltEncoder creates a CELT encoder for the given sampling rate (8/12/16/
// 24/48 kHz) and channel count. It mirrors celt_encoder_init.
func NewCeltEncoder(sampleRate, channels int) *CeltEncoder {
	e := &CeltEncoder{}
	if celtEncoderInit(&e.st, sampleRate, channels) != 0 {
		return nil
	}
	return e
}

// Overlap returns the mode overlap (120 samples at 48 kHz).
func (e *CeltEncoder) Overlap() int { return e.st.mode.overlap }

// Window returns the mode window coefficients.
func (e *CeltEncoder) Window() []float32 { return e.st.mode.window }

// SetEndBand mirrors CELT_SET_END_BAND.
func (e *CeltEncoder) SetEndBand(end int) { e.st.end = end }

// SetStartBand mirrors CELT_SET_START_BAND.
func (e *CeltEncoder) SetStartBand(start int) { e.st.start = start }

// SetChannels mirrors CELT_SET_CHANNELS: the number of coded channels.
func (e *CeltEncoder) SetChannels(ch int) { e.st.streamChannels = ch }

// SetVBR mirrors OPUS_SET_VBR on the CELT encoder.
func (e *CeltEncoder) SetVBR(v bool) {
	if v {
		e.st.vbr = 1
	} else {
		e.st.vbr = 0
	}
}

// SetVBRConstraint mirrors OPUS_SET_VBR_CONSTRAINT.
func (e *CeltEncoder) SetVBRConstraint(v bool) {
	if v {
		e.st.constrainedVbr = 1
	} else {
		e.st.constrainedVbr = 0
	}
}

// SetBitrate mirrors OPUS_SET_BITRATE; use BitrateMax for CBR.
func (e *CeltEncoder) SetBitrate(bps int32) { e.st.bitrate = bps }

// SetComplexity mirrors OPUS_SET_COMPLEXITY.
func (e *CeltEncoder) SetComplexity(c int) { e.st.complexity = c }

// SetLSBDepth mirrors OPUS_SET_LSB_DEPTH.
func (e *CeltEncoder) SetLSBDepth(d int) { e.st.lsbDepth = d }

// SetPrediction mirrors CELT_SET_PREDICTION.
func (e *CeltEncoder) SetPrediction(value int) {
	if value <= 1 {
		e.st.disablePf = 1
	} else {
		e.st.disablePf = 0
	}
	if value == 0 {
		e.st.forceIntra = 1
	} else {
		e.st.forceIntra = 0
	}
}

// SetLossRate mirrors OPUS_SET_PACKET_LOSS_PERC on the CELT encoder.
func (e *CeltEncoder) SetLossRate(p int) { e.st.lossRate = p }

// SetDisableInv mirrors CELT_SET_DISABLE_INV (phase inversion off).
func (e *CeltEncoder) SetDisableInv(v bool) {
	if v {
		e.st.disableInv = 1
	} else {
		e.st.disableInv = 0
	}
}

// Reset mirrors OPUS_RESET_STATE on the CELT encoder.
func (e *CeltEncoder) Reset() { celtEncoderReset(&e.st) }

// SetSilkInfo mirrors CELT_SET_SILK_INFO (hybrid mode only).
func (e *CeltEncoder) SetSilkInfo(info SILKInfo) { e.st.silkInfo = info }

// SetAnalysis mirrors CELT_SET_ANALYSIS: the tonality analysis results for the
// frame about to be encoded. The C top level always sets it in CELT-only mode,
// even when the analysis did not produce a valid frame.
func (e *CeltEncoder) SetAnalysis(info AnalysisInfo) { e.st.analysis = info }

// SetLFE mirrors OPUS_SET_LFE: it marks the stream as an LFE channel, which
// keeps CELT to the first bands and disables the temporal VBR.
func (e *CeltEncoder) SetLFE(v bool) {
	if v {
		e.st.lfe = 1
	} else {
		e.st.lfe = 0
	}
}

// SetEnergyMask mirrors CELT_SET_ENERGY_MASK: the per-band surround masking
// offsets (channels*nbEBands, log2 domain) computed by the multistream
// surround encoder. A nil mask disables the surround path. The C encoder keeps
// the caller's pointer; the mask is copied here so that the caller may reuse
// its buffer for the next stream.
func (e *CeltEncoder) SetEnergyMask(mask []float32) {
	if mask == nil {
		e.st.energyMask = nil
		return
	}
	e.st.energyMask = append([]float32(nil), mask...)
}

// ShortMdctSize returns mode->shortMdctSize.
func (e *CeltEncoder) ShortMdctSize() int { return e.st.mode.shortMdctSize }

// MaxLM returns mode->maxLM.
func (e *CeltEncoder) MaxLM() int { return e.st.mode.maxLM }

// Preemph returns mode->preemph.
func (e *CeltEncoder) Preemph() [4]float32 { return e.st.mode.preemph }

// MdctForward mirrors clt_mdct_forward with the encoder's mode window and MDCT
// state (it trashes in). The multistream surround analysis needs it to compute
// the per-band energy of each channel.
func (e *CeltEncoder) MdctForward(in, out []float32, overlap, shift, stride int) {
	cltMdctForward(&e.st.mode.mdct, in, out, e.st.mode.window, overlap, shift, stride)
}

// ComputeBandEnergies mirrors compute_band_energies for the encoder's mode.
func (e *CeltEncoder) ComputeBandEnergies(X, bandE []float32, end, C, LM int) {
	computeBandEnergies(e.st.mode, X, bandE, end, C, LM)
}

// Amp2Log2 mirrors amp2Log2 for the encoder's mode.
func (e *CeltEncoder) Amp2Log2(effEnd, end int, bandE, bandLogE []float32, C int) {
	amp2Log2(e.st.mode, effEnd, end, bandE, bandLogE, C)
}

// ResamplingFactor mirrors resampling_factor: the CELT decimation factor for
// the given API sampling rate.
func ResamplingFactor(rate int) int { return resamplingFactor(rate) }

// CeltInnerProd mirrors celt_inner_prod (float build).
func CeltInnerProd(x, y []float32, n int) float32 { return celtInnerProd(x, y, n) }

// CeltLog2 mirrors celt_log2 (float build).
func CeltLog2(x float32) float32 { return celtLog2(x) }

// CeltPreemphasis mirrors celt_preemphasis (float build): it filters pcm into
// inp with the mode's pre-emphasis coefficients, keeping the filter state in
// *mem. The multistream surround analysis uses it before the MDCT.
func CeltPreemphasis(pcm, inp []float32, N, CC, upsample int, coef [4]float32, mem *float32, clip int) {
	celtPreemphasis(pcm, inp, N, CC, upsample, coef, mem, clip)
}

// EncodeWithEc mirrors celt_encode_with_ec with an existing range coder, which
// is what hybrid mode needs after SILK has written into the same packet.
func (e *CeltEncoder) EncodeWithEc(pcm []float32, frameSize int, compressed []byte,
	nbCompressedBytes int, enc *RangeEncoder) (int, uint32) {
	n := celtEncodeWithEc(&e.st, pcm, frameSize, compressed, nbCompressedBytes, enc)
	if n < 0 {
		return n, 0
	}
	return n, enc.Rng()
}

// Encode mirrors celt_encode_with_ec with a fresh range coder over compressed
// (whose length is the buffer capacity) and a target of nbCompressedBytes. It
// returns the number of bytes written and the final range, or a negative opus
// error code.
func (e *CeltEncoder) Encode(pcm []float32, frameSize int, compressed []byte, nbCompressedBytes int) (int, uint32) {
	enc := &ecEnc{}
	enc.ecEncInit(compressed)
	// The top level always shrinks the range coder to the payload size first
	// (ec_enc_shrink right before the call), which is what anchors the tail
	// bytes of the frame.
	enc.ecEncShrink(uint32(nbCompressedBytes))
	n := celtEncodeWithEc(&e.st, pcm, frameSize, compressed, nbCompressedBytes, enc)
	if n < 0 {
		return n, 0
	}
	return n, enc.rng
}
