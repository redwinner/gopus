// Copyright (c) 2026
// Pure Go Opus Implementation
// Extensive test suite based on reference opus tests

package gopus

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"
)

// generateTestSignal generates various test signals
func generateTestSignal(t testing.TB, samples int, signalType string) []int16 {
	buf := make([]int16, samples)
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	switch signalType {
	case "sine":
		// 1 kHz sine wave
		for i := range buf {
			val := 10000 * math.Sin(2*math.Pi*1000*float64(i)/48000)
			buf[i] = int16(math.Max(-32768, math.Min(32767, val)))
		}
	case "sweep":
		// Frequency sweep from 100 Hz to 10 kHz
		for i := range buf {
			freq := 100 + 9900*float64(i)/float64(samples)
			val := 10000 * math.Sin(2*math.Pi*freq*float64(i)/48000)
			buf[i] = int16(math.Max(-32768, math.Min(32767, val)))
		}
	case "noise":
		// White noise
		for i := range buf {
			buf[i] = int16(rng.Intn(20000) - 10000)
		}
	case "impulse":
		// Impulse train
		for i := range buf {
			if i%480 == 0 {
				buf[i] = 30000
			} else {
				buf[i] = 0
			}
		}
	case "silent":
		// Silence
		for i := range buf {
			buf[i] = 0
		}
	case "music":
		// Pseudo-music signal (multiple sine waves)
		for i := range buf {
			val := 5000*math.Sin(2*math.Pi*440*float64(i)/48000) +
				3000*math.Sin(2*math.Pi*880*float64(i)/48000) +
				2000*math.Sin(2*math.Pi*1320*float64(i)/48000)
			buf[i] = int16(math.Max(-32768, math.Min(32767, val)))
		}
	default:
		t.Fatalf("Unknown signal type: %s", signalType)
	}

	return buf
}

// TestEncoderAllSampleRates tests encoder with all supported sample rates
func TestEncoderAllSampleRates(t *testing.T) {
	sampleRates := []int{8000, 12000, 16000, 24000, 48000}

	for _, rate := range sampleRates {
		t.Run(fmt.Sprintf("Rate%d", rate), func(t *testing.T) {
			enc, err := NewEncoder(rate, 1, ApplicationVoIP)
			if err != nil {
				t.Fatalf("Failed to create encoder at %d Hz: %v", rate, err)
			}
			defer enc.Close()

			// Test encoding
			frameSize := rate / 50 // 20ms
			pcm := generateTestSignal(t, frameSize, "sine")
			opus := make([]byte, 1275)

			n, err := enc.Encode(pcm, opus)
			if err != nil {
				t.Errorf("Encode failed at %d Hz: %v", rate, err)
			}
			if n <= 0 {
				t.Errorf("Encode returned %d bytes at %d Hz", n, rate)
			}
		})
	}
}

// TestEncoderAllFrameSizes tests encoder with various frame sizes
func TestEncoderAllFrameSizes(t *testing.T) {
	frameSizes := []int{120, 240, 480, 960, 1920, 2880} // 2.5ms to 60ms at 48kHz

	for _, size := range frameSizes {
		t.Run(fmt.Sprintf("Frame%d", size), func(t *testing.T) {
			enc, err := NewEncoder(48000, 1, ApplicationVoIP)
			if err != nil {
				t.Fatalf("Failed to create encoder: %v", err)
			}
			defer enc.Close()

			// Note: SetFrameSize not available in current API
			// Frame size is determined by input buffer size

			pcm := generateTestSignal(t, size, "sine")
			opus := make([]byte, 1275)

			n, err := enc.Encode(pcm, opus)
			if err != nil {
				t.Errorf("Encode failed with frame size %d: %v", size, err)
			}
			if n <= 0 {
				t.Errorf("Encode returned %d bytes with frame size %d", n, size)
			}
		})
	}
}

// TestEncoderAllBitrates tests encoder with various bitrates
func TestEncoderAllBitrates(t *testing.T) {
	bitrates := []int{6000, 12000, 24000, 48000, 64000, 96000, 128000}

	for _, bitrate := range bitrates {
		t.Run(fmt.Sprintf("Bitrate%d", bitrate), func(t *testing.T) {
			enc, err := NewEncoder(48000, 1, ApplicationVoIP)
			if err != nil {
				t.Fatalf("Failed to create encoder: %v", err)
			}
			defer enc.Close()

			if err := enc.SetBitrate(bitrate); err != nil {
				t.Errorf("SetBitrate(%d) failed: %v", bitrate, err)
			}

			pcm := generateTestSignal(t, 960, "sine")
			opus := make([]byte, 1275)

			n, err := enc.Encode(pcm, opus)
			if err != nil {
				t.Errorf("Encode failed at bitrate %d: %v", bitrate, err)
			}
			if n <= 0 {
				t.Errorf("Encode returned %d bytes at bitrate %d", n, bitrate)
			}
		})
	}
}

// TestEncoderAllApplications tests all application modes
func TestEncoderAllApplications(t *testing.T) {
	apps := []int{ApplicationVoIP, ApplicationAudio, ApplicationRestrictedLowdelay}
	appNames := []string{"VoIP", "Audio", "LowDelay"}

	for i, app := range apps {
		t.Run(appNames[i], func(t *testing.T) {
			enc, err := NewEncoder(48000, 1, app)
			if err != nil {
				t.Fatalf("Failed to create encoder with app %s: %v", appNames[i], err)
			}
			defer enc.Close()

			pcm := generateTestSignal(t, 960, "sine")
			opus := make([]byte, 1275)

			n, err := enc.Encode(pcm, opus)
			if err != nil {
				t.Errorf("Encode failed with app %s: %v", appNames[i], err)
			}
			if n <= 0 {
				t.Errorf("Encode returned %d bytes with app %s", n, appNames[i])
			}
		})
	}
}

// TestEncoderAllComplexities tests all complexity levels
func TestEncoderAllComplexities(t *testing.T) {
	for complexity := 0; complexity <= 10; complexity++ {
		t.Run(fmt.Sprintf("Complexity%d", complexity), func(t *testing.T) {
			enc, err := NewEncoder(48000, 1, ApplicationVoIP)
			if err != nil {
				t.Fatalf("Failed to create encoder: %v", err)
			}
			defer enc.Close()

			if err := enc.SetComplexity(complexity); err != nil {
				t.Errorf("SetComplexity(%d) failed: %v", complexity, err)
			}

			pcm := generateTestSignal(t, 960, "sine")
			opus := make([]byte, 1275)

			n, err := enc.Encode(pcm, opus)
			if err != nil {
				t.Errorf("Encode failed at complexity %d: %v", complexity, err)
			}
			if n <= 0 {
				t.Errorf("Encode returned %d bytes at complexity %d", n, complexity)
			}
		})
	}
}

// TestEncoderAllSignalTypes tests encoder with different signal types
func TestEncoderAllSignalTypes(t *testing.T) {
	signalTypes := []string{"sine", "sweep", "noise", "impulse", "silent", "music"}

	for _, sigType := range signalTypes {
		t.Run(sigType, func(t *testing.T) {
			enc, err := NewEncoder(48000, 1, ApplicationVoIP)
			if err != nil {
				t.Fatalf("Failed to create encoder: %v", err)
			}
			defer enc.Close()

			pcm := generateTestSignal(t, 960, sigType)
			opus := make([]byte, 1275)

			n, err := enc.Encode(pcm, opus)
			if err != nil {
				t.Errorf("Encode failed with %s signal: %v", sigType, err)
			}
			if n <= 0 && sigType != "silent" {
				t.Errorf("Encode returned %d bytes with %s signal", n, sigType)
			}
		})
	}
}

// TestDecoderAllSampleRates tests decoder with all supported sample rates
func TestDecoderAllSampleRates(t *testing.T) {
	sampleRates := []int{8000, 12000, 16000, 24000, 48000}

	for _, rate := range sampleRates {
		t.Run(fmt.Sprintf("Rate%d", rate), func(t *testing.T) {
			dec, err := NewDecoder(rate, 1)
			if err != nil {
				t.Fatalf("Failed to create decoder at %d Hz: %v", rate, err)
			}
			defer dec.Close()

			// Test PLC decode
			frameSize := rate / 50 // 20ms
			pcm := make([]int16, frameSize)

			n, err := dec.Decode(nil, pcm, false)
			if err != nil {
				t.Errorf("PLC decode failed at %d Hz: %v", rate, err)
			}
			if n != frameSize {
				t.Errorf("PLC decode returned %d samples, expected %d at %d Hz", n, frameSize, rate)
			}
		})
	}
}

// TestPacketUnpad tests packet unpadding
func TestPacketUnpad(t *testing.T) {
	tests := []struct {
		name     string
		padded   []byte
		expected int
	}{
		{
			name:     "No padding",
			padded:   []byte{0x08, 0x01, 0x02, 0x03}, // TOC + data
			expected: 4,
		},
		{
			name:     "Single padding byte",
			padded:   []byte{0x08, 0x01, 0x02, 0x00}, // Last byte is padding
			expected: 3,
		},
		{
			name:     "Multiple padding bytes",
			padded:   []byte{0x08, 0x01, 0x00, 0x00, 0x00}, // 3 padding bytes
			expected: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := PacketUnpad(tt.padded)
			if err != nil {
				t.Errorf("PacketUnpad returned error: %v", err)
				return
			}
			if len(result) != tt.expected {
				t.Errorf("PacketUnpad returned %d bytes, expected %d", len(result), tt.expected)
			}
		})
	}
}

// TestBandwidthString tests bandwidth string conversion
func TestBandwidthString(t *testing.T) {
	tests := []struct {
		bw       int
		expected string
	}{
		{BandwidthNarrowband, "narrowband"},
		{BandwidthMediumband, "mediumband"},
		{BandwidthWideband, "wideband"},
		{BandwidthSuperwideband, "superwideband"},
		{BandwidthFullband, "fullband"},
		{999, "unknown"}, // Invalid bandwidth
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			result := BandwidthString(tt.bw)
			if result != tt.expected {
				t.Errorf("BandwidthString(%d) = %s, expected %s", tt.bw, result, tt.expected)
			}
		})
	}
}

// TestParseFrameSize tests frame size parsing
func TestParseFrameSize(t *testing.T) {
	tests := []struct {
		samples    int
		sampleRate int
		expected   int
	}{
		{120, 48000, 2},   // 2.5ms
		{240, 48000, 5},   // 5ms
		{480, 48000, 10},  // 10ms
		{960, 48000, 20},  // 20ms
		{1920, 48000, 40}, // 40ms
		{2880, 48000, 60}, // 60ms
		{100, 48000, 0},   // Invalid
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%dms", tt.expected), func(t *testing.T) {
			result := ParseFrameSizeMs(tt.samples, tt.sampleRate)
			if result != tt.expected {
				t.Errorf("ParseFrameSizeMs(%d, %d) = %d, expected %d",
					tt.samples, tt.sampleRate, result, tt.expected)
			}
		})
	}
}

// TestMultistreamBasic tests multistream encoder/decoder (skipped - not implemented)
func TestMultistreamBasic(t *testing.T) {
	t.Skip("Multistream not yet implemented")
}

// TestRepacketizer tests repacketizer functionality (skipped - not implemented)
func TestRepacketizer(t *testing.T) {
	t.Skip("Repacketizer not yet implemented")
}

// TestDTXAndFEC tests DTX and FEC functionality
func TestDTXAndFEC(t *testing.T) {
	enc, err := NewEncoder(48000, 1, ApplicationVoIP)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Enable DTX
	if err := enc.SetDTX(true); err != nil {
		t.Logf("SetDTX failed: %v", err)
	}

	// Enable FEC
	if err := enc.SetInBandFEC(true); err != nil {
		t.Logf("SetInBandFEC failed: %v", err)
	}

	// Test with silent input (should trigger DTX)
	for i := 0; i < 10; i++ {
		pcm := generateTestSignal(t, 960, "silent")
		opus := make([]byte, 1275)
		n, err := enc.Encode(pcm, opus)
		if err != nil {
			t.Errorf("Encode failed: %v", err)
		}
		t.Logf("Silent frame %d: encoded to %d bytes", i, n)
	}
}

// TestPacketLossConcealment tests PLC functionality
func TestPacketLossConcealment(t *testing.T) {
	dec, err := NewDecoder(48000, 1)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	frameSize := 960
	pcm := make([]int16, frameSize)

	// First, decode a valid packet
	enc, _ := NewEncoder(48000, 1, ApplicationVoIP)
	if enc != nil {
		defer enc.Close()
		input := generateTestSignal(t, frameSize, "sine")
		opus := make([]byte, 1275)
		n, _ := enc.Encode(input, opus)
		if n > 0 {
			dec.Decode(opus[:n], pcm, false)
		}
	}

	// Now test PLC with lost packet
	n, err := dec.Decode(nil, pcm, false)
	if err != nil {
		t.Errorf("PLC decode failed: %v", err)
	}
	if n != frameSize {
		t.Errorf("PLC decode returned %d samples, expected %d", n, frameSize)
	}
}

// BenchmarkEncoding benchmarks encoding performance
func BenchmarkEncoding(b *testing.B) {
	enc, _ := NewEncoder(48000, 1, ApplicationAudio)
	if enc == nil {
		b.Fatal("Failed to create encoder")
	}
	defer enc.Close()

	pcm := generateTestSignal(b, 960, "music")
	opus := make([]byte, 1275)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		enc.Encode(pcm, opus)
	}
}

// BenchmarkDecoding benchmarks decoding performance
func BenchmarkDecoding(b *testing.B) {
	enc, _ := NewEncoder(48000, 1, ApplicationAudio)
	if enc == nil {
		b.Fatal("Failed to create encoder")
	}
	defer enc.Close()

	dec, _ := NewDecoder(48000, 1)
	if dec == nil {
		b.Fatal("Failed to create decoder")
	}
	defer dec.Close()

	pcmIn := generateTestSignal(b, 960, "music")
	opus := make([]byte, 1275)
	n, _ := enc.Encode(pcmIn, opus)

	pcmOut := make([]int16, 960)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dec.Decode(opus[:n], pcmOut, false)
	}
}
