// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK encoder main flow

package silk

import (
	"errors"
)

// NewEncoder creates a new SILK encoder
func NewEncoder() *EncoderState {
	return &EncoderState{
		ProcessingMode: ModeFloat, // Default to floating-point mode
	}
}

// NewEncoderFIX creates a new SILK encoder with fixed-point mode
func NewEncoderFIX() *EncoderStateFIX {
	return &EncoderStateFIX{
		FsKHz: FsKHz16,
		NBSubframes: 4,
	}
}

// NewEncoderFLP creates a new SILK encoder with floating-point mode
func NewEncoderFLP() *EncoderStateFLP {
	return &EncoderStateFLP{
		FsKHz: FsKHz16,
		NBSubframes: 4,
	}
}

// SetProcessingMode sets the processing mode for the encoder
func (st *EncoderState) SetProcessingMode(mode ProcessingMode) {
	st.ProcessingMode = mode
}

// GetProcessingMode returns the current processing mode
func (st *EncoderState) GetProcessingMode() ProcessingMode {
	return st.ProcessingMode
}

// Init initializes the SILK encoder with parameters
func (st *EncoderState) Init(sampleRate, channels, bitrate int) error {
	return InitEncoder(st, sampleRate)
}

// Encode encodes a SILK frame
func (st *EncoderState) Encode(input []int16, output []byte) (int, error) {
	if st == nil {
		return 0, errors.New("nil encoder state")
	}

	if len(input) == 0 {
		return 0, errors.New("empty input")
	}

	if len(output) < 10 {
		return 0, errors.New("output buffer too small")
	}

	// Update frame parameters
	st.UpdateFrameParameters()

	// Convert input to float
	inputFloat := make([]float32, len(input))
	for i, v := range input {
		inputFloat[i] = float32(v) / 32768.0
	}

	// Preprocess: high-pass filter and DC offset removal
	st.preprocess(inputFloat)

	// Resample to internal sampling rate if needed
	if st.Control.APISampleRate != st.FsKHz*1000 {
		inputFloat = st.resample(inputFloat, st.Control.APISampleRate, st.FsKHz*1000)
	}

	// Copy to input buffer
	frameLength := st.FrameLength
	if len(inputFloat) < frameLength {
		// Pad with zeros
		padded := make([]float32, frameLength)
		copy(padded, inputFloat)
		inputFloat = padded
	}

	// Store in input buffer
	for i := 0; i < frameLength && st.InputBufIx+i < len(st.InputBuf); i++ {
		st.InputBuf[st.InputBufIx+i] = inputFloat[i]
	}

	// Voice Activity Detection
	vad := st.detectVAD(inputFloat)

	// If DTX enabled and no voice activity, encode silence
	if st.Control.UseDTX != 0 && !vad {
		return st.encodeSilence(output)
	}

	// LPC analysis
	lpc := NewLPCAnalysis(MinLpcOrder)
	lpc.Analyze(inputFloat)

	// Convert LPC to LSF
	lsf := make([]float32, MinLpcOrder)
	LPCToLSF(lpc.ACoeff[1:], lsf, MinLpcOrder)

	// Quantize LSF
	lsfQuant := make([]int32, MinLpcOrder)
	lsfQuantizer := NewNLSFQuantizer(MinLpcOrder)
	lsfQuantizer.Quantize(lsf, lsfQuant)

	// Pitch estimation
	pitchEstimator := NewPitchEstimator(st.FsKHz * 1000)
	pitchLag, pitchGain := pitchEstimator.EstimatePitchAndGain(inputFloat)

	// Quantize pitch
	pitchQuantizer := NewPitchQuantizer(pitchEstimator.MinLag, pitchEstimator.MaxLag)
	pitchLagQuant := pitchQuantizer.Quantize(float32(pitchLag))
	pitchGainQuant := QuantizeGain(pitchGain)

	// Encode subframes
	outputIx := 0

	// Write header
	vadByte := byte(0)
	if vad {
		vadByte = 1
	}
	output[outputIx] = vadByte
	outputIx++

	// Encode LSF
	for i := 0; i < MinLpcOrder && outputIx < len(output); i++ {
		output[outputIx] = byte(lsfQuant[i])
		outputIx++
	}

	// Encode pitch
	if outputIx+2 < len(output) {
		output[outputIx] = byte(pitchLagQuant >> 8)
		outputIx++
		output[outputIx] = byte(pitchLagQuant & 0xFF)
		outputIx++
		output[outputIx] = byte(pitchGainQuant)
		outputIx++
	}

	// Process subframes
	for subframe := 0; subframe < st.NBSubframes; subframe++ {
		subframeStart := subframe * st.SubFrameLength
		subframeEnd := subframeStart + st.SubFrameLength

		if subframeEnd > len(inputFloat) {
			break
		}

		subframeData := inputFloat[subframeStart:subframeEnd]

		// Apply LPC analysis filter
		lpcFiltered := make([]float32, len(subframeData))
		copy(lpcFiltered, subframeData)
		LPCAnalysisFilter(lpcFiltered, lpc.ACoeff[1:], MinLpcOrder)

		// NSQ quantization
		nsq := NewNSQQuantizer(MinLpcOrder)
		nsqOutput := make([]int16, len(lpcFiltered))
		nsq.Quantize(lpcFiltered, lpc.ACoeff[1:], st.LTPBuf, pitchLagQuant, pitchGain, nsqOutput)

		// Encode NSQ output
		for _, v := range nsqOutput {
			if outputIx < len(output)-1 {
				output[outputIx] = byte(v >> 8)
				outputIx++
				output[outputIx] = byte(v & 0xFF)
				outputIx++
			}
		}
	}

	// Update state
	st.PrevGain = pitchGain
	copy(st.PrevNLSF[:], lsf)
	st.FrameCount++

	return outputIx, nil
}

// preprocess applies preprocessing (HP filter, DC removal)
func (st *EncoderState) preprocess(signal []float32) {
	// DC offset removal
	mean := float32(0.0)
	for _, v := range signal {
		mean += v
	}
	mean /= float32(len(signal))

	for i := range signal {
		signal[i] -= mean
	}

	// Simple high-pass filter (cutoff ~50 Hz)
	hpCoef := float32(0.99)
	hpState := float32(0.0)
	for i := range signal {
		hpOut := signal[i] - hpState
		hpState = signal[i]*hpCoef + hpOut*(1-hpCoef)
		signal[i] = hpOut
	}
}

// resample resamples signal from one rate to another
func (st *EncoderState) resample(input []float32, inRate, outRate int) []float32 {
	if inRate == outRate {
		return input
	}

	// Simple linear interpolation resampling
	ratio := float64(inRate) / float64(outRate)
	outLen := int(float64(len(input)) / ratio)
	output := make([]float32, outLen)

	for i := 0; i < outLen; i++ {
		srcPos := float64(i) * ratio
		srcIdx := int(srcPos)
		frac := float32(srcPos - float64(srcIdx))

		if srcIdx < len(input)-1 {
			output[i] = input[srcIdx]*(1-frac) + input[srcIdx+1]*frac
		} else if srcIdx < len(input) {
			output[i] = input[srcIdx]
		}
	}

	return output
}

// detectVAD performs voice activity detection
func (st *EncoderState) detectVAD(signal []float32) bool {
	// Simple energy-based VAD
	energy := float32(0.0)
	for _, v := range signal {
		energy += v * v
	}
	energy /= float32(len(signal))

	// Threshold (adjust based on your needs)
	threshold := float32(1e-4)

	return energy > threshold
}

// encodeSilence encodes a silence frame (for DTX)
func (st *EncoderState) encodeSilence(output []byte) (int, error) {
	if len(output) < 2 {
		return 0, errors.New("output buffer too small")
	}

	// Silence indicator
	output[0] = 0x00
	output[1] = 0x00

	return 2, nil
}

// SetBitRate sets the target bitrate
func (st *EncoderState) SetBitRate(bitrate int) error {
	if bitrate < 500 || bitrate > 512000 {
		return errors.New("bitrate out of range")
	}
	st.Control.BitRate = bitrate
	return nil
}

// SetSampleRate sets the internal sampling rate
func (st *EncoderState) SetSampleRate(sampleRate int) error {
	switch sampleRate {
	case FsKHz8 * 1000, FsKHz12 * 1000, FsKHz16 * 1000:
		st.FsKHz = sampleRate / 1000
		st.UpdateFrameParameters()
		return nil
	}
	return errors.New("unsupported sample rate")
}

// SetPacketLossPercentage sets expected packet loss percentage
func (st *EncoderState) SetPacketLossPercentage(percentage int) error {
	if percentage < 0 || percentage > 100 {
		return errors.New("percentage out of range")
	}
	st.Control.PacketLossPercentage = percentage
	return nil
}

// GetBitRate returns current bitrate
func (st *EncoderState) GetBitRate() int {
	return st.Control.BitRate
}

// GetSampleRate returns current sample rate
func (st *EncoderState) GetSampleRate() int {
	return st.FsKHz * 1000
}

// GetFrameSize returns frame size in samples
func (st *EncoderState) GetFrameSize() int {
	return st.FrameLength
}
