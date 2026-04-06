// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT decoder implementation

package celt

import (
	"errors"
	"math"

	"github.com/redwinner/gopus/dsp"
)

// DecoderState represents the CELT decoder state
type DecoderState struct {
	// Mode
	Mode *CELTMode

	// Configuration
	SampleRate   int
	Channels     int
	Complexity   int

	// Output buffers
	OutputBuffer []float32

	// MDCT state
	MDCTOverlap  []float32

	// Frequency domain data
	Freq         []float32  // Frequency bins
	BandE        []float32  // Band energies (coarse)
	BandLogE     []float32  // Log band energies
	BandEFine    []float32  // Fine energies
	NormFreq     []float32  // Normalized frequency data

	// Bit allocation
	Pulses       []int      // Pulses per band
	EBits        []int      // Energy bits per band
	FineBits     []int      // Fine energy bits per band

	// De-emphasis
	DeemphMem    []float32

	// Range decoder
	Dec          *RangeDecoder

	// Statistics
	TotalBytes   int
	FrameCount   int

	// PLC
	PLCEnabled   bool
	PLCState     PLCState
}

// PLCState holds packet loss concealment state
type PLCState struct {
	PreviousFreq     []float32
	PreviousBandE    []float32
	PreviousLogE     []float32
	PitchPeriod      int
	PitchGain        float32
	DecayFactor      float32
	ConcealCount     int
}

// DecoderGetSize returns the size needed for the decoder state
func DecoderGetSize(sampleRate, channels int) int {
	// Calculate based on maximum possible allocation
	mode := FindMode(sampleRate, 960)

	size := 0
	size += 4096                              // Base structure
	size += mode.MDCTSize * channels * 4      // Output buffers
	size += mode.MDCTSize * channels * 4      // MDCT overlap
	size += mode.MDCTSize * 2 * channels * 4  // Frequency domain
	size += mode.NBands * channels * 4 * 4    // Band data
	size += mode.NBands * channels * 4        // PLC state
	size += 65536                             // Range decoder input buffer

	return size
}

// DecoderInit initializes a CELT decoder
func DecoderInit(st *DecoderState, sampleRate, channels, frameSize int) error {
	if st == nil {
		return errors.New("nil decoder state")
	}

	// Find mode
	mode := FindMode(sampleRate, frameSize)
	if mode == nil {
		return errors.New("unsupported sample rate or frame size")
	}

	st.Mode = mode
	st.SampleRate = sampleRate
	st.Channels = channels
	st.Complexity = 5

	// Allocate buffers
	sampleCount := frameSize * channels
	st.OutputBuffer = make([]float32, sampleCount)
	st.MDCTOverlap = make([]float32, mode.Overlap*channels)

	// Frequency domain buffers
	freqBins := mode.MDCTSize / 2
	st.Freq = make([]float32, freqBins*channels*2) // Complex
	st.NormFreq = make([]float32, freqBins*channels*2)

	// Band data
	st.BandE = make([]float32, mode.NBands*channels)
	st.BandLogE = make([]float32, mode.NBands*channels)
	st.BandEFine = make([]float32, mode.NBands*channels)

	st.Pulses = make([]int, mode.NBands*channels)
	st.EBits = make([]int, mode.NBands*channels)
	st.FineBits = make([]int, mode.NBands*channels)

	// De-emphasis memory
	st.DeemphMem = make([]float32, channels)

	// Initialize PLC state
	st.PLCEnabled = true
	st.PLCState.PreviousFreq = make([]float32, freqBins*channels*2)
	st.PLCState.PreviousBandE = make([]float32, mode.NBands*channels)
	st.PLCState.PreviousLogE = make([]float32, mode.NBands*channels)
	st.PLCState.DecayFactor = 1.0
	st.PLCState.ConcealCount = 0

	st.FrameCount = 0
	st.TotalBytes = 0

	return nil
}

// CreateDecoder creates a new CELT decoder
func CreateDecoder(sampleRate, channels, frameSize int) (*DecoderState, error) {
	st := &DecoderState{}
	if err := DecoderInit(st, sampleRate, channels, frameSize); err != nil {
		return nil, err
	}
	return st, nil
}

// Close releases decoder resources
func (st *DecoderState) Close() {
	st.OutputBuffer = nil
	st.MDCTOverlap = nil
	st.Freq = nil
	st.NormFreq = nil
	st.BandE = nil
	st.BandLogE = nil
	st.BandEFine = nil
	st.Pulses = nil
	st.EBits = nil
	st.FineBits = nil
	st.DeemphMem = nil
	st.Dec = nil
	st.PLCState.PreviousFreq = nil
	st.PLCState.PreviousBandE = nil
	st.PLCState.PreviousLogE = nil
}

// Reset resets decoder state
func (st *DecoderState) Reset() error {
	if st == nil {
		return errors.New("nil decoder state")
	}

	// Clear overlap buffer
	for i := range st.MDCTOverlap {
		st.MDCTOverlap[i] = 0
	}

	// Clear de-emphasis memory
	for i := range st.DeemphMem {
		st.DeemphMem[i] = 0
	}

	// Reset PLC state
	st.PLCState.PitchPeriod = 0
	st.PLCState.PitchGain = 0
	st.PLCState.DecayFactor = 1.0
	st.PLCState.ConcealCount = 0

	return nil
}

// SetComplexity sets decoding complexity
func (st *DecoderState) SetComplexity(complexity int) error {
	if complexity < 0 || complexity > 10 {
		return errors.New("complexity out of range")
	}
	st.Complexity = complexity
	return nil
}

// GetComplexity returns current complexity
func (st *DecoderState) GetComplexity() int {
	return st.Complexity
}

// GetFrameSize returns the frame size in samples
func (st *DecoderState) GetFrameSize() int {
	return st.Mode.FrameSize
}

// GetSampleRate returns the sample rate
func (st *DecoderState) GetSampleRate() int {
	return st.SampleRate
}

// GetChannels returns the number of channels
func (st *DecoderState) GetChannels() int {
	return st.Channels
}

// GetMode returns the CELT mode
func (st *DecoderState) GetMode() *CELTMode {
	return st.Mode
}

// DecodePLC performs packet loss concealment
func (st *DecoderState) DecodePLC(output []float32) error {
	if !st.PLCEnabled {
		// Fill with silence
		for i := range output {
			output[i] = 0
		}
		return nil
	}

	mode := st.Mode
	plc := &st.PLCState

	// Use previous frame's energy with decay
	decay := float32(1.0 - 0.5*float64(plc.ConcealCount)/10.0)
	if decay < 0.5 {
		decay = 0.5
	}

	for c := 0; c < st.Channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*2 + c
			if idx < len(st.BandE) && idx < len(plc.PreviousBandE) {
				st.BandE[idx] = plc.PreviousBandE[idx] * decay
				st.BandLogE[idx] = plc.PreviousLogE[idx] + float32(math.Log10(float64(decay)))
			}
		}
	}

	// Use previous frequency data with some randomization
	for i := range st.Freq {
		if i < len(plc.PreviousFreq) {
			// Add some noise
			noise := float32(math.Sin(float64(i))) * 0.1 * decay
			st.Freq[i] = plc.PreviousFreq[i] * decay * (1.0 + noise)
		}
	}

	// Apply IMDCT
	if err := st.Synthesize(output); err != nil {
		return err
	}

	// Update PLC state
	plc.ConcealCount++
	if plc.ConcealCount > 10 {
		plc.ConcealCount = 10
	}

	return nil
}

// Synthesize applies IMDCT and overlap-add
func (st *DecoderState) Synthesize(output []float32) error {
	mode := st.Mode
	n := mode.MDCTSize

	// Denormalize frequency data
	st.DenormalizeMDCT()

	// Apply IMDCT for each channel
	for c := 0; c < st.Channels; c++ {
		// Extract frequency data for this channel
		freqChannel := make([]float32, n)
		for i := 0; i < n/2; i++ {
			idx := i*2 + c
			if idx < len(st.Freq) {
				freqChannel[i] = st.Freq[idx]
			}
		}

		// Apply IMDCT (simplified)
		timeSignal := make([]float32, n)
		if err := st.applyIMDCT(freqChannel, timeSignal); err != nil {
			return err
		}

		// Apply window and overlap-add
		// Window size is FrameSize, but timeSignal size is MDCTSize
		// Only apply window to the first FrameSize samples
		windowLen := len(mode.Window)
		for i := 0; i < n && i < windowLen; i++ {
			timeSignal[i] *= mode.Window[i]
		}

		// Overlap-add
		outIdx := c
		for i := 0; i < mode.Overlap; i++ {
			if outIdx < len(output) {
				overlapIdx := i*st.Channels + c
				if overlapIdx < len(st.MDCTOverlap) {
					output[outIdx] = timeSignal[i] + st.MDCTOverlap[overlapIdx]
					st.MDCTOverlap[overlapIdx] = timeSignal[n-mode.Overlap+i]
				}
			}
			outIdx += st.Channels
		}

		// Direct output for remaining samples
		for i := mode.Overlap; i < n-mode.Overlap; i++ {
			if outIdx < len(output) {
				output[outIdx] = timeSignal[i]
			}
			outIdx += st.Channels
		}
	}

	// De-emphasis
	st.Deemphasis(output, 0.85)

	return nil
}

// Decode decodes a CELT frame from compressed data
func (st *DecoderState) Decode(data []byte, output []float32) (int, error) {
	if st.Mode == nil {
		return 0, errors.New("decoder not initialized")
	}

	if len(data) < 2 {
		// PLC for lost packets
		if err := st.DecodePLC(output); err != nil {
			return 0, err
		}
		return len(output), nil
	}

	// Parse CELT header
	flags := data[0]
	_ = flags

	// Create entropy decoder
	dec := NewRangeDecoder(data[2:])
	if dec == nil {
		return 0, errors.New("failed to create range decoder")
	}
	st.Dec = dec

	mode := st.Mode
	channels := st.Channels

	// Step 1: Decode coarse energy
	eq := NewEnergyQuantization(mode, channels)
	eq.DecodeCoarseEnergy(dec)

	// Reconstruct band energies from coarse quantization
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			if idx < len(eq.CoarseLogE) && idx < len(st.BandLogE) {
				// Convert coarse index back to log energy (6 dB steps)
				st.BandLogE[idx] = float32(eq.CoarseLogE[idx]) * 0.6
				st.BandE[idx] = float32(math.Pow(10.0, float64(st.BandLogE[idx])))
			}
		}
	}

	// Step 2: Bit allocation with new allocator
	availableBits := len(data) * 8
	if availableBits < 100 {
		availableBits = 100
	}
	availableBits -= 20 // Energy coding overhead

	allocConfig := &BitAllocConfig{
		AvailableBits:  availableBits,
		Channels:       channels,
		Transients:     nil,
		IntensityStart: -1,
		DualStereo:     false,
	}

	allocator := NewBitAllocator(mode, allocConfig)
	allocator.Compute(st.BandLogE)
	st.Pulses = allocator.Pulses
	st.FineBits = allocator.FineBits
	st.EBits = allocator.EBits

	// Step 3: Decode fine energy
	eq.DecodeFineEnergy(dec, st.FineBits)

	// Apply fine energy correction
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			if idx < len(st.BandLogE) && idx < len(eq.FineLogE) {
				st.BandLogE[idx] += eq.FineLogE[idx]
				st.BandE[idx] = float32(math.Pow(10.0, float64(st.BandLogE[idx])))
			}
		}
	}

	// Step 4: Decode PVQ pulses using BandQuantizer
	bq := NewBandQuantizer(mode, channels)
	bq.DecodeBands(dec, channels)

	// Step 5: Reconstruct normalized frequency data
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			pulses := bq.GetPulseData(b, c)
			
			if pulses != nil {
				// Decode PVQ pulses to reconstruct band
				dim := band.NLines
				k := st.Pulses[b*channels+c]
				
				// Compute gain from band energy
				eIdx := b*channels + c
				gain := float32(0)
				if eIdx < len(st.BandE) {
					gain = float32(math.Sqrt(float64(st.BandE[eIdx])))
				}
				
				// Decode pulses
				codec := NewPVQCodec(dim)
				decoded := codec.Decode(0, k, gain)
				
				// Copy to normalized frequency buffer
				for i := 0; i < dim && i < len(decoded); i++ {
					freqIdx := (band.StartBin+i)*2 + c
					if freqIdx < len(st.NormFreq) {
						st.NormFreq[freqIdx] = decoded[i]
					}
				}
			}
		}
	}

	// Step 6: Synthesize output
	if err := st.Synthesize(output); err != nil {
		return 0, err
	}

	// Save PLC state for future loss concealment
	st.SavePLCState()
	st.TotalBytes += len(data)
	st.FrameCount++

	return len(output), nil
}

// applyIMDCT applies inverse MDCT using FFT-based implementation
func (st *DecoderState) applyIMDCT(input, output []float32) error {
	n := len(output)
	if n == 0 {
		return errors.New("invalid MDCT size")
	}

	// Use optimized FFT-based IMDCT from dsp package
	mdct := dsp.NewMDCT(n)
	if mdct == nil {
		return errors.New("failed to create MDCT context")
	}

	// Apply IMDCT
	mdct.Inverse(input, output)

	return nil
}

// DenormalizeMDCT denormalizes frequency data using band energies
func (st *DecoderState) DenormalizeMDCT() {
	mode := st.Mode
	for c := 0; c < st.Channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			eIdx := b*st.Channels + c
			if eIdx >= len(st.BandE) {
				continue
			}
			energy := st.BandE[eIdx]
			norm := float32(math.Sqrt(float64(energy)))
			for i := band.StartBin; i < band.EndBin; i++ {
				idx := i*2 + c
				if idx < len(st.Freq) && idx < len(st.NormFreq) {
					st.Freq[idx] = st.NormFreq[idx] * norm
				}
			}
		}
	}
}

// DequantEnergy dequantizes band energies
func (st *DecoderState) DequantEnergy() {
	// Inverse of energy quantization
	for i := range st.BandLogE {
		if i < len(st.BandE) {
			st.BandE[i] = float32(math.Pow(10.0, float64(st.BandLogE[i])))
		}
	}
}

// Deemphasis applies de-emphasis filter
func (st *DecoderState) Deemphasis(output []float32, coef float32) {
	for c := 0; c < st.Channels; c++ {
		mem := st.DeemphMem[c]
		for i := c; i < len(output); i += st.Channels {
			output[i] = output[i] + coef*mem
			mem = output[i]
		}
		st.DeemphMem[c] = mem
	}
}

// GetTotalBytes returns total decoded bytes
func (st *DecoderState) GetTotalBytes() int {
	return st.TotalBytes
}

// GetFrameCount returns number of decoded frames
func (st *DecoderState) GetFrameCount() int {
	return st.FrameCount
}

// SavePLCState saves current state for PLC
func (st *DecoderState) SavePLCState() {
	// Copy frequency data
	copy(st.PLCState.PreviousFreq, st.Freq)
	copy(st.PLCState.PreviousBandE, st.BandE)
	copy(st.PLCState.PreviousLogE, st.BandLogE)

	// Reset conceal count on successful decode
	st.PLCState.ConcealCount = 0
}

// SetPLCEnabled enables or disables PLC
func (st *DecoderState) SetPLCEnabled(enabled bool) {
	st.PLCEnabled = enabled
}
