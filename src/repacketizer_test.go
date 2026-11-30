package opus

import (
	"errors"
	"testing"
)

func TestRepacketizerBasics(t *testing.T) {
	rp := NewRepacketizer()
	if rp.NumFrames() != 0 {
		t.Errorf("new repacketizer must be empty")
	}
	if err := rp.Add(buildPacket(t, 0x00, []byte{1, 2, 3})); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if rp.NumFrames() != 1 {
		t.Errorf("NumFrames = %d, want 1", rp.NumFrames())
	}
	// TOC mismatch must be rejected.
	if err := rp.Add([]byte{0x80, 0x01}); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("TOC mismatch = %v, want ErrInvalidPacket", err)
	}
	if err := rp.Reset(); err != nil {
		t.Errorf("Reset: %v", err)
	}
	if rp.NumFrames() != 0 {
		t.Errorf("after Reset NumFrames = %d, want 0", rp.NumFrames())
	}
}

func TestRepacketizerGet(t *testing.T) {
	rp := NewRepacketizer()
	if err := rp.Add(buildPacket(t, 0x00, []byte{1, 2, 3})); err != nil {
		t.Fatal(err)
	}
	if err := rp.Add(buildPacket(t, 0x00, []byte{4, 5})); err != nil {
		t.Fatal(err)
	}
	out, err := rp.Get(4096)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	// Two VBR frames of 3 and 2 bytes.
	if len(out) != 1+1+3+2 {
		t.Errorf("packet len = %d, want 7", len(out))
	}
	if out[0]&0x03 != 0x02 {
		t.Errorf("TOC code = %x, want 2", out[0]&0x03)
	}
	n, _ := PacketGetNbFrames(out)
	if n != 2 {
		t.Errorf("nb frames = %d, want 2", n)
	}
	// Re-adding the output must round-trip.
	rp2 := NewRepacketizer()
	if err := rp2.Add(out); err != nil {
		t.Fatalf("re-add: %v", err)
	}
	out2, err := rp2.Get(4096)
	if err != nil {
		t.Fatalf("Get2: %v", err)
	}
	if len(out2) != len(out) {
		t.Errorf("roundtrip len = %d, want %d", len(out2), len(out))
	}
	for i := range out {
		if out2[i] != out[i] {
			t.Errorf("roundtrip byte %d mismatch", i)
		}
	}
}

func TestRepacketizerGetRange(t *testing.T) {
	rp := NewRepacketizer()
	if err := rp.Add(buildPacket(t, 0x00, []byte{1, 2, 3})); err != nil {
		t.Fatal(err)
	}
	if err := rp.Add(buildPacket(t, 0x00, []byte{4, 5})); err != nil {
		t.Fatal(err)
	}
	if err := rp.Add(buildPacket(t, 0x00, []byte{6})); err != nil {
		t.Fatal(err)
	}
	if rp.NumFrames() != 3 {
		t.Fatalf("NumFrames = %d", rp.NumFrames())
	}
	// Single frame range: code 0, one frame.
	out, err := rp.GetRange(1, 2, 4096)
	if err != nil {
		t.Fatalf("GetRange: %v", err)
	}
	if out[0]&0x03 != 0x00 {
		t.Errorf("range TOC code = %x, want 0", out[0]&0x03)
	}
	if n, _ := PacketGetNbFrames(out); n != 1 {
		t.Errorf("range frames = %d, want 1", n)
	}
	if len(out) != 3 { // TOC + 2 bytes
		t.Errorf("range len = %d, want 3", len(out))
	}
	if out[1] != 4 || out[2] != 5 {
		t.Errorf("range content wrong")
	}
	// Invalid ranges.
	if _, err := rp.GetRange(0, 0, 4096); !errors.Is(err, ErrBadArg) {
		t.Errorf("GetRange(0,0) = %v, want ErrBadArg", err)
	}
	if _, err := rp.GetRange(2, 1, 4096); !errors.Is(err, ErrBadArg) {
		t.Errorf("GetRange(2,1) = %v, want ErrBadArg", err)
	}
	if _, err := rp.GetRange(0, 4, 4096); !errors.Is(err, ErrBadArg) {
		t.Errorf("GetRange(0,4) = %v, want ErrBadArg", err)
	}
	// Buffer too small.
	if _, err := rp.Get(2); !errors.Is(err, ErrBufferTooSmall) {
		t.Errorf("Get(2) = %v, want ErrBufferTooSmall", err)
	}
}

func TestRepacketizerLargeFrames(t *testing.T) {
	// Frames >= 252 bytes exercise the 2-byte size headers.
	big := make([]byte, 300)
	small := make([]byte, 100)
	rp := NewRepacketizer()
	if err := rp.Add(buildPacket(t, 0x00, big)); err != nil {
		t.Fatal(err)
	}
	if err := rp.Add(buildPacket(t, 0x00, small)); err != nil {
		t.Fatal(err)
	}
	out, err := rp.Get(4096)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	_, frames, _, _, _, count, err := packetParse(out, false)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if count != 2 || len(frames[0]) != 300 || len(frames[1]) != 100 {
		t.Errorf("large-frame parse mismatch: count=%d sizes=%d,%d",
			count, len(frames[0]), len(frames[1]))
	}
}

func TestRepacketizerInvalidAdd(t *testing.T) {
	rp := NewRepacketizer()
	if err := rp.Add(nil); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("Add(nil) = %v, want ErrInvalidPacket", err)
	}
	if err := rp.Add([]byte{}); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("Add(empty) = %v, want ErrInvalidPacket", err)
	}
	// Too many frames (> 120 ms).
	f := make([]byte, 480)
	pkt := buildPacket(t, 0x00, f)
	rp2 := NewRepacketizer()
	for i := 0; i < 2; i++ {
		if err := rp2.Add(pkt); err != nil {
			t.Fatalf("Add pkt: %v", err)
		}
	}
	// Third packet of 480 samples at 8k framesize (120 samples/frame at 8k?
	// framesize at 8000 for TOC 0x00 = 80). 80*(2+1)=240 ok; use more.
	// TOC 0x18 (60ms) at 8k -> framesize 480.
	rp3 := NewRepacketizer()
	f60 := buildPacket(t, 0x18, f)
	for i := 0; i < 3; i++ {
		if i < 2 {
			if err := rp3.Add(f60); err != nil {
				t.Fatalf("Add f60 %d: %v", i, err)
			}
		} else {
			if err := rp3.Add(f60); !errors.Is(err, ErrInvalidPacket) {
				t.Errorf("120ms overflow = %v, want ErrInvalidPacket", err)
			}
		}
	}
}
