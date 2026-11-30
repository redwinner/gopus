package opus

import (
	"errors"
	"fmt"
	"testing"
)

func TestErrorCodes(t *testing.T) {
	checks := []struct {
		err  error
		want int
	}{
		{ErrOK, 0},
		{ErrBadArg, -1},
		{ErrBufferTooSmall, -2},
		{ErrInternalError, -3},
		{ErrInvalidPacket, -4},
		{ErrUnimplemented, -5},
		{ErrInvalidState, -6},
		{ErrAllocFail, -7},
	}
	for _, c := range checks {
		if got := ErrorCode(c.err); got != c.want {
			t.Errorf("ErrorCode(%v) = %d, want %d", c.err, got, c.want)
		}
		if c.err != nil && c.err.Error() == "" {
			t.Errorf("error message must not be empty for %v", c.err)
		}
	}
	if ErrorCode(nil) != 0 {
		t.Errorf("ErrorCode(nil) = %d, want 0", ErrorCode(nil))
	}
	// Non-Opus errors yield code 0.
	if ErrorCode(errors.New("plain")) != 0 {
		t.Errorf("ErrorCode(plain) should be 0")
	}
}

func TestErrorsIs(t *testing.T) {
	wrapped := fmt.Errorf("opus: wrapped: %w", ErrBadArg)
	if !errors.Is(wrapped, ErrBadArg) {
		t.Errorf("errors.Is on wrapped ErrBadArg failed")
	}
	if errors.Is(ErrInvalidPacket, ErrBadArg) {
		t.Errorf("distinct sentinel errors must not be equal")
	}
}

func TestOpusErrorString(t *testing.T) {
	if ErrBadArg.Error() != "opus: one or more invalid/out of range arguments" {
		t.Errorf("unexpected ErrBadArg message: %q", ErrBadArg.Error())
	}
	// Unknown codes still produce a message.
	unknown := OpusError(-42)
	if unknown.Error() == "" {
		t.Errorf("unknown error code must produce a message")
	}
}
