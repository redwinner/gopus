// Copyright (c) 2026
// Pure Go Opus Implementation
// Range encoder for entropy coding (based on opus/src/entenc.c)

package celt

import (
	"errors"
)

// RangeEncoder represents the range encoder state
type RangeEncoder struct {
	Buf        []byte // Output buffer
	BufPtr     int    // Current position in buffer
	Val        uint32 // Current value
	Range      uint32 // Current range
	Ext        int    // Number of outstanding extension bytes
	Storage    int    // Total allocated storage
	Error      int    // Error code
	NbEncBytes int    // Number of encoded bytes
}

// EC_ILOG constants for range coder
const (
	EC_ILOG = 7 // EC_ILOG for 32-bit values
	EC_SYM_BITS = 8
	EC_CODE_BITS = 32
	EC_CODE_EXTRA = (EC_CODE_BITS - 2) % EC_SYM_BITS + 1
	EC_CODE_SHIFT = EC_CODE_BITS - EC_CODE_EXTRA
	EC_SYM_MAX = (1 << EC_SYM_BITS) - 1
	EC_MIN_PROB = 1
)

// EC_UINT_BITS is the number of bits to use for unsigned integers
const EC_UINT_BITS = 8

// NewRangeEncoder creates a new range encoder
func NewRangeEncoder(buf []byte) *RangeEncoder {
	enc := &RangeEncoder{
		Buf:     buf,
		Storage: len(buf),
		Range:   0xFFFFFFFF,
		Val:     0,
		Ext:     0,
		BufPtr:  0,
		Error:   0,
	}
	return enc
}

// Encode encodes a symbol with the given cumulative frequency
// ft: total frequency
// fl: low cumulative frequency of the symbol
// fh: high cumulative frequency of the symbol
func (enc *RangeEncoder) Encode(fl, fh, ft uint32) error {
	if enc.Error != 0 {
		return errors.New("encoder in error state")
	}

	// Normalize
	for enc.Range <= (0xFFFFFFFF >> EC_SYM_BITS) {
		enc.Range <<= EC_SYM_BITS
		enc.Val <<= EC_SYM_BITS
	}

	r := enc.Range / ft
	diff := r * (ft - fh)

	enc.Val += diff
	if fl > 0 {
		enc.Range = r * (fh - fl)
	} else {
		enc.Range -= diff
	}

	enc.NbEncBytes++
	return nil
}

// EncodeBin encodes a binary symbol
// Prob is the probability of the "1" symbol (0-256)
func (enc *RangeEncoder) EncodeBin(val int, prob uint16) error {
	if enc.Error != 0 {
		return errors.New("encoder in error state")
	}

	// Normalize if needed
	for enc.Range <= 0x7FFFFFFF {
		if enc.BufPtr >= enc.Storage {
			enc.Error = -1
			return errors.New("buffer overflow")
		}

		// Output a byte
		if enc.Ext > 0 {
			// Handle extension bytes
			extVal := int((enc.Val >> EC_CODE_SHIFT) & EC_SYM_MAX)
			enc.Val -= uint32(extVal) << EC_CODE_SHIFT

			if extVal+enc.Ext > EC_SYM_MAX {
				enc.Buf[enc.BufPtr] = byte(extVal + enc.Ext)
				enc.Ext = 0
			} else {
				enc.Buf[enc.BufPtr] = byte(extVal)
			}
			enc.BufPtr++
		} else {
			enc.Buf[enc.BufPtr] = byte((enc.Val >> EC_CODE_SHIFT) & EC_SYM_MAX)
			enc.BufPtr++
			enc.Val <<= EC_SYM_BITS
		}
		enc.Range <<= EC_SYM_BITS
	}

	// Encode binary symbol
	r := enc.Range >> 8
	r *= uint32(prob)

	if val != 0 {
		enc.Val += enc.Range - r
		enc.Range = r
	} else {
		enc.Range -= r
	}

	return nil
}

// EncodeSymbol encodes a symbol from a cumulative frequency table
func (enc *RangeEncoder) EncodeSymbol(sym int, freq []uint32, ft uint32) error {
	if sym < 0 || sym >= len(freq)-1 {
		return errors.New("invalid symbol")
	}

	fl := freq[sym]
	fh := freq[sym+1]

	return enc.Encode(fl, fh, ft)
}

// EncodeBits encodes a number of bits directly
func (enc *RangeEncoder) EncodeBits(bits uint32, n int) error {
	if n < 0 || n > 32 {
		return errors.New("invalid number of bits")
	}

	// Encode bit by bit
	for i := n - 1; i >= 0; i-- {
		bit := int((bits >> uint(i)) & 1)
		if err := enc.EncodeBin(bit, 128); err != nil {
			return err
		}
	}
	return nil
}

// EncodeUInt encodes an unsigned integer
func (enc *RangeEncoder) EncodeUInt(val uint32, n int) error {
	if n < 0 || n > 32 {
		return errors.New("invalid number of bits")
	}

	// Normalize
	for enc.Range <= 0x7FFFFFFF {
		if enc.BufPtr >= enc.Storage {
			enc.Error = -1
			return errors.New("buffer overflow")
		}

		enc.Buf[enc.BufPtr] = byte((enc.Val >> EC_CODE_SHIFT) & EC_SYM_MAX)
		enc.BufPtr++
		enc.Val <<= EC_SYM_BITS
		enc.Range <<= EC_SYM_BITS
	}

	// Encode the value
	enc.EncodeBits(val, n)
	return nil
}

// EncodeRaw encodes raw bits (for bypassing the range coder)
func (enc *RangeEncoder) EncodeRaw(bits uint32, n int) error {
	// This is a simplified version - just encode bits at fixed probability
	return enc.EncodeBits(bits, n)
}

// Tell returns the current position in bits
func (enc *RangeEncoder) Tell() int {
	return enc.BufPtr*8 + 8 - ec_ilog(enc.Range)
}

// TellFrac returns the current position with fractional precision
func (enc *RangeEncoder) TellFrac() int {
	return enc.BufPtr*8 + 8 - ec_ilog(enc.Range)
}

// Done finalizes the encoding and returns the output
func (enc *RangeEncoder) Done() ([]byte, int) {
	// Debug: print initial state
	// fmt.Printf("DEBUG Done: Range=%d, BufPtr=%d, Storage=%d\n", enc.Range, enc.BufPtr, enc.Storage)
	
	// Flush remaining bits
	iteration := 0
	for enc.Range <= 0x7FFFFFFF && enc.Range > 0 {
		if enc.BufPtr >= enc.Storage {
			break
		}

		enc.Buf[enc.BufPtr] = byte((enc.Val >> EC_CODE_SHIFT) & EC_SYM_MAX)
		enc.BufPtr++
		enc.Val <<= EC_SYM_BITS
		enc.Range <<= EC_SYM_BITS
		iteration++
		if iteration > 10 {
			// fmt.Printf("DEBUG: breaking after %d iterations, Range=%d\n", iteration, enc.Range)
			break
		}
	}
	// fmt.Printf("DEBUG Done after: BufPtr=%d\n", enc.BufPtr)

	return enc.Buf[:enc.BufPtr], enc.BufPtr
}

// Reset resets the encoder state
func (enc *RangeEncoder) Reset() {
	enc.Val = 0
	enc.Range = 0xFFFFFFFF
	enc.Ext = 0
	enc.BufPtr = 0
	enc.Error = 0
	enc.NbEncBytes = 0
}

// ec_ilog returns the integer base-2 logarithm of v
func ec_ilog(v uint32) int {
	if v == 0 {
		return 0
	}
	ret := 0
	for v > 0 {
		v >>= 1
		ret++
	}
	return ret
}

// EncodeLogp encodes a symbol using a probability in log domain
func (enc *RangeEncoder) EncodeLogp(val int, logp uint32) error {
	// Simplified version - use binary encode with converted probability
	prob := uint16((1 << (16 - logp)) - 1)
	return enc.EncodeBin(val, prob)
}

// EncodeBitsStep encodes bits one at a time (for iterative encoding)
func (enc *RangeEncoder) EncodeBitsStep(bits uint32, n int) error {
	return enc.EncodeBits(bits, n)
}

// WriteCdf writes a value using a CDF (cumulative distribution function)
func (enc *RangeEncoder) WriteCdf(val int, cdf []uint16) error {
	if val < 0 || val >= len(cdf)-1 {
		return errors.New("invalid CDF value")
	}

	fl := uint32(cdf[val])
	fh := uint32(cdf[val+1])
	ft := uint32(cdf[len(cdf)-1])

	return enc.Encode(fl, fh, ft)
}

// WriteSymbol writes a symbol with the given probability
func (enc *RangeEncoder) WriteSymbol(sym int, prob []uint16) error {
	// Build cumulative distribution
	ft := uint32(0)
	freq := make([]uint32, len(prob)+1)
	for i, p := range prob {
		freq[i] = ft
		ft += uint32(p)
	}
	freq[len(prob)] = ft

	return enc.EncodeSymbol(sym, freq, ft)
}

// WriteInt writes an integer using a variable-length encoding
func (enc *RangeEncoder) WriteInt(val int, n int) error {
	if n <= 0 {
		return nil
	}

	// Encode sign bit
	sign := 0
	if val < 0 {
		sign = 1
		val = -val
	}
	enc.EncodeBin(sign, 128)

	// Encode magnitude
	return enc.EncodeBits(uint32(val), n)
}

// GetError returns the encoder error state
func (enc *RangeEncoder) GetError() int {
	return enc.Error
}

// GetNbBytes returns the number of bytes encoded so far
func (enc *RangeEncoder) GetNbBytes() int {
	return enc.BufPtr
}
