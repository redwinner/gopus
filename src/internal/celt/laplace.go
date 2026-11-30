package celt

// Port of celt/laplace.c (floating-point build — the code is integer-based
// and identical in both builds).

// LAPLACE_LOG_MINP / LAPLACE_MINP / LAPLACE_NMIN.
const (
	laplaceLogMinP = 0
	laplaceMinP    = 1 << laplaceLogMinP
	laplaceNMin    = 16
)

// ecLaplaceGetFreq1 mirrors ec_laplace_get_freq1. decay is positive and at
// most 11456.
func ecLaplaceGetFreq1(fs0 uint32, decay int) uint32 {
	ft := 32768 - laplaceMinP*(2*laplaceNMin) - fs0
	return ft * uint32(16384-decay) >> 15
}

// ecLaplaceGetStartFreq mirrors ec_laplace_get_start_freq from
// celt/tests/test_unit_laplace.c (used to derive fs from decay).
func ecLaplaceGetStartFreq(decay int) uint32 {
	ft := uint32(32768 - laplaceMinP*(2*laplaceNMin+1))
	fs := ft * uint32(16384-decay) / uint32(16384+decay)
	return fs + laplaceMinP
}

// ecLaplaceEncode mirrors ec_laplace_encode.
func ecLaplaceEncode(enc *ecEnc, value *int, fs uint32, decay int) {
	var fl uint32
	val := *value
	fl = 0
	if val != 0 {
		// C: s = -(val<0), i.e. 0 or -1 (used as an all-ones mask in
		// `fl += fs&~s`), not 0/1.
		s := 0
		if val < 0 {
			s = -1
		}
		val = (val + s) ^ s
		fl = fs
		fs = ecLaplaceGetFreq1(fs, decay)
		// Search the decaying part of the PDF.
		i := 1
		for ; fs > 0 && i < val; i++ {
			fs *= 2
			fl += fs + 2*laplaceMinP
			fs = (fs * uint32(decay)) >> 15
		}
		// Everything beyond that has probability LAPLACE_MINP.
		if fs == 0 {
			var di int
			ndiMax := int((32768 - fl + laplaceMinP - 1) >> laplaceLogMinP)
			ndiMax = (ndiMax - s) >> 1
			di = imin(val-i, ndiMax-1)
			fl += uint32((2*di + 1 + s) * laplaceMinP)
			fs = imin32(laplaceMinP, 32768-fl)
			*value = (i + di + s) ^ s
		} else {
			fs += laplaceMinP
			fl += fs &^ uint32(s)
		}
	}
	enc.ecEncodeBin(fl, fl+fs, 15)
}

// ecLaplaceDecode mirrors ec_laplace_decode.
func ecLaplaceDecode(dec *ecDec, fs uint32, decay int) int {
	val := 0
	var fl uint32
	fm := dec.ecDecodeBin(15)
	fl = 0
	if fm >= fs {
		val++
		fl = fs
		fs = ecLaplaceGetFreq1(fs, decay) + laplaceMinP
		// Search the decaying part of the PDF.
		for fs > laplaceMinP && fm >= fl+2*fs {
			fs *= 2
			fl += fs
			fs = ((fs - 2*laplaceMinP) * uint32(decay)) >> 15
			fs += laplaceMinP
			val++
		}
		// Everything beyond that has probability LAPLACE_MINP.
		if fs <= laplaceMinP {
			di := int(fm-fl) >> (laplaceLogMinP + 1)
			val += di
			fl += uint32(2 * di * laplaceMinP)
		}
		if fm < fl+fs {
			val = -val
		} else {
			fl += fs
		}
	}
	dec.ecDecUpdate(fl, imin32(fl+fs, 32768), 32768)
	return val
}

// ecLaplaceEncodeP0 mirrors ec_laplace_encode_p0.
func ecLaplaceEncodeP0(enc *ecEnc, value int, p0 uint16, decay uint16) {
	var s int
	signIcdf := [3]uint16{}
	signIcdf[0] = 32768 - p0
	signIcdf[1] = signIcdf[0] / 2
	signIcdf[2] = 0
	if value == 0 {
		s = 0
	} else if value > 0 {
		s = 1
	} else {
		s = 2
	}
	enc.ecEncIcdf16(s, signIcdf[:], 15)
	value = abs(value)
	if value != 0 {
		var icdf [8]uint16
		icdf[0] = uint16(imax(7, int(decay)))
		for i := 1; i < 7; i++ {
			icdf[i] = uint16(imax(7-i, int(icdf[i-1])*int(decay)>>15))
		}
		icdf[7] = 0
		value--
		for {
			enc.ecEncIcdf16(imin(value, 7), icdf[:], 15)
			value -= 7
			if value < 0 {
				break
			}
		}
	}
}

// ecLaplaceDecodeP0 mirrors ec_laplace_decode_p0.
func ecLaplaceDecodeP0(dec *ecDec, p0 uint16, decay uint16) int {
	var s int
	signIcdf := [3]uint16{}
	signIcdf[0] = 32768 - p0
	signIcdf[1] = signIcdf[0] / 2
	signIcdf[2] = 0
	s = dec.ecDecIcdf16(signIcdf[:], 15)
	if s == 2 {
		s = -1
	}
	if s != 0 {
		var icdf [8]uint16
		icdf[0] = uint16(imax(7, int(decay)))
		for i := 1; i < 7; i++ {
			icdf[i] = uint16(imax(7-i, int(icdf[i-1])*int(decay)>>15))
		}
		icdf[7] = 0
		value := 1
		for {
			v := dec.ecDecIcdf16(icdf[:], 15)
			value += v
			if v != 7 {
				break
			}
		}
		return s * value
	}
	return 0
}

func imin(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func imax(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func imin32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}
