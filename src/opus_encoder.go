package opus

import (
	"fmt"
	"sync"

	"github.com/redwinner/gopus/internal/celt"
	"github.com/redwinner/gopus/internal/silk"
)

// encoderConfig holds all tunable encoder parameters. Defaults mirror the C
// opus_encoder_init() / opus_encoder_ctl() initial values.
type encoderConfig struct {
	application            Application
	sampleRate             int
	channels               int
	complexity             int // silk_mode.complexity, default 9
	userBitrate            int // user_bitrate_bps, default Auto
	vbr                    bool
	vbrConstraint          bool
	maxBandwidth           Bandwidth
	userBandwidth          Bandwidth // default Auto
	signal                 Signal
	inbandFEC              bool
	packetLossPerc         int
	dtx                    bool
	forceChannels          int // default Auto
	forceMode              ForceMode
	lsbDepth               int // default 24
	expertFrameDuration    FrameDuration
	predictionDisabled     bool
	phaseInversionDisabled bool
	gain                   int
	maxPacketBytes         int // single-packet cap, default 4000
	dredDuration           int
	dnnBlob                []byte
	qext                   bool
	ignoreExtensions       bool
	lfe                    bool // OPUS_SET_LFE: the stream is an LFE channel
}

func defaultEncoderConfig() encoderConfig {
	return encoderConfig{
		application:            VoIP,
		complexity:             9,
		userBitrate:            Auto,
		vbr:                    true,
		vbrConstraint:          true,
		maxBandwidth:           BandwidthFullband,
		userBandwidth:          Bandwidth(Auto),
		signal:                 AutoSignal,
		lsbDepth:               24,
		expertFrameDuration:    FrameSizeArg,
		forceChannels:          Auto,
		forceMode:              ForceModeAuto,
		maxPacketBytes:         4000,
		phaseInversionDisabled: false,
	}
}

// EncoderOption is a functional option applied at Encoder construction time.
// It corresponds to the C OPUS_SET_* encoder CTLs.
type EncoderOption func(*encoderConfig) error

func optionError(name string, err error) error {
	return fmt.Errorf("opus: %s: %w", name, err)
}

// WithBitrate sets the target bitrate in bits per second, or Auto /
// BitrateMax. Values below 500 are clamped up and values above 750000
// per channel are clamped down, as in the C OPUS_SET_BITRATE ctl.
func WithBitrate(bps int) EncoderOption {
	return func(c *encoderConfig) error {
		if bps != Auto && bps != BitrateMax {
			if bps <= 0 {
				return optionError("bitrate", ErrBadArg)
			}
			if bps <= 500 {
				bps = 500
			} else if limit := 750000 * c.channels; bps > limit {
				bps = limit
			}
		}
		c.userBitrate = bps
		return nil
	}
}

// WithVBR enables (true) or disables (false) variable bitrate.
func WithVBR(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.vbr = v
		return nil
	}
}

// WithVBRConstraint enables or disables constrained VBR.
func WithVBRConstraint(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.vbrConstraint = v
		return nil
	}
}

// WithComplexity sets the computational complexity, in [0, 10].
func WithComplexity(cplx int) EncoderOption {
	return func(c *encoderConfig) error {
		if cplx < 0 || cplx > 10 {
			return optionError("complexity", ErrBadArg)
		}
		c.complexity = cplx
		return nil
	}
}

// WithMaxBandwidth sets the maximum bandwidth the encoder may use.
func WithMaxBandwidth(bw Bandwidth) EncoderOption {
	return func(c *encoderConfig) error {
		if bw < BandwidthNarrowband || bw > BandwidthFullband {
			return optionError("max-bandwidth", ErrBadArg)
		}
		c.maxBandwidth = bw
		return nil
	}
}

// WithBandwidth sets the bandwidth to use, or Auto for automatic selection.
func WithBandwidth(bw Bandwidth) EncoderOption {
	return func(c *encoderConfig) error {
		if bw != Bandwidth(Auto) && (bw < BandwidthNarrowband || bw > BandwidthFullband) {
			return optionError("bandwidth", ErrBadArg)
		}
		c.userBandwidth = bw
		return nil
	}
}

// WithSignal hints the encoder about the signal type: AutoSignal, SignalVoice
// or SignalMusic.
func WithSignal(s Signal) EncoderOption {
	return func(c *encoderConfig) error {
		if s != AutoSignal && s != SignalVoice && s != SignalMusic {
			return optionError("signal", ErrBadArg)
		}
		c.signal = s
		return nil
	}
}

// WithInbandFEC enables or disables in-band forward error correction.
func WithInbandFEC(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.inbandFEC = v
		return nil
	}
}

// WithPacketLossPerc sets the expected packet loss percentage, in [0, 100].
func WithPacketLossPerc(p int) EncoderOption {
	return func(c *encoderConfig) error {
		if p < 0 || p > 100 {
			return optionError("packet-loss-percentage", ErrBadArg)
		}
		c.packetLossPerc = p
		return nil
	}
}

// WithDTX enables or disables discontinuous transmission.
func WithDTX(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.dtx = v
		return nil
	}
}

// WithForceChannels forces the number of mono/stereo channels in the stream,
// in [1, channels], or Auto for automatic selection.
func WithForceChannels(n int) EncoderOption {
	return func(c *encoderConfig) error {
		if n != Auto && (n < 1 || n > c.channels) {
			return optionError("force-channels", ErrBadArg)
		}
		c.forceChannels = n
		return nil
	}
}

// WithForceMode pins the coding mode (ForceModeSilk, ForceModeHybrid or
// ForceModeCelt), or ForceModeAuto to let the encoder choose. It corresponds
// to the C OPUS_SET_FORCE_MODE ctl and is ignored by the restricted
// applications, which always pin their own mode.
func WithForceMode(m ForceMode) EncoderOption {
	return func(c *encoderConfig) error {
		if m != ForceModeAuto && (m < ForceModeSilk || m > ForceModeCelt) {
			return optionError("force-mode", ErrBadArg)
		}
		c.forceMode = m
		return nil
	}
}

// WithLSBDepth sets the least significant bit depth of the input signal, in
// [8, 24].
func WithLSBDepth(d int) EncoderOption {
	return func(c *encoderConfig) error {
		if d < 8 || d > 24 {
			return optionError("lsb-depth", ErrBadArg)
		}
		c.lsbDepth = d
		return nil
	}
}

// WithExpertFrameDuration selects the frame duration for encoding.
func WithExpertFrameDuration(d FrameDuration) EncoderOption {
	return func(c *encoderConfig) error {
		if !validFrameDuration(d) {
			return optionError("expert-frame-duration", ErrBadArg)
		}
		c.expertFrameDuration = d
		return nil
	}
}

// WithPredictionDisabled disables prediction for the SILK codec.
func WithPredictionDisabled(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.predictionDisabled = v
		return nil
	}
}

// WithPhaseInversionDisabled disables phase inversion for the CELT codec.
func WithPhaseInversionDisabled(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.phaseInversionDisabled = v
		return nil
	}
}

// WithGain sets the decoder gain in Q8 dB units, in [-32768, 32767].
func WithGain(g int) EncoderOption {
	return func(c *encoderConfig) error {
		if g < -32768 || g > 32767 {
			return optionError("gain", ErrBadArg)
		}
		c.gain = g
		return nil
	}
}

// WithMaxPacketBytes caps the encoded packet size in bytes (default 4000).
// It plays the role of the C opus_encode max_data_bytes argument.
func WithMaxPacketBytes(n int) EncoderOption {
	return func(c *encoderConfig) error {
		if n <= 0 {
			return optionError("max-packet-bytes", ErrBadArg)
		}
		c.maxPacketBytes = n
		return nil
	}
}

// WithDREDDuration sets the DRED redundancy duration in frames (M5).
func WithDREDDuration(d int) EncoderOption {
	return func(c *encoderConfig) error {
		// DRED is not yet ported; validate the range and record the setting.
		if d < 0 || d > dredMaxFrames {
			return optionError("dred-duration", ErrBadArg)
		}
		c.dredDuration = d
		return nil
	}
}

// WithDNNBlob sets the DRED DNN blob (M5).
func WithDNNBlob(data []byte) EncoderOption {
	return func(c *encoderConfig) error {
		c.dnnBlob = append([]byte(nil), data...)
		return nil
	}
}

// WithQEXT enables or disables the QEXT extension (M5).
func WithQEXT(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.qext = v
		return nil
	}
}

// WithIgnoreExtensions makes the decoder ignore unknown packet extensions.
func WithIgnoreExtensions(v bool) EncoderOption {
	return func(c *encoderConfig) error {
		c.ignoreExtensions = v
		return nil
	}
}

// dredMaxFrames mirrors DRED_MAX_FRAMES from the C source.
const dredMaxFrames = 20

// validFrameDuration reports whether d is one of the OPUS_FRAMESIZE_* values.
func validFrameDuration(d FrameDuration) bool {
	switch d {
	case FrameSizeArg, FrameSize2_5ms, FrameSize5ms, FrameSize10ms,
		FrameSize20ms, FrameSize40ms, FrameSize60ms, FrameSize80ms,
		FrameSize100ms, FrameSize120ms:
		return true
	}
	return false
}

// validSampleRate reports whether Fs is a legal Opus sampling rate.
func validSampleRate(Fs int) bool {
	switch Fs {
	case 8000, 12000, 16000, 24000, 48000:
		return true
	}
	return false
}

// validFrameSize reports whether frameSize (samples per channel at Fs)
// corresponds to a legal Opus frame duration of 2.5/5/10/20/40/60 ms.
func validFrameSize(Fs, frameSize int) bool {
	switch frameSize {
	case Fs / 400, Fs / 200, Fs / 100, Fs / 50, // 2.5, 5, 10, 20 ms
		Fs * 2 / 50, Fs * 3 / 50, Fs * 4 / 50, Fs * 5 / 50, Fs * 6 / 50: // 40, 60, 80, 100, 120 ms
		return true
	}
	return false
}

// Encoder is an Opus encoder state.
//
// A single Encoder is not safe for concurrent use; create one per encode
// goroutine (as with the C API). Configurable parameters may be changed
// between calls to Encode with the Set* methods.
type Encoder struct {
	mu     sync.Mutex
	cfg    encoderConfig
	closed bool

	// Codec state.
	celt                 *celt.CeltEncoder
	silk                 *silk.Encoder
	silkMode             silk.EncControl
	streamChannels       int
	bitrateBps           int32
	mode                 int
	prevMode             int
	prevChannels         int
	prevFrameSize        int
	first                bool
	bandwidth            Bandwidth
	autoBandwidth        Bandwidth
	voiceRatio           int
	detectedBandwidth    Bandwidth
	analysis             tonalityAnalysisState
	peakSignalEnergy     float32
	nbNoActivityMsQ1     int
	widthMem             stereoWidthState
	variableHPSmth2Q15   int32
	prevHBGain           float32
	encoderBuffer        int
	delayCompensation    int
	delayBuffer          []float32
	hpMem                [4]float32
	rangeFinal           uint32
	hybridStereoWidthQ14 int

	// energyMasking mirrors st->energy_masking: the surround masking offsets
	// (21 per channel) set by the multistream surround encoder. It sits after
	// OPUS_ENCODER_RESET_START in the C state, so Reset clears it.
	energyMasking []float32
}

// NewEncoder creates a new encoder with the given sampling rate, number of
// channels (1 or 2) and application mode, optionally applying configuration
// options.
func NewEncoder(sampleRate int, channels int, app Application, opts ...EncoderOption) (*Encoder, error) {
	if !validSampleRate(sampleRate) {
		return nil, optionError("sample-rate", ErrBadArg)
	}
	if channels != 1 && channels != 2 {
		return nil, optionError("channels", ErrBadArg)
	}
	switch app {
	case VoIP, Audio, RestrictedLowDelay, RestrictedSilk, RestrictedCelt:
	default:
		return nil, optionError("application", ErrBadArg)
	}
	cfg := defaultEncoderConfig()
	cfg.application = app
	cfg.sampleRate = sampleRate
	cfg.channels = channels
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	e := &Encoder{cfg: cfg}
	// The C encoder allocates the CELT core unless the application is
	// restricted to SILK, and the SILK core unless it is restricted to CELT.
	if cfg.application != RestrictedSilk {
		e.celt = celt.NewCeltEncoder(cfg.sampleRate, cfg.channels)
		if e.celt == nil {
			return nil, optionError("encoder-init", ErrInternalError)
		}
		e.celt.SetComplexity(cfg.complexity)
		e.celt.SetLossRate(cfg.packetLossPerc)
		e.celt.SetDisableInv(cfg.phaseInversionDisabled)
		if cfg.predictionDisabled {
			e.celt.SetPrediction(0)
		} else {
			e.celt.SetPrediction(2)
		}
	}
	if cfg.application != RestrictedCelt {
		e.silk = &silk.Encoder{}
		silk.InitEncoder(e.silk, cfg.channels, 0, &e.silkMode)
	}
	e.silkMode.NChannelsAPI = int32(cfg.channels)
	e.silkMode.NChannelsInternal = int32(cfg.channels)
	e.silkMode.APISampleRate = int32(cfg.sampleRate)
	e.silkMode.MaxInternalSampleRate = 16000
	e.silkMode.MinInternalSampleRate = 8000
	e.silkMode.DesiredInternalSampleRate = 16000
	e.silkMode.PayloadSizeMs = 20
	e.silkMode.BitRate = 25000
	e.silkMode.PacketLossPercentage = 0
	e.silkMode.Complexity = 9
	e.silkMode.UseInBandFEC = 0
	e.silkMode.UseDRED = 0
	e.silkMode.UseDTX = 0
	e.silkMode.UseCBR = 0
	e.silkMode.ReducedDependency = 0
	e.streamChannels = channels
	e.bitrateBps = 3000 + int32(sampleRate*channels)
	e.mode = modeHybrid
	e.first = true
	e.bandwidth = BandwidthFullband
	e.hybridStereoWidthQ14 = 1 << 14
	e.voiceRatio = -1
	e.variableHPSmth2Q15 = silk.Lin2Log(silk.VariableHPMinCutoffHz) << 8
	e.prevHBGain = 1
	tonalityAnalysisInit(&e.analysis, int32(sampleRate))
	// The C initialiser keeps a Fs/100 delay line for everything except the
	// restricted CELT and SILK applications, but only the non-restricted ones
	// actually look ahead (delay_compensation is dropped in the frame encoder).
	if cfg.application != RestrictedCelt && cfg.application != RestrictedSilk {
		e.encoderBuffer = sampleRate / 100
		e.delayBuffer = make([]float32, cfg.channels*e.encoderBuffer)
	}
	if cfg.application != RestrictedCelt && cfg.application != RestrictedLowDelay &&
		cfg.application != RestrictedSilk {
		e.delayCompensation = sampleRate / 250
	}
	return e, nil
}

// Close releases the encoder. It is idempotent; using an encoder after Close
// returns ErrInvalidState.
func (e *Encoder) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	return nil
}

// SampleRate returns the encoder sampling rate in Hz.
func (e *Encoder) SampleRate() int {
	return e.cfg.sampleRate
}

// Channels returns the number of channels the encoder was created with.
func (e *Encoder) Channels() int {
	return e.cfg.channels
}

// MaxPacketBytes returns the maximum encoded packet size in bytes.
func (e *Encoder) MaxPacketBytes() int {
	return e.cfg.maxPacketBytes
}

// Lookahead returns the number of samples of look-ahead the encoder needs,
// matching the C OPUS_GET_LOOKAHEAD ctl.
func (e *Encoder) Lookahead() int {
	Fs := e.cfg.sampleRate
	if e.cfg.application == RestrictedLowDelay || e.cfg.application == RestrictedCelt {
		return Fs / 400
	}
	return Fs/400 + Fs/250 // Fs/250 = delay compensation
}

// checkOpen returns ErrInvalidState if the encoder has been closed.
func (e *Encoder) checkOpen() error {
	if e.closed {
		return ErrInvalidState
	}
	return nil
}

// Encode encodes one Opus frame of 16-bit PCM (interleaved if stereo) and
// returns the compressed packet. The frame size is derived from len(pcm) /
// channels and must be a legal Opus duration. A returned packet with length
// <= 2 indicates DTX: it does not need to be transmitted.
func (e *Encoder) Encode(pcm []int16) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return nil, err
	}
	if e.cfg.channels <= 0 || len(pcm)%e.cfg.channels != 0 {
		return nil, optionError("encode", ErrBadArg)
	}
	res := make([]float32, len(pcm))
	for i, v := range pcm {
		res[i] = float32(v) * (1.0 / 32768.0)
	}
	return e.encodeRes(res, len(pcm)/e.cfg.channels, 16, false, "encode")
}

// Encode24 encodes one Opus frame of 24-bit PCM held in int32 samples.
func (e *Encoder) Encode24(pcm []int32) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return nil, err
	}
	if e.cfg.channels <= 0 || len(pcm)%e.cfg.channels != 0 {
		return nil, optionError("encode24", ErrBadArg)
	}
	res := make([]float32, len(pcm))
	for i, v := range pcm {
		res[i] = (1.0 / 32768.0 / 256.0) * float32(v)
	}
	return e.encodeRes(res, len(pcm)/e.cfg.channels, 24, false, "encode24")
}

// EncodeFloat encodes one Opus frame of float PCM in the normal range
// +/-1.0 (interleaved if stereo).
func (e *Encoder) EncodeFloat(pcm []float32) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return nil, err
	}
	if e.cfg.channels <= 0 || len(pcm)%e.cfg.channels != 0 {
		return nil, optionError("encode-float", ErrBadArg)
	}
	return e.encodeRes(append([]float32(nil), pcm...), len(pcm)/e.cfg.channels, 24, true, "encode-float")
}

// encodeRes runs the frame through the top-level encoder.
func (e *Encoder) encodeRes(res []float32, frameSize int, lsbDepth int, floatAPI bool, name string) ([]byte, error) {
	if !validFrameSize(e.cfg.sampleRate, frameSize) {
		return nil, optionError(name, ErrBadArg)
	}
	if e.celt == nil && e.silk == nil {
		// Hybrid coding is not wired yet.
		return nil, optionError(name, ErrUnimplemented)
	}
	maxDataBytes := e.maxDataBytesFor(frameSize)
	data := make([]byte, maxDataBytes)
	n, err := e.encodeNative(res, frameSize, data, maxDataBytes, lsbDepth, floatAPI)
	if err != nil {
		return nil, err
	}
	return data[:n], nil
}

// Reset resets the encoder state, corresponding to the C OPUS_RESET_STATE ctl.
func (e *Encoder) Reset() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	// Mirrors OPUS_RESET_STATE: the analysis and both codec cores are reset and
	// everything from stream_channels onwards is cleared, while the configured
	// parameters (and voice_ratio, which sits before the marker) survive.
	tonalityAnalysisReset(&e.analysis)
	if e.celt != nil {
		e.celt.Reset()
	}
	if e.silk != nil {
		var dummy silk.EncControl
		silk.InitEncoder(e.silk, e.cfg.channels, 0, &dummy)
	}
	e.streamChannels = e.cfg.channels
	e.hybridStereoWidthQ14 = 1 << 14
	e.widthMem = stereoWidthState{}
	e.hpMem = [4]float32{}
	e.mode = modeHybrid
	e.prevMode = 0
	e.prevChannels = 0
	e.prevFrameSize = 0
	e.bandwidth = BandwidthFullband
	e.autoBandwidth = 0
	e.first = true
	e.detectedBandwidth = 0
	e.peakSignalEnergy = 0
	e.nbNoActivityMsQ1 = 0
	e.variableHPSmth2Q15 = silk.Lin2Log(silk.VariableHPMinCutoffHz) << 8
	e.prevHBGain = 1
	e.rangeFinal = 0
	// energy_masking sits after OPUS_ENCODER_RESET_START, so the reset clears
	// it (the multistream encoder sets it again on the next frame).
	e.energyMasking = nil
	// The reference clears everything past stream_channels up to the end of the
	// encoder allocation, which includes the delay line.
	for i := range e.delayBuffer {
		e.delayBuffer[i] = 0
	}
	return nil
}

// SetApplication changes the application mode. It cannot be changed once the
// encoder has started, and is disabled for RestrictedSilk/RestrictedCelt.
func (e *Encoder) SetApplication(app Application) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if e.cfg.application == RestrictedSilk || e.cfg.application == RestrictedCelt {
		return ErrBadArg
	}
	if app != VoIP && app != Audio && app != RestrictedLowDelay {
		return ErrBadArg
	}
	e.cfg.application = app
	return nil
}

// SetBitrate changes the target bitrate; see WithBitrate for the range rules.
func (e *Encoder) SetBitrate(bps int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	return WithBitrate(bps)(&e.cfg)
}

// SetVBR changes the variable-bitrate setting.
func (e *Encoder) SetVBR(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.vbr = v
	return nil
}

// SetVBRConstraint changes the constrained-VBR setting.
func (e *Encoder) SetVBRConstraint(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.vbrConstraint = v
	return nil
}

// SetComplexity changes the complexity, in [0, 10].
func (e *Encoder) SetComplexity(cplx int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if cplx < 0 || cplx > 10 {
		return ErrBadArg
	}
	e.cfg.complexity = cplx
	if e.celt != nil {
		e.celt.SetComplexity(cplx)
	}
	return nil
}

// SetMaxBandwidth changes the maximum bandwidth.
func (e *Encoder) SetMaxBandwidth(bw Bandwidth) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if bw < BandwidthNarrowband || bw > BandwidthFullband {
		return ErrBadArg
	}
	e.cfg.maxBandwidth = bw
	return nil
}

// SetBandwidth changes the bandwidth, or selects automatic selection with
// Bandwidth(Auto).
func (e *Encoder) SetBandwidth(bw Bandwidth) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if bw != Bandwidth(Auto) && (bw < BandwidthNarrowband || bw > BandwidthFullband) {
		return ErrBadArg
	}
	e.cfg.userBandwidth = bw
	return nil
}

// SetSignal changes the signal type hint.
func (e *Encoder) SetSignal(s Signal) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if s != AutoSignal && s != SignalVoice && s != SignalMusic {
		return ErrBadArg
	}
	e.cfg.signal = s
	return nil
}

// SetInbandFEC enables or disables in-band FEC.
func (e *Encoder) SetInbandFEC(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.inbandFEC = v
	return nil
}

// SetPacketLossPerc changes the expected packet loss percentage.
func (e *Encoder) SetPacketLossPerc(p int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if p < 0 || p > 100 {
		return ErrBadArg
	}
	e.cfg.packetLossPerc = p
	if e.celt != nil {
		e.celt.SetLossRate(p)
	}
	return nil
}

// SetDTX enables or disables DTX.
func (e *Encoder) SetDTX(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.dtx = v
	return nil
}

// SetForceChannels forces the number of stream channels.
func (e *Encoder) SetForceChannels(n int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if n != Auto && (n < 1 || n > e.cfg.channels) {
		return ErrBadArg
	}
	e.cfg.forceChannels = n
	return nil
}

// SetForceMode pins the coding mode, or ForceModeAuto to let the encoder
// choose (the restricted applications ignore it).
func (e *Encoder) SetForceMode(m ForceMode) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if m != ForceModeAuto && (m < ForceModeSilk || m > ForceModeCelt) {
		return ErrBadArg
	}
	e.cfg.forceMode = m
	return nil
}

// SetLSBDepth changes the input LSB depth, in [8, 24].
func (e *Encoder) SetLSBDepth(d int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if d < 8 || d > 24 {
		return ErrBadArg
	}
	e.cfg.lsbDepth = d
	return nil
}

// SetExpertFrameDuration changes the frame duration for encoding.
func (e *Encoder) SetExpertFrameDuration(d FrameDuration) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if !validFrameDuration(d) {
		return ErrBadArg
	}
	e.cfg.expertFrameDuration = d
	return nil
}

// SetPredictionDisabled enables or disables prediction.
func (e *Encoder) SetPredictionDisabled(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.predictionDisabled = v
	if e.celt != nil {
		if v {
			e.celt.SetPrediction(0)
		} else {
			e.celt.SetPrediction(2)
		}
	}
	return nil
}

// SetPhaseInversionDisabled enables or disables phase inversion.
func (e *Encoder) SetPhaseInversionDisabled(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.phaseInversionDisabled = v
	if e.celt != nil {
		e.celt.SetDisableInv(v)
	}
	return nil
}

// SetGain changes the decoder gain in Q8 dB units.
func (e *Encoder) SetGain(g int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if g < -32768 || g > 32767 {
		return ErrBadArg
	}
	e.cfg.gain = g
	return nil
}

// SetDREDDuration sets the DRED redundancy duration (M5).
func (e *Encoder) SetDREDDuration(d int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if d < 0 || d > dredMaxFrames {
		return ErrBadArg
	}
	e.cfg.dredDuration = d
	return nil
}

// SetDNNBlob sets the DRED DNN blob (M5).
func (e *Encoder) SetDNNBlob(data []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.dnnBlob = append([]byte(nil), data...)
	return nil
}

// SetQEXT enables or disables the QEXT extension (M5).
func (e *Encoder) SetQEXT(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.qext = v
	return nil
}

// SetIgnoreExtensions makes the decoder ignore unknown packet extensions.
func (e *Encoder) SetIgnoreExtensions(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.ignoreExtensions = v
	return nil
}

// SetLFE marks the stream as an LFE channel, mirroring the C OPUS_SET_LFE ctl.
// It forces CELT-only mode and narrowband, and disables the surround masking
// and the temporal VBR. The multistream encoder uses it for the LFE stream of
// a surround layout.
func (e *Encoder) SetLFE(v bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	e.cfg.lfe = v
	if e.celt != nil && e.cfg.application != RestrictedSilk {
		e.celt.SetLFE(v)
	}
	return nil
}

// SetEnergyMask sets the per-band surround masking offsets, mirroring the C
// OPUS_SET_ENERGY_MASK ctl. mask holds 21 entries per channel in the log2
// domain (the bandLogE values the multistream surround encoder computes); a
// nil mask disables the surround path. The mask is applied by the next encode
// call and cleared by Reset.
func (e *Encoder) SetEnergyMask(mask []float32) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return err
	}
	if mask != nil && len(mask) < 21*e.cfg.channels {
		return optionError("energy-mask", ErrBadArg)
	}
	// The C encoder keeps the caller's pointer and only reads the first
	// 21*channels entries; the multistream encoder passes one shared buffer
	// for every stream, so only that prefix is copied.
	e.energyMasking = append([]float32(nil), mask[:21*e.cfg.channels]...)
	if e.celt != nil && e.cfg.application != RestrictedSilk {
		e.celt.SetEnergyMask(e.energyMasking)
	}
	return nil
}

// Application returns the current application mode.
func (e *Encoder) Application() (Application, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.application, nil
}

// Bitrate returns the current bitrate in bits per second, mirroring
// OPUS_GET_BITRATE: user_bitrate_to_bitrate(prev_framesize, 1276). The Auto
// and BitrateMax settings are resolved using the previous frame size and the
// result is capped by what fits in a 1276-byte packet of that frame size.
func (e *Encoder) Bitrate() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return int(userBitrateToBitrate(&e.cfg, e.prevFrameSize, packetSizeCap)), nil
}

// VBR reports whether variable bitrate is enabled.
func (e *Encoder) VBR() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.vbr, nil
}

// VBRConstraint reports whether constrained VBR is enabled.
func (e *Encoder) VBRConstraint() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.vbrConstraint, nil
}

// Complexity returns the encoder complexity.
func (e *Encoder) Complexity() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.complexity, nil
}

// MaxBandwidth returns the configured maximum bandwidth.
func (e *Encoder) MaxBandwidth() (Bandwidth, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.maxBandwidth, nil
}

// Bandwidth returns the bandwidth the encoder is currently using, mirroring
// OPUS_GET_BANDWIDTH (st->bandwidth, which the encode path updates). It is the
// resolved value, not the OPUS_SET_BANDWIDTH setting; use the config getter to
// read back the request.
func (e *Encoder) Bandwidth() (Bandwidth, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.bandwidth, nil
}

// Signal returns the signal type hint.
func (e *Encoder) Signal() (Signal, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.signal, nil
}

// InbandFEC reports whether in-band FEC is enabled.
func (e *Encoder) InbandFEC() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.inbandFEC, nil
}

// PacketLossPerc returns the expected packet loss percentage.
func (e *Encoder) PacketLossPerc() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.packetLossPerc, nil
}

// DTX reports whether DTX is enabled.
func (e *Encoder) DTX() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.dtx, nil
}

// ForceChannels returns the forced channel count (Auto if not forced).
func (e *Encoder) ForceChannels() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.forceChannels, nil
}

// ForceMode returns the pinned coding mode (ForceModeAuto by default).
func (e *Encoder) ForceMode() (ForceMode, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return ForceModeAuto, err
	}
	return e.cfg.forceMode, nil
}

// LSBDepth returns the input LSB depth.
func (e *Encoder) LSBDepth() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.lsbDepth, nil
}

// ExpertFrameDuration returns the configured frame duration.
func (e *Encoder) ExpertFrameDuration() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return int(e.cfg.expertFrameDuration), nil
}

// PredictionDisabled reports whether prediction is disabled.
func (e *Encoder) PredictionDisabled() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.predictionDisabled, nil
}

// PhaseInversionDisabled reports whether phase inversion is disabled.
func (e *Encoder) PhaseInversionDisabled() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.phaseInversionDisabled, nil
}

// InDTX reports whether the encoder is currently in DTX, i.e. whether the
// no-activity counter has reached the 200 ms gate (C OPUS_GET_IN_DTX).
func (e *Encoder) InDTX() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.nbNoActivityMsQ1 >= nbSpeechFramesBeforeDTX*20*2, nil
}

// DREDDuration returns the DRED duration setting (M5).
func (e *Encoder) DREDDuration() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.cfg.dredDuration, nil
}

// QEXT reports whether the QEXT extension is enabled (M5).
func (e *Encoder) QEXT() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.qext, nil
}

// IgnoreExtensions reports whether unknown packet extensions are ignored.
func (e *Encoder) IgnoreExtensions() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return false, err
	}
	return e.cfg.ignoreExtensions, nil
}

// FinalRange returns the final range coder state of the last encoded frame,
// mirroring OPUS_GET_FINAL_RANGE. It is zero when no frame has been encoded yet.
func (e *Encoder) FinalRange() (uint32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return e.rangeFinal, nil
}

// VoiceRatio returns the voice activity ratio of the last frame, in Q7,
// mirroring OPUS_GET_VOICE_RATIO. It is -1 when the analysis did not run.
func (e *Encoder) VoiceRatio() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkOpen(); err != nil {
		return 0, err
	}
	return int(e.voiceRatio), nil
}
