// Copyright (c) 2026
// Pure Go Opus Implementation
// Opus encoder

package gopus

import (
	"errors"
	"fmt"

	"github.com/redwinner/gopus/celt"
	"github.com/redwinner/gopus/silk"
)

// Encoder represents an Opus encoder
type Encoder struct {
	SampleRate      int
	Channels        int
	Application     int
	Bitrate         int
	Complexity      int
	MaxBandwidth    int
	UseVBR          bool
	VBRConstraint   bool
	ForceChannels   int
	SignalType      int
	LSBDepth        int
	PacketLossPerc  int
	UseInbandFEC    int
	UseDTX          bool
	ExpertFrameDuration int
	PredictionDisabled bool
	
	// Internal state
	mode            int
	bandwidth       int
	prevBandwidth   int
	frameSize       int
	lookahead       int
	
	// Sub-encoders
	silkEncoder     *silk.EncoderState
	celtEncoder     *celt.EncoderState
	
	// Buffer
	delayBuf        []float32
	bufPtr          int
	
	// State flags
	initialized     bool
	first           bool
}

// NewEncoder creates a new Opus encoder
func NewEncoder(sampleRate, channels, application int) (*Encoder, error) {
	enc := &Encoder{}
	err := enc.Init(sampleRate, channels, application)
	if err != nil {
		return nil, err
	}
	return enc, nil
}

// Init initializes an Opus encoder
func (enc *Encoder) Init(sampleRate, channels, application int) error {
	// Validate parameters
	if !IsValidSampleRate(sampleRate) {
		return fmt.Errorf("invalid sample rate: %d", sampleRate)
	}
	if !IsValidChannels(channels) {
		return fmt.Errorf("invalid channels: %d", channels)
	}
	if application != ApplicationVoIP && 
	   application != ApplicationAudio && 
	   application != ApplicationRestrictedLowdelay {
		return fmt.Errorf("invalid application: %d", application)
	}

	// Initialize encoder
	enc.SampleRate = sampleRate
	enc.Channels = channels
	enc.Application = application
	enc.Bitrate = AutoBandwidth
	enc.Complexity = 10
	enc.MaxBandwidth = BandwidthFullband
	enc.UseVBR = true
	enc.VBRConstraint = true
	enc.ForceChannels = AutoBandwidth
	enc.SignalType = SignalAuto
	enc.LSBDepth = 24
	enc.PacketLossPerc = 0
	enc.UseInbandFEC = 0
	enc.UseDTX = false
	enc.ExpertFrameDuration = FramesizeArg
	enc.PredictionDisabled = false
	
	// Set initial mode
	if application == ApplicationRestrictedLowdelay {
		enc.mode = ModeCeltOnly
	} else {
		enc.mode = ModeHybrid
	}
	
	enc.bandwidth = AutoBandwidth
	enc.prevBandwidth = BandwidthFullband
	enc.frameSize = sampleRate / 50 // Default 20ms
	enc.lookahead = 0
	
	// Allocate delay buffer
	enc.delayBuf = make([]float32, channels*MaxFrameSizeSamples)
	enc.bufPtr = 0
	
	enc.initialized = true
	enc.first = true

	return nil
}

// Encode encodes PCM samples to Opus
// pcm: input PCM samples (interleaved for stereo)
// data: output buffer for encoded data
// Returns number of bytes written to data, or error
func (enc *Encoder) Encode(pcm []int16, data []byte) (int, error) {
	if !enc.initialized {
		return 0, errors.New("encoder not initialized")
	}
	
	if len(pcm) == 0 {
		return 0, errors.New("empty input")
	}
	
	if len(data) == 0 {
		return 0, errors.New("empty output buffer")
	}
	
	// Convert int16 to float32
	frameSamples := len(pcm) / enc.Channels
	pcmFloat := make([]float32, len(pcm))
	for i, s := range pcm {
		pcmFloat[i] = float32(s) / 32768.0
	}
	
	return enc.EncodeFloat(pcmFloat, data, frameSamples)
}

// EncodeFloat encodes float PCM samples to Opus
// pcm: input PCM samples (interleaved for stereo)
// data: output buffer for encoded data
// frameSize: number of samples per frame (per channel)
// Returns number of bytes written to data, or error
func (enc *Encoder) EncodeFloat(pcm []float32, data []byte, frameSize int) (int, error) {
	if !enc.initialized {
		return 0, errors.New("encoder not initialized")
	}
	
	if len(pcm) == 0 {
		return 0, errors.New("empty input")
	}
	
	if len(data) == 0 {
		return 0, errors.New("empty output buffer")
	}
	
	// Validate frame size
	if !IsValidFrameSize(frameSize, enc.SampleRate) {
		return 0, fmt.Errorf("invalid frame size: %d", frameSize)
	}
	
	// Determine TOC byte based on mode and channels
	toc := enc.generateTOC(frameSize)
	
	// Encode audio based on mode
	var audioData []byte
	var err error
	
	switch enc.mode {
	case ModeSilkOnly:
		audioData, err = enc.encodeSILK(pcm, frameSize)
	case ModeCeltOnly:
		audioData, err = enc.encodeCELT(pcm, frameSize)
	case ModeHybrid:
		audioData, err = enc.encodeHybrid(pcm, frameSize)
	default:
		return 0, fmt.Errorf("unknown mode: %d", enc.mode)
	}
	
	if err != nil {
		return 0, err
	}
	
	// Assemble packet: TOC + audio data
	totalLen := 1 + len(audioData)
	if len(data) < totalLen {
		// If output buffer is too small, truncate the data
		// This shouldn't happen with properly sized buffers (1275 bytes max packet)
		totalLen = len(data)
		audioData = audioData[:totalLen-1]
	}
	
	data[0] = toc
	copy(data[1:], audioData)
	
	return totalLen, nil
}

// encodeSILK encodes using SILK codec
func (enc *Encoder) encodeSILK(pcm []float32, frameSize int) ([]byte, error) {
	if enc.silkEncoder == nil {
		// Initialize SILK encoder
		enc.silkEncoder = silk.NewEncoder()
		err := enc.silkEncoder.Init(enc.SampleRate, enc.Channels, enc.Bitrate)
		if err != nil {
			return nil, err
		}
	}
	
	// Convert float32 to int16
	samples := make([]int16, len(pcm))
	for i, v := range pcm {
		samples[i] = int16(v * 32767.0)
	}
	
	// Encode using SILK
	output := make([]byte, 1275)
	n, err := enc.silkEncoder.Encode(samples, output)
	if err != nil {
		return nil, err
	}
	
	return output[:n], nil
}

// encodeCELT encodes using CELT codec
func (enc *Encoder) encodeCELT(pcm []float32, frameSize int) ([]byte, error) {
	if enc.celtEncoder == nil {
		// Initialize CELT encoder
		enc.celtEncoder = celt.NewEncoder(enc.SampleRate, enc.Channels)
	}
	
	// Encode using CELT
	output := make([]byte, 1275)
	n, err := enc.celtEncoder.Encode(pcm, output)
	if err != nil {
		return nil, err
	}
	
	return output[:n], nil
}

// encodeHybrid encodes using SILK + CELT hybrid mode
func (enc *Encoder) encodeHybrid(pcm []float32, frameSize int) ([]byte, error) {
	// Split between SILK (low frequencies) and CELT (high frequencies)
	// For simplicity, we use SILK for now
	return enc.encodeSILK(pcm, frameSize)
}

// generateTOC generates the TOC (Table of Contents) byte
func (enc *Encoder) generateTOC(frameSize int) byte {
	var toc byte
	
	// Set mode bits
	switch enc.mode {
	case ModeSilkOnly:
		// SILK mode
		toc = 0x00
	case ModeHybrid:
		// Hybrid mode
		toc = 0x00
	case ModeCeltOnly:
		// CELT mode
		toc = 0x80
	}
	
	// Set bandwidth
	bwIndex := 0
	switch enc.bandwidth {
	case BandwidthNarrowband:
		bwIndex = 0
	case BandwidthMediumband:
		bwIndex = 1
	case BandwidthWideband:
		bwIndex = 2
	case BandwidthSuperwideband:
		bwIndex = 3
	case BandwidthFullband:
		bwIndex = 3
	}
	
	if enc.mode == ModeCeltOnly {
		toc |= byte(bwIndex << 5)
	} else {
		toc |= byte(bwIndex << 4)
	}
	
	// Set frame size
	frameSizeMs := frameSize * 1000 / enc.SampleRate
	switch frameSizeMs {
	case 2, 5:
		toc |= 0x03 // Special case for 2.5ms and 5ms
	case 10:
		toc |= 0x00
	case 20:
		toc |= 0x01 << 3
	case 40:
		toc |= 0x02 << 3
	case 60:
		toc |= 0x03 << 3
	}
	
	// Set stereo flag
	if enc.Channels == 2 {
		toc |= 0x04
	}
	
	return toc
}

// SetBitrate sets the target bitrate
func (enc *Encoder) SetBitrate(bitrate int) error {
	if bitrate != AutoBandwidth && bitrate != BitrateMax {
		if bitrate < 500 || bitrate > 512000 {
			return errors.New("bitrate out of range")
		}
	}
	enc.Bitrate = bitrate
	return nil
}

// GetBitrate returns the current target bitrate
func (enc *Encoder) GetBitrate() int {
	if enc.Bitrate == AutoBandwidth {
		// Return default based on channels and sample rate
		if enc.Channels == 1 {
			return 32000
		}
		return 64000
	}
	return enc.Bitrate
}

// SetComplexity sets the encoder complexity (0-10)
func (enc *Encoder) SetComplexity(complexity int) error {
	if complexity < 0 || complexity > 10 {
		return errors.New("complexity out of range (0-10)")
	}
	enc.Complexity = complexity
	return nil
}

// GetComplexity returns the current complexity
func (enc *Encoder) GetComplexity() int {
	return enc.Complexity
}

// SetApplication sets the application mode
func (enc *Encoder) SetApplication(application int) error {
	if application != ApplicationVoIP && 
	   application != ApplicationAudio && 
	   application != ApplicationRestrictedLowdelay {
		return errors.New("invalid application")
	}
	enc.Application = application
	return nil
}

// GetApplication returns the current application mode
func (enc *Encoder) GetApplication() int {
	return enc.Application
}

// SetMaxBandwidth sets the maximum allowed bandwidth
func (enc *Encoder) SetMaxBandwidth(bandwidth int) error {
	switch bandwidth {
	case BandwidthNarrowband, BandwidthMediumband, BandwidthWideband,
	     BandwidthSuperwideband, BandwidthFullband, AutoBandwidth:
		enc.MaxBandwidth = bandwidth
		return nil
	}
	return errors.New("invalid bandwidth")
}

// GetMaxBandwidth returns the current maximum bandwidth
func (enc *Encoder) GetMaxBandwidth() int {
	return enc.MaxBandwidth
}

// SetVBR enables or disables VBR
func (enc *Encoder) SetVBR(vbr bool) {
	enc.UseVBR = vbr
}

// GetVBR returns whether VBR is enabled
func (enc *Encoder) GetVBR() bool {
	return enc.UseVBR
}

// SetVBRConstraint enables or disables constrained VBR
func (enc *Encoder) SetVBRConstraint(constrained bool) {
	enc.VBRConstraint = constrained
}

// GetVBRConstraint returns whether constrained VBR is enabled
func (enc *Encoder) GetVBRConstraint() bool {
	return enc.VBRConstraint
}

// SetForceChannels forces mono or stereo
func (enc *Encoder) SetForceChannels(channels int) error {
	if channels != AutoBandwidth && channels != 1 && channels != 2 {
		return errors.New("invalid force channels")
	}
	enc.ForceChannels = channels
	return nil
}

// GetForceChannels returns the current forced channel mode
func (enc *Encoder) GetForceChannels() int {
	return enc.ForceChannels
}

// SetSignal sets the signal type hint
func (enc *Encoder) SetSignal(signal int) error {
	switch signal {
	case SignalAuto, SignalVoice, SignalMusic:
		enc.SignalType = signal
		return nil
	}
	return errors.New("invalid signal type")
}

// GetSignal returns the current signal type
func (enc *Encoder) GetSignal() int {
	return enc.SignalType
}

// SetPacketLossPerc sets the expected packet loss percentage
func (enc *Encoder) SetPacketLossPerc(percentage int) error {
	if percentage < 0 || percentage > 100 {
		return errors.New("percentage out of range (0-100)")
	}
	enc.PacketLossPerc = percentage
	return nil
}

// GetPacketLossPerc returns the expected packet loss percentage
func (enc *Encoder) GetPacketLossPerc() int {
	return enc.PacketLossPerc
}

// SetDTX enables or disables DTX
func (enc *Encoder) SetDTX(dtx bool) error {
	enc.UseDTX = dtx
	return nil
}

// GetDTX returns whether DTX is enabled
func (enc *Encoder) GetDTX() bool {
	return enc.UseDTX
}

// SetInBandFEC enables or disables in-band forward error correction
func (enc *Encoder) SetInBandFEC(fec bool) error {
	if fec {
		enc.UseInbandFEC = 1
	} else {
		enc.UseInbandFEC = 0
	}
	return nil
}

// GetInBandFEC returns whether in-band FEC is enabled
func (enc *Encoder) GetInBandFEC() bool {
	return enc.UseInbandFEC != 0
}

// SetLSBDepth sets the input signal depth
func (enc *Encoder) SetLSBDepth(depth int) error {
	if depth < 8 || depth > 24 {
		return errors.New("depth out of range (8-24)")
	}
	enc.LSBDepth = depth
	return nil
}

// GetLSBDepth returns the input signal depth
func (enc *Encoder) GetLSBDepth() int {
	return enc.LSBDepth
}

// GetLookahead returns the number of lookahead samples
func (enc *Encoder) GetLookahead() int {
	return enc.lookahead
}

// Reset resets the encoder state
func (enc *Encoder) Reset() error {
	if !enc.initialized {
		return errors.New("encoder not initialized")
	}
	
	// Reset sub-encoders
	enc.silkEncoder = nil
	enc.celtEncoder = nil
	
	// Reset buffers
	for i := range enc.delayBuf {
		enc.delayBuf[i] = 0
	}
	enc.bufPtr = 0
	enc.first = true
	
	return nil
}

// Close releases encoder resources
func (enc *Encoder) Close() error {
	enc.initialized = false
	enc.silkEncoder = nil
	enc.celtEncoder = nil
	enc.delayBuf = nil
	return nil
}
