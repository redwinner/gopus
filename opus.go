// Copyright (c) 2026
// Pure Go Opus Implementation
// Main API entry points

// Package gopus provides a pure Go implementation of the Opus audio codec.
//
// Opus is a totally open, royalty-free, highly versatile audio codec.
// It is primarily designed for interactive speech and music transmission over
// the Internet, but is also applicable to storage and streaming applications.
//
// This package provides encoding and decoding of Opus audio data, supporting
// various sample rates (8, 12, 16, 24, 48 kHz), mono and stereo channels,
// and multiple frame sizes (2.5ms to 120ms).
//
// Basic usage:
//
// Encoding:
//   enc, err := gopus.NewEncoder(48000, 2, gopus.ApplicationAudio)
//   if err != nil {
//       log.Fatal(err)
//   }
//   defer enc.Close()
//   
//   pcm := make([]int16, 960) // 20ms of 48kHz stereo
//   opusData := make([]byte, 1275)
//   n, err := enc.Encode(pcm, opusData)
//
// Decoding:
//   dec, err := gopus.NewDecoder(48000, 2)
//   if err != nil {
//       log.Fatal(err)
//   }
//   defer dec.Close()
//   
//   pcmOut := make([]int16, 960)
//   n, err := dec.Decode(opusData, pcmOut, false)
//
package gopus

// Version information
const (
	Version = "0.1.0"
)

// Encode is a convenience function to encode a single frame
// This is a simple wrapper around Encoder for one-shot encoding
func Encode(enc *Encoder, pcm []int16, data []byte) (int, error) {
	if enc == nil {
		return 0, Error{Code: BadArg}
	}
	return enc.Encode(pcm, data)
}

// EncodeFloat is a convenience function to encode float PCM samples
func EncodeFloat(enc *Encoder, pcm []float32, data []byte, frameSize int) (int, error) {
	if enc == nil {
		return 0, Error{Code: BadArg}
	}
	return enc.EncodeFloat(pcm, data, frameSize)
}

// Decode is a convenience function to decode a single frame
func Decode(dec *Decoder, data []byte, pcm []int16, fec bool) (int, error) {
	if dec == nil {
		return 0, Error{Code: BadArg}
	}
	return dec.Decode(data, pcm, fec)
}

// DecodeFloat is a convenience function to decode to float PCM samples
func DecodeFloat(dec *Decoder, data []byte, pcm []float32, fec bool) (int, error) {
	if dec == nil {
		return 0, Error{Code: BadArg}
	}
	return dec.DecodeFloat(data, pcm, fec)
}

// EncoderGetSize returns the size of the encoder structure
// This is mainly for compatibility with the C API
func EncoderGetSize(channels int) int {
	// Return a reasonable estimate
	return 4096 + channels*MaxFrameSizeSamples*4
}

// DecoderGetSize returns the size of the decoder structure
func DecoderGetSize(channels int) int {
	// Return a reasonable estimate
	return 2048 + channels*MaxFrameSizeSamples*4
}

// EncoderInit initializes an encoder
// This is a convenience function for low-level initialization
func EncoderInit(enc *Encoder, sampleRate, channels, application int) error {
	if enc == nil {
		return Error{Code: BadArg}
	}
	return enc.Init(sampleRate, channels, application)
}

// DecoderInit initializes a decoder
func DecoderInit(dec *Decoder, sampleRate, channels int) error {
	if dec == nil {
		return Error{Code: BadArg}
	}
	return dec.Init(sampleRate, channels)
}

// Helper functions

// EncodeFrameSize calculates the frame size in samples from milliseconds
func EncodeFrameSizeMs(ms int, sampleRate int) int {
	return ms * sampleRate / 1000
}

// EncodeFrameSizeMsFromSamples calculates frame size in milliseconds from samples
func EncodeFrameSizeMsFromSamples(samples int, sampleRate int) int {
	return samples * 1000 / sampleRate
}
