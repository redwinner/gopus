package celt

// Exported range-decoder surface used by the SILK decoder (internal/silk) and
// by the top-level Opus decoder for hybrid packets.

// RangeDecoder is the Opus range decoder shared by CELT and SILK.
type RangeDecoder = ecDec

// NewRangeDecoder initialises a range decoder over buf.
func NewRangeDecoder(buf []byte) *RangeDecoder {
	d := &RangeDecoder{}
	d.ecDecInit(buf)
	return d
}

// DecBitLogp mirrors ec_dec_bit_logp.
func (e *ecCtx) DecBitLogp(logp uint32) int { return e.ecDecBitLogp(logp) }

// DecIcdf mirrors ec_dec_icdf.
func (e *ecCtx) DecIcdf(icdf []byte, ftb uint32) int { return e.ecDecIcdf(icdf, ftb) }

// DecUint mirrors ec_dec_uint.
func (e *ecCtx) DecUint(ft uint32) uint32 { return e.ecDecUint(ft) }

// DecBits mirrors ec_dec_bits.
func (e *ecCtx) DecBits(bits uint) uint32 { return e.ecDecBits(bits) }

// Tell mirrors ec_tell.
func (e *ecCtx) Tell() int { return e.ecTell() }

// TellFrac mirrors ec_tell_frac.
func (e *ecCtx) TellFrac() uint32 { return e.ecTellFrac() }

// GetError mirrors ec_get_error.
func (e *ecCtx) GetError() int { return e.ecGetError() }

// Rng returns the current range (OPUS_GET_FINAL_RANGE for a decoder).
func (e *ecCtx) Rng() uint32 { return e.rng }

// ShrinkStorage reduces the decoder storage by n bytes (dec.storage -= n),
// used to drop trailing redundancy bytes.
func (e *ecCtx) ShrinkStorage(n int) { e.storage -= uint32(n) }
