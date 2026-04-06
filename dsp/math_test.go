// Copyright (c) 2026
// Pure Go Opus Implementation
// Tests for DSP math functions

package dsp

import (
	"math"
	"testing"
)

func TestAbs(t *testing.T) {
	tests := []struct {
		input    Val32
		expected Val32
	}{
		{5.0, 5.0},
		{-5.0, 5.0},
		{0.0, 0.0},
		{-0.0, 0.0},
	}

	for _, tt := range tests {
		result := Abs(tt.input)
		if result != tt.expected {
			t.Errorf("Abs(%v) = %v, want %v", tt.input, result, tt.expected)
		}
	}
}

func TestMaxMin(t *testing.T) {
	tests := []struct {
		a, b     Val32
		maxExpected Val32
		minExpected Val32
	}{
		{5.0, 3.0, 5.0, 3.0},
		{-5.0, -3.0, -3.0, -5.0},
		{0.0, 0.0, 0.0, 0.0},
		{1.0, -1.0, 1.0, -1.0},
	}

	for _, tt := range tests {
		maxResult := Max(tt.a, tt.b)
		if maxResult != tt.maxExpected {
			t.Errorf("Max(%v, %v) = %v, want %v", tt.a, tt.b, maxResult, tt.maxExpected)
		}
		minResult := Min(tt.a, tt.b)
		if minResult != tt.minExpected {
			t.Errorf("Min(%v, %v) = %v, want %v", tt.a, tt.b, minResult, tt.minExpected)
		}
	}
}

func TestClip16(t *testing.T) {
	tests := []struct {
		input    Val32
		expected int16
	}{
		{0.0, 0},
		{0.5, 16384},
		{1.0, 32767},
		{-1.0, -32768},
		{2.0, 32767},
		{-2.0, -32768},
		{32767.0, 32767},
		{-32768.0, -32768},
	}

	for _, tt := range tests {
		result := Clip16(tt.input)
		if result != tt.expected {
			t.Errorf("Clip16(%v) = %v, want %v", tt.input, result, tt.expected)
		}
	}
}

func TestInt2FloatFloat2Int(t *testing.T) {
	// Test Int2Float
	intIn := []int16{0, 32767, -32768, 16384, -16384}
	floatOut := make([]Val32, len(intIn))
	Int2Float(intIn, floatOut, len(intIn))

	expected := []Val32{0.0, 0.9999695, -1.0, 0.5, -0.5}
	for i := range intIn {
		if math.Abs(float64(floatOut[i]-expected[i])) > 0.0001 {
			t.Errorf("Int2Float[%d] = %v, want %v", i, floatOut[i], expected[i])
		}
	}

	// Test Float2Int
	floatIn := []Val32{0.0, 1.0, -1.0, 0.5, -0.5}
	intOut := make([]int16, len(floatIn))
	Float2Int(floatIn, intOut, len(floatIn))

	expectedInt := []int16{0, 32767, -32768, 16384, -16384}
	for i := range floatIn {
		if intOut[i] != expectedInt[i] {
			t.Errorf("Float2Int[%d] = %v, want %v", i, intOut[i], expectedInt[i])
		}
	}
}

func TestDotProduct(t *testing.T) {
	a := []Val32{1.0, 2.0, 3.0, 4.0}
	b := []Val32{5.0, 6.0, 7.0, 8.0}
	expected := Val32(5.0 + 12.0 + 21.0 + 32.0)

	result := DotProduct(a, b, len(a))
	if result != expected {
		t.Errorf("DotProduct = %v, want %v", result, expected)
	}
}

func TestEnergy(t *testing.T) {
	x := []Val32{1.0, 2.0, 3.0}
	expected := Val32(1.0 + 4.0 + 9.0)

	result := Energy(x, len(x))
	if result != expected {
		t.Errorf("Energy = %v, want %v", result, expected)
	}
}

func TestRMS(t *testing.T) {
	x := []Val32{1.0, 1.0, 1.0, 1.0}
	expected := Val32(1.0)

	result := RMS(x, len(x))
	if math.Abs(float64(result-expected)) > 0.0001 {
		t.Errorf("RMS = %v, want %v", result, expected)
	}
}

func TestDBToLinearLinearToDB(t *testing.T) {
	tests := []struct {
		db Val32
	}{
		{0},
		{20},
		{-20},
		{6},
		{-6},
	}

	for _, tt := range tests {
		linear := DBToLinear(tt.db)
		dbBack := LinearToDB(linear)
		if math.Abs(float64(dbBack-tt.db)) > 0.01 {
			t.Errorf("DB conversion failed: %v dB -> %v linear -> %v dB", tt.db, linear, dbBack)
		}
	}
}

func TestBitReverse(t *testing.T) {
	tests := []struct {
		n     int
		bits  int
		expected int
	}{
		{0, 3, 0},
		{1, 3, 4},
		{2, 3, 2},
		{3, 3, 6},
		{4, 3, 1},
		{5, 3, 5},
		{6, 3, 3},
		{7, 3, 7},
	}

	for _, tt := range tests {
		result := BitReverse(tt.n, tt.bits)
		if result != tt.expected {
			t.Errorf("BitReverse(%d, %d) = %d, want %d", tt.n, tt.bits, result, tt.expected)
		}
	}
}

func TestIsPowerOf2(t *testing.T) {
	tests := []struct {
		n        int
		expected bool
	}{
		{1, true},
		{2, true},
		{4, true},
		{8, true},
		{16, true},
		{3, false},
		{5, false},
		{0, false},
		{-1, false},
	}

	for _, tt := range tests {
		result := IsPowerOf2(tt.n)
		if result != tt.expected {
			t.Errorf("IsPowerOf2(%d) = %v, want %v", tt.n, result, tt.expected)
		}
	}
}

func TestNextPowerOf2(t *testing.T) {
	tests := []struct {
		n        int
		expected int
	}{
		{0, 1},
		{1, 1},
		{2, 2},
		{3, 4},
		{4, 4},
		{5, 8},
		{8, 8},
		{9, 16},
	}

	for _, tt := range tests {
		result := NextPowerOf2(tt.n)
		if result != tt.expected {
			t.Errorf("NextPowerOf2(%d) = %d, want %d", tt.n, result, tt.expected)
		}
	}
}
