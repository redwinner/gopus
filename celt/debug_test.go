// Copyright (c) 2026
package celt

import (
	"fmt"
	"math"
	"testing"
)

func TestEncodeDebug(t *testing.T) {
	enc, err := CreateEncoder(48000, 1, 960, nil)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	frameSize := 960
	pcmIn := make([]float32, frameSize)
	for i := range pcmIn {
		pcmIn[i] = float32(math.Sin(float64(i) * 2 * math.Pi * 440 / 48000))
	}

	opusData := make([]byte, 1275)
	n, err := enc.EncodeWithEC(pcmIn, opusData)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	t.Logf("Encoded %d bytes", n)
	t.Logf("First 30 bytes: %v", opusData[:min(n, 30)])
	
	// Check header bytes
	if n >= 2 {
		t.Logf("Header: flags=%d, length=%d", opusData[0], opusData[1])
	}

	// Check that bytes are non-zero
	allZero := true
	for i := 0; i < n; i++ {
		if opusData[i] != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		t.Error("All encoded bytes are zero")
	}
	
	// Debug: print non-zero byte positions
	nonZeroCount := 0
	firstNonZero := -1
	lastNonZero := -1
	for i := 0; i < n; i++ {
		if opusData[i] != 0 {
			nonZeroCount++
			if firstNonZero == -1 {
				firstNonZero = i
			}
			lastNonZero = i
		}
	}
	fmt.Printf("Total non-zero bytes: %d out of %d\n", nonZeroCount, n)
	fmt.Printf("First non-zero at: %d, Last non-zero at: %d\n", firstNonZero, lastNonZero)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
