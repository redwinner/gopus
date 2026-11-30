package opus

import (
	"errors"
	"testing"
)

// buildPacket constructs an Opus packet from raw frames using the internal
// repacketizer writer, which mirrors opus_repacketizer_out_range in C.
func buildPacket(t *testing.T, toc byte, frames ...[]byte) []byte {
	t.Helper()
	rp := &Repacketizer{toc: toc, framesize: 480}
	for _, f := range frames {
		rp.frames = append(rp.frames, f)
		rp.lens = append(rp.lens, len(f))
		rp.paddings = append(rp.paddings, nil)
		rp.paddingLens = append(rp.paddingLens, 0)
		rp.paddingCount = append(rp.paddingCount, 1)
	}
	out, err := rp.outRange(0, len(frames), 4096, false, false)
	if err != nil {
		t.Fatalf("buildPacket: %v", err)
	}
	return out
}

func TestPacketGetNbFrames(t *testing.T) {
	// Code 0: one frame.
	if n, _ := PacketGetNbFrames(buildPacket(t, 0x00, []byte{1, 2, 3})); n != 1 {
		t.Errorf("single frame nb_frames = %d, want 1", n)
	}
	// Code 1: two CBR frames.
	if n, _ := PacketGetNbFrames(buildPacket(t, 0x00, []byte{1, 2}, []byte{1, 2})); n != 2 {
		t.Errorf("two CBR frames nb_frames = %d, want 2", n)
	}
	// Code 2: two VBR frames.
	if n, _ := PacketGetNbFrames(buildPacket(t, 0x00, []byte{1, 2, 3}, []byte{4, 5})); n != 2 {
		t.Errorf("two VBR frames nb_frames = %d, want 2", n)
	}
	// Code 3: three CBR frames.
	if n, _ := PacketGetNbFrames(buildPacket(t, 0x00, []byte{1}, []byte{1}, []byte{1})); n != 3 {
		t.Errorf("three frames nb_frames = %d, want 3", n)
	}
	// Code 3 with explicit count byte.
	if n, _ := PacketGetNbFrames([]byte{0x03, 0x06}); n != 6 {
		t.Errorf("code3 count = %d, want 6", n)
	}
	// Code 3 with len < 2 is invalid.
	if _, err := PacketGetNbFrames([]byte{0x03}); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("code3 short = %v, want ErrInvalidPacket", err)
	}
	if _, err := PacketGetNbFrames(nil); !errors.Is(err, ErrBadArg) {
		t.Errorf("empty = %v, want ErrBadArg", err)
	}
}

func TestPacketGetSamplesPerFrame(t *testing.T) {
	checks := []struct {
		toc  byte
		Fs   int
		want int
	}{
		{0x00, 48000, 480},  // SILK 10 ms
		{0x08, 48000, 960},  // SILK 20 ms
		{0x10, 48000, 1920}, // SILK 40 ms
		{0x18, 48000, 2880}, // SILK 60 ms
		{0x80, 48000, 120},  // CELT 2.5 ms
		{0x88, 48000, 240},  // CELT 5 ms
		{0x90, 48000, 480},  // CELT 10 ms
		{0x98, 48000, 960},  // CELT 20 ms
		{0x60, 48000, 480},  // hybrid 10 ms
		{0x68, 48000, 960},  // hybrid 20 ms
		{0x00, 8000, 80},    // SILK 10 ms at 8 kHz
		{0x00, 16000, 160},  // SILK 10 ms at 16 kHz
	}
	for _, c := range checks {
		got, err := PacketGetSamplesPerFrame([]byte{c.toc}, c.Fs)
		if err != nil {
			t.Fatalf("PacketGetSamplesPerFrame(0x%02x): %v", c.toc, err)
		}
		if got != c.want {
			t.Errorf("PacketGetSamplesPerFrame(0x%02x, %d) = %d, want %d",
				c.toc, c.Fs, got, c.want)
		}
	}
}

func TestPacketGetBandwidth(t *testing.T) {
	checks := []struct {
		toc  byte
		want Bandwidth
	}{
		{0x00, BandwidthNarrowband},    // SILK 10ms NB
		{0x20, BandwidthMediumband},    // SILK MB
		{0x40, BandwidthWideband},      // SILK WB
		{0x68, BandwidthSuperWideband}, // SILK SWB
		{0x80, BandwidthNarrowband},    // CELT 2.5ms (MB code mapped to NB)
		{0xA0, BandwidthWideband},      // CELT WB
		{0xC0, BandwidthSuperWideband}, // CELT SWB
		{0xE0, BandwidthFullband},      // CELT FB
		{0x60, BandwidthSuperWideband}, // hybrid SWB
		{0x70, BandwidthFullband},      // hybrid FB
	}
	for _, c := range checks {
		got, err := PacketGetBandwidth([]byte{c.toc})
		if err != nil {
			t.Fatalf("PacketGetBandwidth(0x%02x): %v", c.toc, err)
		}
		if got != c.want {
			t.Errorf("PacketGetBandwidth(0x%02x) = %v, want %v", c.toc, got, c.want)
		}
	}
	if _, err := PacketGetBandwidth(nil); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("empty bandwidth = %v, want ErrInvalidPacket", err)
	}
}

func TestPacketGetNbChannels(t *testing.T) {
	if n, _ := PacketGetNbChannels([]byte{0x00}); n != 1 {
		t.Errorf("0x00 channels = %d, want 1", n)
	}
	if n, _ := PacketGetNbChannels([]byte{0x04}); n != 2 {
		t.Errorf("0x04 channels = %d, want 2", n)
	}
	if _, err := PacketGetNbChannels(nil); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("empty = %v", err)
	}
}

func TestPacketGetNbSamples(t *testing.T) {
	// Three 10 ms SILK frames at 48 kHz.
	pkt := buildPacket(t, 0x00, []byte{1}, []byte{1}, []byte{1})
	n, err := PacketGetNbSamples(pkt, 48000)
	if err != nil {
		t.Fatalf("PacketGetNbSamples: %v", err)
	}
	if n != 1440 {
		t.Errorf("PacketGetNbSamples = %d, want 1440", n)
	}
	// Packet with 2.5ms CELT frames at 48kHz (120 samples each).
	pkt2 := buildPacket(t, 0x80, []byte{1}, []byte{1}, []byte{1})
	if n, _ := PacketGetNbSamples(pkt2, 48000); n != 360 {
		t.Errorf("CELT samples = %d, want 360", n)
	}
	// >120 ms is invalid: 13 frames of 10 ms = 130 ms.
	if _, err := PacketGetNbSamples([]byte{0x03, 0x0D}, 48000); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("13 frames = %v, want ErrInvalidPacket", err)
	}
}

func TestPacketHasLBRR(t *testing.T) {
	// CELT packets never contain LBRR.
	if l, _ := PacketHasLBRR([]byte{0x80, 0x01, 0x02}); l {
		t.Errorf("CELT packet must not have LBRR")
	}
	// SILK packet with LBRR bit (bit 6) set in the first frame.
	if l, err := PacketHasLBRR([]byte{0x00, 0x40, 0x01}); err != nil || !l {
		t.Errorf("SILK LBRR set = %v (err %v), want true", l, err)
	}
	// SILK packet without LBRR.
	if l, _ := PacketHasLBRR([]byte{0x00, 0x00, 0x01}); l {
		t.Errorf("SILK without LBRR must be false")
	}
}

func TestPacketParseTwoVBRFrames(t *testing.T) {
	// [TOC 0x02][size0=3][f0 3B][f1 2B]
	pkt := []byte{0x02, 0x03, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE}
	toc, frames, padding, payloadOffset, packetOffset, count, err := packetParse(pkt, false)
	if err != nil {
		t.Fatalf("packetParse: %v", err)
	}
	if toc != 0x02 || count != 2 {
		t.Errorf("toc=%x count=%d", toc, count)
	}
	if len(frames) != 2 || len(frames[0]) != 3 || len(frames[1]) != 2 {
		t.Errorf("frames sizes = %d,%d", len(frames[0]), len(frames[1]))
	}
	if frames[0][0] != 0xAA || frames[1][0] != 0xDD {
		t.Errorf("frame content mismatch")
	}
	if len(padding) != 0 {
		t.Errorf("unexpected padding: %d", len(padding))
	}
	if payloadOffset != 2 || packetOffset != 7 {
		t.Errorf("offsets = %d,%d, want 2,7", payloadOffset, packetOffset)
	}
}

func TestPacketParsePadding(t *testing.T) {
	// Code 3: two CBR frames + trailing padding.
	// [TOC 0x03][ch 0x42 (count=2, padding)][marker 4][f0 3B][f1 3B][4B padding]
	pkt := []byte{0x03, 0x42, 0x04,
		0x11, 0x11, 0x11, 0x11, 0x11, 0x11,
		0xAA, 0xAA, 0xAA, 0xAA}
	toc, frames, padding, payloadOffset, packetOffset, count, err := packetParse(pkt, false)
	if err != nil {
		t.Fatalf("packetParse: %v", err)
	}
	if toc != 0x03 || count != 2 {
		t.Errorf("toc=%x count=%d", toc, count)
	}
	if len(frames) != 2 || len(frames[0]) != 3 || len(frames[1]) != 3 {
		t.Errorf("frame sizes wrong")
	}
	if len(padding) != 4 {
		t.Errorf("padding len = %d, want 4", len(padding))
	}
	if padding[0] != 0xAA {
		t.Errorf("padding content wrong")
	}
	if payloadOffset != 3 {
		t.Errorf("payloadOffset = %d, want 3", payloadOffset)
	}
	if packetOffset != len(pkt) {
		t.Errorf("packetOffset = %d, want %d", packetOffset, len(pkt))
	}
}

func TestPacketParseSelfDelimited(t *testing.T) {
	// Two VBR frames, self-delimited: last size is explicit.
	// [TOC 0x02][size0=3][size1=2][f0 3B][f1 2B]
	pkt := []byte{0x02, 0x03, 0x02, 0xAA, 0xBB, 0xCC, 0xDD, 0xEE}
	_, frames, _, _, _, count, err := packetParse(pkt, true)
	if err != nil {
		t.Fatalf("packetParse(sd): %v", err)
	}
	if count != 2 || len(frames) != 2 || len(frames[0]) != 3 || len(frames[1]) != 2 {
		t.Errorf("self-delimited parse mismatch: count=%d sizes=%d,%d",
			count, len(frames[0]), len(frames[1]))
	}
}

func TestPacketParseErrors(t *testing.T) {
	// Empty packet.
	if _, _, _, _, _, _, err := packetParse(nil, false); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("empty = %v, want ErrInvalidPacket", err)
	}
	// Two CBR frames with odd payload length.
	if _, _, _, _, _, _, err := packetParse([]byte{0x01, 0x01, 0x02, 0x03}, false); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("odd CBR = %v, want ErrInvalidPacket", err)
	}
	// Code 2 with a size larger than the payload.
	if _, _, _, _, _, _, err := packetParse([]byte{0x02, 0x63, 0x01}, false); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("oversize = %v, want ErrInvalidPacket", err)
	}
	// Code 3 with zero frames.
	if _, _, _, _, _, _, err := packetParse([]byte{0x03, 0x00}, false); !errors.Is(err, ErrInvalidPacket) {
		t.Errorf("zero frames = %v, want ErrInvalidPacket", err)
	}
}

func TestPacketPadUnpad(t *testing.T) {
	pkt := buildPacket(t, 0x00, []byte{1, 2, 3}, []byte{1, 2, 3})
	padded, err := PacketPad(pkt, 32)
	if err != nil {
		t.Fatalf("PacketPad: %v", err)
	}
	if len(padded) != 32 {
		t.Errorf("padded len = %d, want 32", len(padded))
	}
	if n, _ := PacketGetNbFrames(padded); n != 2 {
		t.Errorf("padded frames = %d, want 2", n)
	}
	unpadded, err := PacketUnpad(padded)
	if err != nil {
		t.Fatalf("PacketUnpad: %v", err)
	}
	if len(unpadded) != len(pkt) {
		t.Errorf("unpadded len = %d, want %d", len(unpadded), len(pkt))
	}
	// Contents must match the original packet.
	if len(unpadded) != len(pkt) {
		t.Fatalf("length mismatch")
	}
	for i := range pkt {
		if unpadded[i] != pkt[i] {
			t.Errorf("byte %d = %02x, want %02x", i, unpadded[i], pkt[i])
		}
	}
	// Errors.
	if _, err := PacketPad(pkt, 3); !errors.Is(err, ErrBadArg) {
		t.Errorf("PacketPad shrink = %v, want ErrBadArg", err)
	}
	if _, err := PacketUnpad(nil); !errors.Is(err, ErrBadArg) {
		t.Errorf("PacketUnpad empty = %v, want ErrBadArg", err)
	}
	// newLen == len is a no-op.
	same, err := PacketPad(pkt, len(pkt))
	if err != nil || len(same) != len(pkt) {
		t.Errorf("PacketPad same-len failed")
	}
}

func TestMultistreamPadUnpad(t *testing.T) {
	// Two streams. The first (non-final) stream uses self-delimited framing:
	// its last frame size is explicit. The final stream is not
	// self-delimited.
	s1 := []byte{0x00, 0x03, 0x01, 0x02, 0x03} // TOC, size, frame(3 bytes)
	s2 := []byte{0x00, 0x04, 0x05}             // TOC, frame(2 bytes)
	ms := append(append([]byte{}, s1...), s2...)
	padded, err := MultistreamPacketPad(ms, len(ms)+10, 2)
	if err != nil {
		t.Fatalf("MultistreamPacketPad: %v", err)
	}
	if len(padded) != len(ms)+10 {
		t.Errorf("ms padded len = %d, want %d", len(padded), len(ms)+10)
	}
	unpadded, err := MultistreamPacketUnpad(padded, 2)
	if err != nil {
		t.Fatalf("MultistreamPacketUnpad: %v", err)
	}
	if len(unpadded) != len(ms) {
		t.Errorf("ms unpadded len = %d, want %d", len(unpadded), len(ms))
	}
	for i := range ms {
		if unpadded[i] != ms[i] {
			t.Errorf("ms byte %d = %02x, want %02x", i, unpadded[i], ms[i])
		}
	}
}
