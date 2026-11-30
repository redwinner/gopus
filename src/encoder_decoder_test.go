package opus

import (
	"errors"
	"testing"
)

func TestNewEncoderValidation(t *testing.T) {
	// Valid construction.
	enc, err := NewEncoder(48000, 2, Audio, WithBitrate(32000), WithComplexity(7))
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	defer enc.Close()
	if enc.SampleRate() != 48000 || enc.Channels() != 2 {
		t.Errorf("encoder params mismatch")
	}
	if b, _ := enc.Bitrate(); b != 32000 {
		t.Errorf("Bitrate() = %d, want 32000", b)
	}
	if c, _ := enc.Complexity(); c != 7 {
		t.Errorf("Complexity() = %d, want 7", c)
	}

	// Invalid sample rates.
	for _, fs := range []int{0, 1000, 96000, 44100, 48001} {
		if _, err := NewEncoder(fs, 1, VoIP); !errors.Is(err, ErrBadArg) {
			t.Errorf("NewEncoder(%d,1) err = %v, want ErrBadArg", fs, err)
		}
	}
	// Invalid channels.
	if _, err := NewEncoder(48000, 0, VoIP); !errors.Is(err, ErrBadArg) {
		t.Errorf("channels=0 must fail")
	}
	if _, err := NewEncoder(48000, 3, VoIP); !errors.Is(err, ErrBadArg) {
		t.Errorf("channels=3 must fail")
	}
	// Invalid application.
	if _, err := NewEncoder(48000, 1, Application(1234)); !errors.Is(err, ErrBadArg) {
		t.Errorf("bad application must fail")
	}
}

func TestEncoderOptionValidation(t *testing.T) {
	cases := []struct {
		name string
		opt  EncoderOption
	}{
		{"complexity-high", WithComplexity(11)},
		{"complexity-low", WithComplexity(-1)},
		{"bitrate-zero", WithBitrate(0)},
		{"maxbandwidth", WithMaxBandwidth(Bandwidth(1000))},
		{"signal", WithSignal(Signal(1234))},
		{"packet-loss", WithPacketLossPerc(101)},
		{"force-channels", WithForceChannels(3)},
		{"lsb-depth", WithLSBDepth(25)},
		{"expert-duration", WithExpertFrameDuration(FrameDuration(4999))},
		{"gain", WithGain(40000)},
		{"max-packet", WithMaxPacketBytes(0)},
		{"dred-duration", WithDREDDuration(dredMaxFrames + 1)},
	}
	for _, c := range cases {
		if _, err := NewEncoder(48000, 2, Audio, c.opt); !errors.Is(err, ErrBadArg) {
			t.Errorf("%s: err = %v, want ErrBadArg", c.name, err)
		}
	}
}

func TestEncoderSetters(t *testing.T) {
	enc, err := NewEncoder(48000, 1, Audio)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()

	if err := enc.SetBitrate(128000); err != nil {
		t.Fatalf("SetBitrate: %v", err)
	}
	if b, _ := enc.Bitrate(); b != 128000 {
		t.Errorf("Bitrate = %d", b)
	}
	// Bitrate below 500 clamps to 500 (C OPUS_SET_BITRATE).
	if err := enc.SetBitrate(100); err != nil {
		t.Fatalf("SetBitrate(100): %v", err)
	}
	if b, _ := enc.Bitrate(); b != 500 {
		t.Errorf("Bitrate = %d, want 500", b)
	}
	if err := enc.SetBitrate(0); !errors.Is(err, ErrBadArg) {
		t.Errorf("SetBitrate(0) = %v, want ErrBadArg", err)
	}
	if err := enc.SetVBR(false); err != nil {
		t.Errorf("SetVBR: %v", err)
	}
	if v, _ := enc.VBR(); v {
		t.Errorf("VBR should be false")
	}
	if err := enc.SetComplexity(10); err != nil {
		t.Errorf("SetComplexity: %v", err)
	}
	if err := enc.SetComplexity(11); !errors.Is(err, ErrBadArg) {
		t.Errorf("SetComplexity(11) = %v, want ErrBadArg", err)
	}
	// The forced mode accepts Auto and the three internal mode values only.
	for _, m := range []ForceMode{ForceModeAuto, ForceModeSilk, ForceModeHybrid, ForceModeCelt} {
		if err := enc.SetForceMode(m); err != nil {
			t.Errorf("SetForceMode(%v): %v", m, err)
		}
		if got, _ := enc.ForceMode(); got != m {
			t.Errorf("ForceMode() = %v, want %v", got, m)
		}
	}
	if err := enc.SetForceMode(ForceMode(1003)); !errors.Is(err, ErrBadArg) {
		t.Errorf("SetForceMode(1003) = %v, want ErrBadArg", err)
	}
	if _, err := NewEncoder(48000, 1, Audio, WithForceMode(ForceMode(999))); !errors.Is(err, ErrBadArg) {
		t.Errorf("WithForceMode(999): err = %v, want ErrBadArg", err)
	}
}

func TestEncoderDTX(t *testing.T) {
	// After 200 ms of digital silence the encoder emits a bare-TOC frame.
	enc, err := NewEncoder(48000, 1, Audio, WithDTX(true), WithComplexity(9))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	// 20 ms frames: the gate opens on the 11th silent frame.
	for f := 0; f < 15; f++ {
		pkt, err := enc.Encode(make([]int16, 960))
		if err != nil {
			t.Fatalf("frame %d: %v", f, err)
		}
		inDTX, _ := enc.InDTX()
		if f < 10 {
			continue // still coding the silence normally
		}
		if len(pkt) != 1 {
			t.Fatalf("frame %d: packet is %d bytes, want 1 (DTX)", f, len(pkt))
		}
		if !inDTX {
			t.Fatalf("frame %d: InDTX() = false, want true", f)
		}
	}
}

func TestEncoderLookahead(t *testing.T) {
	// VoIP at 48 kHz: Fs/400 + Fs/250 = 120 + 192 = 312.
	enc, err := NewEncoder(48000, 1, VoIP)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	if l := enc.Lookahead(); l != 312 {
		t.Errorf("Lookahead = %d, want 312", l)
	}
	// RestrictedLowDelay: Fs/400 only.
	enc2, err := NewEncoder(48000, 1, RestrictedLowDelay)
	if err != nil {
		t.Fatal(err)
	}
	defer enc2.Close()
	if l := enc2.Lookahead(); l != 120 {
		t.Errorf("low-delay Lookahead = %d, want 120", l)
	}
}

func TestEncoderCloseState(t *testing.T) {
	enc, err := NewEncoder(48000, 1, Audio)
	if err != nil {
		t.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := enc.Close(); err != nil {
		t.Errorf("Close must be idempotent: %v", err)
	}
	if _, err := enc.Encode(make([]int16, 960)); !errors.Is(err, ErrInvalidState) {
		t.Errorf("Encode after Close = %v, want ErrInvalidState", err)
	}
	if _, err := enc.Bitrate(); !errors.Is(err, ErrInvalidState) {
		t.Errorf("Bitrate after Close = %v, want ErrInvalidState", err)
	}
}

func TestEncoderFrameSizeValidation(t *testing.T) {
	enc, err := NewEncoder(48000, 1, Audio)
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	// Valid sizes at 48 kHz: 2.5, 5, 10, 20, 40, 60, 80, 100 and 120 ms.
	for _, n := range []int{120, 240, 480, 960, 1920, 2880, 3840, 4800, 5760} {
		if _, err := enc.Encode(make([]int16, n)); err != nil {
			t.Errorf("Encode(%d) = %v, want success (frame size valid)", n, err)
		}
	}
	// Invalid sizes.
	for _, n := range []int{0, 1, 100, 481, 720, 6000} {
		if _, err := enc.Encode(make([]int16, n)); !errors.Is(err, ErrBadArg) {
			t.Errorf("Encode(%d) = %v, want ErrBadArg", n, err)
		}
	}
	// Stereo: total sample count must be divisible by the channel count.
	enc2, _ := NewEncoder(48000, 2, Audio)
	defer enc2.Close()
	if _, err := enc2.Encode(make([]int16, 959)); !errors.Is(err, ErrBadArg) {
		t.Errorf("Encode odd total samples = %v, want ErrBadArg", err)
	}
}

func TestNewDecoderValidation(t *testing.T) {
	if _, err := NewDecoder(44100, 1); !errors.Is(err, ErrBadArg) {
		t.Errorf("NewDecoder(44100) = %v, want ErrBadArg", err)
	}
	if _, err := NewDecoder(48000, 3); !errors.Is(err, ErrBadArg) {
		t.Errorf("NewDecoder channels=3 = %v, want ErrBadArg", err)
	}
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	if dec.SampleRate() != 48000 || dec.Channels() != 2 {
		t.Errorf("decoder params mismatch")
	}
}

func TestDecoderCloseState(t *testing.T) {
	dec, _ := NewDecoder(48000, 1)
	if err := dec.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := dec.Close(); err != nil {
		t.Errorf("Close idempotent: %v", err)
	}
	if _, err := dec.Decode([]byte{0x00, 0x01}, false); !errors.Is(err, ErrInvalidState) {
		t.Errorf("Decode after Close = %v, want ErrInvalidState", err)
	}
}

func TestDecoderGain(t *testing.T) {
	dec, _ := NewDecoder(48000, 1)
	defer dec.Close()
	if err := dec.SetGain(-100); err != nil {
		t.Fatalf("SetGain: %v", err)
	}
	if g, _ := dec.Gain(); g != -100 {
		t.Errorf("Gain = %d, want -100", g)
	}
	if err := dec.SetGain(40000); !errors.Is(err, ErrBadArg) {
		t.Errorf("SetGain(40000) = %v, want ErrBadArg", err)
	}
}
