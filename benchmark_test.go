// Copyright (c) 2026
// Pure Go Opus Implementation
// Benchmark tests

package gopus

import (
	"math"
	"math/rand"
	"runtime"
	"testing"
)

// BenchmarkEncode benchmarks encoder performance
func BenchmarkEncode(b *testing.B) {
	configs := []struct {
		name       string
		sampleRate int
		channels   int
		frameSize  int
		bitrate    int
	}{
		{"48kHz_Mono_20ms", 48000, 1, 960, 64000},
		{"48kHz_Stereo_20ms", 48000, 2, 960, 128000},
		{"48kHz_Mono_10ms", 48000, 1, 480, 64000},
		{"48kHz_Mono_40ms", 48000, 1, 1920, 64000},
		{"24kHz_Mono_20ms", 24000, 1, 480, 32000},
		{"16kHz_Mono_20ms", 16000, 1, 320, 24000},
	}

	for _, cfg := range configs {
		b.Run(cfg.name, func(b *testing.B) {
			enc, err := NewEncoder(cfg.sampleRate, cfg.channels, ApplicationAudio)
			if err != nil {
				b.Fatalf("Failed to create encoder: %v", err)
			}
			defer enc.Close()

			enc.SetBitrate(cfg.bitrate)

			pcm := make([]int16, cfg.frameSize*cfg.channels)
			for i := range pcm {
				pcm[i] = int16(8000 * math.Sin(2*math.Pi*1000*float64(i)/float64(cfg.sampleRate)))
			}

			packetBuf := make([]byte, 1275)
			b.ResetTimer()
			b.SetBytes(int64(len(pcm) * 2))

			for i := 0; i < b.N; i++ {
				_, err := enc.Encode(pcm, packetBuf)
				if err != nil {
					b.Fatalf("Encode failed: %v", err)
				}
			}
		})
	}
}

// BenchmarkDecode benchmarks decoder performance
func BenchmarkDecode(b *testing.B) {
	configs := []struct {
		name       string
		sampleRate int
		channels   int
		frameSize  int
	}{
		{"48kHz_Mono_20ms", 48000, 1, 960},
		{"48kHz_Stereo_20ms", 48000, 2, 960},
		{"48kHz_Mono_10ms", 48000, 1, 480},
		{"48kHz_Mono_40ms", 48000, 1, 1920},
	}

	for _, cfg := range configs {
		b.Run(cfg.name, func(b *testing.B) {
			enc, _ := NewEncoder(cfg.sampleRate, cfg.channels, ApplicationAudio)
			defer enc.Close()

			dec, _ := NewDecoder(cfg.sampleRate, cfg.channels)
			defer dec.Close()

			pcm := make([]int16, cfg.frameSize*cfg.channels)
			for i := range pcm {
				pcm[i] = int16(8000 * math.Sin(2*math.Pi*1000*float64(i)/float64(cfg.sampleRate)))
			}

			packetBuf := make([]byte, 1275)
			n, _ := enc.Encode(pcm, packetBuf)
			packet := packetBuf[:n]

			decoded := make([]int16, cfg.frameSize*cfg.channels)
			b.ResetTimer()
			b.SetBytes(int64(len(packet)))

			for i := 0; i < b.N; i++ {
				_, err := dec.Decode(packet, decoded, false)
				if err != nil {
					b.Fatalf("Decode failed: %v", err)
				}
			}
		})
	}
}

// BenchmarkEncodeDecode benchmarks full encode-decode cycle
func BenchmarkEncodeDecode(b *testing.B) {
	sampleRate := 48000
	channels := 2
	frameSize := 960

	enc, _ := NewEncoder(sampleRate, channels, ApplicationAudio)
	defer enc.Close()

	dec, _ := NewDecoder(sampleRate, channels)
	defer dec.Close()

	enc.SetBitrate(128000)

	pcm := make([]int16, frameSize*channels)
	for i := range pcm {
		pcm[i] = int16(8000 * math.Sin(2*math.Pi*1000*float64(i)/float64(sampleRate)))
	}

	packetBuf := make([]byte, 1275)
	decoded := make([]int16, frameSize*channels)

	b.ResetTimer()
	b.SetBytes(int64(len(pcm) * 2))

	for i := 0; i < b.N; i++ {
		n, err := enc.Encode(pcm, packetBuf)
		if err != nil {
			b.Fatalf("Encode failed: %v", err)
		}

		_, err = dec.Decode(packetBuf[:n], decoded, false)
		if err != nil {
			b.Fatalf("Decode failed: %v", err)
		}
	}
}

// BenchmarkPacketLoss benchmarks PLC (Packet Loss Concealment)
func BenchmarkPacketLoss(b *testing.B) {
	sampleRate := 48000
	channels := 1
	frameSize := 960

	dec, _ := NewDecoder(sampleRate, channels)
	defer dec.Close()

	decoded := make([]int16, frameSize*channels)
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, err := dec.Decode(nil, decoded, true)
		if err != nil {
			b.Fatalf("PLC decode failed: %v", err)
		}
	}
}

// BenchmarkStereoEncoding benchmarks stereo processing
func BenchmarkStereoEncoding(b *testing.B) {
	frameSize := 960
	pcm := make([]float32, frameSize*2)
	for i := 0; i < frameSize; i++ {
		pcm[i*2] = float32(math.Sin(2 * math.Pi * 500 * float64(i) / 48000))
		pcm[i*2+1] = float32(math.Sin(2 * math.Pi * 1000 * float64(i) / 48000))
	}

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		sp := NewStereoProcessor()
		sp.EncodeMS(pcm)
		sp.DecodeMS(pcm)
	}
}

// BenchmarkMemoryAllocation benchmarks memory allocation patterns
func BenchmarkMemoryAllocation(b *testing.B) {
	sampleRate := 48000
	channels := 2
	frameSize := 960

	enc, _ := NewEncoder(sampleRate, channels, ApplicationAudio)
	defer enc.Close()

	dec, _ := NewDecoder(sampleRate, channels)
	defer dec.Close()

	pcm := make([]int16, frameSize*channels)
	for i := range pcm {
		pcm[i] = int16(rand.Intn(20000) - 10000)
	}

	packetBuf := make([]byte, 1275)
	decoded := make([]int16, frameSize*channels)

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		n, _ := enc.Encode(pcm, packetBuf)
		dec.Decode(packetBuf[:n], decoded, false)
	}
}

// TestMemoryUsage measures memory consumption
func TestMemoryUsage(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping memory test in short mode")
	}

	sampleRate := 48000
	channels := 2

	var m1, m2 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m1)

	enc, _ := NewEncoder(sampleRate, channels, ApplicationAudio)
	dec, _ := NewDecoder(sampleRate, channels)

	runtime.GC()
	runtime.ReadMemStats(&m2)

	encoderMem := m2.TotalAlloc - m1.TotalAlloc
	t.Logf("Memory after creation: encoder+decoder = %d KB", encoderMem/1024)

	frameSize := 960
	numFrames := 1000
	pcm := make([]int16, frameSize*channels)
	for i := range pcm {
		pcm[i] = int16(rand.Intn(20000) - 10000)
	}

	runtime.GC()
	runtime.ReadMemStats(&m1)

	packetBuf := make([]byte, 1275)
	decoded := make([]int16, frameSize*channels)
	for i := 0; i < numFrames; i++ {
		n, _ := enc.Encode(pcm, packetBuf)
		dec.Decode(packetBuf[:n], decoded, false)
	}

	runtime.GC()
	runtime.ReadMemStats(&m2)

	totalMem := m2.TotalAlloc - m1.TotalAlloc
	memPerFrame := totalMem / uint64(numFrames)
	t.Logf("Memory per frame: %d bytes", memPerFrame)

	enc.Close()
	dec.Close()

	runtime.GC()
	runtime.ReadMemStats(&m1)

	if m1.HeapAlloc > encoderMem*2 {
		t.Logf("Warning: High heap allocation after cleanup: %d KB", m1.HeapAlloc/1024)
	}
}

// TestLongRunningStability tests long-running stability
func TestLongRunningStability(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping long-running test in short mode")
	}

	sampleRate := 48000
	channels := 2
	frameSize := 960
	numFrames := 10000

	enc, _ := NewEncoder(sampleRate, channels, ApplicationAudio)
	defer enc.Close()
	dec, _ := NewDecoder(sampleRate, channels)
	defer dec.Close()

	enc.SetBitrate(128000)

	packetBuf := make([]byte, 1275)
	decoded := make([]int16, frameSize*channels)
	for i := 0; i < numFrames; i++ {
		freq := 200 + float64(i%800)
		pcm := make([]int16, frameSize*channels)
		for j := range pcm {
			pcm[j] = int16(8000 * math.Sin(2*math.Pi*freq*float64(j)/float64(sampleRate)))
		}

		n, err := enc.Encode(pcm, packetBuf)
		if err != nil {
			t.Fatalf("Frame %d: Encode failed: %v", i, err)
		}

		if i%20 == 0 {
			_, err = dec.Decode(nil, decoded, true)
		} else {
			_, err = dec.Decode(packetBuf[:n], decoded, false)
		}

		if err != nil {
			t.Fatalf("Frame %d: Decode failed: %v", i, err)
		}

		if i%1000 == 0 && i > 0 {
			t.Logf("Processed %d frames", i)
		}
	}

	t.Logf("Test completed successfully")
}
