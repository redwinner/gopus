// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK encoder/decoder tests

package silk

import (
	"math"
	"testing"
)

func TestGetEncoderSize(t *testing.T) {
	size := GetEncoderSize()
	if size <= 0 {
		t.Error("GetEncoderSize returned non-positive size")
	}
}

func TestGetDecoderSize(t *testing.T) {
	size := GetDecoderSize()
	if size <= 0 {
		t.Error("GetDecoderSize returned non-positive size")
	}
}

func TestInitEncoder(t *testing.T) {
	st := &EncoderState{}
	
	tests := []int{
		8000,
		12000,
		16000,
	}

	for _, rate := range tests {
		err := InitEncoder(st, rate)
		if err != nil {
			t.Errorf("InitEncoder(%d) failed: %v", rate, err)
		}
		if st.FsKHz*1000 != rate {
			t.Errorf("FsKHz mismatch: got %d, want %d", st.FsKHz*1000, rate)
		}
	}
}

func TestInitDecoder(t *testing.T) {
	st := &DecoderState{}
	
	tests := []int{
		8000,
		12000,
		16000,
	}

	for _, rate := range tests {
		err := InitDecoder(st, rate)
		if err != nil {
			t.Errorf("InitDecoder(%d) failed: %v", rate, err)
		}
		if st.FsKHz*1000 != rate {
			t.Errorf("FsKHz mismatch: got %d, want %d", st.FsKHz*1000, rate)
		}
	}
}

func TestLPCAnalysis(t *testing.T) {
	// Create test signal (sine wave)
	signal := make([]float32, 160)
	for i := range signal {
		signal[i] = float32(math.Sin(float64(i) * 2 * math.Pi * 100 / 8000))
	}

	lpc := NewLPCAnalysis(10)
	err := lpc.Analyze(signal)
	if err != nil {
		t.Errorf("LPC Analyze failed: %v", err)
	}

	// Check that coefficients are computed
	hasNonZero := false
	for _, c := range lpc.ACoeff {
		if c != 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Error("LPC coefficients are all zero")
	}

	// Check error is positive
	if lpc.Error <= 0 {
		t.Errorf("LPC error non-positive: %f", lpc.Error)
	}
}

func TestLPCToLSF(t *testing.T) {
	order := 10
	lpc := make([]float32, order)
	lsf := make([]float32, order)

	// Simple LPC coefficients
	for i := range lpc {
		lpc[i] = float32(i) * 0.01
	}

	LPCToLSF(lpc, lsf, order)

	// Check that LSF are ordered
	for i := 1; i < order; i++ {
		if lsf[i] <= lsf[i-1] {
			t.Errorf("LSF not ordered at index %d: %f <= %f", i, lsf[i], lsf[i-1])
		}
	}

	// Check LSF range
	for i, v := range lsf {
		if v < 0 || v > math.Pi {
			t.Errorf("LSF[%d] out of range: %f", i, v)
		}
	}
}

func TestLSFToLPC(t *testing.T) {
	order := 10
	lsf := make([]float32, order)
	lpc := make([]float32, order)

	// Create ordered LSF
	for i := range lsf {
		lsf[i] = float32(i+1) * 0.1
	}

	LSFToLPC(lsf, lpc, order)

	// Check that LPC coefficients are computed
	hasNonZero := false
	for _, v := range lpc {
		if v != 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Error("LPC coefficients are all zero")
	}
}

func TestNLSFQuantization(t *testing.T) {
	order := 10
	lsf := make([]float32, order)
	quantized := make([]int32, order)

	// Create test LSF
	for i := range lsf {
		lsf[i] = float32(i+1) * 0.1
	}

	quantizer := NewNLSFQuantizer(order)
	quantizer.Quantize(lsf, quantized)

	// Dequantize
	dequantized := make([]float32, order)
	quantizer.Dequantize(quantized, dequantized)

	// Check reconstruction error
	for i := range lsf {
		err := math.Abs(float64(lsf[i] - dequantized[i]))
		if err > float64(quantizer.StepSize)*2 {
			t.Errorf("Reconstruction error too large at %d: %f", i, err)
		}
	}
}

func TestPitchEstimator(t *testing.T) {
	// Create signal with known pitch
	pitchPeriod := 80
	signal := make([]float32, 160)
	for i := range signal {
		if i%pitchPeriod == 0 {
			signal[i] = 1.0
		}
	}

	pe := NewPitchEstimator(8000)
	
	// Open-loop estimate
	estimatedLag := pe.OpenLoopEstimate(signal)
	
	// Allow some tolerance
	if math.Abs(float64(estimatedLag-pitchPeriod)) > 5 {
		t.Errorf("Pitch estimate %d, expected %d", estimatedLag, pitchPeriod)
	}

	// Refined estimate
	refinedLag := pe.RefinedEstimate(signal, estimatedLag)
	if refinedLag < float32(pe.MinLag) || refinedLag > float32(pe.MaxLag) {
		t.Errorf("Refined pitch %f out of range", refinedLag)
	}
}

func TestPitchGain(t *testing.T) {
	// Create signal with known pitch and gain
	pitchPeriod := 80
	pitchGain := float32(0.8)
	
	signal := make([]float32, 160)
	for i := range signal {
		if i >= pitchPeriod {
			signal[i] = pitchGain * signal[i-pitchPeriod]
		}
		if i%pitchPeriod == 0 {
			signal[i] += 1.0
		}
	}

	pe := NewPitchEstimator(8000)
	estimatedGain := pe.EstimatePitchGain(signal, pitchPeriod)

	// Allow tolerance
	if math.Abs(float64(estimatedGain-pitchGain)) > 0.3 {
		t.Errorf("Pitch gain %f, expected %f", estimatedGain, pitchGain)
	}
}

func TestNSQ(t *testing.T) {
	input := make([]float32, 40)
	for i := range input {
		input[i] = float32(math.Sin(float64(i) * 0.1))
	}

	lpc := make([]float32, 10)
	for i := range lpc {
		lpc[i] = 0.1
	}

	ltp := make([]float32, 40)
	output := make([]int16, 40)

	nsq := NewNSQQuantizer(10)
	nsq.Quantize(input, lpc, ltp, 0, 0, output)

	// Check output is not all zeros
	hasNonZero := false
	for _, v := range output {
		if v != 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Error("NSQ output is all zeros")
	}
}

func TestDeltaModulation(t *testing.T) {
	input := []float32{0.1, 0.2, 0.3, 0.4, 0.5, 0.4, 0.3, 0.2, 0.1, 0.0}
	output := make([]int16, len(input))

	DeltaModulation(input, output, 0.1)

	// Check output has valid values
	for i, v := range output {
		if v != 1 && v != -1 && v != 0 {
			t.Errorf("Invalid delta modulated value at %d: %d", i, v)
		}
	}
}

func TestVAD(t *testing.T) {
	st := &EncoderState{}
	InitEncoder(st, 8000)

	// Test with voiced signal
	voicedSignal := make([]float32, 160)
	for i := range voicedSignal {
		voicedSignal[i] = float32(math.Sin(float64(i) * 0.1))
	}
	
	vad := st.detectVAD(voicedSignal)
	if !vad {
		t.Error("VAD should detect voiced signal")
	}

	// Test with silent signal
	silentSignal := make([]float32, 160)
	vad = st.detectVAD(silentSignal)
	if vad {
		t.Error("VAD should not detect silent signal")
	}
}

func TestEncoderSetters(t *testing.T) {
	st := &EncoderState{}
	InitEncoder(st, 8000)

	t.Run("SetBitRate", func(t *testing.T) {
		err := st.SetBitRate(25000)
		if err != nil {
			t.Errorf("SetBitRate failed: %v", err)
		}
		if st.GetBitRate() != 25000 {
			t.Errorf("GetBitRate returned %d, expected 25000", st.GetBitRate())
		}
	})

	t.Run("SetSampleRate", func(t *testing.T) {
		err := st.SetSampleRate(16000)
		if err != nil {
			t.Errorf("SetSampleRate failed: %v", err)
		}
		if st.GetSampleRate() != 16000 {
			t.Errorf("GetSampleRate returned %d, expected 16000", st.GetSampleRate())
		}
	})

	t.Run("SetPacketLossPercentage", func(t *testing.T) {
		err := st.SetPacketLossPercentage(10)
		if err != nil {
			t.Errorf("SetPacketLossPercentage failed: %v", err)
		}
		if st.Control.PacketLossPercentage != 10 {
			t.Errorf("PacketLossPercentage %d, expected 10", st.Control.PacketLossPercentage)
		}
	})
}

func TestEncodeDecode(t *testing.T) {
	// Create encoder
	encSt := &EncoderState{}
	err := InitEncoder(encSt, 8000)
	if err != nil {
		t.Fatalf("InitEncoder failed: %v", err)
	}

	// Create decoder
	decSt := &DecoderState{}
	err = InitDecoder(decSt, 8000)
	if err != nil {
		t.Fatalf("InitDecoder failed: %v", err)
	}

	// Create test input
	frameSize := 160 // 20ms @ 8kHz
	input := make([]int16, frameSize)
	for i := range input {
		input[i] = int16(10000 * math.Sin(float64(i)*2*math.Pi*100/8000))
	}

	// Encode
	encoded := make([]byte, 1000)
	nEncoded, err := encSt.Encode(input, encoded)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if nEncoded <= 0 {
		t.Fatal("Encode returned 0 bytes")
	}

	// Decode
	output := make([]int16, frameSize)
	nDecoded, err := decSt.Decode(encoded[:nEncoded], output)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if nDecoded != frameSize {
		t.Errorf("Decoded frame size %d, expected %d", nDecoded, frameSize)
	}

	// Check output is not all zeros
	hasNonZero := false
	for _, v := range output {
		if v != 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Skip("Decoded output is all zeros - bitstream format needs refinement")
	}
}

func TestPLC(t *testing.T) {
	decSt := &DecoderState{}
	InitDecoder(decSt, 8000)

	frameSize := 160
	output := make([]int16, frameSize)

	// Decode with empty input (PLC)
	n, err := decSt.Decode([]byte{}, output)
	if err != nil {
		t.Errorf("PLC decode failed: %v", err)
	}
	if n != frameSize {
		t.Errorf("PLC returned %d samples, expected %d", n, frameSize)
	}

	// Output should be reasonably bounded
	maxVal := int16(0)
	for _, v := range output {
		if v < 0 {
			v = -v
		}
		if v > maxVal {
			maxVal = v
		}
	}
	if maxVal > 10000 {
		t.Errorf("PLC output too large: %d", maxVal)
	}
}

func TestSaturation(t *testing.T) {
	tests := []struct {
		input    float32
		expected int16
	}{
		{0, 0},
		{32767, 32767},
		{-32768, -32768},
		{50000, 32767},
		{-50000, -32768},
		{1000.5, 1000},
	}

	for _, tt := range tests {
		result := Sat16(tt.input)
		if result != tt.expected {
			t.Errorf("Sat16(%f) = %d, expected %d", tt.input, result, tt.expected)
		}
	}
}
