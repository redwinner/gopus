package opus

import (
	"errors"
	"testing"
)

// TestPaddingOverflow mirrors tests/test_opus_padding.c from the reference
// implementation: a packet whose padding length markers overflow must be
// rejected as corrupt (OPUS_INVALID_PACKET), not crash or misparse.
func TestPaddingOverflow(t *testing.T) {
	const (
		packetSize = 16909318 // PACKETSIZE
		channels   = 2        // CHANNELS
	)
	in := make([]byte, packetSize)
	in[0] = 0xff
	in[1] = 0x41
	for i := 2; i < packetSize-1; i++ {
		in[i] = 0xff
	}
	in[packetSize-1] = 0x0b

	dec, err := NewDecoder(48000, channels)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	defer dec.Close()

	if _, err := dec.Decode(in, false); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("Decode(padding overflow) = %v, want ErrInvalidPacket", err)
	}
}
