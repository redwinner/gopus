// Copyright (c) 2026
// Pure Go Opus Implementation
// Tests for decoder

package gopus

import (
	"testing"
)

func TestNewDecoder(t *testing.T) {
	tests := []struct {
		name        string
		sampleRate  int
		channels    int
		expectError bool
	}{
		{
			name:        "Valid decoder 48kHz stereo",
			sampleRate:  48000,
			channels:    2,
			expectError: false,
		},
		{
			name:        "Valid decoder 48kHz mono",
			sampleRate:  48000,
			channels:    1,
			expectError: false,
		},
		{
			name:        "Valid decoder 16kHz mono",
			sampleRate:  16000,
			channels:    1,
			expectError: false,
		},
		{
			name:        "Valid decoder 8kHz mono",
			sampleRate:  8000,
			channels:    1,
			expectError: false,
		},
		{
			name:        "Invalid sample rate",
			sampleRate:  44100,
			channels:    2,
			expectError: true,
		},
		{
			name:        "Invalid channels",
			sampleRate:  48000,
			channels:    3,
			expectError: true,
		},
		{
			name:        "Zero sample rate",
			sampleRate:  0,
			channels:    2,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dec, err := NewDecoder(tt.sampleRate, tt.channels)
			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				} else {
					if dec == nil {
						t.Error("Expected decoder but got nil")
					} else {
						dec.Close()
					}
				}
			}
		})
	}
}

func TestDecoderDecode(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	// Test PLC (empty packet)
	t.Run("PLC decode", func(t *testing.T) {
		pcm := make([]int16, 960*2) // stereo needs 2x samples
		n, err := dec.Decode([]byte{}, pcm, false)
		if err != nil {
			t.Errorf("PLC Decode failed: %v", err)
		}
		if n != 960 {
			t.Errorf("PLC Decode returned %d samples, expected 960", n)
		}
	})

	// Test with valid packet (simplified)
	t.Run("Basic decode", func(t *testing.T) {
		// Create a minimal opus packet
		// TOC byte for CELT mode, 20ms, stereo
		data := []byte{0x88 | 0x04} // CELT mode (0x80), 20ms (0x08), stereo (0x04)
		pcm := make([]int16, 960*2) // stereo needs 2x samples
		n, err := dec.Decode(data, pcm, false)
		if err != nil {
			t.Errorf("Decode failed: %v", err)
		}
		if n != 960 {
			t.Errorf("Decode returned %d samples, expected 960", n)
		}
	})

	// Test empty output buffer
	t.Run("Empty output", func(t *testing.T) {
		data := []byte{0x80}
		_, err := dec.Decode(data, []int16{}, false)
		if err == nil {
			t.Error("Decode with empty output should have failed")
		}
	})
}

func TestDecoderSetGain(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	// Valid gain values
	t.Run("Valid gain", func(t *testing.T) {
		for _, gain := range []int{-32768, -1000, 0, 1000, 32767} {
			if err := dec.SetGain(gain); err != nil {
				t.Errorf("SetGain(%d) failed: %v", gain, err)
			}
			if dec.GetGain() != gain {
				t.Errorf("GetGain returned %d, expected %d", dec.GetGain(), gain)
			}
		}
	})

	// Invalid gain values
	t.Run("Invalid gain", func(t *testing.T) {
		if err := dec.SetGain(-32769); err == nil {
			t.Error("SetGain(-32769) should have failed")
		}
		if err := dec.SetGain(32768); err == nil {
			t.Error("SetGain(32768) should have failed")
		}
	})
}

func TestDecoderReset(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	// Decode something to change state
	pcm := make([]int16, 960*2) // stereo needs 2x samples
	dec.Decode([]byte{}, pcm, false)
	dec.SetGain(1000)

	// Reset
	if err := dec.Reset(); err != nil {
		t.Errorf("Reset failed: %v", err)
	}

	// Verify decoder is still usable
	_, err = dec.Decode([]byte{}, pcm, false)
	if err != nil {
		t.Errorf("Decode after reset failed: %v", err)
	}
}

func TestDecoderGetters(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	// Test GetSampleRate
	t.Run("GetSampleRate", func(t *testing.T) {
		if dec.GetSampleRate() != 48000 {
			t.Errorf("GetSampleRate returned %d, expected 48000", dec.GetSampleRate())
		}
	})

	// Test GetChannels
	t.Run("GetChannels", func(t *testing.T) {
		if dec.GetChannels() != 2 {
			t.Errorf("GetChannels returned %d, expected 2", dec.GetChannels())
		}
	})

	// Test GetLastPacketDuration
	t.Run("GetLastPacketDuration", func(t *testing.T) {
		// Initially should be 0
		if dec.GetLastPacketDuration() != 0 {
			t.Errorf("GetLastPacketDuration returned %d, expected 0", dec.GetLastPacketDuration())
		}

		// After decoding, should be updated
		pcm := make([]int16, 960*2) // stereo needs 2x samples
		dec.Decode([]byte{0x88}, pcm, false)
		if dec.GetLastPacketDuration() != 960 {
			t.Errorf("GetLastPacketDuration returned %d, expected 960", dec.GetLastPacketDuration())
		}
	})
}

func TestPCMSoftClip(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	t.Run("Soft clip within range", func(t *testing.T) {
		pcm := []float32{0.5, -0.5, 0.25, -0.25}
		dec.PCMSoftClip(pcm, 2)
		// Should not change much when within range
		for i, v := range pcm {
			if v < -1.0 || v > 1.0 {
				t.Errorf("Sample %d out of range: %f", i, v)
			}
		}
	})

	t.Run("Soft clip outside range", func(t *testing.T) {
		pcm := []float32{1.5, -1.5, 2.0, -2.0}
		dec.PCMSoftClip(pcm, 2)
		// Should be clipped
		for i, v := range pcm {
			if v < -1.0 || v > 1.0 {
				t.Errorf("Sample %d out of range after clip: %f", i, v)
			}
		}
	})
}

func TestParseBandwidth(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	tests := []struct {
		toc      byte
		expected int
	}{
		{0x80, BandwidthMediumband}, // CELT
		{0xA0, BandwidthWideband},
		{0xC0, BandwidthSuperwideband},
		{0xE0, BandwidthFullband},
		{0x00, BandwidthNarrowband}, // SILK/hybrid
		{0x10, BandwidthMediumband},
		{0x20, BandwidthWideband},
		{0x30, BandwidthSuperwideband},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			result := dec.parseBandwidth(tt.toc)
			if result != tt.expected {
				t.Errorf("parseBandwidth(0x%02X) = %d, expected %d", tt.toc, result, tt.expected)
			}
		})
	}
}

func TestParseFrameSizeMs(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("Failed to create decoder: %v", err)
	}
	defer dec.Close()

	tests := []struct {
		toc      byte
		expected int
	}{
		{0x80, 10},  // CELT 10ms
		{0x88, 20},  // CELT 20ms
		{0x90, 40},  // CELT 40ms
		{0x98, 60},  // CELT 60ms
		{0x60, 10},  // SILK 10ms
		{0x68, 20},  // SILK 20ms
		{0x00, 10},  // Hybrid/SILK 10ms
		{0x08, 20},  // Hybrid/SILK 20ms
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			result := dec.parseFrameSizeMs(tt.toc)
			if result != tt.expected {
				t.Errorf("parseFrameSizeMs(0x%02X) = %d, expected %d", tt.toc, result, tt.expected)
			}
		})
	}
}
