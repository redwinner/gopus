package opus

// Port of test_dec_api() from tests/test_opus_api.c of the reference
// implementation: the decoder-interface tests that do not require the
// codec cores. Cases that need real decoding are gated in
// test_opus_gated_test.go.

import (
	"errors"
	"testing"
)

// TestDecoderCreateValidation mirrors the decoder invalid-configuration
// sweep: all sample rates from -7..96000 with channels 0..3 must fail, while
// the valid rates with 1/2 channels are skipped.
func TestDecoderCreateValidation(t *testing.T) {
	validRates := map[int]bool{8000: true, 12000: true, 16000: true, 24000: true, 48000: true}
	for c := 0; c < 4; c++ {
		for i := -7; i <= 96000; i++ {
			fs := i
			switch i {
			case -5:
				fs = -8000
			case -6:
				fs = int(^uint32(0) >> 1) // INT32_MAX
			case -7:
				fs = -int(^uint32(0)>>1) - 1 // INT32_MIN
			}
			if validRates[fs] && (c == 1 || c == 2) {
				continue
			}
			if _, err := NewDecoder(fs, c); !errors.Is(err, ErrBadArg) {
				t.Fatalf("NewDecoder(%d, %d) = %v, want ErrBadArg", fs, c, err)
			}
		}
	}
}

// TestDecoderInitialState mirrors the initial-state CTL checks on a fresh
// decoder.
func TestDecoderInitialState(t *testing.T) {
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	defer dec.Close()

	// OPUS_GET_FINAL_RANGE on a fresh decoder is 0.
	fr, err := dec.FinalRange()
	if err != nil || fr != 0 {
		t.Fatalf("FinalRange() = %d, %v (want 0)", fr, err)
	}
	// OPUS_GET_SAMPLE_RATE.
	if dec.SampleRate() != 48000 {
		t.Fatalf("SampleRate = %d", dec.SampleRate())
	}
	// OPUS_GET_PITCH on a fresh decoder is 0 or -1.
	p, err := dec.Pitch()
	if err != nil || p > 0 || p < -1 {
		t.Fatalf("Pitch() = %d, %v", p, err)
	}
	// OPUS_GET_GAIN initial value is 0; SET_GAIN range is [-32768, 32767].
	g, err := dec.Gain()
	if err != nil || g != 0 {
		t.Fatalf("Gain() = %d, %v (want 0)", g, err)
	}
	if err := dec.SetGain(-32769); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetGain(-32769) = %v, want ErrBadArg", err)
	}
	if err := dec.SetGain(32768); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetGain(32768) = %v, want ErrBadArg", err)
	}
	if err := dec.SetGain(-15); err != nil {
		t.Fatalf("SetGain(-15) = %v", err)
	}
	if g, _ := dec.Gain(); g != -15 {
		t.Fatalf("Gain() = %d, want -15", g)
	}
	// OPUS_GET_LAST_PACKET_DURATION initial value is 0.
	d, err := dec.LastPacketDuration()
	if err != nil || d != 0 {
		t.Fatalf("LastPacketDuration() = %d, %v (want 0)", d, err)
	}
	// OPUS_GET_COMPLEXITY defaults to 0; SET_COMPLEXITY range is [0, 10].
	if c, err := dec.Complexity(); err != nil || c != 0 {
		t.Fatalf("Complexity() = %d, %v (want 0)", c, err)
	}
	if err := dec.SetComplexity(11); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetComplexity(11) = %v, want ErrBadArg", err)
	}
	if err := dec.SetComplexity(7); err != nil {
		t.Fatalf("SetComplexity(7) = %v", err)
	}
	if c, _ := dec.Complexity(); c != 7 {
		t.Fatalf("Complexity() = %d, want 7", c)
	}
	// OPUS_GET_PHASE_INVERSION_DISABLED: a stereo decoder starts enabled (0),
	// a mono decoder starts disabled (1), like celt_decoder_init.
	if v, err := dec.PhaseInversionDisabled(); err != nil || v {
		t.Fatalf("PhaseInversionDisabled(stereo) = %v, %v (want false)", v, err)
	}
	mdec, err := NewDecoder(48000, 1)
	if err != nil {
		t.Fatalf("NewDecoder(mono): %v", err)
	}
	defer mdec.Close()
	if v, err := mdec.PhaseInversionDisabled(); err != nil || !v {
		t.Fatalf("PhaseInversionDisabled(mono) = %v, %v (want true)", v, err)
	}
	if err := dec.SetPhaseInversionDisabled(true); err != nil {
		t.Fatalf("SetPhaseInversionDisabled: %v", err)
	}
	if v, _ := dec.PhaseInversionDisabled(); !v {
		t.Fatalf("PhaseInversionDisabled = false after enabling")
	}
	// OPUS_GET_IGNORE_EXTENSIONS defaults to false.
	if v, err := dec.IgnoreExtensions(); err != nil || v {
		t.Fatalf("IgnoreExtensions() = %v, %v (want false)", v, err)
	}
	if err := dec.SetIgnoreExtensions(true); err != nil {
		t.Fatalf("SetIgnoreExtensions: %v", err)
	}
	if v, _ := dec.IgnoreExtensions(); !v {
		t.Fatalf("IgnoreExtensions() = false after enabling")
	}
	// OPUS_GET_BANDWIDTH on a fresh decoder reports the initial mode.
	if bw, err := dec.Bandwidth(); err != nil {
		t.Fatalf("Bandwidth() = %v", err)
	} else if bw > BandwidthFullband {
		t.Fatalf("Bandwidth() = %d, out of range", bw)
	}
}

// TestDecoderNbSamples mirrors the opus_{packet,decoder}_get_nb_samples
// cases.
func TestDecoderNbSamples(t *testing.T) {
	dec, err := NewDecoder(48000, 1)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	defer dec.Close()

	packet := []byte{0}
	if n, _ := PacketGetNbSamples(packet, 48000); n != 480 {
		t.Fatalf("nb_samples(0x00,48k) = %d", n)
	}
	if n, _ := PacketGetNbSamples(packet, 96000); n != 960 {
		t.Fatalf("nb_samples(0x00,96k) = %d", n)
	}
	if n, _ := PacketGetNbSamples(packet, 32000); n != 320 {
		t.Fatalf("nb_samples(0x00,32k) = %d", n)
	}
	if n, _ := PacketGetNbSamples(packet, 8000); n != 80 {
		t.Fatalf("nb_samples(0x00,8k) = %d", n)
	}
	// Code 3 with a single byte: invalid.
	if _, err := PacketGetNbSamples([]byte{3}, 24000); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("nb_samples(0x03,1B) = %v, want ErrInvalidPacket", err)
	}
	packet = []byte{(63 << 2) | 3, 63}
	// Zero length.
	if _, err := PacketGetNbSamples(packet[:0], 24000); !errors.Is(err, ErrBadArg) {
		t.Fatalf("nb_samples(len0) = %v, want ErrBadArg", err)
	}
	// 63 frames exceed 120 ms.
	if _, err := PacketGetNbSamples(packet, 48000); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("nb_samples(63 frames) = %v, want ErrInvalidPacket", err)
	}
	if _, err := dec.GetNbSamples(packet); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("decoder get_nb_samples(63 frames) = %v, want ErrInvalidPacket", err)
	}
}

// TestPacketGetNbFramesExhaustive mirrors the full 256x256 sweep of the
// reference test, using the l1res table.
func TestPacketGetNbFramesExhaustive(t *testing.T) {
	l1val := [4]int{1, 2, 2, 0}
	packet := make([]byte, 2)
	for i := 0; i < 256; i++ {
		packet[0] = byte(i)
		code := int(packet[0] & 0x3)
		n, err := PacketGetNbFrames(packet[:1])
		if code == 3 {
			if !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("nb_frames(%#x, len1) = %d, %v (want ErrInvalidPacket)", i, n, err)
			}
		} else if err != nil || n != l1val[code] {
			t.Fatalf("nb_frames(%#x, len1) = %d, %v (want %d)", i, n, err, l1val[code])
		}
		for j := 0; j < 256; j++ {
			packet[1] = byte(j)
			n, err := PacketGetNbFrames(packet)
			want := l1val[code]
			if code == 3 {
				want = int(packet[1] & 0x3F)
			}
			if err != nil || n != want {
				t.Fatalf("nb_frames(i=%d j=%d) = %d, %v (want %d)", i, j, n, err, want)
			}
		}
	}
}

// TestPacketGetBandwidthExhaustive compares PacketGetBandwidth against the
// bit-twiddling formula embedded in the reference test for all 256 TOC
// bytes.
func TestPacketGetBandwidthExhaustive(t *testing.T) {
	for i := 0; i < 256; i++ {
		bw := i >> 4
		bwIs8 := 0
		if bw&8 != 0 {
			bwIs8 = 1
		}
		bw = 1101 + (((((bw & 7) * 9) & (63 - (bw & 8))) + 2 + 12*bwIs8) >> 4)
		got, err := PacketGetBandwidth([]byte{byte(i)})
		if err != nil {
			t.Fatalf("get_bandwidth(%#x): %v", i, err)
		}
		if int(got) != bw {
			t.Fatalf("get_bandwidth(%#x) = %d, want %d", i, got, bw)
		}
	}
}

// TestPacketGetSamplesPerFrameExhaustive compares
// PacketGetSamplesPerFrame against the reference formula for all 256 TOC
// bytes at all five sampling rates.
func TestPacketGetSamplesPerFrameExhaustive(t *testing.T) {
	rates := [5]int{48000, 24000, 16000, 12000, 8000}
	for i := 0; i < 256; i++ {
		fp3s := i >> 3
		is3 := 0
		if fp3s&3 == 3 {
			is3 = 1
		}
		gt13 := 0
		if fp3s > 13 {
			gt13 = 1
		}
		fp3s = ((((3 - (fp3s & 3)) * 13 & 119) + 9) >> 2) * (gt13*(3-is3) + 1) * 25
		if fp3s == 0 {
			t.Fatalf("formula produced 0 for i=%d", i)
		}
		for _, rate := range rates {
			want := rate * 3 / fp3s
			got, err := PacketGetSamplesPerFrame([]byte{byte(i)}, rate)
			if err != nil {
				t.Fatalf("get_samples_per_frame(%#x, %d): %v", i, rate, err)
			}
			if got != want {
				t.Fatalf("get_samples_per_frame(%#x, %d) = %d, want %d", i, rate, got, want)
			}
		}
	}
}
