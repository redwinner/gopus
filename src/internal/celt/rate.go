package celt

// Port of celt/rate.c (non-CUSTOM_MODES, non-QEXT parts) plus the inline
// helpers from rate.h: the pulse allocation used by both encoder and decoder.

const (
	allocSteps   = 6
	maxPseudo    = 40
	logMaxPseudo = 6
	maxFineBits  = 8
	fineOffset   = 21
)

// log2FracTable mirrors LOG2_FRAC_TABLE.
var log2FracTable = [24]uint8{
	0,
	8, 13,
	16, 19, 21, 23,
	24, 26, 27, 28, 29, 30, 31, 32,
	32, 33, 34, 34, 35, 36, 36, 37, 37,
}

// getPulses mirrors the get_pulses helper.
func getPulses(i int) int {
	if i < 8 {
		return i
	}
	return (8 + (i & 7)) << ((i >> 3) - 1)
}

// bits2pulses mirrors the bits2pulses inline helper.
func bits2pulses(m *celtMode, band, LM, bits int) int {
	var i int
	lm := LM + 1
	cache := m.cache.bits[m.cache.index[lm*m.nbEBands+band]:]
	lo := 0
	hi := int(cache[0])
	bits--
	for i = 0; i < logMaxPseudo; i++ {
		mid := (lo + hi + 1) >> 1
		if int(cache[mid]) >= bits {
			hi = mid
		} else {
			lo = mid
		}
	}
	loBits := -1
	if lo != 0 {
		loBits = int(cache[lo])
	}
	if bits-loBits <= int(cache[hi])-bits {
		return lo
	}
	return hi
}

// pulses2bits mirrors the pulses2bits inline helper.
func pulses2bits(m *celtMode, band, LM, pulses int) int {
	lm := LM + 1
	cache := m.cache.bits[m.cache.index[lm*m.nbEBands+band]:]
	if pulses == 0 {
		return 0
	}
	return int(cache[pulses]) + 1
}

// interpBits2pulses mirrors interp_bits2pulses.
func interpBits2pulses(m *celtMode, start, end, skipStart int, bits1, bits2, thresh, cap []int,
	total int32, balance *int32, skipRsv int, intensity *int, intensityRsv int,
	dualStereo *int, dualStereoRsv int, bits, ebits, finePriority []int,
	C, LM int, ec *ecCtx, encode bool, prev, signalBandwidth int) int {

	allocFloor := C << bitres
	stereo := 0
	if C > 1 {
		stereo = 1
	}
	logM := LM << bitres
	lo := 0
	hi := 1 << allocSteps
	for i := 0; i < allocSteps; i++ {
		mid := (lo + hi) >> 1
		psum := int32(0)
		done := false
		for j := end - 1; j >= start; j-- {
			tmp := bits1[j] + (mid * bits2[j] >> allocSteps)
			if tmp >= thresh[j] || done {
				done = true
				// Don't allocate more than we can actually use.
				psum += int32(imin(tmp, cap[j]))
			} else {
				if tmp >= allocFloor {
					psum += int32(allocFloor)
				}
			}
		}
		if psum > total {
			hi = mid
		} else {
			lo = mid
		}
	}
	psum := int32(0)
	done := false
	for j := end - 1; j >= start; j-- {
		tmp := bits1[j] + (lo * bits2[j] >> allocSteps)
		if tmp < thresh[j] && !done {
			if tmp >= allocFloor {
				tmp = allocFloor
			} else {
				tmp = 0
			}
		} else {
			done = true
		}
		// Don't allocate more than we can actually use.
		tmp = imin(tmp, cap[j])
		bits[j] = tmp
		psum += int32(tmp)
	}

	// Decide which bands to skip, working backwards from the end.
	codedBands := end
	for {
		var bandWidth, bandBits, rem int
		j := codedBands - 1
		// Never skip the first band, nor a band boosted by dynalloc.
		if j <= skipStart {
			// Give the bit reserved to end skipping back.
			total += int32(skipRsv)
			break
		}
		// Figure out how many left-over bits we would add to this band.
		left := total - psum
		percoeff := celtUdiv(uint32(left), uint32(int(m.eBands[codedBands])-int(m.eBands[start])))
		left -= int32(int(m.eBands[codedBands])-int(m.eBands[start])) * int32(percoeff)
		rem = imax(int(left-int32(int(m.eBands[j])-int(m.eBands[start]))), 0)
		bandWidth = int(m.eBands[codedBands]) - int(m.eBands[j])
		bandBits = bits[j] + int(percoeff)*bandWidth + rem
		// Only code a skip decision if we're above the threshold for this band.
		if bandBits >= imax(thresh[j], allocFloor+(1<<bitres)) {
			if encode {
				depthThreshold := 0
				if codedBands > 17 {
					if j < prev {
						depthThreshold = 7
					} else {
						depthThreshold = 9
					}
				}
				if codedBands <= start+2 || (bandBits > (depthThreshold*bandWidth<<LM<<bitres)>>4 && j <= signalBandwidth) {
					ec.ecEncBitLogp(1, 1)
					break
				}
				ec.ecEncBitLogp(0, 1)
			} else if ec.ecDecBitLogp(1) != 0 {
				break
			}
			// We used a bit to skip this band.
			psum += 1 << bitres
			bandBits -= 1 << bitres
		}
		// Reclaim the bits originally allocated to this band.
		psum -= int32(bits[j]) + int32(intensityRsv)
		if intensityRsv > 0 {
			intensityRsv = int(log2FracTable[j-start])
		}
		psum += int32(intensityRsv)
		if bandBits >= allocFloor {
			// If we have enough for a fine energy bit per channel, use it.
			psum += int32(allocFloor)
			bits[j] = allocFloor
		} else {
			// Otherwise this band gets nothing at all.
			bits[j] = 0
		}
		codedBands--
	}

	// Code the intensity and dual stereo parameters.
	if intensityRsv > 0 {
		if encode {
			if *intensity > start {
				*intensity = imin(*intensity, codedBands)
			}
			ec.ecEncUint(uint32(*intensity-start), uint32(codedBands+1-start))
		} else {
			*intensity = start + int(ec.ecDecUint(uint32(codedBands+1-start)))
		}
	} else {
		*intensity = 0
	}
	if *intensity <= start {
		total += int32(dualStereoRsv)
		dualStereoRsv = 0
	}
	if dualStereoRsv > 0 {
		if encode {
			ec.ecEncBitLogp(*dualStereo, 1)
		} else {
			*dualStereo = ec.ecDecBitLogp(1)
		}
	} else {
		*dualStereo = 0
	}

	// Allocate the remaining bits.
	left := total - psum
	percoeff := celtUdiv(uint32(left), uint32(int(m.eBands[codedBands])-int(m.eBands[start])))
	left -= int32(int(m.eBands[codedBands])-int(m.eBands[start])) * int32(percoeff)
	for j := start; j < codedBands; j++ {
		bits[j] += int(percoeff) * (int(m.eBands[j+1]) - int(m.eBands[j]))
	}
	for j := start; j < codedBands; j++ {
		tmp := imin32(uint32(left), uint32(int(m.eBands[j+1])-int(m.eBands[j])))
		bits[j] += int(tmp)
		left -= int32(tmp)
	}

	bal := int32(0)
	for j := start; j < codedBands; j++ {
		var offset int
		var excess, bit int32
		N0 := int(m.eBands[j+1]) - int(m.eBands[j])
		N := N0 << LM
		bit = int32(bits[j]) + bal

		if N > 1 {
			excess = imax32(bit-int32(cap[j]), 0)
			bits[j] = int(bit - excess)

			// Compensate for the extra DoF in stereo.
			den := C * N
			if C == 2 && N > 2 && *dualStereo == 0 && j < *intensity {
				den++
			}
			NClogN := den * (int(m.logN[j]) + logM)

			// Offset for the number of fine bits by log2(N)/2 + FINE_OFFSET.
			offset = (NClogN >> 1) - den*fineOffset

			// N=2 is the only point that doesn't match the curve.
			if N == 2 {
				offset += den << bitres >> 2
			}

			// Changing the offset for allocating the second and third fine
			// energy bits.
			if bits[j]+offset < den*2<<bitres {
				offset += NClogN >> 2
			} else if bits[j]+offset < den*3<<bitres {
				offset += NClogN >> 3
			}

			// Divide with rounding.
			ebits[j] = imax(0, (bits[j] + offset + (den << (bitres - 1))))
			ebits[j] = int(celtUdiv(uint32(ebits[j]), uint32(den))) >> bitres

			// Make sure not to bust.
			if C*ebits[j] > (bits[j] >> bitres) {
				ebits[j] = bits[j] >> stereo >> bitres
			}

			// More than that is useless because that's about as far as PVQ can go.
			ebits[j] = imin(ebits[j], maxFineBits)

			// If we rounded down or capped this band, make it a candidate for
			// the final fine energy pass.
			if ebits[j]*(den<<bitres) >= bits[j]+offset {
				finePriority[j] = 1
			} else {
				finePriority[j] = 0
			}

			// Remove the allocated fine bits; the rest are assigned to PVQ.
			bits[j] -= C * ebits[j] << bitres
		} else {
			// For N=1, all bits go to fine energy except for a single sign bit.
			excess = imax32(0, bit-int32(C<<bitres))
			bits[j] = int(bit - excess)
			ebits[j] = 0
			finePriority[j] = 1
		}

		// Fine energy can't take advantage of the re-balancing in
		// quant_all_bands(); do the re-balancing here.
		if excess > 0 {
			extraFine := imin(int(excess>>(stereo+bitres)), maxFineBits-ebits[j])
			ebits[j] += extraFine
			extraBits := extraFine * C << bitres
			if extraBits >= int(excess-bal) {
				finePriority[j] = 1
			} else {
				finePriority[j] = 0
			}
			excess -= int32(extraBits)
		}
		bal = excess
	}
	*balance = bal

	// The skipped bands use all their bits for fine energy.
	for j := codedBands; j < end; j++ {
		ebits[j] = bits[j] >> stereo >> bitres
		bits[j] = 0
		if ebits[j] < 1 {
			finePriority[j] = 1
		} else {
			finePriority[j] = 0
		}
	}
	return codedBands
}

// cltComputeAllocation mirrors clt_compute_allocation.
func cltComputeAllocation(m *celtMode, start, end int, offsets, cap []int, allocTrim int,
	intensity, dualStereo *int, total int32, balance *int32, pulses, ebits, finePriority []int,
	C, LM int, ec *ecCtx, encode bool, prev, signalBandwidth int) int {

	total = imax32(total, 0)
	length := m.nbEBands
	skipStart := start
	// Reserve a bit to signal the end of manually skipped bands.
	skipRsv := 0
	if total >= 1<<bitres {
		skipRsv = 1 << bitres
	}
	total -= int32(skipRsv)
	// Reserve bits for the intensity and dual stereo parameters.
	intensityRsv, dualStereoRsv := 0, 0
	if C == 2 {
		intensityRsv = int(log2FracTable[end-start])
		if intensityRsv > int(total) {
			intensityRsv = 0
		} else {
			total -= int32(intensityRsv)
			if total >= 1<<bitres {
				dualStereoRsv = 1 << bitres
			}
			total -= int32(dualStereoRsv)
		}
	}
	bits1 := make([]int, length)
	bits2 := make([]int, length)
	thresh := make([]int, length)
	trimOffset := make([]int, length)

	for j := start; j < end; j++ {
		// Below this threshold, we're sure not to allocate any PVQ bits.
		thresh[j] = imax(C<<bitres, (3*(int(m.eBands[j+1])-int(m.eBands[j]))<<LM<<bitres)>>4)
		// Tilt of the allocation curve.
		trimOffset[j] = C * (int(m.eBands[j+1]) - int(m.eBands[j])) * (allocTrim - 5 - LM) * (end - j - 1) *
			(1 << (LM + bitres)) >> 6
		// Giving less resolution to single-coefficient bands.
		if (int(m.eBands[j+1])-int(m.eBands[j]))<<LM == 1 {
			trimOffset[j] -= C << bitres
		}
	}
	lo := 1
	hi := m.nbAllocVectors - 1
	for lo <= hi {
		done := false
		psum := int32(0)
		mid := (lo + hi) >> 1
		for j := end - 1; j >= start; j-- {
			N := int(m.eBands[j+1]) - int(m.eBands[j])
			bitsj := C * N * int(m.allocVectors[mid*length+j]) << LM >> 2
			if bitsj > 0 {
				bitsj = imax(0, bitsj+trimOffset[j])
			}
			bitsj += offsets[j]
			if bitsj >= thresh[j] || done {
				done = true
				// Don't allocate more than we can actually use.
				psum += int32(imin(bitsj, cap[j]))
			} else {
				if bitsj >= C<<bitres {
					psum += int32(C << bitres)
				}
			}
		}
		if psum > total {
			hi = mid - 1
		} else {
			lo = mid + 1
		}
	}
	hi = lo
	lo = hi - 1
	// Interpolate between lo and hi.
	for j := start; j < end; j++ {
		N := int(m.eBands[j+1]) - int(m.eBands[j])
		bits1j := C * N * int(m.allocVectors[lo*length+j]) << LM >> 2
		var bits2j int
		if hi >= m.nbAllocVectors {
			bits2j = cap[j]
		} else {
			bits2j = C * N * int(m.allocVectors[hi*length+j]) << LM >> 2
		}
		if bits1j > 0 {
			bits1j = imax(0, bits1j+trimOffset[j])
		}
		if bits2j > 0 {
			bits2j = imax(0, bits2j+trimOffset[j])
		}
		if lo > 0 {
			bits1j += offsets[j]
		}
		bits2j += offsets[j]
		if offsets[j] > 0 {
			skipStart = j
		}
		bits2j = imax(0, bits2j-bits1j)
		bits1[j] = bits1j
		bits2[j] = bits2j
	}
	return interpBits2pulses(m, start, end, skipStart, bits1, bits2, thresh, cap,
		total, balance, skipRsv, intensity, intensityRsv, dualStereo, dualStereoRsv,
		pulses, ebits, finePriority, C, LM, ec, encode, prev, signalBandwidth)
}

func imax32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
