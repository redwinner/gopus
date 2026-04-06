// Copyright (c) 2026
// Pure Go Opus Implementation
// Mode switching logic for SILK/CELT/Hybrid

package gopus

import (
	"errors"
)

// ModeType represents the encoding mode (using constants from const.go)
type ModeType = int

// ModeThresholds contains mode switching thresholds
type ModeThresholds struct {
	// Voice/Music thresholds for mode switching
	MonoVoiceThreshold  int
	StereoVoiceThreshold int
	MonoMusicThreshold  int
	StereoMusicThreshold int
	
	// Bandwidth thresholds
	BandwidthThresholds []BandwidthThreshold
}

// BandwidthThreshold defines threshold for a bandwidth level
type BandwidthThreshold struct {
	Bandwidth    int
	VoiceBitrate int
	MusicBitrate int
}

// DefaultModeThresholds returns default mode thresholds
func DefaultModeThresholds() ModeThresholds {
	return ModeThresholds{
		MonoVoiceThreshold:   25000,
		StereoVoiceThreshold: 35000,
		MonoMusicThreshold:   28000,
		StereoMusicThreshold: 40000,
		BandwidthThresholds: []BandwidthThreshold{
			{BandwidthNarrowband, 6000, 8000},
			{BandwidthMediumband, 8000, 12000},
			{BandwidthWideband, 10000, 16000},
			{BandwidthSuperwideband, 16000, 24000},
			{BandwidthFullband, 20000, 32000},
		},
	}
}

// ModeSelector handles mode selection logic
type ModeSelector struct {
	SampleRate    int
	Channels      int
	Application   int
	Complexity    int
	BitRate       int
	SignalType    int
	
	CurrentMode   ModeType
	CurrentBW     int
	Thresholds    ModeThresholds
	
	// Statistics
	VoiceActivity float32
	MusicProb     float32
	SpeechProb    float32
}

// NewModeSelector creates a new mode selector
func NewModeSelector(sampleRate, channels, application int) *ModeSelector {
	return &ModeSelector{
		SampleRate:  sampleRate,
		Channels:    channels,
		Application: application,
		Complexity:  5,
		BitRate:     AutoBandwidth,
		SignalType:  SignalAuto,
		CurrentMode: ModeHybrid,
		CurrentBW:   BandwidthFullband,
		Thresholds:  DefaultModeThresholds(),
	}
}

// SelectMode selects the best encoding mode based on current parameters
func (ms *ModeSelector) SelectMode() ModeType {
	// Force mode based on application
	switch ms.Application {
	case ApplicationRestrictedLowdelay:
		// Force CELT for low delay
		ms.CurrentMode = ModeCeltOnly
		return ModeCeltOnly
	}
	
	// Determine based on bitrate and signal type
	effectiveBitrate := ms.BitRate
	if effectiveBitrate == AutoBandwidth {
		// Use default based on sample rate and channels
		effectiveBitrate = ms.getDefaultBitrate()
	}
	
	// Mode selection logic
	switch ms.SignalType {
	case SignalVoice:
		ms.CurrentMode = ms.selectModeForVoice(effectiveBitrate)
	case SignalMusic:
		ms.CurrentMode = ms.selectModeForMusic(effectiveBitrate)
	default:
		// Auto-detect based on bitrate
		ms.CurrentMode = ms.selectModeAuto(effectiveBitrate)
	}
	
	return ms.CurrentMode
}

// selectModeForVoice selects mode for voice signals
func (ms *ModeSelector) selectModeForVoice(bitrate int) ModeType {
	threshold := ms.Thresholds.MonoVoiceThreshold
	if ms.Channels == 2 {
		threshold = ms.Thresholds.StereoVoiceThreshold
	}
	
	if bitrate < threshold/2 {
		// Very low bitrate - use SILK only
		return ModeSilkOnly
	} else if bitrate < threshold*2 {
		// Medium bitrate - use hybrid
		return ModeHybrid
	}
	// High bitrate - can use CELT for better quality
	return ModeCeltOnly
}

// selectModeForMusic selects mode for music signals
func (ms *ModeSelector) selectModeForMusic(bitrate int) ModeType {
	threshold := ms.Thresholds.MonoMusicThreshold
	if ms.Channels == 2 {
		threshold = ms.Thresholds.StereoMusicThreshold
	}
	
	if bitrate < threshold {
		// Low bitrate for music - try hybrid
		return ModeHybrid
	}
	// Music at medium/high bitrate - use CELT
	return ModeCeltOnly
}

// selectModeAuto auto-selects mode based on bitrate
func (ms *ModeSelector) selectModeAuto(bitrate int) ModeType {
	// Simple heuristic: low bitrate = SILK, medium = Hybrid, high = CELT
	if bitrate < 20000 {
		return ModeSilkOnly
	} else if bitrate < 40000 {
		return ModeHybrid
	}
	return ModeCeltOnly
}

// SelectBandwidth selects appropriate bandwidth based on bitrate and mode
func (ms *ModeSelector) SelectBandwidth() int {
	if ms.BitRate == AutoBandwidth {
		ms.CurrentBW = ms.getDefaultBandwidth()
		return ms.CurrentBW
	}
	
	// Find appropriate bandwidth from thresholds
	selectedBW := BandwidthNarrowband
	for _, thresh := range ms.Thresholds.BandwidthThresholds {
		var threshold int
		if ms.SignalType == SignalVoice {
			threshold = thresh.VoiceBitrate
		} else {
			threshold = thresh.MusicBitrate
		}
		
		if ms.BitRate >= threshold {
			selectedBW = thresh.Bandwidth
		}
	}
	
	// Limit by sample rate
	maxBW := bandwidthFromSampleRate(ms.SampleRate)
	if selectedBW > maxBW {
		selectedBW = maxBW
	}
	
	ms.CurrentBW = selectedBW
	return selectedBW
}

// bandwidthFromSampleRate returns maximum bandwidth supported by sample rate
func bandwidthFromSampleRate(sampleRate int) int {
	switch {
	case sampleRate >= 48000:
		return BandwidthFullband
	case sampleRate >= 24000:
		return BandwidthSuperwideband
	case sampleRate >= 16000:
		return BandwidthWideband
	case sampleRate >= 12000:
		return BandwidthMediumband
	default:
		return BandwidthNarrowband
	}
}

// getDefaultBitrate returns default bitrate for current configuration
func (ms *ModeSelector) getDefaultBitrate() int {
	baseRate := 20000
	if ms.Channels == 2 {
		baseRate = 40000
	}
	
	// Adjust for bandwidth
	switch ms.CurrentBW {
	case BandwidthNarrowband:
		baseRate = baseRate * 2 / 5
	case BandwidthMediumband:
		baseRate = baseRate * 3 / 5
	case BandwidthWideband:
		baseRate = baseRate * 4 / 5
	case BandwidthSuperwideband:
		baseRate = baseRate * 9 / 10
	}
	
	return baseRate
}

// getDefaultBandwidth returns default bandwidth for sample rate
func (ms *ModeSelector) getDefaultBandwidth() int {
	return bandwidthFromSampleRate(ms.SampleRate)
}

// UpdateSignalType updates signal type detection
func (ms *ModeSelector) UpdateSignalType(activity float32) {
	ms.VoiceActivity = activity
	
	if ms.SignalType == SignalAuto {
		// Auto-detect based on activity
		if activity > 0.7 {
			// High activity - likely speech
			ms.SpeechProb = activity
			ms.MusicProb = 1.0 - activity
		} else if activity < 0.3 {
			// Low activity - likely music or noise
			ms.MusicProb = 1.0 - activity
			ms.SpeechProb = activity
		}
	}
}

// GetFrameSize returns appropriate frame size for current mode
func (ms *ModeSelector) GetFrameSize() int {
	// Frame size depends on mode and application
	switch ms.CurrentMode {
	case ModeSilkOnly:
		// SILK prefers 20ms frames
		return ms.SampleRate / 50
	case ModeHybrid:
		// Hybrid uses 20ms or 40ms
		if ms.BitRate > 40000 {
			return ms.SampleRate / 25 // 40ms
		}
		return ms.SampleRate / 50 // 20ms
	case ModeCeltOnly:
		// CELT can use various frame sizes
		return ms.SampleRate / 50 // Default 20ms
	}
	return ms.SampleRate / 50
}

// GetModeName returns string name of mode
func (ms *ModeSelector) GetModeName() string {
	switch ms.CurrentMode {
	case ModeSilkOnly:
		return "SILK"
	case ModeCeltOnly:
		return "CELT"
	case ModeHybrid:
		return "Hybrid"
	}
	return "Unknown"
}

// RateController manages bitrate control
type RateController struct {
	TargetBitrate   int
	CurrentBitrate  int
	BufferFullness  float32
	MaxBuffer       int
	FrameCount      int
}

// NewRateController creates a new rate controller
func NewRateController(targetBitrate int) *RateController {
	return &RateController{
		TargetBitrate:  targetBitrate,
		CurrentBitrate: targetBitrate,
		BufferFullness: 0,
		MaxBuffer:      targetBitrate * 5 / 100, // 5 frames worth
		FrameCount:     0,
	}
}

// Update updates rate control after encoding
func (rc *RateController) Update(bytesEncoded int) {
	rc.FrameCount++
	bitsEncoded := bytesEncoded * 8
	
	// Update buffer fullness
	targetBitsPerFrame := rc.TargetBitrate / 50 // Assume 20ms frames
	rc.BufferFullness += float32(bitsEncoded - targetBitsPerFrame)
	
	// Limit buffer
	if rc.BufferFullness > float32(rc.MaxBuffer) {
		rc.BufferFullness = float32(rc.MaxBuffer)
	}
	if rc.BufferFullness < -float32(rc.MaxBuffer) {
		rc.BufferFullness = -float32(rc.MaxBuffer)
	}
	
	// Adjust current bitrate based on buffer
	if rc.BufferFullness > float32(rc.MaxBuffer)/2 {
		// Buffer too full, reduce bitrate
		rc.CurrentBitrate = rc.TargetBitrate * 9 / 10
	} else if rc.BufferFullness < -float32(rc.MaxBuffer)/2 {
		// Buffer empty, can increase bitrate
		rc.CurrentBitrate = rc.TargetBitrate * 11 / 10
	} else {
		rc.CurrentBitrate = rc.TargetBitrate
	}
}

// GetAvailableBits returns available bits for next frame
func (rc *RateController) GetAvailableBits() int {
	// Base on current bitrate and buffer state
	baseBits := rc.CurrentBitrate / 50 // 20ms frames
	
	// Adjust for buffer state
	bufferAdjustment := int(rc.BufferFullness / 10)
	
	return baseBits - bufferAdjustment
}

// FrameSizeManager manages frame sizes
type FrameSizeManager struct {
	SampleRate     int
	MinFrameSize   int
	MaxFrameSize   int
	CurrentFrameMs int
	AvailableSizes []int
}

// NewFrameSizeManager creates frame size manager
func NewFrameSizeManager(sampleRate int) *FrameSizeManager {
	fsm := &FrameSizeManager{
		SampleRate:     sampleRate,
		MinFrameSize:   sampleRate / 400, // 2.5ms
		MaxFrameSize:   sampleRate * 3 / 50, // 60ms
		CurrentFrameMs: 20,
		AvailableSizes: []int{5, 10, 20, 40, 60},
	}
	return fsm
}

// GetFrameSizeSamples returns frame size in samples
func (fsm *FrameSizeManager) GetFrameSizeSamples() int {
	return fsm.SampleRate * fsm.CurrentFrameMs / 1000
}

// SetFrameSizeMs sets frame size in milliseconds
func (fsm *FrameSizeManager) SetFrameSizeMs(ms int) error {
	// Validate
	valid := false
	for _, size := range fsm.AvailableSizes {
		if size == ms {
			valid = true
			break
		}
	}
	if !valid {
		return errors.New("invalid frame size")
	}
	
	fsm.CurrentFrameMs = ms
	return nil
}

// GetOptimalFrameSize returns optimal frame size for given conditions
func (fsm *FrameSizeManager) GetOptimalFrameSize(bitrate int, complexity int) int {
	// Smaller frames for lower latency (higher complexity)
	// Larger frames for higher efficiency (lower bitrate)
	
	if complexity >= 8 {
		// Low latency mode - prefer smaller frames
		if bitrate > 40000 {
			return 10
		}
		return 20
	}
	
	if bitrate < 20000 {
		// Low bitrate - larger frames for efficiency
		return 40
	}
	
	// Default
	return 20
}

// EncodeModeInfo encodes mode information to TOC byte
func EncodeModeInfo(mode ModeType, bandwidth int, channels int, frameSizeMs int) byte {
	var toc byte
	
	// Mode bit (bit 7)
	switch mode {
	case ModeCeltOnly:
		toc = 0x80
	case ModeHybrid:
		toc = 0x00 // Will be determined by bandwidth
	case ModeSilkOnly:
		toc = 0x00
	}
	
	// Bandwidth bits (bits 4-6)
	var bwBits byte
	switch bandwidth {
	case BandwidthNarrowband:
		bwBits = 0x00
	case BandwidthMediumband:
		bwBits = 0x10
	case BandwidthWideband:
		bwBits = 0x20
	case BandwidthSuperwideband:
		bwBits = 0x30
	case BandwidthFullband:
		bwBits = 0x30
	}
	toc |= bwBits
	
	// Frame size bits (bits 3-4)
	var fsBits byte
	switch frameSizeMs {
	case 5, 10:
		fsBits = 0x00
	case 20:
		fsBits = 0x08
	case 40:
		fsBits = 0x10
	case 60:
		fsBits = 0x18
	}
	toc |= fsBits
	
	// Stereo bit (bit 2)
	if channels == 2 {
		toc |= 0x04
	}
	
	return toc
}

// DecodeModeInfo decodes TOC byte to mode information
func DecodeModeInfo(toc byte) (mode ModeType, bandwidth int, channels int, frameSizeMs int) {
	// Mode from bit 7
	if toc&0x80 != 0 {
		mode = ModeCeltOnly
	} else if toc&0x60 == 0x60 {
		mode = ModeSilkOnly
	} else {
		mode = ModeHybrid
	}
	
	// Bandwidth from bits 4-6
	bwBits := (toc >> 4) & 0x07
	switch bwBits {
	case 0:
		bandwidth = BandwidthNarrowband
	case 1:
		bandwidth = BandwidthMediumband
	case 2:
		bandwidth = BandwidthWideband
	case 3:
		bandwidth = BandwidthSuperwideband
	default:
		bandwidth = BandwidthFullband
	}
	
	// Frame size from bits 3-4
	fsBits := (toc >> 3) & 0x03
	switch fsBits {
	case 0:
		frameSizeMs = 10
	case 1:
		frameSizeMs = 20
	case 2:
		frameSizeMs = 40
	case 3:
		frameSizeMs = 60
	}
	
	// Channels from bit 2
	if toc&0x04 != 0 {
		channels = 2
	} else {
		channels = 1
	}
	
	return
}

// GetModeBitrateRange returns recommended bitrate range for a mode
func GetModeBitrateRange(mode ModeType, channels int) (min, max int) {
	baseMin := 6000
	baseMax := 510000
	
	if channels == 2 {
		baseMin *= 2
		baseMax *= 2
	}
	
	switch mode {
	case ModeSilkOnly:
		return baseMin, baseMax / 4
	case ModeHybrid:
		return baseMax / 8, baseMax / 2
	case ModeCeltOnly:
		return baseMax / 16, baseMax
	}
	
	return baseMin, baseMax
}

// ComplexToFloat converts complexity (0-10) to various internal parameters
func ComplexToFloat(complexity int) (lpcOrder int, pitchEstLoops int, quantizerSteps int) {
	// LPC order increases with complexity
	lpcOrder = 8 + complexity/2
	if lpcOrder > 16 {
		lpcOrder = 16
	}
	
	// Pitch estimation loops
	pitchEstLoops = 1 + complexity/3
	
	// Quantizer steps
	quantizerSteps = 2 + complexity
	
	return
}
