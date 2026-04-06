// Copyright (c) 2026
// Pure Go Opus Implementation
// Constants for opus encoder/decoder

package gopus

// Application modes
const (
	// ApplicationVoIP is best for most VoIP/videoconference applications
	// where listening quality and intelligibility matter most
	ApplicationVoIP = 2048

	// ApplicationAudio is best for broadcast/high-fidelity applications
	// where decoded audio should be close as possible to input
	ApplicationAudio = 2049

	// ApplicationRestrictedLowdelay configures minimum possible coding delay
	// Voice-optimized modes cannot be used
	ApplicationRestrictedLowdelay = 2051
)

// Bandwidth settings
const (
	AutoBandwidth          = -1000
	BitrateMax             = -1

	BandwidthNarrowband    = 1101 // 4 kHz passband
	BandwidthMediumband    = 1102 // 6 kHz passband
	BandwidthWideband      = 1103 // 8 kHz passband
	BandwidthSuperwideband = 1104 // 12 kHz passband
	BandwidthFullband      = 1105 // 20 kHz passband
)

// Signal types
const (
	SignalAuto   = -1000
	SignalVoice  = 3001
	SignalMusic  = 3002
)

// Frame sizes in milliseconds
const (
	FramesizeArg     = 5000 // Select frame size from the argument (default)
	Framesize2_5Ms   = 5001 // 2.5 ms frames
	Framesize5Ms     = 5002 // 5 ms frames
	Framesize10Ms    = 5003 // 10 ms frames
	Framesize20Ms    = 5004 // 20 ms frames
	Framesize40Ms    = 5005 // 40 ms frames
	Framesize60Ms    = 5006 // 60 ms frames
	Framesize80Ms    = 5007 // 80 ms frames
	Framesize100Ms   = 5008 // 100 ms frames
	Framesize120Ms   = 5009 // 120 ms frames
)

// Channel count
const (
	ChannelsMono   = 1
	ChannelsStereo = 2
)

// Sampling rates supported by opus
const (
	SampleRate8000  = 8000
	SampleRate12000 = 12000
	SampleRate16000 = 16000
	SampleRate24000 = 24000
	SampleRate48000 = 48000
)

// Maximum frame sizes
const (
	MaxFrameSizeMs    = 120 // Maximum frame size in milliseconds
	MaxFrameSize48kHz = 5760 // Maximum samples at 48kHz
	MaxFrameSizeSamples = 5760
)

// Maximum packet sizes
const (
	MaxPacketSize    = 1275 // Maximum packet size for a single frame
	MaxPayloadSize   = 1275
)

// CTL request numbers (internal use)
const (
	setApplicationRequest         = 4000
	getApplicationRequest         = 4001
	setBitrateRequest             = 4002
	getBitrateRequest             = 4003
	setMaxBandwidthRequest        = 4004
	getMaxBandwidthRequest        = 4005
	setVBRRequest                 = 4006
	getVBRRequest                 = 4007
	setBandwidthRequest           = 4008
	getBandwidthRequest           = 4009
	setComplexityRequest          = 4010
	getComplexityRequest          = 4011
	setInbandFECRequest           = 4012
	getInbandFECRequest           = 4013
	setPacketLossPercRequest      = 4014
	getPacketLossPercRequest      = 4015
	setDTXRequest                 = 4016
	getDTXRequest                 = 4017
	setVBRConstraintRequest       = 4020
	getVBRConstraintRequest       = 4021
	setForceChannelsRequest       = 4022
	getForceChannelsRequest       = 4023
	setSignalRequest              = 4024
	getSignalRequest              = 4025
	getLookaheadRequest           = 4027
	resetStateRequest             = 4028
	getSampleRateRequest          = 4029
	getFinalRangeRequest          = 4031
	getPitchRequest               = 4033
	setGainRequest                = 4034
	getGainRequest                = 4045
	setLSBDepthRequest            = 4036
	getLSBDepthRequest            = 4037
	getLastPacketDurationRequest  = 4039
	setExpertFrameDurationRequest = 4040
	getExpertFrameDurationRequest = 4041
	setPredictionDisabledRequest  = 4042
	getPredictionDisabledRequest  = 4043
	setPhaseInversionDisabledRequest = 4046
	getPhaseInversionDisabledRequest = 4047
	getInDTXRequest               = 4049
)

// Mode constants for internal use
const (
	ModeSilkOnly   = 1000
	ModeHybrid     = 1001
	ModeCeltOnly   = 1002
)

// Valid sample rates for opus
var ValidSampleRates = []int{8000, 12000, 16000, 24000, 48000}

// IsValidSampleRate checks if a sample rate is supported by opus
func IsValidSampleRate(rate int) bool {
	for _, r := range ValidSampleRates {
		if r == rate {
			return true
		}
	}
	return false
}

// IsValidChannels checks if channel count is supported
func IsValidChannels(channels int) bool {
	return channels == 1 || channels == 2
}

// FrameSizeFromArg converts frame size argument to samples
func FrameSizeFromArg(arg int, sampleRate int) int {
	switch arg {
	case Framesize2_5Ms:
		return sampleRate / 400
	case Framesize5Ms:
		return sampleRate / 200
	case Framesize10Ms:
		return sampleRate / 100
	case Framesize20Ms:
		return sampleRate / 50
	case Framesize40Ms:
		return sampleRate / 25
	case Framesize60Ms:
		return sampleRate * 3 / 50
	case Framesize80Ms:
		return sampleRate * 4 / 50
	case Framesize100Ms:
		return sampleRate * 5 / 50
	case Framesize120Ms:
		return sampleRate * 6 / 50
	default:
		return 0
	}
}

// BandwidthToString returns string representation of bandwidth constant
func BandwidthToString(bw int) string {
	switch bw {
	case BandwidthNarrowband:
		return "narrowband (4kHz)"
	case BandwidthMediumband:
		return "mediumband (6kHz)"
	case BandwidthWideband:
		return "wideband (8kHz)"
	case BandwidthSuperwideband:
		return "superwideband (12kHz)"
	case BandwidthFullband:
		return "fullband (20kHz)"
	case AutoBandwidth:
		return "auto"
	default:
		return "unknown"
	}
}

// ApplicationToString returns string representation of application constant
func ApplicationToString(app int) string {
	switch app {
	case ApplicationVoIP:
		return "VoIP"
	case ApplicationAudio:
		return "audio"
	case ApplicationRestrictedLowdelay:
		return "restricted lowdelay"
	default:
		return "unknown"
	}
}

// BandwidthString returns short string representation of bandwidth constant
func BandwidthString(bw int) string {
	switch bw {
	case BandwidthNarrowband:
		return "narrowband"
	case BandwidthMediumband:
		return "mediumband"
	case BandwidthWideband:
		return "wideband"
	case BandwidthSuperwideband:
		return "superwideband"
	case BandwidthFullband:
		return "fullband"
	default:
		return "unknown"
	}
}

// ParseFrameSizeMs converts frame size in samples to milliseconds
func ParseFrameSizeMs(samples, sampleRate int) int {
	// Check for exact valid frame sizes (with tolerance for floating point)
	// Valid Opus frame sizes: 2.5, 5, 10, 20, 40, 60, 80, 100, 120 ms
	// At 48000 Hz: 120, 240, 480, 960, 1920, 2880, 3840, 4800, 5760 samples

	// Use a stricter check - exact match for expected values
	switch samples {
	case sampleRate / 400: // 2.5ms
		return 2
	case sampleRate / 200: // 5ms
		return 5
	case sampleRate / 100: // 10ms
		return 10
	case sampleRate / 50: // 20ms
		return 20
	case sampleRate / 25: // 40ms
		return 40
	case sampleRate * 3 / 50: // 60ms = 2880 at 48kHz
		return 60
	case sampleRate * 4 / 50: // 80ms
		return 80
	case sampleRate * 5 / 50: // 100ms
		return 100
	case sampleRate * 6 / 50: // 120ms
		return 120
	default:
		return 0 // Invalid
	}
}
