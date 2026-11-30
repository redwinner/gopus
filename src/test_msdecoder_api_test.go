package opus

// Port of test_msdec_api() from tests/test_opus_api.c of the reference
// implementation: the multistream decoder interface tests. The real-decode
// cases are covered by TestMultiStreamDecodeGolden; the ctl fan-out (gain,
// complexity, phase inversion, final range, reset) is covered by
// TestMSDecoderCtls.

import (
	"errors"
	"testing"
)

// TestMSDecoderCreateValidation mirrors the multistream decoder
// invalid-configuration sweep: all sample rates from -7..96000 with
// channels 1..2, streams=1, coupled=c-1 must fail.
func TestMSDecoderCreateValidation(t *testing.T) {
	validRates := map[int]bool{8000: true, 12000: true, 16000: true, 24000: true, 48000: true}
	for c := 1; c < 3; c++ {
		for i := -7; i <= 96000; i++ {
			fs := i
			switch i {
			case -5:
				fs = -8000
			case -6:
				fs = int(^uint32(0) >> 1)
			case -7:
				fs = -int(^uint32(0)>>1) - 1
			}
			if validRates[fs] && (c == 1 || c == 2) {
				continue
			}
			mapping := []byte{0}
			if c == 2 {
				mapping = []byte{0, 1}
			}
			if _, err := NewMultiStreamDecoder(fs, c, 1, c-1, mapping); !errors.Is(err, ErrBadArg) {
				t.Fatalf("NewMultiStreamDecoder(%d, %d, 1, %d) = %v, want ErrBadArg",
					fs, c, c-1, err)
			}
		}
	}
}

// TestMSDecoderConfigs mirrors the layout-validation assertions of
// test_msdec_api(). The decoder is more permissive than the encoder: no
// streams+coupled<=channels check and no per-stream channel-presence
// requirement.
func TestMSDecoderConfigs(t *testing.T) {
	valid := []struct {
		ch, st, coup int
		mapping      []byte
	}{
		{2, 1, 0, []byte{0, 0}},    // mapping {0,0} for one mono stream
		{1, 4, 1, []byte{0}},       // streams+coupled (5) > channels (1) is OK
		{3, 2, 1, []byte{0, 0, 0}}, // no per-stream presence requirement
		{4, 2, 1, []byte{0, 255, 1, 2}},
		{2, 1, 1, []byte{0, 1}}, // one coupled stream
	}
	for i, c := range valid {
		if _, err := NewMultiStreamDecoder(48000, c.ch, c.st, c.coup, c.mapping); err != nil {
			t.Fatalf("valid case %d (%d,%d,%d) rejected: %v", i, c.ch, c.st, c.coup, err)
		}
	}

	invalid := []struct {
		ch, st, coup int
		mapping      []byte
	}{
		{2, 1, 0, []byte{0, 1}},      // mapping[1] out of range (maxChannel=1)
		{255, 255, 1, []byte{0}},     // streams > 255-coupled
		{-1, 1, 1, []byte{0}},        // channels < 1
		{0, 1, 1, []byte{0}},         // channels == 0
		{1, -1, 2, []byte{0}},        // streams < 1
		{1, -1, -1, []byte{0}},       // coupled < 0
		{256, 255, 1, []byte{0}},     // channels > 255
		{256, 255, 0, []byte{0}},     // channels > 255
		{3, 2, 0, []byte{255, 1, 2}}, // mapping[2]=2 out of range
		{1, 0, 0, []byte{0}},         // streams < 1 (init case)
	}
	for i, c := range invalid {
		if _, err := NewMultiStreamDecoder(48000, c.ch, c.st, c.coup, c.mapping); !errors.Is(err, ErrBadArg) {
			t.Fatalf("invalid case %d (%d,%d,%d): err = %v, want ErrBadArg",
				i, c.ch, c.st, c.coup, err)
		}
	}
	// Invalid sampling rate.
	if _, err := NewMultiStreamDecoder(48001, 5, 4, 1, []byte{0, 255, 1, 2, 3}); !errors.Is(err, ErrBadArg) {
		t.Fatalf("decoder bad rate = %v, want ErrBadArg", err)
	}
}

// TestMSDecoderDecodeValidation mirrors the multistream decode packet
// validation: structurally invalid packets are rejected.
func TestMSDecoderDecodeValidation(t *testing.T) {
	dec, err := NewMultiStreamDecoder(48000, 2, 1, 1, []byte{0, 1})
	if err != nil {
		t.Fatalf("NewMultiStreamDecoder: %v", err)
	}
	defer dec.Close()
	// 49 frames at 20ms exceed 120 ms.
	packet := make([]byte, 51)
	packet[0] = (63 << 2) | 3
	packet[1] = 49
	if _, err := dec.Decode(packet, false); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("Decode(invalid 49-frame packet) = %v, want ErrInvalidPacket", err)
	}
	if _, err := dec.DecodeFloat(packet, false); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("DecodeFloat(invalid) = %v, want ErrInvalidPacket", err)
	}
	// A structurally valid packet decodes (the payload is empty, so the PLC
	// path produces the frame).
	valid := []byte{(63 << 2), 0, 0}
	pcm, err := dec.Decode(valid, false)
	if err != nil {
		t.Fatalf("Decode(valid): %v", err)
	}
	if len(pcm) != 960*2 {
		t.Fatalf("Decode(valid) returned %d samples, want %d", len(pcm), 960*2)
	}
}

// TestMSDecoderCtls checks the multistream decoder ctl fan-out against the
// per-stream decoders: GET_FINAL_RANGE is the XOR of the streams, the single
// stream GETs read stream 0, SET_GAIN/COMPLEXITY/PHASE_INVERSION fan out, and
// RESET clears the range state.
func TestMSDecoderCtls(t *testing.T) {
	enc, err := NewSurroundMultiStreamEncoder(48000, 6, 1, Audio)
	if err != nil {
		t.Fatalf("encoder: %v", err)
	}
	defer enc.Close()
	dec, err := NewMultiStreamDecoder(48000, 6, enc.Streams(), enc.CoupledStreams(), enc.Mapping())
	if err != nil {
		t.Fatalf("decoder: %v", err)
	}
	defer dec.Close()

	pcm := make([]int16, 6*960)
	for i := range pcm {
		pcm[i] = int16((i * 7919) % 65536)
	}
	pkt, err := enc.Encode(pcm)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, err := dec.Decode(pkt, false); err != nil {
		t.Fatalf("decode: %v", err)
	}

	// OPUS_GET_FINAL_RANGE: XOR of the per-stream values.
	var want uint32
	for s := 0; s < dec.Streams(); s++ {
		sd, err := dec.DecoderState(s)
		if err != nil {
			t.Fatalf("DecoderState(%d): %v", s, err)
		}
		r, err := sd.FinalRange()
		if err != nil {
			t.Fatalf("FinalRange(%d): %v", s, err)
		}
		want ^= r
	}
	got, err := dec.FinalRange()
	if err != nil || got != want {
		t.Fatalf("FinalRange() = %08x, %v, want %08x", got, err, want)
	}

	// The single-stream GETs read stream 0.
	first, _ := dec.DecoderState(0)
	if bw, err := dec.Bandwidth(); err != nil {
		t.Fatalf("Bandwidth: %v", err)
	} else if fbw, _ := first.Bandwidth(); bw != fbw {
		t.Fatalf("Bandwidth() = %d, want %d", bw, fbw)
	}
	if d, err := dec.LastPacketDuration(); err != nil || d != 960 {
		t.Fatalf("LastPacketDuration() = %d, %v, want 960", d, err)
	}

	// SET_COMPLEXITY / SET_GAIN fan out to every stream.
	if err := dec.SetComplexity(9); err != nil {
		t.Fatalf("SetComplexity: %v", err)
	}
	if c, err := dec.Complexity(); err != nil || c != 9 {
		t.Fatalf("Complexity() = %d, %v, want 9", c, err)
	}
	for s := 0; s < dec.Streams(); s++ {
		sd, _ := dec.DecoderState(s)
		if c, _ := sd.Complexity(); c != 9 {
			t.Fatalf("stream %d complexity = %d, want 9", s, c)
		}
	}
	if err := dec.SetGain(-15); err != nil {
		t.Fatalf("SetGain: %v", err)
	}
	if g, err := dec.Gain(); err != nil || g != -15 {
		t.Fatalf("Gain() = %d, %v, want -15", g, err)
	}

	// SET_PHASE_INVERSION_DISABLED fans out. The first stream of the 5.1
	// layout is coupled, so it starts with inversion enabled.
	if v, err := dec.PhaseInversionDisabled(); err != nil || v {
		t.Fatalf("PhaseInversionDisabled() = %v, %v, want false", v, err)
	}
	if err := dec.SetPhaseInversionDisabled(true); err != nil {
		t.Fatalf("SetPhaseInversionDisabled: %v", err)
	}
	for s := 0; s < dec.Streams(); s++ {
		sd, _ := dec.DecoderState(s)
		if v, _ := sd.PhaseInversionDisabled(); !v {
			t.Fatalf("stream %d phase inversion not disabled", s)
		}
	}

	// RESET clears the per-stream range state.
	if err := dec.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if got, err := dec.FinalRange(); err != nil || got != 0 {
		t.Fatalf("FinalRange() after Reset = %08x, %v, want 0", got, err)
	}
}
