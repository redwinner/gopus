package opus

import "sync"

// ProjectionEncoder encodes an Ambisonics (projection) Opus stream, which is
// a multistream stream with an Ambisonics channel mapping. Ported from
// src/opus_projection_encoder.c; the implementation lands in M5.
type ProjectionEncoder struct {
	mu       sync.Mutex
	Fs       int
	channels int
	mapping  []byte
	ms       *MultiStreamEncoder
	closed   bool
}

// NewProjectionEncoder creates an Ambisonics projection encoder. mapping has
// one entry per channel following the Ambisonics channel numbering; valid
// orders and families are validated by the reference implementation.
func NewProjectionEncoder(sampleRate, channels int, mapping []byte, app Application, opts ...EncoderOption) (*ProjectionEncoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if channels < 1 || channels > 255 {
		return nil, optionError("channels", ErrBadArg)
	}
	if len(mapping) != channels {
		return nil, optionError("mapping", ErrBadArg)
	}
	// Compute streams/coupled streams from the Ambisonics order, as in the C
	// opus_projection encoder init.
	streams, coupled, err := projectionStreams(channels)
	if err != nil {
		return nil, err
	}
	ms, err := NewMultiStreamEncoder(sampleRate, channels, streams, coupled, mapping, app, opts...)
	if err != nil {
		return nil, err
	}
	return &ProjectionEncoder{Fs: sampleRate, channels: channels, mapping: append([]byte(nil), mapping...), ms: ms}, nil
}

// projectionStreams computes the number of streams and coupled streams for an
// Ambisonics input with the given channel count, mirroring
// get_order_plus_one_from_channels / get_streams_from_channels in the C
// projection encoder (mapping family 3). Valid channel counts are (1+n)^2 + 2j
// for n = 0..14 and j = 0 or 1.
func projectionStreams(channels int) (streams, coupled int, err error) {
	if channels < 1 || channels > 227 {
		return 0, 0, optionError("channels", ErrBadArg)
	}
	orderPlusOne := isqrt(channels)
	acnChannels := orderPlusOne * orderPlusOne
	nondiegetic := channels - acnChannels
	if nondiegetic != 0 && nondiegetic != 2 {
		return 0, 0, optionError("channels", ErrBadArg)
	}
	return (channels + 1) / 2, channels / 2, nil
}

// isqrt returns the integer square root of x.
func isqrt(x int) int {
	if x < 2 {
		return x
	}
	r := x
	for {
		n := (r + x/r) / 2
		if n >= r {
			break
		}
		r = n
	}
	return r
}

// Close releases the encoder. It is idempotent.
func (e *ProjectionEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	return nil
}

// SampleRate returns the encoder sampling rate in Hz.
func (e *ProjectionEncoder) SampleRate() int { return e.Fs }

// Channels returns the total channel count.
func (e *ProjectionEncoder) Channels() int { return e.channels }

// Encode encodes one frame of interleaved 16-bit Ambisonics PCM.
func (e *ProjectionEncoder) Encode(pcm []int16) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrInvalidState
	}
	if len(pcm) == 0 || len(pcm)%e.channels != 0 {
		return nil, ErrBadArg
	}
	return nil, ErrUnimplemented
}

// EncodeFloat encodes one frame of interleaved float Ambisonics PCM.
func (e *ProjectionEncoder) EncodeFloat(pcm []float32) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrInvalidState
	}
	if len(pcm) == 0 || len(pcm)%e.channels != 0 {
		return nil, ErrBadArg
	}
	return nil, ErrUnimplemented
}

// ProjectionDecoder decodes an Ambisonics (projection) Opus stream. Ported
// from src/opus_projection_decoder.c; implementation lands in M5.
type ProjectionDecoder struct {
	mu       sync.Mutex
	Fs       int
	channels int
	mapping  []byte
	closed   bool
}

// NewProjectionDecoder creates an Ambisonics projection decoder.
func NewProjectionDecoder(sampleRate, channels int, mapping []byte) (*ProjectionDecoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if channels < 1 || channels > 255 {
		return nil, optionError("channels", ErrBadArg)
	}
	if len(mapping) != channels {
		return nil, optionError("mapping", ErrBadArg)
	}
	return &ProjectionDecoder{Fs: sampleRate, channels: channels, mapping: append([]byte(nil), mapping...)}, nil
}

// Close releases the decoder. It is idempotent.
func (d *ProjectionDecoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	return nil
}

// SampleRate returns the decoder sampling rate in Hz.
func (d *ProjectionDecoder) SampleRate() int { return d.Fs }

// Channels returns the total channel count.
func (d *ProjectionDecoder) Channels() int { return d.channels }

// Decode decodes a projection packet into interleaved 16-bit Ambisonics PCM.
func (d *ProjectionDecoder) Decode(packet []byte, decodeFEC bool) ([]int16, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrInvalidState
	}
	if len(packet) < 1 {
		return nil, ErrInvalidPacket
	}
	return nil, ErrUnimplemented
}

// DecodeFloat decodes a projection packet into interleaved float PCM.
func (d *ProjectionDecoder) DecodeFloat(packet []byte, decodeFEC bool) ([]float32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrInvalidState
	}
	if len(packet) < 1 {
		return nil, ErrInvalidPacket
	}
	return nil, ErrUnimplemented
}
