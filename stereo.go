// Copyright (c) 2026
// Pure Go Opus Implementation
// Stereo processing (Mid-Side, Intensity Stereo)

package gopus

import "math"

// Helper functions for stereo processing
func sqrt32(x float32) float32 {
	return float32(math.Sqrt(float64(x)))
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// StereoMode represents stereo encoding mode
type StereoMode int

const (
	StereoModeLR       StereoMode = iota // Left-Right (separate)
	StereoModeMS                         // Mid-Side
	StereoModeIntensity                  // Intensity stereo
)

// StereoProcessor handles stereo encoding/decoding
type StereoProcessor struct {
	Mode          StereoMode
	IntensityScale float32
	MSWeight      float32
}

// NewStereoProcessor creates a new stereo processor
func NewStereoProcessor() *StereoProcessor {
	return &StereoProcessor{
		Mode:           StereoModeMS,
		IntensityScale: 1.0,
		MSWeight:       1.0,
	}
}

// EncodeMS encodes stereo signal to Mid-Side
// Input: interleaved LR samples
// Output: interleaved MS samples (M = (L+R)/2, S = (L-R)/2)
func (sp *StereoProcessor) EncodeMS(input []float32) {
	if len(input)%2 != 0 {
		return
	}
	
	for i := 0; i < len(input); i += 2 {
		l := input[i]
		r := input[i+1]
		
		// Mid = (L + R) / 2
		mid := (l + r) * 0.5 * sp.MSWeight
		// Side = (L - R) / 2
		side := (l - r) * 0.5 * sp.MSWeight
		
		input[i] = mid
		input[i+1] = side
	}
}

// DecodeMS decodes Mid-Side to stereo
// Input: interleaved MS samples
// Output: interleaved LR samples (L = M + S, R = M - S)
func (sp *StereoProcessor) DecodeMS(input []float32) {
	if len(input)%2 != 0 {
		return
	}
	
	for i := 0; i < len(input); i += 2 {
		mid := input[i]
		side := input[i+1]
		
		// L = M + S
		l := mid + side
		// R = M - S
		r := mid - side
		
		input[i] = l
		input[i+1] = r
	}
}

// EncodeIntensity encodes stereo using intensity stereo
// Only encodes the dominant channel and a scale factor
func (sp *StereoProcessor) EncodeIntensity(input []float32) (dominant []float32, scale float32) {
	if len(input)%2 != 0 {
		return input, 1.0
	}
	
	// Calculate energy in each channel
	var energyL, energyR float32
	for i := 0; i < len(input); i += 2 {
		energyL += input[i] * input[i]
		energyR += input[i+1] * input[i+1]
	}
	
	// Use channel with more energy as dominant
	if energyL >= energyR {
		// Left is dominant
		dominant = make([]float32, len(input)/2)
		for i := 0; i < len(input); i += 2 {
			dominant[i/2] = input[i]
		}
		if energyL > 0 {
			scale = sqrt32(energyR / energyL)
		}
	} else {
		// Right is dominant
		dominant = make([]float32, len(input)/2)
		for i := 0; i < len(input); i += 2 {
			dominant[i/2] = input[i+1]
		}
		if energyR > 0 {
			scale = sqrt32(energyL / energyR)
		}
	}
	
	return dominant, scale * sp.IntensityScale
}

// DecodeIntensity decodes intensity stereo
func (sp *StereoProcessor) DecodeIntensity(dominant []float32, scale float32, useLeft bool) []float32 {
	output := make([]float32, len(dominant)*2)
	
	for i := 0; i < len(dominant); i++ {
		if useLeft {
			output[i*2] = dominant[i]
			output[i*2+1] = dominant[i] * scale
		} else {
			output[i*2] = dominant[i] * scale
			output[i*2+1] = dominant[i]
		}
	}
	
	return output
}

// IsPseudoStereo checks if signal is pseudo-stereo (nearly mono)
func (sp *StereoProcessor) IsPseudoStereo(input []float32) bool {
	if len(input)%2 != 0 {
		return false
	}
	
	// Check if L and R are nearly identical
	var diffEnergy, totalEnergy float32
	
	for i := 0; i < len(input); i += 2 {
		l := input[i]
		r := input[i+1]
		diff := l - r
		
		diffEnergy += diff * diff
		totalEnergy += l*l + r*r
	}
	
	if totalEnergy > 0 {
		// If difference is very small relative to total energy, it's pseudo-stereo
		return diffEnergy/totalEnergy < 0.01
	}
	
	return false
}

// ApplyStereoWidth adjusts stereo width
// width = 0: mono, width = 1: original, width > 1: expanded
func (sp *StereoProcessor) ApplyStereoWidth(input []float32, width float32) {
	if len(input)%2 != 0 {
		return
	}
	
	// Calculate current width
	currentWidth := CalculateStereoWidth(input)
	
	// If width > 1 and current width is very small (mono), create artificial stereo
	if width > 1.0 && currentWidth < 0.1 {
		// Create artificial stereo from mono signal
		// Use alternating inversion to create decorrelated channels
		for i := 0; i < len(input); i += 4 {
			l1 := input[i]
			l2 := float32(0)
			if i+2 < len(input) {
				l2 = input[i+2]
			}
			// Create stereo by inverting alternate samples
			// This creates decorrelation between L and R
			s := (width - 1.0) * 1.2
			input[i] = l1 * (1.0 + s)
			input[i+1] = l1 * (1.0 - s)
			if i+2 < len(input) {
				input[i+2] = l2 * (1.0 - s)
				if i+3 < len(input) {
					input[i+3] = l2 * (1.0 + s)
				}
			}
		}
		return
	}
	
	// Deinterleave to process
	left, right := Deinterleave(input)
	
	// Calculate mid (mono) component
	mono := make([]float32, len(left))
	for i := range left {
		mono[i] = (left[i] + right[i]) * 0.5
	}
	
	// Calculate side (stereo difference) component
	side := make([]float32, len(left))
	for i := range left {
		side[i] = (left[i] - right[i]) * 0.5
	}
	
	// Reconstruct with adjusted width
	for i := 0; i < len(input)/2; i++ {
		// New left = mono + width * side
		// New right = mono - width * side
		input[i*2] = mono[i] + width*side[i]
		input[i*2+1] = mono[i] - width*side[i]
	}
}

// StereoParameter represents stereo encoding parameters
type StereoParameter struct {
	Mode          StereoMode
	MSEnergyRatio float32  // Energy ratio in MS encoding
	IntensityScale float32 // Scale factor for intensity stereo
	UseLeft       bool     // Which channel is dominant for intensity stereo
}

// EncodeStereoParameters encodes stereo parameters
func EncodeStereoParameters(params StereoParameter) []byte {
	data := make([]byte, 4)
	
	// Mode (2 bits)
	data[0] = byte(params.Mode) & 0x03
	
	// MS energy ratio (6 bits, 0-63 mapped to 0.0-1.0)
	msQuant := uint8(params.MSEnergyRatio * 63)
	data[0] |= (msQuant & 0x3F) << 2
	
	// Intensity scale (8 bits, 0-255 mapped to 0.0-2.0)
	intensityQuant := uint8(params.IntensityScale * 127.5)
	data[1] = intensityQuant
	
	// UseLeft flag
	if params.UseLeft {
		data[2] = 1
	}
	
	return data
}

// DecodeStereoParameters decodes stereo parameters
func DecodeStereoParameters(data []byte) StereoParameter {
	if len(data) < 4 {
		return StereoParameter{Mode: StereoModeMS}
	}
	
	params := StereoParameter{}
	
	// Mode
	params.Mode = StereoMode(data[0] & 0x03)
	
	// MS energy ratio
	msQuant := (data[0] >> 2) & 0x3F
	params.MSEnergyRatio = float32(msQuant) / 63.0
	
	// Intensity scale
	params.IntensityScale = float32(data[1]) / 127.5
	
	// UseLeft
	params.UseLeft = data[2] != 0
	
	return params
}

// Interleave interleaves left and right channels
func Interleave(left, right []float32) []float32 {
	if len(left) != len(right) {
		return nil
	}
	
	output := make([]float32, len(left)*2)
	for i := 0; i < len(left); i++ {
		output[i*2] = left[i]
		output[i*2+1] = right[i]
	}
	
	return output
}

// Deinterleave deinterleaves stereo signal into left and right channels
func Deinterleave(input []float32) (left, right []float32) {
	if len(input)%2 != 0 {
		return nil, nil
	}
	
	left = make([]float32, len(input)/2)
	right = make([]float32, len(input)/2)
	
	for i := 0; i < len(input); i += 2 {
		left[i/2] = input[i]
		right[i/2] = input[i+1]
	}
	
	return left, right
}

// DownmixStereo downmixes stereo to mono
func DownmixStereo(input []float32) []float32 {
	if len(input)%2 != 0 {
		return nil
	}
	
	mono := make([]float32, len(input)/2)
	for i := 0; i < len(input); i += 2 {
		mono[i/2] = (input[i] + input[i+1]) * 0.5
	}
	
	return mono
}

// UpmixMono upmixes mono to stereo
func UpmixMono(input []float32) []float32 {
	stereo := make([]float32, len(input)*2)
	for i, v := range input {
		stereo[i*2] = v
		stereo[i*2+1] = v
	}
	
	return stereo
}

// CalculateStereoWidth calculates stereo width (0 = mono, 1 = full stereo)
func CalculateStereoWidth(input []float32) float32 {
	if len(input)%2 != 0 {
		return 0
	}
	
	var energyL, energyR float32
	
	for i := 0; i < len(input); i += 2 {
		l := input[i]
		r := input[i+1]
		
		energyL += l * l
		energyR += r * r
	}
	
	if energyL == 0 && energyR == 0 {
		return 0
	}
	
	// Calculate energy difference
	energyDiff := abs32(energyL-energyR) / (energyL + energyR)
	
	// Calculate correlation between L and R
	var correlation float32
	for i := 0; i < len(input); i += 2 {
		correlation += input[i] * input[i+1]
	}
	
	// Correlation coefficient
	denom := sqrt32(energyL * energyR)
	if denom > 0 {
		corr := correlation / denom
		// Map correlation to width
		// corr=1 (identical signals) -> width=0 (mono)
		// corr=-1 (opposite signals) -> width=1 (full stereo)
		width := (1.0 - corr) * 0.5
		
		// If energies are very different, reduce width (not true stereo)
		if energyDiff > 0.5 {
			width *= 0.5
		}
		
		if width > 1.0 {
			width = 1.0
		}
		if width < 0 {
			width = 0
		}
		return width
	}
	
	return 0
}

// AdaptiveStereoSwitching adaptively switches between stereo modes
func AdaptiveStereoSwitching(input []float32, targetBits int) StereoMode {
	width := CalculateStereoWidth(input)
	
	// Determine best mode based on stereo width and bitrate
	if width < 0.1 {
		// Nearly mono - use simple LR mode (will effectively be mono)
		return StereoModeLR
	}
	
	// For stereo signals
	if width > 0.5 {
		if targetBits < 32000 {
			// Wide stereo at low bitrate - use intensity stereo
			return StereoModeIntensity
		}
	}
	
	// Default to MS for good balance at medium/high bitrates
	return StereoModeMS
}

// StereoMasking computes stereo masking threshold
func StereoMasking(mid, side []float32) []float32 {
	if len(mid) != len(side) {
		return nil
	}
	
	mask := make([]float32, len(mid))
	
	for i := range mid {
		// Side can be masked by mid
		threshold := abs32(mid[i]) * 0.1
		if threshold < 0.001 {
			threshold = 0.001
		}
		mask[i] = threshold
	}
	
	return mask
}

// ApplyPhaseInversion applies phase inversion for improved mono downmix
func ApplyPhaseInversion(left, right []float32, invertPhase bool) {
	if !invertPhase {
		return
	}
	
	// Invert phase of one channel before processing
	for i := range right {
		right[i] = -right[i]
	}
}
