// Copyright (c) 2026
// Pure Go Opus Implementation
// Tests for encoder

package gopus

import (
	"testing"
)

func TestNewEncoder(t *testing.T) {
	tests := []struct {
		name        string
		sampleRate  int
		channels    int
		application int
		expectError bool
	}{
		{
			name:        "Valid encoder 48kHz stereo audio",
			sampleRate:  48000,
			channels:    2,
			application: ApplicationAudio,
			expectError: false,
		},
		{
			name:        "Valid encoder 48kHz mono VoIP",
			sampleRate:  48000,
			channels:    1,
			application: ApplicationVoIP,
			expectError: false,
		},
		{
			name:        "Valid encoder 16kHz mono lowdelay",
			sampleRate:  16000,
			channels:    1,
			application: ApplicationRestrictedLowdelay,
			expectError: false,
		},
		{
			name:        "Invalid sample rate",
			sampleRate:  44100,
			channels:    2,
			application: ApplicationAudio,
			expectError: true,
		},
		{
			name:        "Invalid channels",
			sampleRate:  48000,
			channels:    3,
			application: ApplicationAudio,
			expectError: true,
		},
		{
			name:        "Invalid application",
			sampleRate:  48000,
			channels:    2,
			application: 999,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			enc, err := NewEncoder(tt.sampleRate, tt.channels, tt.application)
			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				} else {
					if enc == nil {
						t.Error("Expected encoder but got nil")
					} else {
						enc.Close()
					}
				}
			}
		})
	}
}

func TestEncoderSetters(t *testing.T) {
	enc, err := NewEncoder(48000, 2, ApplicationAudio)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Test SetBitrate
	t.Run("SetBitrate", func(t *testing.T) {
		// Valid values
		if err := enc.SetBitrate(64000); err != nil {
			t.Errorf("SetBitrate(64000) failed: %v", err)
		}
		if err := enc.SetBitrate(AutoBandwidth); err != nil {
			t.Errorf("SetBitrate(Auto) failed: %v", err)
		}
		if err := enc.SetBitrate(BitrateMax); err != nil {
			t.Errorf("SetBitrate(Max) failed: %v", err)
		}
		// Invalid values
		if err := enc.SetBitrate(100); err == nil {
			t.Error("SetBitrate(100) should have failed")
		}
		if err := enc.SetBitrate(1000000); err == nil {
			t.Error("SetBitrate(1000000) should have failed")
		}
	})

	// Test SetComplexity
	t.Run("SetComplexity", func(t *testing.T) {
		// Valid values
		for c := 0; c <= 10; c++ {
			if err := enc.SetComplexity(c); err != nil {
				t.Errorf("SetComplexity(%d) failed: %v", c, err)
			}
		}
		// Invalid values
		if err := enc.SetComplexity(-1); err == nil {
			t.Error("SetComplexity(-1) should have failed")
		}
		if err := enc.SetComplexity(11); err == nil {
			t.Error("SetComplexity(11) should have failed")
		}
	})

	// Test SetApplication
	t.Run("SetApplication", func(t *testing.T) {
		if err := enc.SetApplication(ApplicationVoIP); err != nil {
			t.Errorf("SetApplication(VoIP) failed: %v", err)
		}
		if err := enc.SetApplication(ApplicationAudio); err != nil {
			t.Errorf("SetApplication(Audio) failed: %v", err)
		}
		if err := enc.SetApplication(ApplicationRestrictedLowdelay); err != nil {
			t.Errorf("SetApplication(Lowdelay) failed: %v", err)
		}
		if err := enc.SetApplication(999); err == nil {
			t.Error("SetApplication(999) should have failed")
		}
	})

	// Test SetMaxBandwidth
	t.Run("SetMaxBandwidth", func(t *testing.T) {
		bandwidths := []int{
			AutoBandwidth,
			BandwidthNarrowband,
			BandwidthMediumband,
			BandwidthWideband,
			BandwidthSuperwideband,
			BandwidthFullband,
		}
		for _, bw := range bandwidths {
			if err := enc.SetMaxBandwidth(bw); err != nil {
				t.Errorf("SetMaxBandwidth(%d) failed: %v", bw, err)
			}
		}
		if err := enc.SetMaxBandwidth(999); err == nil {
			t.Error("SetMaxBandwidth(999) should have failed")
		}
	})

	// Test SetPacketLossPerc
	t.Run("SetPacketLossPerc", func(t *testing.T) {
		for p := 0; p <= 100; p++ {
			if err := enc.SetPacketLossPerc(p); err != nil {
				t.Errorf("SetPacketLossPerc(%d) failed: %v", p, err)
			}
		}
		if err := enc.SetPacketLossPerc(-1); err == nil {
			t.Error("SetPacketLossPerc(-1) should have failed")
		}
		if err := enc.SetPacketLossPerc(101); err == nil {
			t.Error("SetPacketLossPerc(101) should have failed")
		}
	})
}

func TestEncoderEncode(t *testing.T) {
	enc, err := NewEncoder(48000, 2, ApplicationAudio)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Test basic encoding
	t.Run("Basic encode", func(t *testing.T) {
		pcm := make([]int16, 960) // 20ms @ 48kHz stereo
		opusData := make([]byte, 1275)

		n, err := enc.Encode(pcm, opusData)
		if err != nil {
			t.Errorf("Encode failed: %v", err)
		}
		if n <= 0 {
			t.Errorf("Encode returned %d bytes, expected > 0", n)
		}
	})

	// Test empty input
	t.Run("Empty input", func(t *testing.T) {
		opusData := make([]byte, 1275)
		_, err := enc.Encode([]int16{}, opusData)
		if err == nil {
			t.Error("Encode with empty input should have failed")
		}
	})

	// Test empty output
	t.Run("Empty output", func(t *testing.T) {
		pcm := make([]int16, 960)
		_, err := enc.Encode(pcm, []byte{})
		if err == nil {
			t.Error("Encode with empty output should have failed")
		}
	})
}

func TestEncoderReset(t *testing.T) {
	enc, err := NewEncoder(48000, 2, ApplicationAudio)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Modify some state
	enc.SetBitrate(128000)
	enc.SetComplexity(5)

	// Reset
	if err := enc.Reset(); err != nil {
		t.Errorf("Reset failed: %v", err)
	}

	// Verify encoder is still usable
	pcm := make([]int16, 960)
	opusData := make([]byte, 1275)
	_, err = enc.Encode(pcm, opusData)
	if err != nil {
		t.Errorf("Encode after reset failed: %v", err)
	}
}

func TestEncoderGetters(t *testing.T) {
	enc, err := NewEncoder(48000, 2, ApplicationAudio)
	if err != nil {
		t.Fatalf("Failed to create encoder: %v", err)
	}
	defer enc.Close()

	// Test GetBitrate
	t.Run("GetBitrate", func(t *testing.T) {
		// Default should return auto-derived bitrate
		bitrate := enc.GetBitrate()
		if bitrate <= 0 {
			t.Errorf("GetBitrate returned %d, expected > 0", bitrate)
		}

		// Set specific bitrate
		enc.SetBitrate(64000)
		bitrate = enc.GetBitrate()
		if bitrate != 64000 {
			t.Errorf("GetBitrate returned %d, expected 64000", bitrate)
		}
	})

	// Test GetComplexity
	t.Run("GetComplexity", func(t *testing.T) {
		enc.SetComplexity(5)
		if enc.GetComplexity() != 5 {
			t.Errorf("GetComplexity returned %d, expected 5", enc.GetComplexity())
		}
	})

	// Test GetApplication
	t.Run("GetApplication", func(t *testing.T) {
		if enc.GetApplication() != ApplicationAudio {
			t.Errorf("GetApplication returned %d, expected Audio", enc.GetApplication())
		}
	})

	// Test GetMaxBandwidth
	t.Run("GetMaxBandwidth", func(t *testing.T) {
		enc.SetMaxBandwidth(BandwidthWideband)
		if enc.GetMaxBandwidth() != BandwidthWideband {
			t.Errorf("GetMaxBandwidth returned %d, expected Wideband", enc.GetMaxBandwidth())
		}
	})

	// Test GetVBR/GetVBRConstraint
	t.Run("GetVBR", func(t *testing.T) {
		enc.SetVBR(false)
		if enc.GetVBR() != false {
			t.Error("GetVBR should return false")
		}
		enc.SetVBR(true)
		if enc.GetVBR() != true {
			t.Error("GetVBR should return true")
		}
	})

	// Test GetPacketLossPerc
	t.Run("GetPacketLossPerc", func(t *testing.T) {
		enc.SetPacketLossPerc(10)
		if enc.GetPacketLossPerc() != 10 {
			t.Errorf("GetPacketLossPerc returned %d, expected 10", enc.GetPacketLossPerc())
		}
	})

	// Test GetDTX
	t.Run("GetDTX", func(t *testing.T) {
		enc.SetDTX(true)
		if enc.GetDTX() != true {
			t.Error("GetDTX should return true")
		}
	})
}
