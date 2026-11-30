package celt

// Range encoder, ported from celt/entenc.c.

// ecWriteByte writes one byte at the front of the buffer. Returns -1 on
// overflow (mirroring the C return value).
func (e *ecEnc) ecWriteByte(value uint32) int {
	if e.offs+e.endOffs >= uint32(len(e.buf)) {
		return -1
	}
	e.buf[e.offs] = byte(value)
	e.offs++
	return 0
}

// ecWriteByteAtEnd writes one byte at the back of the buffer. Returns -1 on
// overflow.
func (e *ecEnc) ecWriteByteAtEnd(value uint32) int {
	if e.offs+e.endOffs >= uint32(len(e.buf)) {
		return -1
	}
	e.endOffs++
	e.buf[e.storage-e.endOffs] = byte(value)
	return 0
}

// ecEncCarryOut outputs a symbol, with a carry bit.
func (e *ecEnc) ecEncCarryOut(c int) {
	if c != ecSymMax {
		// No further carry propagation possible, flush buffer.
		carry := c >> ecSymBits
		// Don't output a byte on the first write.
		if e.rem >= 0 {
			e.error |= e.ecWriteByte(uint32(e.rem + carry))
		}
		if e.ext > 0 {
			sym := (ecSymMax + carry) & ecSymMax
			for {
				e.error |= e.ecWriteByte(uint32(sym))
				e.ext--
				if e.ext <= 0 {
					break
				}
			}
		}
		e.rem = c & ecSymMax
	} else {
		e.ext++
	}
}

// ecEncNormalize outputs bits and rescales the range when it gets too small.
func (e *ecEnc) ecEncNormalize() {
	for e.rng <= ecCodeBot {
		e.ecEncCarryOut(int(e.val >> ecCodeShift))
		// Move the next-to-high-order symbol into the high-order position.
		e.val = (e.val << ecSymBits) & (ecCodeTop - 1)
		e.rng <<= ecSymBits
		e.nbitsTotal += ecSymBits
	}
}

// ecEncInit initializes the encoder with an output buffer.
func (e *ecEnc) ecEncInit(buf []byte) {
	e.buf = buf
	e.endOffs = 0
	e.endWindow = 0
	e.nendBits = 0
	// This is the offset from which ecTell will subtract partial bits.
	e.nbitsTotal = ecCodeBits + 1
	e.offs = 0
	e.rng = ecCodeTop
	e.rem = -1
	e.val = 0
	e.ext = 0
	e.storage = uint32(len(buf))
	e.error = 0
}

// ecEncode encodes a symbol in a frequency table of ft entries, with the
// symbol's cumulative frequency in [fl, fh).
func (e *ecEnc) ecEncode(fl, fh, ft uint32) {
	r := celtUdiv(e.rng, ft)
	if fl > 0 {
		e.val += e.rng - r*(ft-fl)
		e.rng = r * (fh - fl)
	} else {
		e.rng -= r * (ft - fh)
	}
	e.ecEncNormalize()
}

// ecEncodeBin encodes a symbol with a probability of _fh-_fl over 1<<_bits.
func (e *ecEnc) ecEncodeBin(fl, fh, bits uint32) {
	r := e.rng >> bits
	if fl > 0 {
		e.val += e.rng - r*((1<<bits)-fl)
		e.rng = r * (fh - fl)
	} else {
		e.rng -= r * ((1 << bits) - fh)
	}
	e.ecEncNormalize()
}

// ecEncBitLogp encodes a single bit with probability of "one" equal to
// 1/(1<<logp).
func (e *ecEnc) ecEncBitLogp(v int, logp uint32) {
	r := e.rng
	l := e.val
	s := r >> logp
	r -= s
	if v != 0 {
		e.val = l + r
	}
	if v != 0 {
		e.rng = s
	} else {
		e.rng = r
	}
	e.ecEncNormalize()
}

// ecEncIcdf encodes a symbol using an inverse cumulative distribution table
// of unsigned bytes with ftb bits of precision.
func (e *ecEnc) ecEncIcdf(s int, icdf []byte, ftb uint32) {
	r := e.rng >> ftb
	if s > 0 {
		e.val += e.rng - r*uint32(icdf[s-1])
		e.rng = r * uint32(icdf[s-1]-icdf[s])
	} else {
		e.rng -= r * uint32(icdf[s])
	}
	e.ecEncNormalize()
}

// ecEncIcdf16 encodes a symbol using an inverse cumulative distribution
// table of unsigned 16-bit entries with ftb bits of precision.
func (e *ecEnc) ecEncIcdf16(s int, icdf []uint16, ftb uint32) {
	r := e.rng >> ftb
	if s > 0 {
		e.val += e.rng - r*uint32(icdf[s-1])
		e.rng = r * uint32(icdf[s-1]-icdf[s])
	} else {
		e.rng -= r * uint32(icdf[s])
	}
	e.ecEncNormalize()
}

// ecEncUint encodes an unsigned integer fl in [0, ft).
func (e *ecEnc) ecEncUint(fl, ft uint32) {
	// In order to optimize EC_ILOG(), it is undefined for the value 0.
	if ft <= 1 {
		panic("celt: ecEncUint requires ft > 1")
	}
	ft--
	ftb := ecIlog(ft)
	if ftb > ecUintBits {
		ftb -= ecUintBits
		t := (ft >> uint(ftb)) + 1
		f := fl >> uint(ftb)
		e.ecEncode(f, f+1, t)
		e.ecEncBits(fl&((1<<uint(ftb))-1), uint(ftb))
	} else {
		e.ecEncode(fl, fl+1, ft+1)
	}
}

// ecEncBits writes raw bits at the end of the stream.
func (e *ecEnc) ecEncBits(fl uint32, bits uint) {
	window := e.endWindow
	used := e.nendBits
	if bits == 0 {
		panic("celt: ecEncBits requires bits > 0")
	}
	if uint(used)+bits > ecWindowSize {
		for {
			e.error |= e.ecWriteByteAtEnd(uint32(window) & ecSymMax)
			window >>= ecSymBits
			used -= ecSymBits
			if used < ecSymBits {
				break
			}
		}
	}
	window |= ecWindow(fl) << uint(used)
	used += int(bits)
	e.endWindow = window
	e.nendBits = used
	e.nbitsTotal += int(bits)
}

// ecEncPatchInitialBits patches the initial _nbits bits of the stream.
func (e *ecEnc) ecEncPatchInitialBits(val uint32, nbits uint) {
	if nbits > ecSymBits {
		panic("celt: ecEncPatchInitialBits requires nbits <= 8")
	}
	shift := ecSymBits - int(nbits)
	mask := uint32((1<<nbits)-1) << uint(shift)
	if e.offs > 0 {
		// The first byte has been finalized.
		e.buf[0] = byte((uint32(e.buf[0]) &^ mask) | (val << uint(shift)))
	} else if e.rem >= 0 {
		// The first byte is still awaiting carry propagation.
		e.rem = (e.rem &^ int(mask)) | int(val)<<uint(shift)
	} else if e.rng <= (ecCodeTop >> nbits) {
		// The renormalization loop has never been run.
		e.val = (e.val &^ (mask << ecCodeShift)) | (val << uint(ecCodeShift+shift))
	} else {
		// The encoder hasn't even encoded _nbits of data yet.
		e.error = -1
	}
}

// ecEncShrink shrinks the storage to _size bytes.
func (e *ecEnc) ecEncShrink(size uint32) {
	if e.offs+e.endOffs > size {
		panic("celt: ecEncShrink: offs+endOffs > size")
	}
	copy(e.buf[size-e.endOffs:size], e.buf[e.storage-e.endOffs:e.storage])
	e.storage = size
}

// ecEncDone finishes the encoding and flushes all buffered bytes.
func (e *ecEnc) ecEncDone() {
	var window ecWindow
	var used int
	var msk uint32
	var end uint32
	var l int
	// We output the minimum number of bits that ensures that the symbols
	// encoded thus far will be decoded correctly regardless of the bits that
	// follow.
	l = ecCodeBits - ecIlog(e.rng)
	msk = (ecCodeTop - 1) >> uint(l)
	end = (e.val + msk) &^ msk
	if (end | msk) >= e.val+e.rng {
		l++
		msk >>= 1
		end = (e.val + msk) &^ msk
	}
	for l > 0 {
		e.ecEncCarryOut(int(end >> ecCodeShift))
		end = (end << ecSymBits) & (ecCodeTop - 1)
		l -= ecSymBits
	}
	// If we have a buffered byte flush it into the output buffer.
	if e.rem >= 0 || e.ext > 0 {
		e.ecEncCarryOut(0)
	}
	// If we have buffered extra bits, flush them as well.
	window = e.endWindow
	used = e.nendBits
	for used >= ecSymBits {
		e.error |= e.ecWriteByteAtEnd(uint32(window) & ecSymMax)
		window >>= ecSymBits
		used -= ecSymBits
	}
	// Clear any excess space and add any remaining extra bits to the last
	// byte.
	if e.error == 0 {
		if e.buf != nil {
			clear(e.buf[e.offs : e.storage-e.endOffs])
		}
		if used > 0 {
			// If there's no range coder data at all, give up.
			if e.endOffs >= e.storage {
				e.error = -1
			} else {
				l = -l
				// If we've busted, don't add too many extra bits to the last
				// byte; it would corrupt the range coder data.
				if e.offs+e.endOffs >= e.storage && uint(l) < uint(used) {
					window &= ecWindow(1<<uint(l)) - 1
					e.error = -1
				}
				e.buf[e.storage-e.endOffs-1] |= byte(window)
			}
		}
	}
}
