package opus

import (
	"errors"
	"testing"
)

func TestMultiStreamEncoder(t *testing.T) {
	// 2 channels, 1 coupled stream, mapping {0, 1}.
	mapping := []byte{0, 1}
	e, err := NewMultiStreamEncoder(48000, 2, 1, 1, mapping, Audio)
	if err != nil {
		t.Fatalf("NewMultiStreamEncoder: %v", err)
	}
	defer e.Close()
	if e.Channels() != 2 || e.Streams() != 1 || e.CoupledStreams() != 1 {
		t.Errorf("layout mismatch")
	}
	// The stereo layout is a single coupled stream, so it encodes like a
	// regular stereo encoder.
	pkt, err := e.Encode(make([]int16, 960))
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if len(pkt) == 0 {
		t.Errorf("Encode produced an empty packet")
	}
	if err := e.SetBitrate(64000); err != nil {
		t.Errorf("SetBitrate: %v", err)
	}
}

func TestMultiStreamLayoutValidation(t *testing.T) {
	cases := []struct {
		ch, st, coup int
		mapping      []byte
	}{
		{2, 1, 2, []byte{0, 1}},    // coupled > streams
		{2, 3, 0, []byte{0, 1, 0}}, // streams+coupled > channels
		{3, 2, 0, []byte{0, 1, 5}}, // mapping value out of range
		{2, 1, 1, []byte{0}},       // mapping too short
		{1, 1, 0, nil},             // nil mapping
	}
	for i, c := range cases {
		if _, err := NewMultiStreamEncoder(48000, c.ch, c.st, c.coup, c.mapping, Audio); !errors.Is(err, ErrBadArg) {
			t.Errorf("case %d: err = %v, want ErrBadArg", i, err)
		}
	}
	// Mono stream must have its channel present: mapping must contain 0.
	if _, err := NewMultiStreamEncoder(48000, 1, 1, 0, []byte{1}, Audio); !errors.Is(err, ErrBadArg) {
		t.Errorf("missing mono channel = %v, want ErrBadArg", err)
	}
	// Coupled stream must have both left and right channels.
	if _, err := NewMultiStreamEncoder(48000, 2, 1, 1, []byte{0, 0}, Audio); !errors.Is(err, ErrBadArg) {
		t.Errorf("missing right channel = %v, want ErrBadArg", err)
	}
	// Valid: 3 channels, 1 coupled + 1 mono.
	if _, err := NewMultiStreamEncoder(48000, 3, 2, 1, []byte{0, 1, 2}, Audio); err != nil {
		t.Errorf("valid layout rejected: %v", err)
	}
}

func TestProjectionEncoder(t *testing.T) {
	// 4-channel first-order Ambisonics.
	e, err := NewProjectionEncoder(48000, 4, []byte{0, 1, 2, 3}, Audio)
	if err != nil {
		t.Fatalf("NewProjectionEncoder: %v", err)
	}
	defer e.Close()
	if e.Channels() != 4 {
		t.Errorf("channels = %d", e.Channels())
	}
	// Non-square channel counts that are not (1+n)^2 + 2j are invalid
	// Ambisonics orders (5 is invalid).
	if _, err := NewProjectionEncoder(48000, 5, []byte{0, 1, 2, 3, 4}, Audio); !errors.Is(err, ErrBadArg) {
		t.Errorf("invalid order = %v, want ErrBadArg", err)
	}
	if _, err := NewProjectionEncoder(48000, 4, []byte{0, 1, 2}, Audio); !errors.Is(err, ErrBadArg) {
		t.Errorf("mapping too short = %v, want ErrBadArg", err)
	}
}

func TestDREDDecoderLifecycle(t *testing.T) {
	dd, err := NewDREDDecoder()
	if err != nil {
		t.Fatalf("NewDREDDecoder: %v", err)
	}
	// Parse returns ErrUnimplemented until the DNN lands in M5.
	if _, _, err := dd.Parse([]byte{0x01}, 960, 48000); !errors.Is(err, ErrUnimplemented) {
		t.Errorf("Parse = %v, want ErrUnimplemented", err)
	}
	if err := dd.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := dd.Close(); err != nil {
		t.Errorf("Close idempotent: %v", err)
	}
	if _, _, err := dd.Parse([]byte{0x01}, 960, 48000); !errors.Is(err, ErrInvalidState) {
		t.Errorf("Parse after Close = %v, want ErrInvalidState", err)
	}
}

func TestDecoderDREDDecodeStub(t *testing.T) {
	dec, _ := NewDecoder(48000, 1)
	defer dec.Close()
	if _, err := dec.DREDDecode(&DRED{}, 0); !errors.Is(err, ErrUnimplemented) {
		t.Errorf("DREDDecode = %v, want ErrUnimplemented", err)
	}
	if _, err := dec.DREDDecode(nil, 0); !errors.Is(err, ErrBadArg) {
		t.Errorf("DREDDecode(nil) = %v, want ErrBadArg", err)
	}
}
