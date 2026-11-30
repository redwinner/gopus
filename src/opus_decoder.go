package opus

import (
	"math"
	"sync"

	"github.com/redwinner/gopus/internal/celt"
	"github.com/redwinner/gopus/internal/silk"
)

// decoderState carries the runtime (non-config) decoder state, mirroring the
// parts of the C OpusDecoder struct that survive a reset.
type decoderState struct {
	frameSize          int    // current frame size in samples per channel
	lastPacketDuration int    // OPUS_GET_LAST_PACKET_DURATION
	finalRange         uint32 // OPUS_GET_FINAL_RANGE
	pitch              int    // OPUS_GET_PITCH (CELT pitch estimate)
	bandwidth          Bandwidth
}

// Decoder is an Opus decoder state.
//
// A single Decoder is not safe for concurrent use; create one per decode
// goroutine (as with the C API).
type Decoder struct {
	mu     sync.Mutex
	Fs     int
	ch     int
	closed bool

	// Configurable decoder parameters (decoder CTLs).
	complexity             int
	gain                   int // decode_gain in Q8 dB
	phaseInversionDisabled bool
	ignoreExtensions       bool

	st decoderState

	// CELT decoder state (M2/M3): used for the CELT-only path.
	celtDec *celt.CeltDecoder
	// silkDec is the SILK decoder state (SILK-only path).
	silkDec *silk.Decoder
	silkCtl silk.DecControl
	// softclipMem is the soft-clipping state (OpusDecoder.softclip_mem).
	softclipMem [2]float32
	// streamChannels is the number of channels in the decoded stream
	// (derived from the TOC), 1 or 2.
	streamChannels int
	prevMode       int
	mode           int
	prevRedundancy bool
}

// Decoder frame modes (src/opus_private.h MODE_*).
const (
	opusModeSilkOnly = 1000
	opusModeHybrid   = 1001
	opusModeCeltOnly = 1002
)

// NewDecoder creates a new decoder for the given sampling rate and number of
// channels (1 or 2).
func NewDecoder(sampleRate int, channels int) (*Decoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if channels != 1 && channels != 2 {
		return nil, optionError("channels", ErrBadArg)
	}
	d := &Decoder{
		Fs:             sampleRate,
		ch:             channels,
		st:             decoderState{frameSize: sampleRate / 400},
		streamChannels: channels,
		celtDec:        celt.NewCeltDecoder(sampleRate, channels),
		silkDec:        silk.NewDecoder(),
	}
	d.mode = opusModeHybrid
	return d, nil
}

// Close releases the decoder. It is idempotent; using a decoder after Close
// returns ErrInvalidState.
func (d *Decoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	return nil
}

// SampleRate returns the decoder sampling rate in Hz.
func (d *Decoder) SampleRate() int {
	return d.Fs
}

// Channels returns the number of channels the decoder was created with.
func (d *Decoder) Channels() int {
	return d.ch
}

func (d *Decoder) checkOpen() error {
	if d.closed {
		return ErrInvalidState
	}
	return nil
}

// Decode decodes one Opus packet into 16-bit PCM (interleaved if stereo).
// The output size is derived from the packet contents.
//
// When a packet is lost, call Decode(nil, true) to run PLC / FEC concealment;
// the decoded length then matches the last successfully decoded frame.
func (d *Decoder) Decode(packet []byte, decodeFEC bool) ([]int16, error) {
	e, err := d.decodeSetup(packet, "decode")
	if err != nil {
		return nil, err
	}
	return decode16(d, packet, decodeFEC, e)
}

// Decode24 decodes one Opus packet into 24-bit PCM held in int32 samples.
func (d *Decoder) Decode24(packet []byte, decodeFEC bool) ([]int32, error) {
	e, err := d.decodeSetup(packet, "decode24")
	if err != nil {
		return nil, err
	}
	return decode24(d, packet, decodeFEC, e)
}

// DecodeFloat decodes one Opus packet into float PCM in the range +/-1.0.
func (d *Decoder) DecodeFloat(packet []byte, decodeFEC bool) ([]float32, error) {
	e, err := d.decodeSetup(packet, "decode-float")
	if err != nil {
		return nil, err
	}
	return decodeFloat(d, packet, decodeFEC, e)
}

// DecodeTo decodes into caller-provided dst and returns the number of decoded
// samples per channel. dst must hold at least PacketGetNbSamples(packet, Fs)
// * channels entries.
func (d *Decoder) DecodeTo(packet []byte, decodeFEC bool, dst []int16) (int, error) {
	e, err := d.decodeSetup(packet, "decode")
	if err != nil {
		return 0, err
	}
	return decode16To(d, packet, decodeFEC, e, dst)
}

// Decode24To is the 24-bit variant of DecodeTo.
func (d *Decoder) Decode24To(packet []byte, decodeFEC bool, dst []int32) (int, error) {
	e, err := d.decodeSetup(packet, "decode24")
	if err != nil {
		return 0, err
	}
	return decode24To(d, packet, decodeFEC, e, dst)
}

// DecodeFloatTo is the float variant of DecodeTo.
func (d *Decoder) DecodeFloatTo(packet []byte, decodeFEC bool, dst []float32) (int, error) {
	e, err := d.decodeSetup(packet, "decode-float")
	if err != nil {
		return 0, err
	}
	return decodeFloatTo(d, packet, decodeFEC, e, dst)
}

// expectedOutputSize returns the expected PCM sample count (per channel) for
// the given packet, using the decoder's sampling rate.
func (d *Decoder) expectedOutputSize(packet []byte, decodeFEC bool) (int, error) {
	if len(packet) == 0 {
		// PLC/FEC concealment: output matches the last decoded frame.
		if d.st.frameSize <= 0 {
			return d.Fs / 400, nil
		}
		return d.st.frameSize, nil
	}
	return PacketGetNbSamples(packet, d.Fs)
}

func (d *Decoder) decodeSetup(packet []byte, name string) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	if len(packet) > 0 {
		// Validate the full packet structure (frame sizes, padding), matching
		// the reference decoder which returns OPUS_INVALID_PACKET for
		// structurally broken packets (e.g. padding length overflow).
		if _, _, _, _, _, _, err := packetParse(packet, false); err != nil {
			return 0, optionError(name, err)
		}
	}
	n, err := d.expectedOutputSize(packet, false)
	if err != nil {
		return 0, optionError(name, err)
	}
	if n <= 0 {
		return 0, optionError(name, ErrBadArg)
	}
	return n, nil
}

// celtError converts a CELT error code to an Opus error.
func celtError(code int) error {
	switch code {
	case -1:
		return ErrBadArg
	case -2:
		return ErrBufferTooSmall
	case -3:
		return ErrInternalError
	case -4:
		return ErrInvalidPacket
	}
	return ErrInternalError
}

func decode16(d *Decoder, packet []byte, decodeFEC bool, samples int) ([]int16, error) {
	pcm, n, err := d.decodeNative(packet, samples, decodeFEC, true)
	if err != nil {
		return nil, err
	}
	out := make([]int16, n*d.ch)
	for i := range out {
		out[i] = celt.FLOAT2INT16(pcm[i])
	}
	return out, nil
}

func decode24(d *Decoder, packet []byte, decodeFEC bool, samples int) ([]int32, error) {
	pcm, n, err := d.decodeNative(packet, samples, decodeFEC, false)
	if err != nil {
		return nil, err
	}
	out := make([]int32, n*d.ch)
	for i := range out {
		out[i] = float2int24(pcm[i])
	}
	return out, nil
}

func decodeFloat(d *Decoder, packet []byte, decodeFEC bool, samples int) ([]float32, error) {
	pcm, _, err := d.decodeNative(packet, samples, decodeFEC, false)
	return pcm, err
}

func decode16To(d *Decoder, packet []byte, decodeFEC bool, samples int, dst []int16) (int, error) {
	if len(dst) < samples*d.ch {
		return 0, ErrBufferTooSmall
	}
	out, err := decode16(d, packet, decodeFEC, samples)
	if err != nil {
		return 0, err
	}
	copy(dst, out)
	return len(out) / d.ch, nil
}

func decode24To(d *Decoder, packet []byte, decodeFEC bool, samples int, dst []int32) (int, error) {
	if len(dst) < samples*d.ch {
		return 0, ErrBufferTooSmall
	}
	out, err := decode24(d, packet, decodeFEC, samples)
	if err != nil {
		return 0, err
	}
	copy(dst, out)
	return len(out) / d.ch, nil
}

func decodeFloatTo(d *Decoder, packet []byte, decodeFEC bool, samples int, dst []float32) (int, error) {
	if len(dst) < samples*d.ch {
		return 0, ErrBufferTooSmall
	}
	out, err := decodeFloat(d, packet, decodeFEC, samples)
	if err != nil {
		return 0, err
	}
	copy(dst, out)
	return len(out) / d.ch, nil
}

// float2int24 mirrors FLOAT2INT24 (float build).
func float2int24(x float32) int32 {
	x = x * (32768.0 * 256.0)
	if x < -16777216 {
		x = -16777216
	}
	if x > 16777216 {
		x = 16777216
	}
	return int32(math.RoundToEven(float64(x)))
}

// Reset resets the decoder state, corresponding to the C OPUS_RESET_STATE ctl.
func (d *Decoder) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return err
	}
	d.st.frameSize = d.Fs / 400
	d.st.lastPacketDuration = 0
	d.st.finalRange = 0
	d.st.pitch = 0
	return nil
}

// SetGain sets the decoder gain in Q8 dB units, in [-32768, 32767].
func (d *Decoder) SetGain(g int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return err
	}
	if g < -32768 || g > 32767 {
		return ErrBadArg
	}
	d.gain = g
	return nil
}

// SetComplexity sets the decoder complexity, in [0, 10].
func (d *Decoder) SetComplexity(cplx int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return err
	}
	if cplx < 0 || cplx > 10 {
		return ErrBadArg
	}
	d.complexity = cplx
	d.celtDec.SetComplexity(cplx)
	return nil
}

// Complexity returns the decoder complexity (OPUS_GET_COMPLEXITY).
func (d *Decoder) Complexity() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	return d.complexity, nil
}

// SetPhaseInversionDisabled enables or disables phase inversion (CELT).
func (d *Decoder) SetPhaseInversionDisabled(v bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return err
	}
	d.phaseInversionDisabled = v
	d.celtDec.SetDisableInv(v)
	return nil
}

// PhaseInversionDisabled reports whether phase inversion is disabled
// (OPUS_GET_PHASE_INVERSION_DISABLED). A mono decoder starts with phase
// inversion disabled, like the C reference.
func (d *Decoder) PhaseInversionDisabled() (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return false, err
	}
	return d.celtDec.DisableInv(), nil
}

// IgnoreExtensions reports whether unknown packet extensions are ignored
// (OPUS_GET_IGNORE_EXTENSIONS).
func (d *Decoder) IgnoreExtensions() (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return false, err
	}
	return d.ignoreExtensions, nil
}

// Bandwidth returns the bandwidth of the last decoded packet
// (OPUS_GET_BANDWIDTH).
func (d *Decoder) Bandwidth() (Bandwidth, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	return d.st.bandwidth, nil
}

// SetIgnoreExtensions controls whether unknown packet extensions are ignored.
func (d *Decoder) SetIgnoreExtensions(v bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return err
	}
	d.ignoreExtensions = v
	return nil
}

// FinalRange returns the decoder's final range-coder state, useful for
// validating stream integrity (OPUS_GET_FINAL_RANGE).
func (d *Decoder) FinalRange() (uint32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	return d.st.finalRange, nil
}

// Pitch returns the pitch estimate of the last decoded frame in samples
// (OPUS_GET_PITCH).
func (d *Decoder) Pitch() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	return d.st.pitch, nil
}

// Gain returns the current decoder gain in Q8 dB (OPUS_GET_GAIN).
func (d *Decoder) Gain() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	return d.gain, nil
}

// LastPacketDuration returns the duration in samples of the last successfully
// decoded packet (OPUS_GET_LAST_PACKET_DURATION).
func (d *Decoder) LastPacketDuration() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOpen(); err != nil {
		return 0, err
	}
	return d.st.lastPacketDuration, nil
}

// GetNbSamples returns the number of samples per channel contained in packet,
// computed at the decoder's sampling rate.
func (d *Decoder) GetNbSamples(packet []byte) (int, error) {
	if d.closed {
		return 0, ErrInvalidState
	}
	return PacketGetNbSamples(packet, d.Fs)
}
