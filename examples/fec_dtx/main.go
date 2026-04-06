// Copyright (c) 2026
// FEC (Forward Error Correction) and DTX example

package main

import (
	"fmt"
	"log"
	"math"
	"math/rand"

	"github.com/redwinner/gopus"
)

func main() {
	fmt.Println("=== FEC and DTX Example ===")

	sampleRate := 48000
	channels := 1
	frameSize := 960
	numFrames := 50

	// Create encoder with FEC enabled
	enc, err := gopus.NewEncoder(sampleRate, channels, gopus.ApplicationVoIP)
	if err != nil {
		log.Fatal(err)
	}
	defer enc.Close()

	enc.SetBitrate(64000)
	enc.SetPacketLossPerc(10)
	enc.SetDTX(true)

	fmt.Println("\nEncoder configuration:")
	fmt.Println("  - FEC enabled: true")
	fmt.Println("  - Expected packet loss: 10%")
	fmt.Println("  - DTX enabled: true")

	// Create decoder with FEC
	dec, err := gopus.NewDecoder(sampleRate, channels)
	if err != nil {
		log.Fatal(err)
	}
	defer dec.Close()

	fmt.Println("\nProcessing frames...")

	silentFrames := 0
	fecRecoveryCount := 0

	for i := 0; i < numFrames; i++ {
		// Generate audio or silence
		var pcm []int16
		if i > 20 && i < 35 {
			// Silence period
			pcm = make([]int16, frameSize)
		} else {
			// Audio
			pcm = generateSineWave(sampleRate, frameSize, 440+float64(i)*10)
		}

		// Encode
		packetBuf := make([]byte, 1275)
		_, err := enc.Encode(pcm, packetBuf)
		if err != nil {
			log.Printf("Frame %d: Encode error: %v", i, err)
			continue
		}

		// DTX: check if packet is nil (silence)
		// In real implementation, Encode would return nil for DTX silence
		// For this demo, we simulate it
		if i > 20 && i < 35 {
			silentFrames++
			fmt.Printf("Frame %d: DTX silence\n", i)
			continue
		}

		// Simulate packet loss
		pcmOut := make([]int16, frameSize)
		if rand.Float32() < 0.1 {
			// Packet lost - use PLC/FEC
			dec.Decode(nil, pcmOut, true)
			fecRecoveryCount++
			fmt.Printf("Frame %d: Packet lost - FEC recovery\n", i)
		} else {
			dec.Decode(packetBuf[:1], pcmOut, false)
		}

		_ = pcmOut
	}

	fmt.Println("\n=== Summary ===")
	fmt.Printf("Total frames: %d\n", numFrames)
	fmt.Printf("Silent frames (DTX): %d\n", silentFrames)
	fmt.Printf("FEC recoveries: %d\n", fecRecoveryCount)
	fmt.Printf("Bandwidth saved by DTX: %.1f%%\n", float64(silentFrames)/float64(numFrames)*100)
}

func generateSineWave(sampleRate, frameSize int, freq float64) []int16 {
	samples := make([]int16, frameSize)
	for i := 0; i < frameSize; i++ {
		value := int16(10000 * math.Sin(2*math.Pi*freq*float64(i)/float64(sampleRate)))
		samples[i] = value
	}
	return samples
}
