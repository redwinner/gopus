package celt

// Entropy coder shared context and helpers, ported from celt/entcode.c,
// celt/entcode.h and celt/mfrngcod.h. The same ecCtx type is used for both
// the encoder and the decoder, exactly like the C ec_ctx struct, so that
// common functions such as ecTell can operate on either.

import "math/bits"

// ec_window is the raw-bits window type (ec_window = opus_uint32).
type ecWindow uint32

// Range coder constants (mfrngcod.h).
const (
	ecSymBits  = 8    // EC_SYM_BITS
	ecCodeBits = 32   // EC_CODE_BITS
	ecSymMax   = 0xFF // EC_SYM_MAX = (1<<EC_SYM_BITS)-1
	// EC_CODE_SHIFT = EC_CODE_BITS-EC_SYM_BITS-1
	ecCodeShift = ecCodeBits - ecSymBits - 1
	// EC_CODE_TOP = 1<<(EC_CODE_BITS-1)
	ecCodeTop = 1 << (ecCodeBits - 1)
	// EC_CODE_BOT = EC_CODE_TOP>>EC_SYM_BITS
	ecCodeBot = ecCodeTop >> ecSymBits
	// EC_CODE_EXTRA = (EC_CODE_BITS-2)%EC_SYM_BITS+1
	ecCodeExtra = (ecCodeBits-2)%ecSymBits + 1
	// EC_WINDOW_SIZE = sizeof(ec_window)*8
	ecWindowSize = 32
	// EC_UINT_BITS = 8
	ecUintBits = 8
	// BITRES = 3
	bitres = 3
)

// ecIlog implements EC_ILOG(x): the number of bits required to represent x,
// i.e. floor(log2(x)) + 1. Undefined for x == 0 in C; bits.Len32 returns 0
// which is a safe Go equivalent.
func ecIlog(v uint32) int {
	return bits.Len32(v)
}

// celtUdiv implements celt_udiv(n, d): unsigned 32-bit division. The small
// division table (USE_SMALL_DIV_TABLE) is only used on ARM in the C build and
// is therefore not ported.
func celtUdiv(n, d uint32) uint32 {
	return n / d
}

// ecMini implements EC_MINI(a,b) = min(a,b).
func ecMini(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

// ecCtx is the shared entropy encoder/decoder context (struct ec_ctx).
type ecCtx struct {
	// Buffered input/output.
	buf []byte
	// The size of the buffer.
	storage uint32
	// The offset at which the last byte containing raw bits was read/written.
	endOffs uint32
	// Bits that will be read from/written at the end.
	endWindow ecWindow
	// Number of valid bits in end_window.
	nendBits int
	// The total number of whole bits read/written, not including partial
	// bits currently in the range coder.
	nbitsTotal int
	// The offset at which the next range coder byte will be read/written.
	offs uint32
	// The number of values in the current range.
	rng uint32
	// In the decoder: the difference between the top of the current range
	// and the input value, minus one. In the encoder: the low end of the
	// current range.
	val uint32
	// In the decoder: the saved normalization factor from ecDecode().
	// In the encoder: the number of outstanding carry propagating symbols.
	ext uint32
	// A buffered input/output symbol, awaiting carry propagation.
	rem int
	// Nonzero if an error occurred.
	error int
}

// ecEnc is the entropy encoder context.
type ecEnc = ecCtx

// ecDec is the entropy decoder context.
type ecDec = ecCtx

// ecRangeBytes returns the number of bytes written/read by the range coder
// (EC_RANGE_BYTES equivalent: ec_range_bytes).
func (e *ecCtx) ecRangeBytes() uint32 { return e.offs }

// ecGetError returns the error flag (ec_get_error).
func (e *ecCtx) ecGetError() int { return e.error }

// ecTell returns the number of bits "used" by the encoded or decoded symbols
// so far. It is always slightly larger than the exact value.
func (e *ecCtx) ecTell() int {
	return e.nbitsTotal - ecIlog(e.rng)
}

// ecTellFrac returns the number of bits used, scaled by 2**BITRES. This is
// the fast linear-interpolation version from entcode.c.
func (e *ecCtx) ecTellFrac() uint32 {
	correction := [8]uint32{
		35733, 38967, 42495, 46340,
		50535, 55109, 60097, 65535,
	}
	nbits := uint32(e.nbitsTotal) << bitres
	l := ecIlog(e.rng)
	r := e.rng >> uint(l-16)
	b := (r >> 12) - 8
	if r > correction[b] {
		b++
	}
	l = (l << 3) + int(b)
	return nbits - uint32(l)
}
