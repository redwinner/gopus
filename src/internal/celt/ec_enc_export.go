package celt

// Exported range-encoder surface used by the SILK encoder (internal/silk) and
// by the top-level Opus encoder. It mirrors ec_export.go (the decoder side) and
// wraps the ecEnc methods of entenc.go; the shared Tell/TellFrac/Rng/GetError
// accessors already exist there for the common ecCtx type.

// RangeEncoder is the Opus range encoder shared by CELT and SILK.
type RangeEncoder = ecEnc

// NewRangeEncoder initialises a range encoder over buf (ec_enc_init).
func NewRangeEncoder(buf []byte) *RangeEncoder {
	e := &RangeEncoder{}
	e.ecEncInit(buf)
	return e
}

// EncEncode mirrors ec_enc_encode: encode a symbol with cumulative frequency
// range [fl, fh) out of ft.
func (e *ecCtx) EncEncode(fl, fh, ft uint32) { e.ecEncode(fl, fh, ft) }

// EncIcdf mirrors ec_enc_icdf: encode symbol s with the inverse CDF icdf using
// ftb bits of precision.
func (e *ecCtx) EncIcdf(s int, icdf []byte, ftb uint32) { e.ecEncIcdf(s, icdf, ftb) }

// EncIcdf16 mirrors ec_enc_icdf16 (16-bit inverse CDF entries).
func (e *ecCtx) EncIcdf16(s int, icdf []uint16, ftb uint32) { e.ecEncIcdf16(s, icdf, ftb) }

// EncBitLogp mirrors ec_enc_bit_logp: encode a single bit with probability of
// "one" equal to 1/(1<<logp).
func (e *ecCtx) EncBitLogp(v int, logp uint32) { e.ecEncBitLogp(v, logp) }

// EncBits mirrors ec_enc_bits: write raw bits at the end of the stream.
func (e *ecCtx) EncBits(fl uint32, bits uint) { e.ecEncBits(fl, bits) }

// EncUint mirrors ec_enc_uint: encode an unsigned integer fl in [0, ft).
func (e *ecCtx) EncUint(fl, ft uint32) { e.ecEncUint(fl, ft) }

// EncPatchInitialBits mirrors ec_enc_patch_initial_bits: patch the initial
// nbits bits of the stream.
func (e *ecCtx) EncPatchInitialBits(val uint32, nbits uint) { e.ecEncPatchInitialBits(val, nbits) }

// EncShrink mirrors ec_enc_shrink: shrink the storage to size bytes.
func (e *ecCtx) EncShrink(size uint32) { e.ecEncShrink(size) }

// EncDone mirrors ec_enc_done: finishes the encoding and flushes all buffered
// bytes.
func (e *ecCtx) EncDone() { e.ecEncDone() }

// RangeBytes mirrors ec_range_bytes: returns the number of range-coder bytes
// written (offs + endOffs after EncDone).
func (e *ecCtx) RangeBytes() uint32 { return e.offs + e.endOffs }
