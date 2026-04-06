// Copyright (c) 2026
// Pure Go Opus Implementation
// Errors and return codes

package gopus

// Error codes - matching opus_defines.h
const (
	OK                = 0
	BadArg           = -1
	BufferTooSmall   = -2
	InternalError    = -3
	InvalidPacket    = -4
	Unimplemented    = -5
	InvalidState     = -6
	AllocFail        = -7
)

// Error represents an opus error
type Error struct {
	Code int
}

func (e Error) Error() string {
	return StrError(e.Code)
}

// StrError converts an opus error code into a human readable string
func StrError(code int) string {
	switch code {
	case OK:
		return "success"
	case BadArg:
		return "invalid argument"
	case BufferTooSmall:
		return "buffer too small"
	case InternalError:
		return "internal error"
	case InvalidPacket:
		return "invalid packet"
	case Unimplemented:
		return "unimplemented"
	case InvalidState:
		return "invalid state"
	case AllocFail:
		return "allocation failed"
	default:
		return "unknown error"
	}
}

// GetVersionString returns the version string
func GetVersionString() string {
	return "gopus 0.1.0 (Pure Go Implementation)"
}
