// Copyright (c) 2026
// Pure Go Opus Implementation
// Repacketizer tests

package gopus

import (
	"bytes"
	"testing"
)

func TestNewRepacketizer(t *testing.T) {
	r := NewRepacketizer()
	if r == nil {
		t.Fatal("Failed to create repacketizer")
	}
	if r.MaxFrames != 48 {
		t.Errorf("MaxFrames = %d, expected 48", r.MaxFrames)
	}
}

func TestRepacketizerAddFrame(t *testing.T) {
	r := NewRepacketizer()
	
	// Add first frame
	frame1 := []byte{0x80, 0x01, 0x02} // CELT mode frame
	if err := r.AddFrame(frame1); err != nil {
		t.Errorf("Failed to add first frame: %v", err)
	}
	
	// Add second frame with same TOC
	frame2 := []byte{0x80, 0x03, 0x04}
	if err := r.AddFrame(frame2); err != nil {
		t.Errorf("Failed to add second frame: %v", err)
	}
	
	// Try to add frame with different TOC
	frame3 := []byte{0x00, 0x05, 0x06} // Different mode
	if err := r.AddFrame(frame3); err == nil {
		t.Error("Should reject frame with different TOC")
	}
}

func TestRepacketizerSingleFrame(t *testing.T) {
	r := NewRepacketizer()
	
	frame := []byte{0x80, 0x01, 0x02, 0x03}
	if err := r.AddFrame(frame); err != nil {
		t.Fatalf("Failed to add frame: %v", err)
	}
	
	packet, err := r.GetPacket()
	if err != nil {
		t.Fatalf("Failed to get packet: %v", err)
	}
	
	// Single frame should be returned as-is
	if !bytes.Equal(packet, frame) {
		t.Error("Single frame packet should be unchanged")
	}
}

func TestRepacketizerTwoFramesCBR(t *testing.T) {
	r := NewRepacketizer()
	
	// Two frames of same size (CBR)
	frame1 := []byte{0x80, 0x01, 0x02, 0x03}
	frame2 := []byte{0x80, 0x04, 0x05, 0x06}
	
	if err := r.AddFrame(frame1); err != nil {
		t.Fatalf("Failed to add frame1: %v", err)
	}
	if err := r.AddFrame(frame2); err != nil {
		t.Fatalf("Failed to add frame2: %v", err)
	}
	
	packet, err := r.GetPacket()
	if err != nil {
		t.Fatalf("Failed to get packet: %v", err)
	}
	
	if len(packet) == 0 {
		t.Error("Empty packet")
	}
	
	// Should be mode 1 (two CBR frames)
	if packet[0]&0x03 != 0x01 {
		t.Errorf("Expected mode 1, got mode %d", packet[0]&0x03)
	}
}

func TestRepacketizerReset(t *testing.T) {
	r := NewRepacketizer()
	
	frame := []byte{0x80, 0x01}
	r.AddFrame(frame)
	
	r.Reset()
	
	if r.FrameCount != 0 {
		t.Errorf("FrameCount = %d after reset, expected 0", r.FrameCount)
	}
	
	_, err := r.GetPacket()
	if err == nil {
		t.Error("Should fail to get packet after reset")
	}
}

func TestSplitPacketSingleFrame(t *testing.T) {
	packet := []byte{0x80, 0x01, 0x02}
	
	frames, err := SplitPacket(packet)
	if err != nil {
		t.Fatalf("Failed to split packet: %v", err)
	}
	
	if len(frames) != 1 {
		t.Errorf("Got %d frames, expected 1", len(frames))
	}
	
	if !bytes.Equal(frames[0], packet) {
		t.Error("Single frame should be unchanged")
	}
}

func TestSplitPacketTwoFramesCBR(t *testing.T) {
	// Create CBR packet manually
	packet := []byte{0x81} // Mode 1 (two CBR frames)
	packet = append(packet, []byte{0x01, 0x02}...) // Frame 1
	packet = append(packet, []byte{0x03, 0x04}...) // Frame 2
	
	frames, err := SplitPacket(packet)
	if err != nil {
		t.Fatalf("Failed to split packet: %v", err)
	}
	
	if len(frames) != 2 {
		t.Errorf("Got %d frames, expected 2", len(frames))
	}
	
	// Check frame sizes
	if len(frames[0]) != 3 { // TOC + 2 bytes
		t.Errorf("Frame1 size = %d, expected 3", len(frames[0]))
	}
	if len(frames[1]) != 3 {
		t.Errorf("Frame2 size = %d, expected 3", len(frames[1]))
	}
}

func TestPadPacket(t *testing.T) {
	packet := []byte{0x80, 0x01, 0x02}
	
	// Pad to larger size
	padded, err := PadPacket(packet, 10)
	if err != nil {
		t.Errorf("Failed to pad packet: %v", err)
	}
	
	if len(padded) != 10 {
		t.Errorf("Padded size = %d, expected 10", len(padded))
	}
	
	// Check original data preserved
	if !bytes.Equal(padded[:3], packet) {
		t.Error("Original data not preserved")
	}
	
	// Check padding is zeros
	for i := 3; i < len(padded); i++ {
		if padded[i] != 0 {
			t.Errorf("Padding byte %d = 0x%02X, expected 0x00", i, padded[i])
		}
	}
	
	// Try to pad to smaller size (should return original)
	padded2, _ := PadPacket(packet, 2)
	if len(padded2) != 3 {
		t.Error("Should not truncate when padding to smaller size")
	}
}

func TestEncodeSizeCompact(t *testing.T) {
	tests := []struct {
		size     int
		expected int
	}{
		{0, 1},
		{100, 1},
		{251, 1},
		{252, 2},
		{1000, 2},
	}
	
	for _, tt := range tests {
		encoded := encodeSizeCompact(tt.size)
		if len(encoded) != tt.expected {
			t.Errorf("Size %d: encoded %d bytes, expected %d", tt.size, len(encoded), tt.expected)
		}
		
		// Decode and verify
		decoded, _ := parseSizeCompact(encoded)
		if decoded != tt.size {
			t.Errorf("Size %d: decoded %d", tt.size, decoded)
		}
	}
}

func TestNewMultiStreamRepacketizer(t *testing.T) {
	msr := NewMultiStreamRepacketizer(2)
	if msr == nil {
		t.Fatal("Failed to create multistream repacketizer")
	}
	if msr.NbStreams != 2 {
		t.Errorf("NbStreams = %d, expected 2", msr.NbStreams)
	}
}

func TestMultiStreamRepacketizer(t *testing.T) {
	msr := NewMultiStreamRepacketizer(2)
	
	frame1 := []byte{0x80, 0x01, 0x02}
	frame2 := []byte{0x80, 0x03, 0x04}
	
	// Add frames to different streams
	if err := msr.AddFrame(0, frame1); err != nil {
		t.Errorf("Failed to add frame to stream 0: %v", err)
	}
	if err := msr.AddFrame(1, frame2); err != nil {
		t.Errorf("Failed to add frame to stream 1: %v", err)
	}
	
	// Get packets
	packets, err := msr.GetPackets()
	if err != nil {
		t.Fatalf("Failed to get packets: %v", err)
	}
	
	if len(packets) != 2 {
		t.Errorf("Got %d packets, expected 2", len(packets))
	}
}

func TestExtractRange(t *testing.T) {
	// Create packet with 3 frames
	r := NewRepacketizer()
	for i := 0; i < 3; i++ {
		frame := []byte{0x80, byte(i)}
		r.AddFrame(frame)
	}
	
	packet, _ := r.GetPacket()
	
	// Extract range [0, 2) - first 2 frames
	extracted, err := ExtractRange(packet, RepacketizerRange{0, 2})
	if err != nil {
		t.Fatalf("Failed to extract range: %v", err)
	}
	
	if len(extracted) == 0 {
		t.Error("Empty extracted packet")
	}
	
	// Verify extracted packet has 2 frames
	frames, _ := SplitPacket(extracted)
	if len(frames) != 2 {
		t.Errorf("Extracted %d frames, expected 2", len(frames))
	}
	
	// Invalid range should fail
	_, err = ExtractRange(packet, RepacketizerRange{2, 5})
	if err == nil {
		t.Error("Should fail for invalid range")
	}
}

func TestEmptyPacket(t *testing.T) {
	_, err := SplitPacket([]byte{})
	if err == nil {
		t.Error("Should fail for empty packet")
	}
}

func TestRepacketizerMaxFrames(t *testing.T) {
	r := NewRepacketizer()
	
	// Try to add more than max frames
	for i := 0; i < r.MaxFrames+5; i++ {
		frame := []byte{0x80, byte(i)}
		err := r.AddFrame(frame)
		if i < r.MaxFrames {
			if err != nil {
				t.Errorf("Failed to add frame %d: %v", i, err)
			}
		} else {
			if err == nil {
				t.Errorf("Should reject frame %d exceeding max", i)
			}
		}
	}
}
