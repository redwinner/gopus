package celt

// Range decoder, ported from celt/entdec.c.

// ecReadByte reads one byte from the front of the buffer, or 0 at the end.
func (e *ecDec) ecReadByte() int {
	if e.offs < uint32(len(e.buf)) {
		b := int(e.buf[e.offs])
		e.offs++
		return b
	}
	return 0
}

// ecReadByteFromEnd reads one byte from the back of the buffer, or 0 at the
// end. It mirrors C's ec_read_byte_from_end, which indexes off storage (so a
// decoder whose storage was shrunk reads raw bits from the reduced end).
func (e *ecDec) ecReadByteFromEnd() int {
	if e.endOffs < e.storage {
		e.endOffs++
		return int(e.buf[e.storage-e.endOffs])
	}
	return 0
}

// ecDecNormalize normalizes the contents of val and rng so that rng lies
// entirely in the high-order symbol.
func (e *ecDec) ecDecNormalize() {
	for e.rng <= ecCodeBot {
		var sym int
		e.nbitsTotal += ecSymBits
		e.rng <<= ecSymBits
		// Use up the remaining bits from our last symbol.
		sym = e.rem
		// Read the next value from the input.
		e.rem = e.ecReadByte()
		// Take the rest of the bits we need from this new symbol.
		sym = (sym<<ecSymBits | e.rem) >> (ecSymBits - ecCodeExtra)
		// And subtract them from val, capped to be less than EC_CODE_TOP.
		e.val = ((e.val << ecSymBits) + uint32(ecSymMax&^sym)) & (ecCodeTop - 1)
	}
}

// ecDecInit initializes the decoder with an input buffer.
func (e *ecDec) ecDecInit(buf []byte) {
	e.buf = buf
	e.storage = uint32(len(buf))
	e.endOffs = 0
	e.endWindow = 0
	e.nendBits = 0
	// This is the offset from which ecTell will subtract partial bits. The
	// final value after the ecDecNormalize() call will be the same as in the
	// encoder, but we have to compensate for the bits that are added there.
	e.nbitsTotal = ecCodeBits + 1 - ((ecCodeBits-ecCodeExtra)/ecSymBits)*ecSymBits
	e.offs = 0
	e.rng = 1 << ecCodeExtra
	e.rem = e.ecReadByte()
	e.val = e.rng - 1 - uint32(e.rem>>(ecSymBits-ecCodeExtra))
	e.error = 0
	// Normalize the interval.
	e.ecDecNormalize()
}

// ecDecode decodes a symbol from a frequency table of ft entries.
func (e *ecDec) ecDecode(ft uint32) uint32 {
	var s uint32
	e.ext = celtUdiv(e.rng, ft)
	s = e.val / e.ext
	return ft - ecMini(s+1, ft)
}

// ecDecodeBin decodes a symbol with a probability of 1 over 1<<_bits.
func (e *ecDec) ecDecodeBin(bits uint32) uint32 {
	var s uint32
	e.ext = e.rng >> bits
	s = e.val / e.ext
	return (1 << bits) - ecMini(s+1, 1<<bits)
}

// ecDecUpdate updates the decoder state after a symbol in [fl, fh) with a
// total frequency of ft.
func (e *ecDec) ecDecUpdate(fl, fh, ft uint32) {
	s := e.ext * (ft - fh)
	e.val -= s
	if fl > 0 {
		e.rng = e.ext * (fh - fl)
	} else {
		e.rng -= s
	}
	e.ecDecNormalize()
}

// ecDecBitLogp decodes a single bit with probability of "one" equal to
// 1/(1<<logp). Returns 0 or 1.
func (e *ecDec) ecDecBitLogp(logp uint32) int {
	r := e.rng
	d := e.val
	s := r >> logp
	ret := 0
	if d < s {
		ret = 1
	}
	if ret == 0 {
		e.val = d - s
	}
	if ret != 0 {
		e.rng = s
	} else {
		e.rng = r - s
	}
	e.ecDecNormalize()
	return ret
}

// ecDecIcdf decodes a symbol using an inverse cumulative distribution table
// of unsigned bytes with ftb bits of precision.
func (e *ecDec) ecDecIcdf(icdf []byte, ftb uint32) int {
	s := e.rng
	r := s >> ftb
	d := e.val
	t := s
	ret := -1
	for {
		t = s
		ret++
		s = r * uint32(icdf[ret])
		if d >= s {
			break
		}
	}
	e.val = d - s
	e.rng = t - s
	e.ecDecNormalize()
	return ret
}

// ecDecIcdf16 decodes a symbol using an inverse cumulative distribution
// table of unsigned 16-bit entries with ftb bits of precision.
func (e *ecDec) ecDecIcdf16(icdf []uint16, ftb uint32) int {
	s := e.rng
	r := s >> ftb
	d := e.val
	t := s
	ret := -1
	for {
		t = s
		ret++
		s = r * uint32(icdf[ret])
		if d >= s {
			break
		}
	}
	e.val = d - s
	e.rng = t - s
	e.ecDecNormalize()
	return ret
}

// ecDecUint decodes an unsigned integer in [0, ft).
func (e *ecDec) ecDecUint(ft uint32) uint32 {
	if ft <= 1 {
		panic("celt: ecDecUint requires ft > 1")
	}
	var ftb int
	ft--
	ftb = ecIlog(ft)
	if ftb > ecUintBits {
		var t uint32
		ftb -= ecUintBits
		t = (ft >> uint(ftb)) + 1
		s := e.ecDecode(t)
		e.ecDecUpdate(s, s+1, t)
		u := (s << uint(ftb)) | e.ecDecBits(uint(ftb))
		if u <= ft {
			return u
		}
		e.error = 1
		return ft
	}
	ft++
	s := e.ecDecode(ft)
	e.ecDecUpdate(s, s+1, ft)
	return s
}

// ecDecBits reads raw bits from the end of the stream.
func (e *ecDec) ecDecBits(bits uint) uint32 {
	window := e.endWindow
	available := e.nendBits
	if uint(available) < bits {
		for {
			window |= ecWindow(e.ecReadByteFromEnd()) << uint(available)
			available += ecSymBits
			if available > ecWindowSize-ecSymBits {
				break
			}
		}
	}
	ret := uint32(window) & ((1 << bits) - 1)
	window >>= bits
	available -= int(bits)
	e.endWindow = window
	e.nendBits = available
	e.nbitsTotal += int(bits)
	return ret
}
