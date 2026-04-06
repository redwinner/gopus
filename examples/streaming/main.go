// Copyright (c) 2026
// Real-time streaming example with Opus

package main

import (
	"fmt"
	"log"
	"math"
	"math/rand"
	"time"

	"github.com/redwinner/gopus"
)

// Simulated audio stream
const (
	SampleRate = 48000
	Channels   = 2
	FrameSize  = 960 // 20ms
	Bitrate    = 128000
)

func main() {
	fmt.Println("=== Real-time Opus Streaming Example ===")
	fmt.Printf("Configuration: %d Hz, %d channels, %d bps\n", SampleRate, Channels, Bitrate)

	// Create encoder and decoder
	enc, err := gopus.NewEncoder(SampleRate, Channels, gopus.ApplicationAudio)
	if err != nil {
		log.Fatal(err)
	}
	defer enc.Close()

	enc.SetBitrate(Bitrate)
	enc.SetComplexity(10)

	dec, err := gopus.NewDecoder(SampleRate, Channels)
	if err != nil {
		log.Fatal(err)
	}
	defer dec.Close()

	// Simulate streaming for 5 seconds
	duration := 5 * time.Second
	frameInterval := time.Duration(FrameSize*1000/SampleRate) * time.Millisecond

	fmt.Printf("\nStreaming for %v (frame interval: %v)...\n\n", duration, frameInterval)

	startTime := time.Now()
	frameCount := 0
	packetLossCount := 0
	totalBytes := 0

	ticker := time.NewTicker(frameInterval)
	defer ticker.Stop()

	deadline := time.After(duration)

	for {
		select {
		case <-ticker.C:
			// Generate audio frame
			pcm := generateAudioFrame(frameCount)

			// Encode
			packetBuf := make([]byte, 1275) // Max packet size
			n, err := enc.Encode(pcm, packetBuf)
			if err != nil {
				log.Printf("Encode error: %v", err)
				continue
			}
			packet := packetBuf[:n]

			totalBytes += len(packet)

			// Simulate packet loss (5%)
			pcmOut := make([]int16, FrameSize*Channels)
			if rand.Float32() < 0.05 {
				packetLossCount++
				dec.Decode(nil, pcmOut, true) // PLC
			} else {
				dec.Decode(packet, pcmOut, false)
			}

			_ = pcmOut // In real app, would play audio
			frameCount++

		case <-deadline:
			// Print statistics
			elapsed := time.Since(startTime)
			actualBitrate := float64(totalBytes*8) / elapsed.Seconds()

			fmt.Println("=== Streaming Statistics ===")
			fmt.Printf("Duration: %v\n", elapsed)
			fmt.Printf("Frames processed: %d\n", frameCount)
			fmt.Printf("Packet loss: %d (%.1f%%)\n", packetLossCount, float64(packetLossCount)/float64(frameCount)*100)
			fmt.Printf("Total bytes: %d\n", totalBytes)
			fmt.Printf("Average bitrate: %.0f bps\n", actualBitrate)
			fmt.Println("\n=== Example Complete ===")
			return
		}
	}
}

func generateAudioFrame(frameNum int) []int16 {
	samples := make([]int16, FrameSize*Channels)

	// Mix of frequencies for "music-like" content
	freq1 := 200 + float64(frameNum%100)
	freq2 := 500 + float64(frameNum%50)

	for i := 0; i < FrameSize; i++ {
		t := float64(frameNum*FrameSize+i) / float64(SampleRate)

		// Left channel
		left := 0.5*math.Sin(2*math.Pi*freq1*t) + 0.3*math.Sin(2*math.Pi*freq2*t)
		samples[i*2] = int16(left * 20000)

		// Right channel (slightly different)
		right := 0.5*math.Sin(2*math.Pi*freq1*t+0.1) + 0.3*math.Sin(2*math.Pi*freq2*t+0.2)
		samples[i*2+1] = int16(right * 20000)
	}

	return samples
}
