// Copyright (c) 2026
// Pure Go Opus Implementation
// Opus decoder

package gopus

import (
	"errors"
	"fmt"
)

// Decoder represents an Opus decoder
type Decoder struct {
	SampleRate     int
	Channels       int
	Gain           int
	
	// Internal state
	bandwidth      int
	mode           int
	prevMode       int
	frameSize      int
	lastPacketDuration int
	
	// Sub-decoders (to be implemented)
	silkDecoder    *SilkDecoder
	celtDecoder    *CeltDecoder
	
	// Soft clip memory
	softClipMem    [2]float32
	
	// State flags
	initialized    bool
}

// SilkDecoder represents SILK decoder (placeholder)
type SilkDecoder struct {
	initialized bool
}

// CeltDecoder represents CELT decoder (placeholder)
type CeltDecoder struct {
	initialized bool
}

// NewDecoder creates a new Opus decoder
func NewDecoder(sampleRate, channels int) (*Decoder, error) {
	dec := &Decoder{}
	err := dec.Init(sampleRate, channels)
	if err != nil {
		return nil, err
	}
	return dec, nil
}

// Init initializes an Opus decoder
func (dec *Decoder) Init(sampleRate, channels int) error {
	// Validate parameters
	if !IsValidSampleRate(sampleRate) {
		return fmt.Errorf("invalid sample rate: %d", sampleRate)
	}
	if !IsValidChannels(channels) {
		return fmt.Errorf("invalid channels: %d", channels)
	}

	// Initialize decoder
	dec.SampleRate = sampleRate
	dec.Channels = channels
	dec.Gain = 0
	dec.bandwidth = BandwidthFullband
	dec.mode = 0
	dec.prevMode = 0
	dec.frameSize = sampleRate / 400 // Default 2.5ms minimum
	dec.lastPacketDuration = 0
	dec.softClipMem[0] = 0
	dec.softClipMem[1] = 0
	dec.initialized = true

	return nil
}

// Decode decodes Opus data to PCM
// data: input Opus data
// pcm: output PCM buffer (interleaved for stereo)
// fec: use FEC (forward error correction)
// Returns number of samples decoded (per channel), or error
func (dec *Decoder) Decode(data []byte, pcm []int16, fec bool) (int, error) {
	if !dec.initialized {
		return 0, errors.New("decoder not initialized")
	}

	if len(data) == 0 {
		// Concealment (PLC)
		return dec.DecodePLC(pcm)
	}

	if len(pcm) == 0 {
		return 0, errors.New("empty output buffer")
	}

	// Parse packet to get frame info
	toc := data[0]
	bandwidth := dec.parseBandwidth(toc)
	frameSizeMs := dec.parseFrameSizeMs(toc)
	frameSize := frameSizeMs * dec.SampleRate / 1000

	// Validate frame size fits in output buffer
	if frameSize*dec.Channels > len(pcm) {
		return 0, errors.New("output buffer too small")
	}

	// Decode (placeholder - just return silence)
	// Real implementation would decode audio data here
	for i := 0; i < frameSize*dec.Channels; i++ {
		pcm[i] = 0
	}

	dec.bandwidth = bandwidth
	dec.lastPacketDuration = frameSize

	return frameSize, nil
}

// DecodeFloat decodes Opus data to float PCM
// data: input Opus data
// pcm: output float PCM buffer (interleaved for stereo)
// fec: use FEC (forward error correction)
// Returns number of samples decoded (per channel), or error
func (dec *Decoder) DecodeFloat(data []byte, pcm []float32, fec bool) (int, error) {
	if !dec.initialized {
		return 0, errors.New("decoder not initialized")
	}

	if len(data) == 0 {
		// Concealment (PLC)
		return dec.DecodeFloatPLC(pcm)
	}

	if len(pcm) == 0 {
		return 0, errors.New("empty output buffer")
	}

	// Parse packet
	toc := data[0]
	frameSizeMs := dec.parseFrameSizeMs(toc)
	frameSize := frameSizeMs * dec.SampleRate / 1000

	if frameSize*dec.Channels > len(pcm) {
		return 0, errors.New("output buffer too small")
	}

	// Decode (placeholder - just return silence)
	for i := 0; i < frameSize*dec.Channels; i++ {
		pcm[i] = 0
	}

	dec.lastPacketDuration = frameSize

	return frameSize, nil
}

// DecodePLC performs packet loss concealment for int16 output
func (dec *Decoder) DecodePLC(pcm []int16) (int, error) {
	if !dec.initialized {
		return 0, errors.New("decoder not initialized")
	}

	// Use last packet duration or default to 20ms
	frameSize := dec.lastPacketDuration
	if frameSize == 0 {
		frameSize = dec.SampleRate / 50 // 20ms
	}

	if frameSize*dec.Channels > len(pcm) {
		return 0, errors.New("output buffer too small")
	}

	// Simple PLC: fill with silence
	// Real implementation would use more sophisticated concealment
	for i := 0; i < frameSize*dec.Channels; i++ {
		pcm[i] = 0
	}

	return frameSize, nil
}

// DecodeFloatPLC performs packet loss concealment for float output
func (dec *Decoder) DecodeFloatPLC(pcm []float32) (int, error) {
	if !dec.initialized {
		return 0, errors.New("decoder not initialized")
	}

	frameSize := dec.lastPacketDuration
	if frameSize == 0 {
		frameSize = dec.SampleRate / 50
	}

	if frameSize*dec.Channels > len(pcm) {
		return 0, errors.New("output buffer too small")
	}

	// Simple PLC: fill with silence
	for i := 0; i < frameSize*dec.Channels; i++ {
		pcm[i] = 0
	}

	return frameSize, nil
}

// parseBandwidth extracts bandwidth from TOC byte
func (dec *Decoder) parseBandwidth(toc byte) int {
	if toc&0x80 != 0 {
		// CELT mode
		bw := (toc >> 5) & 0x3
		switch bw {
		case 0:
			return BandwidthMediumband
		case 1:
			return BandwidthWideband
		case 2:
			return BandwidthSuperwideband
		case 3:
			return BandwidthFullband
		}
	} else if (toc & 0x60) == 0x60 {
		// SILK-only
		bw := (toc >> 4) & 0x1
		if bw == 0 {
			return BandwidthNarrowband
		}
		return BandwidthMediumband
	} else {
		// Hybrid
		bw := (toc >> 4) & 0x3
		switch bw {
		case 0:
			return BandwidthNarrowband
		case 1:
			return BandwidthMediumband
		case 2:
			return BandwidthWideband
		case 3:
			return BandwidthSuperwideband
		}
	}
	return BandwidthFullband
}

// parseFrameSizeMs extracts frame size in ms from TOC byte
func (dec *Decoder) parseFrameSizeMs(toc byte) int {
	if toc&0x80 != 0 {
		// CELT mode
		config := (toc >> 3) & 0x3
		switch config {
		case 0:
			return 10
		case 1:
			return 20
		case 2:
			return 40
		case 3:
			return 60
		}
	} else if (toc & 0x60) == 0x60 {
		// SILK-only
		if toc&0x08 != 0 {
			return 20
		}
		return 10
	} else {
		// Hybrid or SILK
		config := (toc >> 3) & 0x3
		switch config {
		case 0:
			return 10
		case 1:
			return 20
		case 2:
			return 40
		case 3:
			return 60
		}
	}
	return 20
}

// SetGain sets the decoder gain adjustment
func (dec *Decoder) SetGain(gain int) error {
	if gain < -32768 || gain > 32767 {
		return errors.New("gain out of range")
	}
	dec.Gain = gain
	return nil
}

// GetGain returns the current gain adjustment
func (dec *Decoder) GetGain() int {
	return dec.Gain
}

// GetLastPacketDuration returns the duration of the last decoded packet
func (dec *Decoder) GetLastPacketDuration() int {
	return dec.lastPacketDuration
}

// GetBandwidth returns the bandwidth of the last decoded packet
func (dec *Decoder) GetBandwidth() int {
	return dec.bandwidth
}

// GetSampleRate returns the decoder sample rate
func (dec *Decoder) GetSampleRate() int {
	return dec.SampleRate
}

// GetChannels returns the decoder channel count
func (dec *Decoder) GetChannels() int {
	return dec.Channels
}

// Reset resets the decoder state
func (dec *Decoder) Reset() error {
	if !dec.initialized {
		return errors.New("decoder not initialized")
	}

	// Reset sub-decoders
	dec.silkDecoder = nil
	dec.celtDecoder = nil

	// Reset state
	dec.bandwidth = BandwidthFullband
	dec.mode = 0
	dec.prevMode = 0
	dec.frameSize = dec.SampleRate / 400
	dec.lastPacketDuration = 0
	dec.softClipMem[0] = 0
	dec.softClipMem[1] = 0

	return nil
}

// Close releases decoder resources
func (dec *Decoder) Close() error {
	dec.initialized = false
	dec.silkDecoder = nil
	dec.celtDecoder = nil
	return nil
}

// PCMSoftClip applies soft clipping to PCM samples
func (dec *Decoder) PCMSoftClip(pcm []float32, channels int) {
	if channels < 1 || len(pcm) < channels {
		return
	}

	N := len(pcm) / channels

	for c := 0; c < channels; c++ {
		a := dec.softClipMem[c]

		for i := 0; i < N; i++ {
			x := pcm[i*channels+c]

			// Apply soft clipping
			if x > 1.0 {
				x = 1.0
			} else if x < -1.0 {
				x = -1.0
			}

			// Apply memory from previous frame
			if x*a >= 0 {
				// Same sign, continue
			} else {
				x = x + a*x*x
			}

			// Check if clipping is needed
			if x > 1.0 || x < -1.0 {
				// Compute clipping parameter
				maxval := x
				if x < 0 {
					maxval = -x
				}
				a = (maxval - 1.0) / (maxval * maxval)
				if x > 0 {
					a = -a
				}
				x = x + a*x*x
			} else {
				a = 0
			}

			pcm[i*channels+c] = x
		}

		dec.softClipMem[c] = a
	}
}
