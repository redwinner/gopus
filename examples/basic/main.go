// Copyright (c) 2026
// Basic encoding/decoding example

package main

import (
	"fmt"
	"log"
	"math"

	"github.com/redwinner/gopus"
)

func main() {
	fmt.Println("=== Basic Opus Encoding/Decoding Example ===")

	// Configuration
	sampleRate := 48000
	channels := 2
	frameSize := 960 // 20ms @ 48kHz

	// Create encoder
	enc, err := gopus.NewEncoder(sampleRate, channels, gopus.ApplicationAudio)
	if err != nil {
		log.Fatal("Failed to create encoder:", err)
	}
	defer enc.Close()

	// Configure encoder
	enc.SetBitrate(128000)
	enc.SetComplexity(10)

	fmt.Printf("Encoder created: %d Hz, %d channels, %d samples/frame\n",
		sampleRate, channels, frameSize)

	// Create decoder
	dec, err := gopus.NewDecoder(sampleRate, channels)
	if err != nil {
		log.Fatal("Failed to create decoder:", err)
	}
	defer dec.Close()

	// Generate test audio (sine wave)
	pcm := generateSineWave(sampleRate, channels, frameSize, 1000)

	// Encode
	fmt.Println("\nEncoding audio...")
	packetBuf := make([]byte, 1275) // Max packet size
	n, err := enc.Encode(pcm, packetBuf)
	if err != nil {
		log.Fatal("Encode failed:", err)
	}
	packet := packetBuf[:n]

	fmt.Printf("Encoded %d samples (%d bytes PCM) -> %d bytes Opus\n",
		len(pcm), len(pcm)*2, len(packet))
	fmt.Printf("Compression ratio: %.1f:1\n", float64(len(pcm)*2)/float64(len(packet)))

	// Decode
	fmt.Println("\nDecoding audio...")
	decoded := make([]int16, frameSize*channels)
	_, err = dec.Decode(packet, decoded, false)
	if err != nil {
		log.Fatal("Decode failed:", err)
	}

	fmt.Printf("Decoded %d samples\n", len(decoded))

	// Calculate quality metric
	snr := calculateSNR(pcm, decoded)
	fmt.Printf("Signal-to-Noise Ratio: %.2f dB\n", snr)

	fmt.Println("\n=== Example Complete ===")
}

func generateSineWave(sampleRate, channels, frameSize int, freq float64) []int16 {
	samples := make([]int16, frameSize*channels)
	for i := 0; i < frameSize; i++ {
		// Generate sine wave
		value := int16(10000 * math.Sin(2*math.Pi*freq*float64(i)/float64(sampleRate)))
		for ch := 0; ch < channels; ch++ {
			samples[i*channels+ch] = value
		}
	}
	return samples
}

func calculateSNR(original, decoded []int16) float64 {
	minLen := len(original)
	if len(decoded) < minLen {
		minLen = len(decoded)
	}

	var signalPower, noisePower float64
	for i := 0; i < minLen; i++ {
		signal := float64(original[i])
		noise := float64(original[i] - decoded[i])
		signalPower += signal * signal
		noisePower += noise * noise
	}

	if noisePower == 0 {
		return 100
	}

	return 10 * math.Log10(signalPower/noisePower)
}
