package opus

import (
	"errors"
	"fmt"
)

// OpusError is an error carrying the negative error code defined by the Opus
// C API (see OPUS_* constants in thirdparty/opus/include/opus_defines.h).
// The numeric value is preserved so that code can interoperate with C-based
// components and logs.
type OpusError int

// Error implements the error interface.
func (e OpusError) Error() string {
	switch e {
	case ErrOK:
		return "opus: no error"
	case ErrBadArg:
		return "opus: one or more invalid/out of range arguments"
	case ErrBufferTooSmall:
		return "opus: not enough bytes allocated in the buffer"
	case ErrInternalError:
		return "opus: an internal error was detected"
	case ErrInvalidPacket:
		return "opus: the compressed data passed is corrupted"
	case ErrUnimplemented:
		return "opus: invalid/unsupported request number"
	case ErrInvalidState:
		return "opus: an encoder or decoder structure is invalid or already freed"
	case ErrAllocFail:
		return "opus: memory allocation has failed"
	}
	return fmt.Sprintf("opus: unknown error code %d", int(e))
}

// Sentinel errors, mirroring the C error codes. They can be compared with
// errors.Is.
var (
	ErrOK             = OpusError(0)  // No error.
	ErrBadArg         = OpusError(-1) // One or more invalid/out of range arguments.
	ErrBufferTooSmall = OpusError(-2) // Not enough bytes allocated in the buffer.
	ErrInternalError  = OpusError(-3) // An internal error was detected.
	ErrInvalidPacket  = OpusError(-4) // The compressed data passed is corrupted.
	ErrUnimplemented  = OpusError(-5) // Invalid/unsupported request number.
	ErrInvalidState   = OpusError(-6) // An encoder or decoder structure is invalid or already freed.
	ErrAllocFail      = OpusError(-7) // Memory allocation has failed.
)

// ErrorCode returns the raw Opus error code carried by err, or 0 if err is
// nil. If err wraps an OpusError (e.g. via fmt.Errorf with %w), the code of
// the wrapped OpusError is returned. Non-Opus errors yield 0.
func ErrorCode(err error) int {
	if err == nil {
		return 0
	}
	var oe OpusError
	if errors.As(err, &oe) {
		return int(oe)
	}
	return 0
}
