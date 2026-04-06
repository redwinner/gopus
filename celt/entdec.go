// Copyright (c) 2026
// Pure Go Opus Implementation
// Range decoder for entropy coding (based on opus/src/entdec.c)

package celt

import (
	"errors"
)

// RangeDecoder represents the range decoder state
type RangeDecoder struct {
	Buf        []byte // Input buffer
	BufPtr     int    // Current position in buffer
	Val        uint32 // Current value
	Range      uint32 // Current range
	End        int    // End of valid data
	Storage    int    // Total buffer size
	Error      int    // Error code
}

// NewRangeDecoder creates a new range decoder
func NewRangeDecoder(buf []byte) *RangeDecoder {
	if len(buf) < 1 {
		return nil
	}

	dec := &RangeDecoder{
		Buf:     buf,
		Storage: len(buf),
		End:     len(buf),
		Range:   0xFFFFFFFF,
		Error:   0,
	}

	// Initialize with first bytes
	dec.BufPtr = 0
	dec.Val = 0
	for i := 0; i < 4 && dec.BufPtr < dec.End; i++ {
		dec.Val = (dec.Val << 8) | uint32(dec.Buf[dec.BufPtr])
		dec.BufPtr++
	}

	return dec
}

// Decode decodes a symbol with the given cumulative frequency
// Returns the decoded symbol (cumulative frequency index)
// fl: output low cumulative frequency
// fh: output high cumulative frequency
// ft: total frequency
func (dec *RangeDecoder) Decode(ft uint32) (uint32, error) {
	if dec.Error != 0 {
		return 0, errors.New("decoder in error state")
	}

	if ft <= 0 {
		dec.Error = -1
		return 0, errors.New("invalid total frequency")
	}

	// Normalize
	for dec.Range <= 0x7FFFFFFF {
		dec.Range <<= 8
		dec.Val <<= 8
		if dec.BufPtr < dec.End {
			dec.Val |= uint32(dec.Buf[dec.BufPtr])
			dec.BufPtr++
		}
	}

	r := dec.Range / ft
	d := dec.Val / r

	if d >= ft {
		dec.Error = -1
		return 0, errors.New("decoded value exceeds total frequency")
	}

	return d, nil
}

// DecodeBin decodes a binary symbol
// Prob is the probability of the "1" symbol (0-256)
func (dec *RangeDecoder) DecodeBin(prob uint16) (int, error) {
	if dec.Error != 0 {
		return 0, errors.New("decoder in error state")
	}

	// Normalize
	for dec.Range <= 0x7FFFFFFF {
		if dec.BufPtr >= dec.End {
			dec.Error = -1
			return 0, errors.New("buffer underflow")
		}
		dec.Range <<= 8
		dec.Val = (dec.Val << 8) | uint32(dec.Buf[dec.BufPtr])
		dec.BufPtr++
	}

	r := dec.Range >> 8
	r *= uint32(prob)

	var val int
	if dec.Val >= dec.Range-r {
		val = 1
		dec.Val -= dec.Range - r
		dec.Range = r
	} else {
		val = 0
		dec.Range -= r
	}

	return val, nil
}

// Update updates the decoder state after symbol decoding
// fl: low cumulative frequency of the symbol
// fh: high cumulative frequency of the symbol
// ft: total frequency
func (dec *RangeDecoder) Update(fl, fh, ft uint32) error {
	if dec.Error != 0 {
		return errors.New("decoder in error state")
	}

	r := dec.Range / ft
	dec.Val -= r * fl
	if fh < ft {
		dec.Range = r * (fh - fl)
	} else {
		dec.Range -= r * fl
	}

	return nil
}

// DecodeSymbol decodes a symbol from a cumulative frequency table
func (dec *RangeDecoder) DecodeSymbol(freq []uint32, ft uint32) (int, error) {
	d, err := dec.Decode(ft)
	if err != nil {
		return 0, err
	}

	// Find symbol
	sym := 0
	for sym < len(freq)-1 && d >= freq[sym+1] {
		sym++
	}

	fl := freq[sym]
	var fh uint32
	if sym < len(freq)-1 {
		fh = freq[sym+1]
	} else {
		fh = ft
	}

	dec.Update(fl, fh, ft)
	return sym, nil
}

// DecodeBits decodes a number of bits directly
func (dec *RangeDecoder) DecodeBits(n int) (uint32, error) {
	if n < 0 || n > 32 {
		return 0, errors.New("invalid number of bits")
	}

	var val uint32
	for i := n - 1; i >= 0; i-- {
		bit, err := dec.DecodeBin(128)
		if err != nil {
			return 0, err
		}
		val |= uint32(bit) << uint(i)
	}
	return val, nil
}

// DecodeUInt decodes an unsigned integer
func (dec *RangeDecoder) DecodeUInt(n int) (uint32, error) {
	if n < 0 || n > 32 {
		return 0, errors.New("invalid number of bits")
	}

	// Normalize
	for dec.Range <= 0x7FFFFFFF {
		if dec.BufPtr >= dec.End {
			dec.Error = -1
			return 0, errors.New("buffer underflow")
		}
		dec.Range <<= 8
		dec.Val <<= 8
		dec.Val |= uint32(dec.Buf[dec.BufPtr])
		dec.BufPtr++
	}

	return dec.DecodeBits(n)
}

// DecodeRaw decodes raw bits (for bypassing the range coder)
func (dec *RangeDecoder) DecodeRaw(n int) (uint32, error) {
	// Simplified version - just decode bits at fixed probability
	return dec.DecodeBits(n)
}

// Tell returns the current position in bits
func (dec *RangeDecoder) Tell() int {
	return dec.BufPtr*8 - ec_ilog(dec.Range)
}

// TellFrac returns the current position with fractional precision
func (dec *RangeDecoder) TellFrac() int {
	return dec.BufPtr*8 - ec_ilog(dec.Range)
}

// Reset resets the decoder state
func (dec *RangeDecoder) Reset(buf []byte) {
	dec.Buf = buf
	dec.Storage = len(buf)
	dec.End = len(buf)
	dec.Range = 0xFFFFFFFF
	dec.Error = 0
	dec.BufPtr = 0
	dec.Val = 0

	// Initialize with first bytes
	for i := 0; i < 4 && dec.BufPtr < dec.End; i++ {
		dec.Val = (dec.Val << 8) | uint32(dec.Buf[dec.BufPtr])
		dec.BufPtr++
	}
}

// GetError returns the decoder error state
func (dec *RangeDecoder) GetError() int {
	return dec.Error
}

// GetNbBytes returns the number of bytes decoded so far
func (dec *RangeDecoder) GetNbBytes() int {
	return dec.BufPtr
}

// ReadCdf reads a value using a CDF (cumulative distribution function)
func (dec *RangeDecoder) ReadCdf(cdf []uint16) (int, error) {
	ft := uint32(cdf[len(cdf)-1])
	if ft == 0 {
		return 0, errors.New("invalid CDF")
	}

	d, err := dec.Decode(ft)
	if err != nil {
		return 0, err
	}

	// Find symbol
	sym := 0
	for sym < len(cdf)-1 && d >= uint32(cdf[sym+1]) {
		sym++
	}

	fl := uint32(cdf[sym])
	var fh uint32
	if sym < len(cdf)-1 {
		fh = uint32(cdf[sym+1])
	} else {
		fh = ft
	}

	dec.Update(fl, fh, ft)
	return sym, nil
}

// ReadSymbol reads a symbol with the given probability
func (dec *RangeDecoder) ReadSymbol(prob []uint16) (int, error) {
	// Build cumulative distribution
	ft := uint32(0)
	freq := make([]uint32, len(prob)+1)
	for i, p := range prob {
		freq[i] = ft
		ft += uint32(p)
	}
	freq[len(prob)] = ft

	return dec.DecodeSymbol(freq, ft)
}

// ReadInt reads an integer using a variable-length encoding
func (dec *RangeDecoder) ReadInt(n int) (int, error) {
	if n <= 0 {
		return 0, nil
	}

	// Decode sign bit
	sign, err := dec.DecodeBin(128)
	if err != nil {
		return 0, err
	}

	// Decode magnitude
	val, err := dec.DecodeBits(n)
	if err != nil {
		return 0, err
	}

	if sign != 0 {
		return -int(val), nil
	}
	return int(val), nil
}

// Done finalizes the decoding
func (dec *RangeDecoder) Done() error {
	// Verify we have valid state
	if dec.Error != 0 {
		return errors.New("decoder in error state")
	}
	return nil
}
