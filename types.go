// Copyright (c) 2026
// Pure Go Opus Implementation
// Core types and structures

package gopus

import (
	"math"
)

// Val16 represents a 16-bit floating point sample (opus_val16)
type Val16 = float32

// Val32 represents a 32-bit floating point value (opus_val32)
type Val32 = float32

// Int16 represents opus_int16
type Int16 = int16

// Int32 represents opus_int32
type Int32 = int32

// Uint16 represents opus_uint16
type Uint16 = uint16

// Uint32 represents opus_uint32
type Uint32 = uint32

// Res represents the sample type (int16 or float32 depending on build)
type Res = float32 // Use float32 for floating-point build

// PCMBuffer represents a buffer of PCM samples
type PCMBuffer struct {
	Data     []int16
	Channels int
	SampleRate int
}

// EncoderConfig holds encoder configuration
type EncoderConfig struct {
	SampleRate   int
	Channels     int
	Application  int
	Bitrate      int
	Complexity   int
	MaxBandwidth int
	UseVBR       bool
	VBRConstraint bool
	ForceChannels int
	SignalType   int
	LSBDepth     int
	PacketLossPerc int
	UseInbandFEC int
	UseDTX       bool
	ExpertFrameDuration int
	PredictionDisabled bool
}

// DefaultEncoderConfig returns default encoder configuration
func DefaultEncoderConfig() EncoderConfig {
	return EncoderConfig{
		SampleRate:          48000,
		Channels:            2,
		Application:         ApplicationAudio,
		Bitrate:             AutoBandwidth,
		Complexity:          10,
		MaxBandwidth:        BandwidthFullband,
		UseVBR:              true,
		VBRConstraint:       true,
		ForceChannels:       AutoBandwidth,
		SignalType:          SignalAuto,
		LSBDepth:            24,
		PacketLossPerc:      0,
		UseInbandFEC:        0,
		UseDTX:              false,
		ExpertFrameDuration: FramesizeArg,
		PredictionDisabled:  false,
	}
}

// DecoderConfig holds decoder configuration
type DecoderConfig struct {
	SampleRate int
	Channels   int
	Gain       int
}

// DefaultDecoderConfig returns default decoder configuration
func DefaultDecoderConfig() DecoderConfig {
	return DecoderConfig{
		SampleRate: 48000,
		Channels:   2,
		Gain:       0,
	}
}

// PacketInfo holds information about an opus packet
type PacketInfo struct {
	TOC           byte   // Table of contents byte
	Bandwidth     int    // Detected bandwidth
	Channels      int    // Number of channels
	Frames        int    // Number of frames
	SamplesPerFrame int // Samples per frame at 48kHz
	FrameSize     int    // Frame size in samples
	PayloadOffset int    // Offset to payload
	PaddingLength int    // Length of padding
	CBR           bool   // Constant bitrate
}

// BandwidthFromSampleRate converts sample rate to bandwidth constant
func BandwidthFromSampleRate(rate int) int {
	switch {
	case rate >= 48000:
		return BandwidthFullband
	case rate >= 24000:
		return BandwidthSuperwideband
	case rate >= 16000:
		return BandwidthWideband
	case rate >= 12000:
		return BandwidthMediumband
	case rate >= 8000:
		return BandwidthNarrowband
	default:
		return BandwidthNarrowband
	}
}

// SampleRateFromBandwidth converts bandwidth constant to sample rate
func SampleRateFromBandwidth(bw int) int {
	switch bw {
	case BandwidthFullband:
		return 48000
	case BandwidthSuperwideband:
		return 24000
	case BandwidthWideband:
		return 16000
	case BandwidthMediumband:
		return 12000
	case BandwidthNarrowband:
		return 8000
	default:
		return 48000
	}
}

// IsValidFrameSize checks if a frame size is valid for opus
func IsValidFrameSize(samples, sampleRate int) bool {
	ms := samples * 1000 / sampleRate
	switch ms {
	case 2, 5, 10, 20, 40, 60, 80, 100, 120:
		return true
	}
	return false
}

// Align aligns a size to the next multiple of alignment
func Align(size, alignment int) int {
	return (size + alignment - 1) &^ (alignment - 1)
}

// Int16ToFloat converts int16 samples to float32
func Int16ToFloat(in []int16, out []float32) {
	for i, v := range in {
		out[i] = float32(v) / 32768.0
	}
}

// FloatToInt16 converts float32 samples to int16 with clipping
func FloatToInt16(in []float32, out []int16) {
	for i, v := range in {
		// Clip to [-1, 1]
		if v > 1.0 {
			v = 1.0
		} else if v < -1.0 {
			v = -1.0
		}
		out[i] = int16(v * 32767.0)
	}
}

// Clips16 clips a float value to int16 range
func Clips16(val float32) int16 {
	if val > 32767.0 {
		return 32767
	}
	if val < -32768.0 {
		return -32768
	}
	return int16(val)
}

// Sat16 saturates a value to 16-bit range
func Sat16(val int32) int16 {
	if val > 32767 {
		return 32767
	}
	if val < -32768 {
		return -32768
	}
	return int16(val)
}

// Sat32 saturates a value to prevent overflow
func Sat32(val int64) int32 {
	if val > int64(math.MaxInt32) {
		return math.MaxInt32
	}
	if val < int64(math.MinInt32) {
		return math.MinInt32
	}
	return int32(val)
}

// Abs returns absolute value for int
func Abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Abs16 returns absolute value for int16
func Abs16(x int16) int16 {
	if x < 0 {
		return -x
	}
	return x
}

// Abs32 returns absolute value for int32
func Abs32(x int32) int32 {
	if x < 0 {
		return -x
	}
	return x
}

// Max returns maximum of two ints
func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Min returns minimum of two ints
func Min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Max16 returns maximum of two int16
func Max16(a, b int16) int16 {
	if a > b {
		return a
	}
	return b
}

// Min16 returns minimum of two int16
func Min16(a, b int16) int16 {
	if a < b {
		return a
	}
	return b
}

// Max32 returns maximum of two int32
func Max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// Min32 returns minimum of two int32
func Min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// MaxFloat32 returns maximum of two float32
func MaxFloat32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// MinFloat32 returns minimum of two float32
func MinFloat32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
