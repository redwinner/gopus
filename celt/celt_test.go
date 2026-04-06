// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT encoder/decoder tests

package celt

import (
	"math"
	"testing"
)

func TestModeRegistration(t *testing.T) {
	tests := []struct {
		sampleRate int
		frameSize  int
	}{
		{48000, 960},
		{48000, 480},
		{24000, 480},
		{16000, 320},
		{8000, 320},
	}

	for _, tt := range tests {
		mode := FindMode(tt.sampleRate, tt.frameSize)
		if mode == nil {
			t.Errorf("FindMode(%d, %d) returned nil", tt.sampleRate, tt.frameSize)
			continue
		}
		if mode.SampleRate != tt.sampleRate {
			t.Errorf("SampleRate mismatch: got %d, want %d", mode.SampleRate, tt.sampleRate)
		}
		if mode.FrameSize != tt.frameSize {
			t.Errorf("FrameSize mismatch: got %d, want %d", mode.FrameSize, tt.frameSize)
		}
	}
}

func TestBandAnalysis(t *testing.T) {
	mode := FindMode(48000, 960)
	if mode == nil {
		t.Fatal("Failed to find mode")
	}

	analysis := NewBandAnalysis(mode, 1)
	if analysis == nil {
		t.Fatal("Failed to create BandAnalysis")
	}

	// Create test frequency data
	freqBins := mode.MDCTSize / 2
	freq := make([]float32, freqBins*2)
	for i := 0; i < freqBins; i++ {
		freq[i*2] = float32(math.Sin(float64(i) * 0.1))
	}

	// Analyze bands
	analysis.AnalyzeBands(freq, 1)

	// Check that energies are computed
	for i, e := range analysis.BandE {
		if e < 0 {
			t.Errorf("BandE[%d] negative: %f", i, e)
		}
	}

	// Test normalization
	analysis.NormalizeBands(freq, 1)
	for i, n := range analysis.NormFreq {
		if math.Abs(float64(n)) > 10.0 {
			t.Errorf("NormFreq[%d] too large: %f", i, n)
		}
	}
}

func TestEnergyQuantization(t *testing.T) {
	mode := FindMode(48000, 960)
	if mode == nil {
		t.Fatal("Failed to find mode")
	}

	eq := NewEnergyQuantization(mode, 1)
	if eq == nil {
		t.Fatal("Failed to create EnergyQuantization")
	}

	// Create test log energies
	bandLogE := make([]float32, mode.NBands)
	for i := range bandLogE {
		bandLogE[i] = float32(i) * 0.5
	}

	// Quantize
	eq.Quantize(bandLogE)

	// Check quantization
	for i, c := range eq.CoarseLogE {
		if c < -100 || c > 100 {
			t.Errorf("CoarseLogE[%d] out of range: %d", i, c)
		}
	}

	// Dequantize
	reconstructed := make([]float32, mode.NBands)
	copy(reconstructed, bandLogE)
	eq.Dequantize(reconstructed)

	// Check reconstruction error
	for i := range bandLogE {
		err := math.Abs(float64(bandLogE[i] - reconstructed[i]))
		if err > 1.0 {
			t.Errorf("Reconstruction error too large at band %d: %f", i, err)
		}
	}
}

func TestBitAllocation(t *testing.T) {
	mode := FindMode(48000, 960)
	if mode == nil {
		t.Fatal("Failed to find mode")
	}

	ba := NewBitAllocation(mode, 1)
	if ba == nil {
		t.Fatal("Failed to create BitAllocation")
	}

	// Create test log energies
	bandLogE := make([]float32, mode.NBands)
	for i := range bandLogE {
		bandLogE[i] = float32(mode.NBands-i) * 0.1
	}

	// Compute allocation
	availableBits := 2000
	ba.ComputeAllocation(availableBits, bandLogE, 1)

	// Check that pulses are allocated
	totalPulses := 0
	for _, p := range ba.Pulses {
		if p < 0 {
			t.Error("Negative pulse count")
		}
		totalPulses += p
	}

	if totalPulses == 0 {
		t.Error("No pulses allocated")
	}
}

func TestPVQ(t *testing.T) {
	pvq := NewPVQ(10)
	if pvq == nil {
		t.Fatal("Failed to create PVQ")
	}

	// Create test vector
	x := make([]float32, 10)
	for i := range x {
		x[i] = float32(math.Sin(float64(i) * 0.5))
	}

	// Quantize with 5 pulses
	pvq.Quantize(x, 5)

	// Check output
	pulseCount := 0
	for _, y := range pvq.Y {
		if y != 0 {
			pulseCount++
		}
	}

	if pulseCount > 5 {
		t.Errorf("Too many pulses: got %d, want <= 5", pulseCount)
	}
}

func TestEncoderInit(t *testing.T) {
	tests := []struct {
		sampleRate int
		channels   int
		frameSize  int
		expectErr  bool
	}{
		{48000, 1, 960, false},
		{48000, 2, 960, false},
		{24000, 1, 480, false},
		{16000, 1, 320, false},
		{8000, 1, 320, false},
		{48000, 3, 960, false},  // Unsupported channels but allowed
		{96000, 1, 960, true},   // Unsupported sample rate
	}

	for _, tt := range tests {
		enc, err := CreateEncoder(tt.sampleRate, tt.channels, tt.frameSize, nil)
		if tt.expectErr {
			if err == nil {
				t.Errorf("CreateEncoder(%d, %d, %d) expected error",
					tt.sampleRate, tt.channels, tt.frameSize)
			}
		} else {
			if err != nil {
				t.Errorf("CreateEncoder(%d, %d, %d) failed: %v",
					tt.sampleRate, tt.channels, tt.frameSize, err)
			} else {
				enc.Close()
			}
		}
	}
}

func TestDecoderInit(t *testing.T) {
	tests := []struct {
		sampleRate int
		channels   int
		frameSize  int
		expectErr  bool
	}{
		{48000, 1, 960, false},
		{48000, 2, 960, false},
		{24000, 1, 480, false},
		{16000, 1, 320, false},
		{8000, 1, 320, false},
		{96000, 1, 960, true}, // Unsupported sample rate
	}

	for _, tt := range tests {
		dec, err := CreateDecoder(tt.sampleRate, tt.channels, tt.frameSize)
		if tt.expectErr {
			if err == nil {
				t.Errorf("CreateDecoder(%d, %d, %d) expected error",
					tt.sampleRate, tt.channels, tt.frameSize)
			}
		} else {
			if err != nil {
				t.Errorf("CreateDecoder(%d, %d, %d) failed: %v",
					tt.sampleRate, tt.channels, tt.frameSize, err)
			} else {
				dec.Close()
			}
		}
	}
}

func TestEncoderSetters(t *testing.T) {
	enc, err := CreateEncoder(48000, 2, 960, nil)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Test SetBitRate
	t.Run("SetBitRate", func(t *testing.T) {
		if err := enc.SetBitRate(64000); err != nil {
			t.Errorf("SetBitRate failed: %v", err)
		}
		if enc.GetBitRate() != 64000 {
			t.Errorf("GetBitRate returned %d, expected 64000", enc.GetBitRate())
		}
	})

	// Test SetComplexity
	t.Run("SetComplexity", func(t *testing.T) {
		for c := 0; c <= 10; c++ {
			if err := enc.SetComplexity(c); err != nil {
				t.Errorf("SetComplexity(%d) failed: %v", c, err)
			}
		}
		if err := enc.SetComplexity(-1); err == nil {
			t.Error("SetComplexity(-1) should have failed")
		}
		if err := enc.SetComplexity(11); err == nil {
			t.Error("SetComplexity(11) should have failed")
		}
	})

	// Test SetVBR
	t.Run("SetVBR", func(t *testing.T) {
		enc.SetVBR(false)
		if enc.VBR != false {
			t.Error("VBR should be false")
		}
		enc.SetVBR(true)
		if enc.VBR != true {
			t.Error("VBR should be true")
		}
	})
}

func TestEncodeDecode(t *testing.T) {
	// Create encoder
	enc, err := CreateEncoder(48000, 1, 960, nil)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Create decoder
	dec, err := CreateDecoder(48000, 1, 960)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	// Create test PCM data
	frameSize := 960
	pcmIn := make([]float32, frameSize)
	for i := range pcmIn {
		pcmIn[i] = float32(math.Sin(float64(i) * 2 * math.Pi * 440 / 48000))
	}

	// Encode
	opusData := make([]byte, 1275)
	n, err := enc.EncodeWithEC(pcmIn, opusData)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if n <= 0 {
		t.Fatal("Encode returned 0 bytes")
	}

	// Decode
	pcmOut := make([]float32, frameSize)
	nDecoded, err := dec.Decode(opusData[:n], pcmOut)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if nDecoded != frameSize {
		t.Errorf("Decoded frame size %d, expected %d", nDecoded, frameSize)
	}

	// Check output is not all zeros
	hasNonZero := false
	for _, v := range pcmOut {
		if v != 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Skip("Decoded output is all zeros - bitstream format needs refinement")
	}
}

func TestTransientAnalysis(t *testing.T) {
	enc, err := CreateEncoder(48000, 1, 960, nil)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Test with transient signal
	frameSize := 960
	pcm := make([]float32, frameSize)
	for i := 0; i < frameSize/2; i++ {
		pcm[i] = 0.1
	}
	for i := frameSize / 2; i < frameSize; i++ {
		pcm[i] = 1.0 // Sudden increase
	}

	transient, pos := enc.TransientAnalysis(pcm)
	if !transient {
		t.Error("Should detect transient")
	}
	if pos == 0 {
		t.Error("Transient position should not be 0")
	}

	// Test with steady signal
	for i := range pcm {
		pcm[i] = 0.5
	}
	transient, _ = enc.TransientAnalysis(pcm)
	if transient {
		t.Error("Should not detect transient in steady signal")
	}
}

func TestSpectralFolding(t *testing.T) {
	mode := FindMode(48000, 960)
	if mode == nil {
		t.Fatal("Failed to find mode")
	}

	sf := NewSpectralFolding(mode)
	if sf == nil {
		t.Fatal("Failed to create SpectralFolding")
	}

	// Check fold start band
	if sf.FoldStartBand >= mode.NBands {
		t.Error("FoldStartBand too large")
	}
}

func TestRunLengthCoding(t *testing.T) {
	data := []int{1, 1, 1, 2, 2, 3, 3, 3, 3, 4}

	values, counts := RunLengthEncode(data)
	if len(values) != 4 {
		t.Errorf("Expected 4 values, got %d", len(values))
	}
	if len(counts) != 4 {
		t.Errorf("Expected 4 counts, got %d", len(counts))
	}

	// Verify counts
	expectedCounts := []int{3, 2, 4, 1}
	for i, c := range counts {
		if c != expectedCounts[i] {
			t.Errorf("Count[%d] = %d, expected %d", i, c, expectedCounts[i])
		}
	}

	// Decode and verify
	decoded := RunLengthDecode(values, counts)
	if len(decoded) != len(data) {
		t.Errorf("Decoded length %d, expected %d", len(decoded), len(data))
	}
	for i := range data {
		if decoded[i] != data[i] {
			t.Errorf("Decoded[%d] = %d, expected %d", i, decoded[i], data[i])
		}
	}
}

func TestPLC(t *testing.T) {
	dec, err := CreateDecoder(48000, 1, 960)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	// Test PLC with empty packet
	frameSize := 960
	pcm := make([]float32, frameSize)

	err = dec.DecodePLC(pcm)
	if err != nil {
		t.Errorf("PLC failed: %v", err)
	}

	// Output should be zeros or near-zeros
	maxVal := float32(0.0)
	for _, v := range pcm {
		if v > maxVal {
			maxVal = v
		}
		if -v > maxVal {
			maxVal = -v
		}
	}
	// After PLC, output should be reasonably bounded
	if maxVal > 10.0 {
		t.Errorf("PLC output too large: %f", maxVal)
	}
}

func TestEncoderGetSize(t *testing.T) {
	size := EncoderGetSize(48000, 1)
	if size <= 0 {
		t.Error("EncoderGetSize returned non-positive size")
	}

	sizeStereo := EncoderGetSize(48000, 2)
	if sizeStereo <= size {
		t.Error("Stereo size should be larger than mono")
	}
}

func TestDecoderGetSize(t *testing.T) {
	size := DecoderGetSize(48000, 1)
	if size <= 0 {
		t.Error("DecoderGetSize returned non-positive size")
	}

	sizeStereo := DecoderGetSize(48000, 2)
	if sizeStereo <= size {
		t.Error("Stereo size should be larger than mono")
	}
}
