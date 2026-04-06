// Copyright (c) 2026
// Pure Go Opus Implementation
// Stereo processing tests

package gopus

import (
	"math"
	"testing"
)

// absFloat32 returns the absolute value of a float32
func absFloat32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func TestNewStereoProcessor(t *testing.T) {
	sp := NewStereoProcessor()
	if sp == nil {
		t.Fatal("Failed to create stereo processor")
	}
	if sp.Mode != StereoModeMS {
		t.Error("Default mode should be MS")
	}
}

func TestEncodeDecodeMS(t *testing.T) {
	sp := NewStereoProcessor()
	
	// Create stereo signal
	input := []float32{1.0, 2.0, 3.0, 4.0, 5.0, 6.0}
	original := make([]float32, len(input))
	copy(original, input)
	
	// Encode to MS
	sp.EncodeMS(input)
	
	// Verify MS encoding: M = (L+R)/2, S = (L-R)/2
	expectedM := (original[0] + original[1]) * 0.5
	expectedS := (original[0] - original[1]) * 0.5
	
	if input[0] != expectedM {
		t.Errorf("Mid[0] = %f, expected %f", input[0], expectedM)
	}
	if input[1] != expectedS {
		t.Errorf("Side[0] = %f, expected %f", input[1], expectedS)
	}
	
	// Decode back to LR
	sp.DecodeMS(input)
	
	// Should get original back
	for i := range input {
		if absFloat32(input[i]-original[i]) > 0.0001 {
			t.Errorf("Sample %d: got %f, expected %f", i, input[i], original[i])
		}
	}
}

func TestInterleaveDeinterleave(t *testing.T) {
	left := []float32{1.0, 2.0, 3.0, 4.0}
	right := []float32{5.0, 6.0, 7.0, 8.0}
	
	// Interleave
	interleaved := Interleave(left, right)
	
	expectedLen := len(left) * 2
	if len(interleaved) != expectedLen {
		t.Errorf("Interleaved length %d, expected %d", len(interleaved), expectedLen)
	}
	
	// Check interleaving
	for i := 0; i < len(left); i++ {
		if interleaved[i*2] != left[i] {
			t.Errorf("Left[%d]: got %f, expected %f", i, interleaved[i*2], left[i])
		}
		if interleaved[i*2+1] != right[i] {
			t.Errorf("Right[%d]: got %f, expected %f", i, interleaved[i*2+1], right[i])
		}
	}
	
	// Deinterleave
	outLeft, outRight := Deinterleave(interleaved)
	
	for i := range left {
		if outLeft[i] != left[i] {
			t.Errorf("Deinterleaved left[%d]: got %f, expected %f", i, outLeft[i], left[i])
		}
		if outRight[i] != right[i] {
			t.Errorf("Deinterleaved right[%d]: got %f, expected %f", i, outRight[i], right[i])
		}
	}
}

func TestDownmixUpmix(t *testing.T) {
	stereo := []float32{1.0, 2.0, 3.0, 4.0, 5.0, 6.0}
	
	// Downmix
	mono := DownmixStereo(stereo)
	
	expectedLen := len(stereo) / 2
	if len(mono) != expectedLen {
		t.Errorf("Mono length %d, expected %d", len(mono), expectedLen)
	}
	
	// Check downmix: (L+R)/2
	for i := 0; i < len(mono); i++ {
		expected := (stereo[i*2] + stereo[i*2+1]) * 0.5
		if mono[i] != expected {
			t.Errorf("Mono[%d] = %f, expected %f", i, mono[i], expected)
		}
	}
	
	// Upmix
	upmixed := UpmixMono(mono)
	
	expectedUpmixLen := len(mono) * 2
	if len(upmixed) != expectedUpmixLen {
		t.Errorf("Upmixed length %d, expected %d", len(upmixed), expectedUpmixLen)
	}
	
	// Check upmix (both channels equal)
	for i := range mono {
		if upmixed[i*2] != mono[i] {
			t.Errorf("Upmixed left[%d] = %f, expected %f", i, upmixed[i*2], mono[i])
		}
		if upmixed[i*2+1] != mono[i] {
			t.Errorf("Upmixed right[%d] = %f, expected %f", i, upmixed[i*2+1], mono[i])
		}
	}
}

func TestCalculateStereoWidth(t *testing.T) {
	// Mono signal (L = R)
	mono := []float32{1.0, 1.0, 2.0, 2.0, 3.0, 3.0}
	width := CalculateStereoWidth(mono)
	if width > 0.1 {
		t.Errorf("Mono width = %f, should be near 0", width)
	}
	
	// Full stereo (L = -R)
	stereo := []float32{1.0, -1.0, 2.0, -2.0, 3.0, -3.0}
	width = CalculateStereoWidth(stereo)
	if width < 0.9 {
		t.Errorf("Full stereo width = %f, should be near 1", width)
	}
}

func TestApplyStereoWidth(t *testing.T) {
	// Start with mono
	input := []float32{1.0, 1.0, 2.0, 2.0, 3.0, 3.0}
	
	sp := NewStereoProcessor()
	
	// Expand to full stereo
	sp.ApplyStereoWidth(input, 2.0)
	
	// Check that width increased
	width := CalculateStereoWidth(input)
	if width < 0.5 {
		t.Errorf("Width after expansion = %f, should be larger", width)
	}
	
	// Collapse to mono
	input2 := []float32{1.0, 2.0, 3.0, 4.0, 5.0, 6.0}
	sp.ApplyStereoWidth(input2, 0.0)
	
	// Check that it's now mono
	for i := 0; i < len(input2); i += 2 {
		if absFloat32(input2[i]-input2[i+1]) > 0.001 {
			t.Errorf("Not mono at index %d: L=%f, R=%f", i, input2[i], input2[i+1])
		}
	}
}

func TestIsPseudoStereo(t *testing.T) {
	sp := NewStereoProcessor()
	
	// Mono signal
	mono := []float32{1.0, 1.0, 2.0, 2.0, 3.0, 3.0}
	if !sp.IsPseudoStereo(mono) {
		t.Error("Should detect pseudo-stereo for mono signal")
	}
	
	// True stereo
	stereo := []float32{1.0, 0.5, 2.0, 1.0, 3.0, 1.5}
	if sp.IsPseudoStereo(stereo) {
		t.Error("Should not detect pseudo-stereo for true stereo")
	}
}

func TestEncodeDecodeIntensity(t *testing.T) {
	sp := NewStereoProcessor()
	
	// Create stereo with more energy in left channel
	input := []float32{2.0, 1.0, 4.0, 2.0, 6.0, 3.0}
	
	// Encode
	dominant, scale := sp.EncodeIntensity(input)
	
	if len(dominant) != len(input)/2 {
		t.Errorf("Dominant length %d, expected %d", len(dominant), len(input)/2)
	}
	
	// Decode
	decoded := sp.DecodeIntensity(dominant, scale, true)
	
	if len(decoded) != len(input) {
		t.Errorf("Decoded length %d, expected %d", len(decoded), len(input))
	}
}

func TestStereoParameterEncoding(t *testing.T) {
	params := StereoParameter{
		Mode:           StereoModeMS,
		MSEnergyRatio:  0.5,
		IntensityScale: 1.0,
		UseLeft:        true,
	}
	
	// Encode
	data := EncodeStereoParameters(params)
	
	if len(data) != 4 {
		t.Errorf("Encoded length %d, expected 4", len(data))
	}
	
	// Decode
	decoded := DecodeStereoParameters(data)
	
	if decoded.Mode != params.Mode {
		t.Errorf("Mode: got %d, expected %d", decoded.Mode, params.Mode)
	}
	
	// Allow some tolerance for float encoding
	if absFloat32(decoded.MSEnergyRatio-params.MSEnergyRatio) > 0.05 {
		t.Errorf("MSEnergyRatio: got %f, expected %f", decoded.MSEnergyRatio, params.MSEnergyRatio)
	}
}

func TestAdaptiveStereoSwitching(t *testing.T) {
	// Mono signal at low bitrate
	mono := make([]float32, 100)
	for i := 0; i < 50; i++ {
		mono[i*2] = float32(math.Sin(float64(i) * 0.1))
		mono[i*2+1] = mono[i*2]
	}
	
	mode := AdaptiveStereoSwitching(mono, 16000)
	if mode != StereoModeLR {
		t.Errorf("Mono at low bitrate: got mode %d, expected LR", mode)
	}
	
	// Full stereo at low bitrate
	stereo := make([]float32, 100)
	for i := 0; i < 50; i++ {
		stereo[i*2] = float32(math.Sin(float64(i) * 0.1))
		stereo[i*2+1] = -stereo[i*2]
	}
	
	mode = AdaptiveStereoSwitching(stereo, 16000)
	if mode != StereoModeIntensity {
		t.Errorf("Stereo at low bitrate: got mode %d, expected Intensity", mode)
	}
	
	// Normal stereo at medium bitrate
	mode = AdaptiveStereoSwitching(stereo, 48000)
	if mode != StereoModeMS {
		t.Errorf("Stereo at medium bitrate: got mode %d, expected MS", mode)
	}
}

func TestApplyPhaseInversion(t *testing.T) {
	right := []float32{1.0, 2.0, 3.0, 4.0}
	left := []float32{1.0, 2.0, 3.0, 4.0}
	original := make([]float32, len(right))
	copy(original, right)
	
	ApplyPhaseInversion(left, right, true)
	
	// Check phase inversion
	for i := range right {
		if right[i] != -original[i] {
			t.Errorf("Phase inversion failed at %d: got %f, expected %f", i, right[i], -original[i])
		}
	}
	
	// Test no inversion
	copy(right, original)
	ApplyPhaseInversion(left, right, false)
	
	for i := range right {
		if right[i] != original[i] {
			t.Errorf("No inversion expected at %d: got %f, expected %f", i, right[i], original[i])
		}
	}
}

func TestStereoMasking(t *testing.T) {
	mid := []float32{1.0, 2.0, 3.0, 4.0}
	side := []float32{0.1, 0.2, 0.3, 0.4}
	
	mask := StereoMasking(mid, side)
	
	if len(mask) != len(mid) {
		t.Errorf("Mask length %d, expected %d", len(mask), len(mid))
	}
	
	// Mask should be proportional to mid
	for i := range mask {
		if mask[i] <= 0 {
			t.Errorf("Mask[%d] = %f, should be positive", i, mask[i])
		}
	}
}
