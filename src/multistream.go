package opus

import (
	"math"
	"math/bits"
	"sync"

	"github.com/redwinner/gopus/internal/celt"
)

// msMappingType mirrors MappingType in src/opus_multistream_encoder.c.
type msMappingType int

const (
	msMappingNone msMappingType = iota
	msMappingSurround
	msMappingAmbisonics
)

// msMaxOverlap mirrors MAX_OVERLAP: the MDCT overlap used by the surround
// analysis, in samples at 48 kHz (the QEXT extension, which doubles it, is not
// enabled in this build).
const msMaxOverlap = 120

// msFrameTmp mirrors MS_FRAME_TMP: the largest payload a single stream can
// produce (six 20 ms frames plus the self-delimiting lengths).
const msFrameTmp = 6*1275 + 12

// msVorbisLayout mirrors VorbisLayout: the Vorbis channel mappings, indexed by
// channels-1.
type msVorbisLayout struct {
	nbStreams int
	nbCoupled int
	mapping   [8]byte
}

var msVorbisMappings = [8]msVorbisLayout{
	{1, 0, [8]byte{0}},                      // 1: mono
	{1, 1, [8]byte{0, 1}},                   // 2: stereo
	{2, 1, [8]byte{0, 2, 1}},                // 3: 1-d surround
	{2, 2, [8]byte{0, 1, 2, 3}},             // 4: quadraphonic surround
	{3, 2, [8]byte{0, 4, 1, 2, 3}},          // 5: 5-channel surround
	{4, 2, [8]byte{0, 4, 1, 2, 3, 5}},       // 6: 5.1 surround
	{4, 3, [8]byte{0, 4, 1, 2, 3, 5, 6}},    // 7: 6.1 surround
	{5, 3, [8]byte{0, 6, 1, 2, 3, 4, 5, 7}}, // 8: 7.1 surround
}

// msDiffTable mirrors logSum's diff_table. Only the first nine entries are
// initialised in the C source; the remaining eight are zero.
var msDiffTable = [17]float32{
	0.5000000, 0.2924813, 0.1609640, 0.0849625,
	0.0437314, 0.0221971, 0.0111839, 0.0056136,
	0.0028123,
}

// msLogSum mirrors logSum: a rough approximation of log2(2^a + 2^b).
func msLogSum(a, b float32) float32 {
	var max, diff float32
	if a > b {
		max = a
		diff = a - b
	} else {
		max = b
		diff = b - a
	}
	// The test is inverted so that NaNs take the early return.
	if !(diff < 8.0) {
		return max
	}
	low := int(math.Floor(float64(2 * diff)))
	frac := 2*diff - float32(low)
	// The product is pinned: the C build does not contract it into an FMA.
	return max + msDiffTable[low] + mulF32Celt(frac, msDiffTable[low+1]-msDiffTable[low])
}

// msChannelPos mirrors channel_pos: the position of each channel in the mix
// (0: don't mix, 1: left, 2: center, 3: right).
func msChannelPos(channels int, pos *[8]int) {
	switch channels {
	case 4:
		pos[0], pos[1], pos[2], pos[3] = 1, 3, 1, 3
	case 3, 5, 6:
		pos[0], pos[1], pos[2], pos[3], pos[4], pos[5] = 1, 2, 3, 1, 3, 0
	case 7:
		pos[0], pos[1], pos[2], pos[3], pos[4], pos[5], pos[6] = 1, 2, 3, 1, 3, 2, 0
	case 8:
		pos[0], pos[1], pos[2], pos[3], pos[4], pos[5], pos[6], pos[7] = 1, 2, 3, 1, 3, 1, 3, 0
	}
}

// isqrt32 mirrors isqrt32 from celt/mathops.c.
func isqrt32(val uint32) uint32 {
	if val == 0 {
		return 0
	}
	bshift := (bits.Len32(val) - 1) >> 1
	b := uint32(1) << uint(bshift)
	var g uint32
	for {
		t := ((g << 1) + b) << uint(bshift)
		if t <= val {
			g += b
			val -= t
		}
		b >>= 1
		bshift--
		if bshift < 0 {
			break
		}
	}
	return g
}

// ambisonicsLayout mirrors validate_ambisonics: the Ambisonics channel count
// (an ACN channel count, optionally plus two non-diegetic channels) determines
// the number of streams and coupled streams.
func ambisonicsLayout(channels int) (streams, coupled int, err error) {
	if channels < 1 || channels > 227 {
		return 0, 0, optionError("channels", ErrBadArg)
	}
	orderPlusOne := int(isqrt32(uint32(channels)))
	acnChannels := orderPlusOne * orderPlusOne
	nondiegetic := channels - acnChannels
	if nondiegetic != 0 && nondiegetic != 2 {
		return 0, 0, optionError("channels", ErrBadArg)
	}
	streams = acnChannels
	if nondiegetic != 0 {
		streams++
		coupled = 1
	}
	return streams, coupled, nil
}

// MultiStreamEncoder encodes a multistream (surround) Opus stream: several
// independent mono/stereo Opus streams combined into a single packet, together
// with the channel mapping that tells the decoder which channel belongs to
// which stream. Ported from src/opus_multistream_encoder.c.
type MultiStreamEncoder struct {
	mu             sync.Mutex
	Fs             int
	channels       int
	streams        int
	coupledStreams int
	mapping        []byte
	application    Application
	closed         bool

	// encs holds the per-stream encoders, coupled streams first.
	encs []*Encoder

	// mappingType selects the rate allocation and the surround analysis.
	mappingType msMappingType
	// lfeStream is the index of the LFE stream, or -1.
	lfeStream int
	// bitrate mirrors st->bitrate_bps (Auto by default).
	bitrate int
	// variableDuration mirrors st->variable_duration.
	variableDuration FrameDuration
	// maxPacketBytes caps the size of a produced packet.
	maxPacketBytes int

	// Surround analysis state, only allocated for the surround mapping.
	windowMem  []float32 // channels * msMaxOverlap
	preemphMem []float32 // channels
}

// NewMultiStreamEncoder creates a multistream encoder with an explicit channel
// mapping (mapping family NONE). mapping must contain one entry per channel,
// each indexing a stream encoder: channel mapping[i] == s*2 and s*2+1 select
// the left/right of coupled stream s, mapping[i] == s+coupledStreams selects
// mono stream s; 255 marks an ignored channel.
func NewMultiStreamEncoder(sampleRate, channels, streams, coupledStreams int, mapping []byte, app Application, opts ...EncoderOption) (*MultiStreamEncoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if err := validateMSEncoderLayout(channels, streams, coupledStreams, mapping); err != nil {
		return nil, err
	}
	e := &MultiStreamEncoder{
		Fs:             sampleRate,
		channels:       channels,
		streams:        streams,
		coupledStreams: coupledStreams,
		mapping:        append([]byte(nil), mapping...),
		application:    app,
		mappingType:    msMappingNone,
	}
	if err := e.init(opts); err != nil {
		return nil, err
	}
	return e, nil
}

// NewSurroundMultiStreamEncoder creates a surround multistream encoder, where
// the stream layout and the channel mapping are derived from the mapping family
// and the channel count, mirroring opus_multistream_surround_encoder_create.
// The resulting layout can be read back with Streams, CoupledStreams and
// Mapping.
//
// Family 0 is mono/stereo, family 1 is the Vorbis mapping for 1-8 channels
// (with an LFE stream from six channels up), family 255 uses one mono stream
// per channel and family 2 is the Ambisonics mapping.
func NewSurroundMultiStreamEncoder(sampleRate, channels, mappingFamily int, app Application, opts ...EncoderOption) (*MultiStreamEncoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if channels < 1 || channels > 255 {
		return nil, optionError("channels", ErrBadArg)
	}
	var streams, coupled int
	var mapping []byte
	lfeStream := -1
	switch {
	case mappingFamily == 0:
		switch channels {
		case 1:
			streams, coupled, mapping = 1, 0, []byte{0}
		case 2:
			streams, coupled, mapping = 1, 1, []byte{0, 1}
		default:
			return nil, ErrUnimplemented
		}
	case mappingFamily == 1 && channels <= 8:
		layout := msVorbisMappings[channels-1]
		streams, coupled = layout.nbStreams, layout.nbCoupled
		mapping = append([]byte(nil), layout.mapping[:channels]...)
		if channels >= 6 {
			lfeStream = streams - 1
		}
	case mappingFamily == 255:
		streams, coupled = channels, 0
		mapping = make([]byte, channels)
		for i := range mapping {
			mapping[i] = byte(i)
		}
	case mappingFamily == 2:
		var err error
		streams, coupled, err = ambisonicsLayout(channels)
		if err != nil {
			return nil, err
		}
		mapping = make([]byte, channels)
		for i := 0; i < streams-coupled; i++ {
			mapping[i] = byte(i + coupled*2)
		}
		for i := 0; i < coupled*2; i++ {
			mapping[i+streams-coupled] = byte(i)
		}
	default:
		return nil, ErrUnimplemented
	}
	mappingType := msMappingNone
	switch {
	case channels > 2 && mappingFamily == 1:
		mappingType = msMappingSurround
	case mappingFamily == 2:
		mappingType = msMappingAmbisonics
	}
	e := &MultiStreamEncoder{
		Fs:             sampleRate,
		channels:       channels,
		streams:        streams,
		coupledStreams: coupled,
		mapping:        mapping,
		application:    app,
		mappingType:    mappingType,
		lfeStream:      lfeStream,
	}
	if err := e.init(opts); err != nil {
		return nil, err
	}
	return e, nil
}

// init creates the per-stream encoders and the surround analysis state,
// mirroring opus_multistream_encoder_init_impl.
func (e *MultiStreamEncoder) init(opts []EncoderOption) error {
	// init_impl drops the LFE stream unless the mapping is the surround one.
	if e.mappingType != msMappingSurround {
		e.lfeStream = -1
	}
	e.bitrate = Auto
	e.variableDuration = FrameSizeArg
	e.maxPacketBytes = 4000
	for s := 0; s < e.streams; s++ {
		ch := 1
		if s < e.coupledStreams {
			ch = 2
		}
		enc, err := NewEncoder(e.Fs, ch, e.application, opts...)
		if err != nil {
			return err
		}
		if s == e.lfeStream {
			if err := enc.SetLFE(true); err != nil {
				enc.Close()
				return err
			}
		}
		e.encs = append(e.encs, enc)
	}
	// Constructor options are applied to every stream encoder; adopt the
	// multistream-level knobs from the first one so that WithBitrate (total
	// rate, like OPUS_SET_BITRATE), WithMaxPacketBytes and
	// WithExpertFrameDuration behave like the corresponding ctls instead of
	// silently keeping the defaults.
	e.bitrate = e.encs[0].cfg.userBitrate
	e.maxPacketBytes = e.encs[0].cfg.maxPacketBytes
	e.variableDuration = e.encs[0].cfg.expertFrameDuration
	if e.mappingType == msMappingSurround {
		e.preemphMem = make([]float32, e.channels)
		e.windowMem = make([]float32, e.channels*msMaxOverlap)
	}
	return nil
}

// Close releases the encoder and its per-stream encoders. It is idempotent.
func (e *MultiStreamEncoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	for i := range e.encs {
		e.encs[i].Close()
	}
	return nil
}

// SampleRate returns the encoder sampling rate in Hz.
func (e *MultiStreamEncoder) SampleRate() int { return e.Fs }

// Channels returns the total channel count.
func (e *MultiStreamEncoder) Channels() int { return e.channels }

// Streams returns the number of Opus streams (mono + coupled).
func (e *MultiStreamEncoder) Streams() int { return e.streams }

// CoupledStreams returns the number of stereo-coupled streams.
func (e *MultiStreamEncoder) CoupledStreams() int { return e.coupledStreams }

// Mapping returns the channel mapping.
func (e *MultiStreamEncoder) Mapping() []byte { return append([]byte(nil), e.mapping...) }

// EncoderState returns the encoder of the given stream, mirroring
// OPUS_MULTISTREAM_GET_ENCODER_STATE. It is meant for configuring the
// per-stream encoders.
func (e *MultiStreamEncoder) EncoderState(streamID int) (*Encoder, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrInvalidState
	}
	if streamID < 0 || streamID >= e.streams {
		return nil, optionError("stream-id", ErrBadArg)
	}
	return e.encs[streamID], nil
}

// Bitrate returns the sum of the per-stream bitrates, mirroring
// OPUS_GET_BITRATE.
func (e *MultiStreamEncoder) Bitrate() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	sum := 0
	for i := range e.encs {
		rate, err := e.encs[i].Bitrate()
		if err != nil {
			return 0, err
		}
		sum += rate
	}
	return sum, nil
}

// FinalRange returns the XOR of the per-stream final range coder states,
// mirroring OPUS_GET_FINAL_RANGE.
func (e *MultiStreamEncoder) FinalRange() (uint32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	var rng uint32
	for i := range e.encs {
		r, err := e.encs[i].FinalRange()
		if err != nil {
			return 0, err
		}
		rng ^= r
	}
	return rng, nil
}

// SetBitrate changes the total bitrate, mirroring OPUS_SET_BITRATE: the value
// is clamped to 500..750000 bits/s per channel and then divided between the
// streams by the rate allocation.
func (e *MultiStreamEncoder) SetBitrate(bps int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	if bps != Auto && bps != BitrateMax {
		if bps <= 0 {
			return ErrBadArg
		}
		bps = iminInt(750000*e.channels, imaxInt(500*e.channels, bps))
	}
	e.bitrate = bps
	return nil
}

// SetExpertFrameDuration mirrors OPUS_SET_EXPERT_FRAME_DURATION: it forces the
// frame duration of every stream instead of deriving it from the PCM length.
func (e *MultiStreamEncoder) SetExpertFrameDuration(d FrameDuration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	e.variableDuration = d
	return nil
}

// ExpertFrameDuration mirrors OPUS_GET_EXPERT_FRAME_DURATION.
func (e *MultiStreamEncoder) ExpertFrameDuration() (FrameDuration, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.variableDuration, nil
}

// Reset resets the surround analysis state and every stream encoder, mirroring
// the OPUS_RESET_STATE ctl.
func (e *MultiStreamEncoder) Reset() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	for i := range e.preemphMem {
		e.preemphMem[i] = 0
	}
	for i := range e.windowMem {
		e.windowMem[i] = 0
	}
	for i := range e.encs {
		if err := e.encs[i].Reset(); err != nil {
			return err
		}
	}
	return nil
}

// eachStream applies fn to every stream encoder in order, stopping at the first
// error. It mirrors the loop that forwards the int-valued setters of the
// multistream ctl surface.
func (e *MultiStreamEncoder) eachStream(fn func(*Encoder) error) error {
	for _, enc := range e.encs {
		if err := fn(enc); err != nil {
			return err
		}
	}
	return nil
}

// SetLSBDepth mirrors OPUS_SET_LSB_DEPTH.
func (e *MultiStreamEncoder) SetLSBDepth(d int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetLSBDepth(d) })
}

// SetComplexity mirrors OPUS_SET_COMPLEXITY.
func (e *MultiStreamEncoder) SetComplexity(cplx int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetComplexity(cplx) })
}

// SetVBR mirrors OPUS_SET_VBR.
func (e *MultiStreamEncoder) SetVBR(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetVBR(v) })
}

// SetVBRConstraint mirrors OPUS_SET_VBR_CONSTRAINT.
func (e *MultiStreamEncoder) SetVBRConstraint(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetVBRConstraint(v) })
}

// SetMaxBandwidth mirrors OPUS_SET_MAX_BANDWIDTH.
func (e *MultiStreamEncoder) SetMaxBandwidth(bw Bandwidth) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetMaxBandwidth(bw) })
}

// SetBandwidth mirrors OPUS_SET_BANDWIDTH.
func (e *MultiStreamEncoder) SetBandwidth(bw Bandwidth) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetBandwidth(bw) })
}

// SetSignal mirrors OPUS_SET_SIGNAL.
func (e *MultiStreamEncoder) SetSignal(s Signal) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetSignal(s) })
}

// SetApplication mirrors OPUS_SET_APPLICATION.
func (e *MultiStreamEncoder) SetApplication(app Application) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetApplication(app) })
}

// SetInbandFEC mirrors OPUS_SET_INBAND_FEC.
func (e *MultiStreamEncoder) SetInbandFEC(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetInbandFEC(v) })
}

// SetPacketLossPerc mirrors OPUS_SET_PACKET_LOSS_PERC.
func (e *MultiStreamEncoder) SetPacketLossPerc(p int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetPacketLossPerc(p) })
}

// SetDTX mirrors OPUS_SET_DTX.
func (e *MultiStreamEncoder) SetDTX(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetDTX(v) })
}

// SetForceMode mirrors OPUS_SET_FORCE_MODE.
func (e *MultiStreamEncoder) SetForceMode(m ForceMode) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetForceMode(m) })
}

// SetForceChannels mirrors OPUS_SET_FORCE_CHANNELS.
func (e *MultiStreamEncoder) SetForceChannels(n int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetForceChannels(n) })
}

// SetPredictionDisabled mirrors OPUS_SET_PREDICTION_DISABLED.
func (e *MultiStreamEncoder) SetPredictionDisabled(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetPredictionDisabled(v) })
}

// SetPhaseInversionDisabled mirrors OPUS_SET_PHASE_INVERSION_DISABLED.
func (e *MultiStreamEncoder) SetPhaseInversionDisabled(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetPhaseInversionDisabled(v) })
}

// SetQEXT mirrors OPUS_SET_QEXT.
func (e *MultiStreamEncoder) SetQEXT(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrInvalidState
	}
	return e.eachStream(func(enc *Encoder) error { return enc.SetQEXT(v) })
}

// firstStream returns the first stream encoder: the int-valued GET ctls of the
// multistream surface all query it.
func (e *MultiStreamEncoder) firstStream() *Encoder { return e.encs[0] }

// VBR reports whether variable bitrate is enabled.
func (e *MultiStreamEncoder) VBR() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().VBR()
}

// VBRConstraint reports whether constrained VBR is enabled.
func (e *MultiStreamEncoder) VBRConstraint() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().VBRConstraint()
}

// Complexity returns the encoder complexity.
func (e *MultiStreamEncoder) Complexity() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().Complexity()
}

// Application returns the application mode.
func (e *MultiStreamEncoder) Application() (Application, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().Application()
}

// Bandwidth returns the user bandwidth setting (Auto if not set).
func (e *MultiStreamEncoder) Bandwidth() (Bandwidth, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().Bandwidth()
}

// MaxBandwidth returns the configured maximum bandwidth.
func (e *MultiStreamEncoder) MaxBandwidth() (Bandwidth, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().MaxBandwidth()
}

// Signal returns the signal type hint.
func (e *MultiStreamEncoder) Signal() (Signal, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().Signal()
}

// LSBDepth returns the configured LSB depth.
func (e *MultiStreamEncoder) LSBDepth() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().LSBDepth()
}

// InbandFEC reports whether in-band FEC is enabled.
func (e *MultiStreamEncoder) InbandFEC() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().InbandFEC()
}

// PacketLossPerc returns the expected packet loss percentage.
func (e *MultiStreamEncoder) PacketLossPerc() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().PacketLossPerc()
}

// DTX reports whether DTX is enabled.
func (e *MultiStreamEncoder) DTX() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().DTX()
}

// VoiceRatio returns the voice activity ratio of the last frame.
func (e *MultiStreamEncoder) VoiceRatio() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().VoiceRatio()
}

// ForceChannels returns the forced channel count.
func (e *MultiStreamEncoder) ForceChannels() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().ForceChannels()
}

// ForceMode returns the forced mode.
func (e *MultiStreamEncoder) ForceMode() (ForceMode, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return 0, ErrInvalidState
	}
	return e.firstStream().ForceMode()
}

// PredictionDisabled reports whether prediction is disabled.
func (e *MultiStreamEncoder) PredictionDisabled() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().PredictionDisabled()
}

// PhaseInversionDisabled reports whether phase inversion is disabled.
func (e *MultiStreamEncoder) PhaseInversionDisabled() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().PhaseInversionDisabled()
}

// QEXT reports whether the QEXT extension is enabled.
func (e *MultiStreamEncoder) QEXT() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false, ErrInvalidState
	}
	return e.firstStream().QEXT()
}

// Lookahead returns the number of samples of look-ahead, mirroring
// OPUS_GET_LOOKAHEAD.
func (e *MultiStreamEncoder) Lookahead() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.firstStream().Lookahead()
}

// Encode encodes one frame of interleaved 16-bit PCM into a multistream
// packet. The frame size is derived from len(pcm) / channels and must be a
// legal Opus duration.
func (e *MultiStreamEncoder) Encode(pcm []int16) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrInvalidState
	}
	if len(pcm) == 0 || len(pcm)%e.channels != 0 {
		return nil, optionError("encode", ErrBadArg)
	}
	res := make([]float32, len(pcm))
	for i, v := range pcm {
		res[i] = float32(v) * (1.0 / 32768.0)
	}
	return e.encodeRes(res, len(pcm)/e.channels, 16, false, "encode")
}

// Encode24 encodes one frame of interleaved 24-bit PCM held in int32 samples.
func (e *MultiStreamEncoder) Encode24(pcm []int32) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrInvalidState
	}
	if len(pcm) == 0 || len(pcm)%e.channels != 0 {
		return nil, optionError("encode24", ErrBadArg)
	}
	res := make([]float32, len(pcm))
	for i, v := range pcm {
		res[i] = (1.0 / 32768.0 / 256.0) * float32(v)
	}
	return e.encodeRes(res, len(pcm)/e.channels, 24, false, "encode24")
}

// EncodeFloat encodes one frame of interleaved float PCM.
func (e *MultiStreamEncoder) EncodeFloat(pcm []float32) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrInvalidState
	}
	if len(pcm) == 0 || len(pcm)%e.channels != 0 {
		return nil, optionError("encode-float", ErrBadArg)
	}
	return e.encodeRes(append([]float32(nil), pcm...), len(pcm)/e.channels, 24, true, "encode-float")
}

// encodeRes runs the frame through the multistream encoder.
func (e *MultiStreamEncoder) encodeRes(pcm []float32, frameSize, lsbDepth int, floatAPI bool, name string) ([]byte, error) {
	if frameSize <= 0 {
		return nil, optionError(name, ErrBadArg)
	}
	data := make([]byte, e.maxPacketBytes)
	n, err := e.encodeNative(pcm, frameSize, data, e.maxPacketBytes, lsbDepth, floatAPI)
	if err != nil {
		return nil, err
	}
	return data[:n], nil
}

// encodeNative mirrors opus_multistream_encode_native: it runs the surround
// analysis and the rate allocation, then encodes every stream and concatenates
// the payloads, letting the repacketizer add the self-delimiting lengths.
func (e *MultiStreamEncoder) encodeNative(pcm []float32, analysisFrameSize int, data []byte, maxDataBytes int, lsbDepth int, floatAPI bool) (int, error) {
	Fs := int32(e.Fs)
	frameSize := frameSizeSelect(e.application, analysisFrameSize, e.variableDuration, e.Fs)
	if frameSize <= 0 {
		return 0, optionError("frame-size", ErrBadArg)
	}
	// The smallest packet the encoder can produce.
	smallestPacket := e.streams*2 - 1
	// 100 ms needs an extra byte per stream for the ToC.
	if e.Fs/frameSize == 10 {
		smallestPacket += e.streams
	}
	if maxDataBytes < smallestPacket {
		return 0, optionError("max-data-bytes", ErrBufferTooSmall)
	}

	buf := make([]float32, 2*frameSize)
	tmpData := make([]byte, msFrameTmp)

	// The surround analysis runs on the CELT mode of the first stream.
	var bandSMR []float32
	if e.mappingType == msMappingSurround && e.application != RestrictedSilk {
		celtEnc := e.encs[0].celt
		bandSMR = make([]float32, 21*e.channels)
		surroundAnalysis(celtEnc, pcm, bandSMR, e.windowMem, e.preemphMem, frameSize,
			celtEnc.Overlap(), e.channels, e.Fs)
	}

	// Compute the bitrate allocation between streams.
	rates := make([]int32, e.streams)
	rateSum := e.rateAllocation(rates, frameSize)

	vbr := e.encs[0].cfg.vbr
	if !vbr {
		if e.bitrate == Auto {
			maxDataBytes = iminInt(maxDataBytes, int((bitrateToBits(rateSum, Fs, int32(frameSize))+4)/8))
		} else if e.bitrate != BitrateMax {
			maxDataBytes = iminInt(maxDataBytes, imaxInt(smallestPacket,
				int((bitrateToBits(int32(e.bitrate), Fs, int32(frameSize))+4)/8)))
		}
	}

	for s := 0; s < e.streams; s++ {
		enc := e.encs[s]
		enc.SetBitrate(int(rates[s]))
		if e.mappingType == msMappingSurround {
			equivRate := int32(e.bitrate)
			if frameSize*50 < e.Fs {
				equivRate -= 60 * int32(e.Fs/frameSize-50) * int32(e.channels)
			}
			switch {
			case equivRate > 10000*int32(e.channels):
				enc.SetBandwidth(BandwidthFullband)
			case equivRate > 7000*int32(e.channels):
				enc.SetBandwidth(BandwidthSuperWideband)
			case equivRate > 5000*int32(e.channels):
				enc.SetBandwidth(BandwidthWideband)
			default:
				enc.SetBandwidth(BandwidthNarrowband)
			}
			if s < e.coupledStreams {
				// To preserve the spatial image, force stereo CELT on the
				// coupled streams.
				enc.SetForceMode(ForceModeCelt)
				enc.SetForceChannels(2)
			}
		} else if e.mappingType == msMappingAmbisonics {
			enc.SetForceMode(ForceModeCelt)
		}
	}

	// Counting the ToC bytes.
	var bandLogE [42]float32
	totSize := 0
	for s := 0; s < e.streams; s++ {
		enc := e.encs[s]
		rp := NewRepacketizer()
		var c1, c2 int
		if s < e.coupledStreams {
			left := msGetLeftChannel(e.mapping, s)
			right := msGetRightChannel(e.mapping, s)
			for i := 0; i < frameSize; i++ {
				buf[2*i] = pcm[i*e.channels+left]
				buf[2*i+1] = pcm[i*e.channels+right]
			}
			if bandSMR != nil {
				copy(bandLogE[:21], bandSMR[21*left:21*left+21])
				copy(bandLogE[21:], bandSMR[21*right:21*right+21])
			}
			c1, c2 = left, right
		} else {
			ch := msGetMonoChannel(e.mapping, s, e.coupledStreams)
			for i := 0; i < frameSize; i++ {
				buf[i] = pcm[i*e.channels+ch]
			}
			if bandSMR != nil {
				copy(bandLogE[:21], bandSMR[21*ch:21*ch+21])
			}
			c1, c2 = ch, -1
		}
		if bandSMR != nil {
			enc.SetEnergyMask(bandLogE[:])
		}
		// Number of bytes left (+ ToC).
		currMax := maxDataBytes - totSize
		// Reserve one byte for the last stream and two for the others.
		currMax -= imaxInt(0, 2*(e.streams-s-1)-1)
		// For 100 ms, reserve an extra byte per stream for the ToC.
		if e.Fs/frameSize == 10 {
			currMax -= e.streams - s - 1
		}
		currMax = iminInt(currMax, msFrameTmp)
		// The repacketizer adds one or two bytes for the self-delimited frames.
		if s != e.streams-1 {
			if currMax > 253 {
				currMax -= 2
			} else {
				currMax -= 1
			}
		}
		if !vbr && s == e.streams-1 {
			enc.SetBitrate(int(bitsToBitrate(int32(currMax*8), Fs, int32(frameSize))))
		}
		if currMax <= 0 {
			// The reference encoder would reject the frame here.
			return 0, optionError("encode", ErrBadArg)
		}
		n, err := enc.encodeNativeAnalysis(buf, analysisFrameSize, tmpData[:currMax], currMax,
			lsbDepth, floatAPI, pcm, c1, c2, e.channels)
		if err != nil {
			return 0, err
		}
		// The repacketizer adds the self-delimiting lengths, which the
		// encoder's own multi-frame packets need.
		if err := rp.Add(tmpData[:n]); err != nil {
			return 0, optionError("encode", ErrInternalError)
		}
		out, err := rp.outRange(0, rp.NumFrames(), maxDataBytes-totSize,
			s != e.streams-1, !vbr && s == e.streams-1)
		if err != nil {
			return 0, optionError("encode", ErrInternalError)
		}
		copy(data[totSize:], out)
		totSize += len(out)
	}
	return totSize, nil
}

// msGetLeftChannel mirrors get_left_channel: the channel mapped to the left of
// the given coupled stream. The reference implementation always starts its scan
// at channel zero.
func msGetLeftChannel(mapping []byte, streamID int) int {
	for i, m := range mapping {
		if int(m) == streamID*2 {
			return i
		}
	}
	return -1
}

// msGetRightChannel mirrors get_right_channel.
func msGetRightChannel(mapping []byte, streamID int) int {
	for i, m := range mapping {
		if int(m) == streamID*2+1 {
			return i
		}
	}
	return -1
}

// msGetMonoChannel mirrors get_mono_channel.
func msGetMonoChannel(mapping []byte, streamID, coupledStreams int) int {
	for i, m := range mapping {
		if int(m) == streamID+coupledStreams {
			return i
		}
	}
	return -1
}

// rateAllocation mirrors rate_allocation: it fills rate with the per-stream
// bitrates and returns their sum.
func (e *MultiStreamEncoder) rateAllocation(rate []int32, frameSize int) int32 {
	if e.mappingType == msMappingAmbisonics {
		ambisonicsRateAllocation(e, rate, frameSize)
	} else {
		surroundRateAllocation(e, rate, frameSize)
	}
	var rateSum int32
	for i := range rate {
		rate[i] = imax32(rate[i], 500)
		rateSum += rate[i]
	}
	return rateSum
}

// surroundRateAllocation mirrors surround_rate_allocation: it splits the total
// bitrate between the streams, giving the coupled streams a stereo share, the
// LFE stream a small share and each stream a fixed offset for the band energy.
func surroundRateAllocation(e *MultiStreamEncoder, rate []int32, frameSize int) {
	Fs := int32(e.Fs)
	nbLfe := 0
	if e.lfeStream != -1 {
		nbLfe = 1
	}
	nbCoupled := e.coupledStreams
	nbUncoupled := e.streams - nbCoupled - nbLfe
	nbNormal := 2*nbCoupled + nbUncoupled

	// Give each non-LFE channel enough bits per channel for coding band energy.
	channelOffset := int32(40 * imaxInt(50, e.Fs/frameSize))

	var bitrate int32
	switch e.bitrate {
	case Auto:
		bitrate = int32(nbNormal)*(channelOffset+Fs+10000) + 8000*int32(nbLfe)
	case BitrateMax:
		bitrate = int32(nbNormal)*750000 + int32(nbLfe)*128000
	default:
		bitrate = int32(e.bitrate)
	}

	// Give the LFE some basic allocation but never exceed 1/20 of the total
	// rate for the non-energy part, to avoid problems at really low rates.
	lfeOffset := imin32(bitrate/20, 3000) + 15*int32(imaxInt(50, e.Fs/frameSize))

	// Each stream (coupled or not) gets a starting bitrate, which models the
	// main saving of coupled channels over uncoupled ones.
	streamOffset := (bitrate - channelOffset*int32(nbNormal) - lfeOffset*int32(nbLfe)) / int32(nbNormal) / 2
	streamOffset = imax32(0, imin32(20000, streamOffset))

	// Coupled streams get twice the mono rate after the offset is allocated.
	// The LFE stream gets 1/8 of the bits of a mono stream.
	coupledRatio := int32(512) // Q8
	lfeRatio := int32(32)      // Q8

	total := int32(nbUncoupled<<8) + coupledRatio*int32(nbCoupled) + int32(nbLfe)*lfeRatio
	channelRate := int32(256 * (int64(bitrate) - int64(lfeOffset)*int64(nbLfe) -
		int64(streamOffset)*int64(nbCoupled+nbUncoupled) - int64(channelOffset)*int64(nbNormal)) / int64(total))

	for i := 0; i < e.streams; i++ {
		if i < e.coupledStreams {
			rate[i] = 2*channelOffset + imax32(0, streamOffset+(channelRate*coupledRatio>>8))
		} else if i != e.lfeStream {
			rate[i] = channelOffset + imax32(0, streamOffset+channelRate)
		} else {
			rate[i] = imax32(0, lfeOffset+(channelRate*lfeRatio>>8))
		}
	}
}

// ambisonicsRateAllocation mirrors ambisonics_rate_allocation: every stream
// gets an equal share of the total bitrate.
func ambisonicsRateAllocation(e *MultiStreamEncoder, rate []int32, frameSize int) {
	Fs := int32(e.Fs)
	nbChannels := e.streams + e.coupledStreams

	var totalRate int32
	switch e.bitrate {
	case Auto:
		totalRate = int32(e.coupledStreams+e.streams)*(Fs+60*Fs/int32(frameSize)) + int32(e.streams)*15000
	case BitrateMax:
		totalRate = int32(nbChannels) * 750000
	default:
		totalRate = int32(e.bitrate)
	}
	// Allocate an equal number of bits to the Ambisonic (uncoupled) and the
	// non-diegetic (coupled) streams.
	perStreamRate := totalRate / int32(e.streams)
	for i := range rate {
		rate[i] = perStreamRate
	}
}

// surroundAnalysis mirrors surround_analysis: it computes the per-channel,
// per-band energy of the mix and turns it into the masking offsets that the
// per-stream encoders apply through OPUS_SET_ENERGY_MASK. bandLogE receives
// 21 values per channel.
func surroundAnalysis(celtEnc *celt.CeltEncoder, pcm, bandLogE, mem, preemphMem []float32,
	length, overlap, channels, rate int) {
	upsample := celt.ResamplingFactor(rate)
	frameSize := length * upsample

	// LM = log2(frame_size / shortMdctSize).
	var LM int
	for LM = 0; LM < celtEnc.MaxLM(); LM++ {
		if celtEnc.ShortMdctSize()<<uint(LM) == frameSize {
			break
		}
	}
	freqSize := celtEnc.ShortMdctSize() << uint(LM)

	in := make([]float32, frameSize+overlap)
	x := make([]float32, length)
	freq := make([]float32, freqSize)
	preemph := celtEnc.Preemph()

	var pos [8]int
	msChannelPos(channels, &pos)

	var maskLogE [3][21]float32
	for c := 0; c < 3; c++ {
		for i := 0; i < 21; i++ {
			maskLogE[c][i] = -28.0
		}
	}

	var bandE [21]float32
	for c := 0; c < channels; c++ {
		nbFrames := frameSize / freqSize
		copy(in, mem[c*overlap:(c+1)*overlap])
		for i := 0; i < length; i++ {
			x[i] = pcm[i*channels+c]
		}
		celt.CeltPreemphasis(x, in[overlap:], frameSize, 1, upsample, preemph, &preemphMem[c], 0)
		// This filters out both NaNs and ridiculous signals that could cause
		// NaNs further down.
		if sum := celt.CeltInnerProd(in, in, frameSize+overlap); !(sum < 1e18) || sum != sum {
			for i := range in {
				in[i] = 0
			}
			preemphMem[c] = 0
		}
		for i := range bandE {
			bandE[i] = 0
		}
		for frame := 0; frame < nbFrames; frame++ {
			var tmpE [21]float32
			celtEnc.MdctForward(in[frame*freqSize:], freq, overlap, celtEnc.MaxLM()-LM, 1)
			if upsample != 1 {
				bound := freqSize / upsample
				for i := 0; i < bound; i++ {
					freq[i] *= float32(upsample)
				}
				for i := bound; i < freqSize; i++ {
					freq[i] = 0
				}
			}
			celtEnc.ComputeBandEnergies(freq, tmpE[:], 21, 1, LM)
			// If we have multiple frames, take the max energy.
			for i := 0; i < 21; i++ {
				bandE[i] = fmax32(bandE[i], tmpE[i])
			}
		}
		celtEnc.Amp2Log2(21, 21, bandE[:], bandLogE[21*c:21*(c+1)], 1)
		// Apply a spreading function with -6 dB/band going up and
		// -12 dB/band going down.
		for i := 1; i < 21; i++ {
			bandLogE[21*c+i] = fmax32(bandLogE[21*c+i], bandLogE[21*c+i-1]-1.0)
		}
		for i := 19; i >= 0; i-- {
			bandLogE[21*c+i] = fmax32(bandLogE[21*c+i], bandLogE[21*c+i+1]-2.0)
		}
		switch pos[c] {
		case 1:
			for i := 0; i < 21; i++ {
				maskLogE[0][i] = msLogSum(maskLogE[0][i], bandLogE[21*c+i])
			}
		case 3:
			for i := 0; i < 21; i++ {
				maskLogE[2][i] = msLogSum(maskLogE[2][i], bandLogE[21*c+i])
			}
		case 2:
			for i := 0; i < 21; i++ {
				maskLogE[0][i] = msLogSum(maskLogE[0][i], bandLogE[21*c+i]-0.5)
				maskLogE[2][i] = msLogSum(maskLogE[2][i], bandLogE[21*c+i]-0.5)
			}
		}
		copy(mem[c*overlap:(c+1)*overlap], in[frameSize:])
	}
	for i := 0; i < 21; i++ {
		maskLogE[1][i] = fmin32(maskLogE[0][i], maskLogE[2][i])
	}
	channelOffset := 0.5 * celt.CeltLog2(2.0/float32(channels-1))
	for c := 0; c < 3; c++ {
		for i := 0; i < 21; i++ {
			maskLogE[c][i] += channelOffset
		}
	}
	for c := 0; c < channels; c++ {
		if pos[c] != 0 {
			mask := maskLogE[pos[c]-1]
			for i := 0; i < 21; i++ {
				bandLogE[21*c+i] = bandLogE[21*c+i] - mask[i]
			}
		} else {
			for i := 0; i < 21; i++ {
				bandLogE[21*c+i] = 0
			}
		}
	}
}

// validateMSBaseLayout checks the parameters shared by the multistream
// encoder and decoder, mirroring the checks in the C init functions.
func validateMSBaseLayout(channels, streams, coupledStreams int, mapping []byte) error {
	if channels < 1 || channels > 255 {
		return optionError("channels", ErrBadArg)
	}
	if coupledStreams > streams || streams < 1 || coupledStreams < 0 ||
		streams > 255-coupledStreams {
		return optionError("streams", ErrBadArg)
	}
	if len(mapping) != channels {
		return optionError("mapping", ErrBadArg)
	}
	// validate_layout: each mapping entry must be a valid stream index or 255.
	maxChannel := streams + coupledStreams
	for _, m := range mapping {
		if int(m) >= maxChannel && m != 255 {
			return optionError("mapping", ErrBadArg)
		}
	}
	return nil
}

// validateMSEncoderLayout validates a multistream encoder layout, mirroring
// opus_multistream_encoder_init: it additionally requires streams+coupled <=
// channels and that every stream has all of its channels present
// (validate_encoder_layout).
func validateMSEncoderLayout(channels, streams, coupledStreams int, mapping []byte) error {
	if err := validateMSBaseLayout(channels, streams, coupledStreams, mapping); err != nil {
		return err
	}
	if streams+coupledStreams > channels {
		return optionError("streams", ErrBadArg)
	}
	// Every stream must have all of its channels present.
	for s := 0; s < streams; s++ {
		if s < coupledStreams {
			if msGetLeftChannel(mapping, s) == -1 || msGetRightChannel(mapping, s) == -1 {
				return optionError("mapping", ErrBadArg)
			}
		} else if msGetMonoChannel(mapping, s, coupledStreams) == -1 {
			return optionError("mapping", ErrBadArg)
		}
	}
	return nil
}

// validateMSDecoderLayout validates a multistream decoder layout, mirroring
// opus_multistream_decoder_init: unlike the encoder, it does not require
// streams+coupled <= channels, nor that every stream has a mapped channel.
func validateMSDecoderLayout(channels, streams, coupledStreams int, mapping []byte) error {
	return validateMSBaseLayout(channels, streams, coupledStreams, mapping)
}

// msGetLeftChannelFrom mirrors get_left_channel with the `prev` cursor: it
// returns the next output channel mapped to the left half of coupled stream s.
func msGetLeftChannelFrom(mapping []byte, streamID, prev int) int {
	for i := prev + 1; i < len(mapping); i++ {
		if int(mapping[i]) == streamID*2 {
			return i
		}
	}
	return -1
}

// msGetRightChannelFrom mirrors get_right_channel with the `prev` cursor.
func msGetRightChannelFrom(mapping []byte, streamID, prev int) int {
	for i := prev + 1; i < len(mapping); i++ {
		if int(mapping[i]) == streamID*2+1 {
			return i
		}
	}
	return -1
}

// msGetMonoChannelFrom mirrors get_mono_channel with the `prev` cursor.
func msGetMonoChannelFrom(mapping []byte, streamID, coupledStreams, prev int) int {
	for i := prev + 1; i < len(mapping); i++ {
		if int(mapping[i]) == streamID+coupledStreams {
			return i
		}
	}
	return -1
}

// multiStreamPacketValidate mirrors opus_multistream_packet_validate: every
// stream must hold the same number of samples. It returns that sample count.
func multiStreamPacketValidate(packet []byte, streams, Fs int) (int, error) {
	pos := 0
	samples := 0
	for s := 0; s < streams; s++ {
		if len(packet)-pos <= 0 {
			return 0, ErrInvalidPacket
		}
		_, _, _, _, packetOffset, _, err := packetParse(packet[pos:], s != streams-1)
		if err != nil {
			return 0, err
		}
		if packetOffset <= 0 {
			return 0, ErrInvalidPacket
		}
		tmp, err := PacketGetNbSamples(packet[pos:pos+packetOffset], Fs)
		if err != nil {
			return 0, err
		}
		if s != 0 && samples != tmp {
			return 0, ErrInvalidPacket
		}
		samples = tmp
		pos += packetOffset
	}
	return samples, nil
}

// MultiStreamDecoder decodes a multistream Opus packet into interleaved PCM.
// Ported from src/opus_multistream_decoder.c.
type MultiStreamDecoder struct {
	mu             sync.Mutex
	Fs             int
	channels       int
	streams        int
	coupledStreams int
	mapping        []byte
	decs           []*Decoder
	closed         bool
}

// NewMultiStreamDecoder creates a multistream decoder with an explicit channel
// mapping. mapping must contain one entry per channel, each indexing a stream
// decoder: channel mapping[i] == s*2 and s*2+1 select the left/right of coupled
// stream s, mapping[i] == s+coupledStreams selects mono stream s; 255 marks an
// ignored (muted) channel.
func NewMultiStreamDecoder(sampleRate, channels, streams, coupledStreams int, mapping []byte) (*MultiStreamDecoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if err := validateMSDecoderLayout(channels, streams, coupledStreams, mapping); err != nil {
		return nil, err
	}
	d := &MultiStreamDecoder{
		Fs:             sampleRate,
		channels:       channels,
		streams:        streams,
		coupledStreams: coupledStreams,
		mapping:        append([]byte(nil), mapping...),
	}
	for s := 0; s < streams; s++ {
		ch := 1
		if s < coupledStreams {
			ch = 2
		}
		dec, err := NewDecoder(sampleRate, ch)
		if err != nil {
			return nil, err
		}
		d.decs = append(d.decs, dec)
	}
	return d, nil
}

// Close releases the decoder and its per-stream decoders. It is idempotent.
func (d *MultiStreamDecoder) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for _, dec := range d.decs {
		_ = dec.Close()
	}
	return nil
}

// SampleRate returns the decoder sampling rate in Hz.
func (d *MultiStreamDecoder) SampleRate() int { return d.Fs }

// Channels returns the total channel count.
func (d *MultiStreamDecoder) Channels() int { return d.channels }

// Streams returns the number of Opus streams (mono + coupled).
func (d *MultiStreamDecoder) Streams() int { return d.streams }

// CoupledStreams returns the number of stereo-coupled streams.
func (d *MultiStreamDecoder) CoupledStreams() int { return d.coupledStreams }

// Mapping returns the channel mapping.
func (d *MultiStreamDecoder) Mapping() []byte { return append([]byte(nil), d.mapping...) }

// DecoderState returns the decoder of the given stream, mirroring
// OPUS_MULTISTREAM_GET_DECODER_STATE.
func (d *MultiStreamDecoder) DecoderState(stream int) (*Decoder, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrInvalidState
	}
	if stream < 0 || stream >= len(d.decs) {
		return nil, ErrBadArg
	}
	return d.decs[stream], nil
}

// SetGain changes the decoder gain in Q8 dB units of every stream.
func (d *MultiStreamDecoder) SetGain(g int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrInvalidState
	}
	for _, dec := range d.decs {
		if err := dec.SetGain(g); err != nil {
			return err
		}
	}
	return nil
}

// SetComplexity changes the decoder complexity of every stream.
func (d *MultiStreamDecoder) SetComplexity(cplx int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrInvalidState
	}
	for _, dec := range d.decs {
		if err := dec.SetComplexity(cplx); err != nil {
			return err
		}
	}
	return nil
}

// SetPhaseInversionDisabled enables or disables phase inversion on every
// stream (OPUS_SET_PHASE_INVERSION_DISABLED).
func (d *MultiStreamDecoder) SetPhaseInversionDisabled(v bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrInvalidState
	}
	for _, dec := range d.decs {
		if err := dec.SetPhaseInversionDisabled(v); err != nil {
			return err
		}
	}
	return nil
}

// PhaseInversionDisabled reports the first stream's phase-inversion flag
// (OPUS_GET_PHASE_INVERSION_DISABLED).
func (d *MultiStreamDecoder) PhaseInversionDisabled() (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return false, ErrInvalidState
	}
	return d.decs[0].PhaseInversionDisabled()
}

// Complexity returns the first stream's decoder complexity
// (OPUS_GET_COMPLEXITY).
func (d *MultiStreamDecoder) Complexity() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, ErrInvalidState
	}
	return d.decs[0].Complexity()
}

// Bandwidth returns the first stream's last-packet bandwidth
// (OPUS_GET_BANDWIDTH).
func (d *MultiStreamDecoder) Bandwidth() (Bandwidth, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, ErrInvalidState
	}
	return d.decs[0].Bandwidth()
}

// Gain returns the first stream's decoder gain in Q8 dB (OPUS_GET_GAIN).
func (d *MultiStreamDecoder) Gain() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, ErrInvalidState
	}
	return d.decs[0].Gain()
}

// LastPacketDuration returns the first stream's last packet duration
// (OPUS_GET_LAST_PACKET_DURATION).
func (d *MultiStreamDecoder) LastPacketDuration() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, ErrInvalidState
	}
	return d.decs[0].LastPacketDuration()
}

// FinalRange returns the XOR of the final range-coder state of every stream
// (OPUS_GET_FINAL_RANGE), which matches the reference multistream decoder.
func (d *MultiStreamDecoder) FinalRange() (uint32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return 0, ErrInvalidState
	}
	var value uint32
	for _, dec := range d.decs {
		r, err := dec.FinalRange()
		if err != nil {
			return 0, err
		}
		value ^= r
	}
	return value, nil
}

// Reset resets every stream decoder (OPUS_RESET_STATE).
func (d *MultiStreamDecoder) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return ErrInvalidState
	}
	for _, dec := range d.decs {
		if err := dec.Reset(); err != nil {
			return err
		}
	}
	return nil
}

// Decode decodes a multistream packet into interleaved 16-bit PCM.
func (d *MultiStreamDecoder) Decode(packet []byte, decodeFEC bool) ([]int16, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrInvalidState
	}
	n, err := d.expectedSamples(packet)
	if err != nil {
		return nil, optionError("decode", err)
	}
	if n <= 0 {
		return nil, optionError("decode", ErrBadArg)
	}
	pcm := make([]float32, n*d.channels)
	got, err := d.decodeNative(packet, pcm, n, decodeFEC, true)
	if err != nil {
		return nil, err
	}
	out := make([]int16, got*d.channels)
	for i := range out {
		out[i] = celt.FLOAT2INT16(pcm[i])
	}
	return out, nil
}

// DecodeFloat decodes a multistream packet into interleaved float PCM.
func (d *MultiStreamDecoder) DecodeFloat(packet []byte, decodeFEC bool) ([]float32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, ErrInvalidState
	}
	n, err := d.expectedSamples(packet)
	if err != nil {
		return nil, optionError("decode-float", err)
	}
	if n <= 0 {
		return nil, optionError("decode-float", ErrBadArg)
	}
	pcm := make([]float32, n*d.channels)
	got, err := d.decodeNative(packet, pcm, n, decodeFEC, false)
	if err != nil {
		return nil, err
	}
	return pcm[:got*d.channels], nil
}

// expectedSamples returns the per-channel sample count of a packet. For a lost
// packet (nil) it matches the last decoded frame, like the reference decoder.
func (d *MultiStreamDecoder) expectedSamples(packet []byte) (int, error) {
	if len(packet) == 0 {
		if d.decs[0].st.frameSize <= 0 {
			return d.Fs / 400, nil
		}
		return d.decs[0].st.frameSize, nil
	}
	return multiStreamPacketValidate(packet, d.streams, d.Fs)
}

// decodeNative mirrors opus_multistream_decode_native: every stream decodes its
// slice of the packet (self-delimited up to the last one) into a temporary
// buffer, whose channels are then copied to the output channels named by the
// mapping.
func (d *MultiStreamDecoder) decodeNative(packet []byte, pcm []float32, frameSize int,
	decodeFEC, softClipOn bool) (int, error) {
	if frameSize <= 0 {
		return 0, ErrBadArg
	}
	// Limit frame_size to avoid excessive allocations.
	if max := d.Fs / 25 * 3; frameSize > max {
		frameSize = max
	}
	buf := make([]float32, 2*frameSize)
	doPLC := len(packet) == 0
	if !doPLC {
		if len(packet) < 2*d.streams-1 {
			return 0, ErrInvalidPacket
		}
		ret, err := multiStreamPacketValidate(packet, d.streams, d.Fs)
		if err != nil {
			return 0, err
		}
		if ret > frameSize {
			return 0, ErrBufferTooSmall
		}
	}
	pos := 0
	n := frameSize
	for s := 0; s < d.streams; s++ {
		dec := d.decs[s]
		if !doPLC && len(packet)-pos <= 0 {
			return 0, ErrInternalError
		}
		r, off, err := dec.decodeNativeSelfDelimited(packet[pos:], buf[:2*n], n,
			decodeFEC, softClipOn, s != d.streams-1)
		if err != nil {
			return 0, err
		}
		if !doPLC {
			pos += off
		}
		if r <= 0 {
			return 0, ErrInternalError
		}
		n = r
		if s < d.coupledStreams {
			prev := -1
			for {
				chIdx := msGetLeftChannelFrom(d.mapping, s, prev)
				if chIdx == -1 {
					break
				}
				for i := 0; i < n; i++ {
					pcm[i*d.channels+chIdx] = buf[2*i]
				}
				prev = chIdx
			}
			prev = -1
			for {
				chIdx := msGetRightChannelFrom(d.mapping, s, prev)
				if chIdx == -1 {
					break
				}
				for i := 0; i < n; i++ {
					pcm[i*d.channels+chIdx] = buf[2*i+1]
				}
				prev = chIdx
			}
		} else {
			prev := -1
			for {
				chIdx := msGetMonoChannelFrom(d.mapping, s, d.coupledStreams, prev)
				if chIdx == -1 {
					break
				}
				for i := 0; i < n; i++ {
					pcm[i*d.channels+chIdx] = buf[i]
				}
				prev = chIdx
			}
		}
	}
	// Handle muted channels.
	for c := 0; c < d.channels; c++ {
		if d.mapping[c] == 255 {
			for i := 0; i < n; i++ {
				pcm[i*d.channels+c] = 0
			}
		}
	}
	return n, nil
}
