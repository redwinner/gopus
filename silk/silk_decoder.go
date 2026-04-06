// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK decoder main flow

package silk

import (
	"errors"
)

// Decode decodes a SILK frame
func (st *DecoderState) Decode(input []byte, output []int16) (int, error) {
	if st == nil {
		return 0, errors.New("nil decoder state")
	}

	// Update frame parameters
	st.UpdateFrameParameters()

	// Check if this is a PLC frame (empty or too small)
	if len(input) == 0 || len(input) < 2 {
		return st.DecodePLC(output)
	}

	// Check for silence frame (DTX)
	if len(input) == 2 && input[0] == 0x00 && input[1] == 0x00 {
		return st.DecodePLC(output)
	}

	inputIx := 0

	// Read header (VAD flag)
	inputIx++ // Skip VAD byte for now

	// Decode LSF
	lsfQuant := make([]int32, MinLpcOrder)
	for i := 0; i < MinLpcOrder && inputIx < len(input); i++ {
		lsfQuant[i] = int32(input[inputIx])
		inputIx++
	}

	// Dequantize LSF
	lsf := make([]float32, MinLpcOrder)
	lsfQuantizer := NewNLSFQuantizer(MinLpcOrder)
	lsfQuantizer.Dequantize(lsfQuant, lsf)
	NLSFStabilize(lsf, MinLpcOrder)

	// Convert LSF to LPC
	lpc := make([]float32, MinLpcOrder)
	LSFToLPC(lsf, lpc, MinLpcOrder)

	// Decode pitch
	var pitchLagQuant int
	var pitchGainQuant int
	if inputIx+2 < len(input) {
		pitchLagQuant = int(input[inputIx])<<8 | int(input[inputIx+1])
		inputIx += 2
		pitchGainQuant = int(input[inputIx])
		inputIx++
	}

	pitchGain := DequantizeGain(pitchGainQuant)

	// Allocate output buffer
	frameLength := st.FrameLength
	outputFloat := make([]float32, frameLength)

	// Process subframes
	for subframe := 0; subframe < st.NBSubframes; subframe++ {
		subframeLength := st.SubFrameLength
		subframeStart := subframe * subframeLength
		subframeEnd := subframeStart + subframeLength

		if subframeEnd > len(outputFloat) {
			break
		}

		// Decode NSQ output
		nsqOutput := make([]int16, subframeLength)
		for i := 0; i < subframeLength && inputIx < len(input)-1; i++ {
			nsqOutput[i] = int16(input[inputIx])<<8 | int16(input[inputIx+1])
			inputIx += 2
		}

		// Convert to float
		nsqFloat := make([]float32, subframeLength)
		for i, v := range nsqOutput {
			nsqFloat[i] = float32(v) / 32768.0
		}

		// Apply LPC synthesis filter
		lpcSynthesis := make([]float32, subframeLength)
		copy(lpcSynthesis, nsqFloat)
		LPCSynthesisFilter(lpcSynthesis, lpc, nil, MinLpcOrder)

		// Add LTP contribution
		for i := 0; i < subframeLength; i++ {
			if i >= pitchLagQuant {
				lpcSynthesis[i] += pitchGain * lpcSynthesis[i-pitchLagQuant]
			}
		}

		// Store in output
		for i := 0; i < subframeLength && subframeStart+i < len(outputFloat); i++ {
			outputFloat[subframeStart+i] = lpcSynthesis[i]
		}
	}

	// Apply de-emphasis
	st.deemphasis(outputFloat)

	// Convert to int16
	for i := 0; i < frameLength && i < len(output); i++ {
		sample := outputFloat[i] * 32768.0
		if sample > 32767 {
			sample = 32767
		}
		if sample < -32768 {
			sample = -32768
		}
		output[i] = int16(sample)
	}

	// Save PLC state
	st.PLC.LastPitchL = pitchLagQuant
	st.PLC.PitchG = pitchGain
	copy(st.PLC.PrevLPC[:], lpc)

	// Update state
	copy(st.PrevNLSF[:], lsf)
	st.PrevGain = pitchGain
	st.FrameCount++

	return frameLength, nil
}

// DecodePLC performs packet loss concealment
func (st *DecoderState) DecodePLC(output []int16) (int, error) {
	frameLength := st.FrameLength

	// Generate comfort noise
	cng := NewCNGQuantizer()

	// Use previous frame's energy
	energy := st.PrevGain * st.PrevGain
	if energy < 1e-10 {
		energy = 1e-10
	}

	cng.TargetEnergy = energy
	copy(cng.Shape, st.PLC.PrevLPC[:])

	// Generate noise
	noise := make([]float32, frameLength)
	cng.Generate(noise)

	// Apply LPC synthesis to shape the noise
	lpc := make([]float32, MinLpcOrder)
	for i := range lpc {
		if i < len(st.PLC.PrevLPC) {
			lpc[i] = st.PLC.PrevLPC[i]
		}
	}

	// Apply attenuation based on PLC count
	attenuation := float32(1.0 - 0.1*float64(st.PLC.SubFrameloss))
	if attenuation < 0.5 {
		attenuation = 0.5
	}

	// LPC synthesis with decay
	outputFloat := make([]float32, frameLength)
	for i := 0; i < frameLength; i++ {
		outputFloat[i] = noise[i]
		for j := 1; j <= MinLpcOrder && j <= i; j++ {
			if j-1 < len(lpc) {
				outputFloat[i] -= lpc[j-1] * outputFloat[i-j]
			}
		}
		outputFloat[i] *= attenuation
	}

	// Convert to int16
	for i := 0; i < frameLength && i < len(output); i++ {
		sample := outputFloat[i] * 32768.0
		if sample > 32767 {
			sample = 32767
		}
		if sample < -32768 {
			sample = -32768
		}
		output[i] = int16(sample)
	}

	// Update PLC state
	st.PLC.SubFrameloss++
	if st.PLC.SubFrameloss > 10 {
		st.PLC.SubFrameloss = 10
	}

	return frameLength, nil
}

// deemphasis applies de-emphasis filter
func (st *DecoderState) deemphasis(signal []float32) {
	coef := float32(0.85)
	state := float32(0.0)

	for i := range signal {
		signal[i] = signal[i] + coef*state
		state = signal[i]
	}
}

// SetSampleRate sets the internal sampling rate
func (st *DecoderState) SetSampleRate(sampleRate int) error {
	switch sampleRate {
	case FsKHz8 * 1000, FsKHz12 * 1000, FsKHz16 * 1000:
		st.FsKHz = sampleRate / 1000
		st.UpdateFrameParameters()
		return nil
	}
	return errors.New("unsupported sample rate")
}

// GetSampleRate returns current sample rate
func (st *DecoderState) GetSampleRate() int {
	return st.FsKHz * 1000
}

// GetFrameSize returns frame size in samples
func (st *DecoderState) GetFrameSize() int {
	return st.FrameLength
}

// GetLastPitch returns last detected pitch period
func (st *DecoderState) GetLastPitch() int {
	return st.PLC.LastPitchL
}

// GetVAD returns VAD decision for last frame
func (st *DecoderState) GetVAD() bool {
	return st.PLC.PitchG > 0.1
}

// DecodeFloat decodes to float output
func (st *DecoderState) DecodeFloat(input []byte, output []float32) (int, error) {
	intOutput := make([]int16, len(output))
	n, err := st.Decode(input, intOutput)
	if err != nil {
		return 0, err
	}

	for i := 0; i < n && i < len(output); i++ {
		output[i] = float32(intOutput[i]) / 32768.0
	}

	return n, nil
}