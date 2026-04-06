// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT encoder implementation

package celt

import (
	"errors"
	"math"
)

// EncoderState represents the CELT encoder state
type EncoderState struct {
	// Mode
	Mode *CELTMode

	// Configuration
	SampleRate    int
	Channels      int
	BitRate       int
	Complexity    int
	VBR           bool
	ConstrainedVBR bool
	PitchAvailable bool

	// Input/output buffers
	InputBuffer   []float32
	OutputBuffer  []byte

	// MDCT state
	MDCTInput     []float32
	MDCTOutput    []float32
	MDCTOverlap   []float32

	// Frequency domain data
	Freq          []float32  // Frequency bins
	BandE         []float32  // Band energies (coarse)
	BandLogE      []float32  // Log band energies
	BandEFine     []float32  // Fine energies
	NormFreq      []float32  // Normalized frequency data

	// Bit allocation
	Pulses        []int      // Pulses per band
	EBits         []int      // Energy bits per band
	FineBits      []int      // Fine energy bits per band
	AllocCache    ModeAllocCache

	// Transient analysis
	Transient     bool
	TransientPos  int
	TransientProb float32

	// Pre-emphasis
	PreemphMem    []float32

	// Pitch
	PitchPeriod   int
	PitchGain     float32

	// Quantization
	Quantizer     struct {
		DeadZone    float32
		QuantFactor float32
		QuantOffset float32
	}

	// Range encoder
	Enc           *RangeEncoder

	// Statistics
	TotalBytes    int
	FrameCount    int
}

// EncoderConfig holds encoder configuration
type EncoderConfig struct {
	SampleRate     int
	Channels       int
	BitRate        int
	Complexity     int
	VBR            bool
	ConstrainedVBR bool
	MaxBand        int
}

// EncoderGetSize returns the size needed for the encoder state
func EncoderGetSize(sampleRate, channels int) int {
	// Calculate based on maximum possible allocation
	mode := FindMode(sampleRate, 960) // Use largest frame size for estimation

	size := 0
	size += 4096                              // Base structure
	size += 2 * 960 * channels * 4            // Input/output buffers (float32)
	size += mode.MDCTSize * channels * 4      // MDCT buffers
	size += mode.MDCTSize * 2 * channels * 4  // Frequency domain
	size += mode.NBands * channels * 4 * 4    // Band data
	size += 65536                             // Range encoder output buffer

	return size
}

// EncoderInit initializes a CELT encoder
func EncoderInit(st *EncoderState, sampleRate, channels, frameSize int, config *EncoderConfig) error {
	if st == nil {
		return errors.New("nil encoder state")
	}

	// Find or create mode
	mode := FindMode(sampleRate, frameSize)
	if mode == nil {
		return errors.New("unsupported sample rate or frame size")
	}

	st.Mode = mode
	st.SampleRate = sampleRate
	st.Channels = channels

	// Set defaults
	if config != nil {
		st.BitRate = config.BitRate
		st.Complexity = config.Complexity
		st.VBR = config.VBR
		st.ConstrainedVBR = config.ConstrainedVBR
	} else {
		st.BitRate = 64000 * channels
		st.Complexity = 5
		st.VBR = true
		st.ConstrainedVBR = true
	}

	// Validate parameters
	if st.Complexity < 0 || st.Complexity > 10 {
		st.Complexity = 5
	}

	// Allocate buffers
	sampleCount := frameSize * channels
	st.InputBuffer = make([]float32, sampleCount)
	st.MDCTInput = make([]float32, mode.MDCTSize)
	st.MDCTOutput = make([]float32, mode.MDCTSize)
	st.MDCTOverlap = make([]float32, mode.Overlap)

	// Frequency domain buffers
	freqBins := mode.MDCTSize / 2
	st.Freq = make([]float32, freqBins*channels)
	st.NormFreq = make([]float32, freqBins*channels)

	// Band data
	st.BandE = make([]float32, mode.NBands*channels)
	st.BandLogE = make([]float32, mode.NBands*channels)
	st.BandEFine = make([]float32, mode.NBands*channels)

	st.Pulses = make([]int, mode.NBands*channels)
	st.EBits = make([]int, mode.NBands*channels)
	st.FineBits = make([]int, mode.NBands*channels)

	// Pre-emphasis memory
	st.PreemphMem = make([]float32, channels)

	// Initialize quantizer parameters
	st.Quantizer.DeadZone = 0.5
	st.Quantizer.QuantFactor = 1.0 / 0.5
	st.Quantizer.QuantOffset = 0.0

	// Initialize range encoder
	st.Enc = NewRangeEncoder(make([]byte, 1275))

	st.FrameCount = 0
	st.TotalBytes = 0

	return nil
}

// CreateEncoder creates a new CELT encoder
func CreateEncoder(sampleRate, channels, frameSize int, config *EncoderConfig) (*EncoderState, error) {
	st := &EncoderState{}
	if err := EncoderInit(st, sampleRate, channels, frameSize, config); err != nil {
		return nil, err
	}
	return st, nil
}

// NewEncoder creates a new CELT encoder with default settings
func NewEncoder(sampleRate, channels int) *EncoderState {
	// Default frame size: 20ms
	frameSize := sampleRate / 50
	config := &EncoderConfig{
		SampleRate: sampleRate,
		Channels:   channels,
		BitRate:    64000 * channels,
		Complexity: 5,
		VBR:        true,
	}
	st, _ := CreateEncoder(sampleRate, channels, frameSize, config)
	return st
}

// Close releases encoder resources
func (st *EncoderState) Close() {
	st.InputBuffer = nil
	st.MDCTInput = nil
	st.MDCTOutput = nil
	st.MDCTOverlap = nil
	st.Freq = nil
	st.NormFreq = nil
	st.BandE = nil
	st.BandLogE = nil
	st.BandEFine = nil
	st.Pulses = nil
	st.EBits = nil
	st.FineBits = nil
	st.PreemphMem = nil
	st.Enc = nil
}

// Reset resets encoder state
func (st *EncoderState) Reset() error {
	if st == nil {
		return errors.New("nil encoder state")
	}

	// Clear overlap buffer
	for i := range st.MDCTOverlap {
		st.MDCTOverlap[i] = 0
	}

	// Clear pre-emphasis memory
	for i := range st.PreemphMem {
		st.PreemphMem[i] = 0
	}

	// Reset range encoder
	if st.Enc != nil {
		st.Enc.Reset()
	}

	st.Transient = false
	st.TransientPos = 0
	st.TransientProb = 0
	st.PitchPeriod = 0
	st.PitchGain = 0

	return nil
}

// SetBitRate sets the target bitrate
func (st *EncoderState) SetBitRate(bitrate int) error {
	if bitrate < 500 || bitrate > 512000 {
		return errors.New("bitrate out of range")
	}
	st.BitRate = bitrate
	return nil
}

// SetComplexity sets encoding complexity (0-10)
func (st *EncoderState) SetComplexity(complexity int) error {
	if complexity < 0 || complexity > 10 {
		return errors.New("complexity out of range")
	}
	st.Complexity = complexity
	return nil
}

// SetVBR enables/disables VBR
func (st *EncoderState) SetVBR(vbr bool) {
	st.VBR = vbr
}

// GetBitRate returns current bitrate
func (st *EncoderState) GetBitRate() int {
	return st.BitRate
}

// GetComplexity returns current complexity
func (st *EncoderState) GetComplexity() int {
	return st.Complexity
}

// GetFrameSize returns the frame size in samples
func (st *EncoderState) GetFrameSize() int {
	return st.Mode.FrameSize
}

// GetSampleRate returns the sample rate
func (st *EncoderState) GetSampleRate() int {
	return st.SampleRate
}

// GetChannels returns the number of channels
func (st *EncoderState) GetChannels() int {
	return st.Channels
}

// GetMode returns the CELT mode
func (st *EncoderState) GetMode() *CELTMode {
	return st.Mode
}

// Preemphasis applies pre-emphasis filter
func (st *EncoderState) Preemphasis(input, output []float32, coef float32) {
	for c := 0; c < st.Channels; c++ {
		mem := st.PreemphMem[c]
		for i := c; i < len(input); i += st.Channels {
			tmp := input[i] - coef*mem
			output[i] = tmp
			mem = input[i]
		}
		st.PreemphMem[c] = mem
	}
}

// Deemphasis applies de-emphasis filter
func (st *EncoderState) Deemphasis(input, output []float32, coef float32) {
	for c := 0; c < st.Channels; c++ {
		mem := st.PreemphMem[c]
		for i := c; i < len(input); i += st.Channels {
			output[i] = input[i] + coef*mem
			mem = output[i]
		}
		st.PreemphMem[c] = mem
	}
}

// ComputeBandEnergies computes energies for each band
func (st *EncoderState) ComputeBandEnergies(freq []float32) {
	mode := st.Mode
	for c := 0; c < st.Channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			sum := float32(0.0)
			for i := band.StartBin; i < band.EndBin; i++ {
				idx := i*2 + c // Complex interleaved
				if idx < len(freq) {
					sum += freq[idx] * freq[idx]
				}
			}
			energy := sum + 1e-10
			st.BandE[b*2+c] = energy
			st.BandLogE[b*2+c] = float32(math.Log10(float64(energy)))
		}
	}
}

// QuantizeEnergy quantizes band energies
func (st *EncoderState) QuantizeEnergy() {
	// Coarse energy quantization
	for i := range st.BandE {
		// Simplified: just copy for now
		// Real implementation would use predicted energy coding
		if i < len(st.BandLogE) {
			// Quantize log energy to 6 dB steps
			logE := st.BandLogE[i]
			quantized := float32(math.Floor(float64(logE)*10.0+0.5)) / 10.0
			st.BandLogE[i] = quantized
			st.BandE[i] = float32(math.Pow(10.0, float64(quantized)))
		}
	}
}

// NormalizedMDCT normalizes MDCT output by band energies
func (st *EncoderState) NormalizedMDCT(freq []float32) {
	mode := st.Mode
	for c := 0; c < st.Channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			energy := st.BandE[b*2+c]
			norm := float32(1.0 / math.Sqrt(float64(energy)))
			for i := band.StartBin; i < band.EndBin; i++ {
				idx := i*2 + c
				if idx < len(freq) {
					st.NormFreq[idx] = freq[idx] * norm
				}
			}
		}
	}
}

// GetTotalBytes returns total encoded bytes
func (st *EncoderState) GetTotalBytes() int {
	return st.TotalBytes
}

// GetFrameCount returns number of encoded frames
func (st *EncoderState) GetFrameCount() int {
	return st.FrameCount
}

// GetAverageBitrate returns average bitrate in bps
func (st *EncoderState) GetAverageBitrate() float64 {
	if st.FrameCount == 0 {
		return 0
	}
	frameDuration := float64(st.Mode.FrameSize) / float64(st.SampleRate)
	totalDuration := float64(st.FrameCount) * frameDuration
	return float64(st.TotalBytes*8) / totalDuration
}
