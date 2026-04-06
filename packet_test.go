// Copyright (c) 2026
// Pure Go Opus Implementation
// Tests for packet parsing

package gopus

import (
	"testing"
)

func TestPacketGetSamplesPerFrame(t *testing.T) {
	tests := []struct {
		name       string
		data       []byte
		sampleRate int
		expected   int
	}{
		{
			name:       "CELT 10ms @ 48kHz",
			data:       []byte{0x80}, // CELT mode, 10ms
			sampleRate: 48000,
			expected:   480,
		},
		{
			name:       "CELT 20ms @ 48kHz",
			data:       []byte{0x88}, // CELT mode, 20ms
			sampleRate: 48000,
			expected:   960,
		},
		{
			name:       "SILK-only 10ms @ 8kHz",
			data:       []byte{0x60}, // SILK-only
			sampleRate: 8000,
			expected:   80,
		},
		{
			name:       "Empty packet",
			data:       []byte{},
			sampleRate: 48000,
			expected:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := PacketGetSamplesPerFrame(tt.data, tt.sampleRate)
			if result != tt.expected {
				t.Errorf("PacketGetSamplesPerFrame() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestPacketGetBandwidth(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		expected int
	}{
		{
			name:     "CELT mediumband",
			data:     []byte{0x80},
			expected: BandwidthMediumband,
		},
		{
			name:     "CELT wideband",
			data:     []byte{0xA0},
			expected: BandwidthWideband,
		},
		{
			name:     "CELT fullband",
			data:     []byte{0xE0},
			expected: BandwidthFullband,
		},
		{
			name:     "SILK narrowband",
			data:     []byte{0x00},
			expected: BandwidthNarrowband,
		},
		{
			name:     "Empty packet",
			data:     []byte{},
			expected: AutoBandwidth,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := PacketGetBandwidth(tt.data)
			if result != tt.expected {
				t.Errorf("PacketGetBandwidth() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestPacketGetNbChannels(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		expected int
	}{
		{
			name:     "Mono",
			data:     []byte{0x00},
			expected: 1,
		},
		{
			name:     "Stereo",
			data:     []byte{0x04},
			expected: 2,
		},
		{
			name:     "Empty packet",
			data:     []byte{},
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := PacketGetNbChannels(tt.data)
			if result != tt.expected {
				t.Errorf("PacketGetNbChannels() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestPacketGetNbFrames(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		expected int
	}{
		{
			name:     "One frame",
			data:     []byte{0x00},
			expected: 1,
		},
		{
			name:     "Two CBR frames",
			data:     []byte{0x01},
			expected: 2,
		},
		{
			name:     "Two VBR frames",
			data:     []byte{0x02},
			expected: 2,
		},
		{
			name:     "Multiple frames",
			data:     []byte{0x03, 0x02}, // 3 frames (2 in lower 6 bits)
			expected: 2,
		},
		{
			name:     "Empty packet",
			data:     []byte{},
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := PacketGetNbFrames(tt.data)
			if result != tt.expected {
				t.Errorf("PacketGetNbFrames() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	tests := []struct {
		name         string
		data         []byte
		expectedSize int16
		expectedBytes int
		expectError  bool
	}{
		{
			name:         "Small size (1 byte)",
			data:         []byte{100},
			expectedSize: 100,
			expectedBytes: 1,
			expectError:  false,
		},
		{
			name:         "Large size (2 bytes)",
			data:         []byte{252, 10},
			expectedSize: 252 + 4*10,
			expectedBytes: 2,
			expectError:  false,
		},
		{
			name:         "Empty data",
			data:         []byte{},
			expectError:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			size, bytes, err := parseSize(tt.data, 0, len(tt.data))
			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if size != tt.expectedSize {
					t.Errorf("parseSize() size = %v, want %v", size, tt.expectedSize)
				}
				if bytes != tt.expectedBytes {
					t.Errorf("parseSize() bytes = %v, want %v", bytes, tt.expectedBytes)
				}
			}
		})
	}
}

func TestIsValidSampleRate(t *testing.T) {
	tests := []struct {
		rate     int
		expected bool
	}{
		{8000, true},
		{12000, true},
		{16000, true},
		{24000, true},
		{48000, true},
		{44100, false},
		{0, false},
		{96000, false},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			result := IsValidSampleRate(tt.rate)
			if result != tt.expected {
				t.Errorf("IsValidSampleRate(%d) = %v, want %v", tt.rate, result, tt.expected)
			}
		})
	}
}

func TestIsValidChannels(t *testing.T) {
	tests := []struct {
		channels int
		expected bool
	}{
		{1, true},
		{2, true},
		{0, false},
		{3, false},
		{-1, false},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			result := IsValidChannels(tt.channels)
			if result != tt.expected {
				t.Errorf("IsValidChannels(%d) = %v, want %v", tt.channels, result, tt.expected)
			}
		})
	}
}

func TestStrError(t *testing.T) {
	tests := []struct {
		code     int
		expected string
	}{
		{OK, "success"},
		{BadArg, "invalid argument"},
		{BufferTooSmall, "buffer too small"},
		{InternalError, "internal error"},
		{InvalidPacket, "invalid packet"},
		{-999, "unknown error"},
	}

	for _, tt := range tests {
		t.Run("", func(t *testing.T) {
			result := StrError(tt.code)
			if result != tt.expected {
				t.Errorf("StrError(%d) = %v, want %v", tt.code, result, tt.expected)
			}
		})
	}
}
