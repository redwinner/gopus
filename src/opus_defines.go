package opus

// Constants, enumerations and pre-defined values that mirror
// thirdparty/opus/include/opus_defines.h. Numeric values are kept identical
// to the C headers so that code and packets remain interoperable.

// Application selects the coding mode of an encoder.
//
// It corresponds to the C OPUS_APPLICATION_* values.
type Application int32

const (
	// VoIP gives best quality at a given bitrate for voice signals. It
	// enhances the input signal by high-pass filtering and emphasizing
	// formants and harmonics, and optionally includes in-band forward error
	// correction to protect against packet loss.
	VoIP Application = 2048
	// Audio gives best quality for most non-voice signals like music, and is
	// used for broadcast and mixed (music/voice) content.
	Audio Application = 2049
	// RestrictedLowDelay configures low-delay mode that disables the
	// speech-optimized mode in exchange for slightly reduced delay. It can
	// only be set on a newly initialized or freshly reset encoder.
	RestrictedLowDelay Application = 2051
	// RestrictedSilk forces SILK encoding and disables OPUS_SET_APPLICATION.
	// Experts only.
	RestrictedSilk Application = 2052
	// RestrictedCelt forces CELT encoding and disables OPUS_SET_APPLICATION.
	// Experts only.
	RestrictedCelt Application = 2053
)

// Bandwidth is the audio bandwidth of a stream or encoder, corresponding to
// the C OPUS_BANDWIDTH_* values.
type Bandwidth int32

const (
	BandwidthNarrowband    Bandwidth = 1101 // 4 kHz bandpass
	BandwidthMediumband    Bandwidth = 1102 // 6 kHz bandpass
	BandwidthWideband      Bandwidth = 1103 // 8 kHz bandpass
	BandwidthSuperWideband Bandwidth = 1104 // 12 kHz bandpass
	BandwidthFullband      Bandwidth = 1105 // 20 kHz bandpass
)

// ForceMode pins the encoder's coding mode, corresponding to the C
// OPUS_SET_FORCE_MODE ctl (opus_private.h) whose values are the internal
// MODE_* constants. Only the non-restricted applications honour it.
type ForceMode int32

const (
	// ForceModeAuto lets the encoder choose the mode (the default).
	ForceModeAuto ForceMode = Auto
	// ForceModeSilk forces SILK-only mode (C MODE_SILK_ONLY).
	ForceModeSilk ForceMode = 1000
	// ForceModeHybrid forces SILK on the low band and CELT above it
	// (C MODE_HYBRID).
	ForceModeHybrid ForceMode = 1001
	// ForceModeCelt forces CELT-only mode (C MODE_CELT_ONLY).
	ForceModeCelt ForceMode = 1002
)

// String implements fmt.Stringer for ForceMode.
func (f ForceMode) String() string {
	switch f {
	case ForceModeAuto:
		return "auto"
	case ForceModeSilk:
		return "silk"
	case ForceModeHybrid:
		return "hybrid"
	case ForceModeCelt:
		return "celt"
	}
	return "unknown-force-mode"
}

// Signal is the signal type hint for the encoder, corresponding to the C
// OPUS_SIGNAL_* values.
type Signal int32

const (
	AutoSignal  Signal = -1000
	SignalVoice Signal = 3001 // Signal being encoded is voice
	SignalMusic Signal = 3002 // Signal being encoded is music
)

// FrameDuration selects the frame size used by the encoder when
// WithExpertFrameDuration is applied. It corresponds to the C OPUS_FRAMESIZE_*
// values.
type FrameDuration int

const (
	FrameSizeArg   FrameDuration = 5000 // Select frame size from the argument (default)
	FrameSize2_5ms FrameDuration = 5001 // Use 2.5 ms frames
	FrameSize5ms   FrameDuration = 5002 // Use 5 ms frames
	FrameSize10ms  FrameDuration = 5003 // Use 10 ms frames
	FrameSize20ms  FrameDuration = 5004 // Use 20 ms frames
	FrameSize40ms  FrameDuration = 5005 // Use 40 ms frames
	FrameSize60ms  FrameDuration = 5006 // Use 60 ms frames
	FrameSize80ms  FrameDuration = 5007 // Use 80 ms frames
	FrameSize100ms FrameDuration = 5008 // Use 100 ms frames
	FrameSize120ms FrameDuration = 5009 // Use 120 ms frames
)

const (
	// Auto requests an automatic/default setting, corresponding to C
	// OPUS_AUTO.
	Auto = -1000
	// BitrateMax requests the maximum bitrate, corresponding to C
	// OPUS_BITRATE_MAX.
	BitrateMax = -1
)

// String implements fmt.Stringer for Application.
func (a Application) String() string {
	switch a {
	case VoIP:
		return "voip"
	case Audio:
		return "audio"
	case RestrictedLowDelay:
		return "restricted-lowdelay"
	case RestrictedSilk:
		return "restricted-silk"
	case RestrictedCelt:
		return "restricted-celt"
	}
	return "unknown-application"
}

// String implements fmt.Stringer for Bandwidth.
func (b Bandwidth) String() string {
	switch b {
	case BandwidthNarrowband:
		return "narrowband"
	case BandwidthMediumband:
		return "mediumband"
	case BandwidthWideband:
		return "wideband"
	case BandwidthSuperWideband:
		return "super-wideband"
	case BandwidthFullband:
		return "fullband"
	}
	return "unknown-bandwidth"
}

// String implements fmt.Stringer for Signal.
func (s Signal) String() string {
	switch s {
	case AutoSignal:
		return "auto"
	case SignalVoice:
		return "voice"
	case SignalMusic:
		return "music"
	}
	return "unknown-signal"
}
