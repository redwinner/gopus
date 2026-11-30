// Mirrors silk/encode_pulses.c, silk/shell_coder.c (encoder side) and
// silk/code_signs.c (encoder side).
package silk

import "github.com/redwinner/gopus/internal/celt"

// combineAndCheck mirrors the static combine_and_check in encode_pulses.c:
// pairwise-combines pulses_in into pulses_comb (len output values), returning
// 1 (without writing the failing slot) if any sum exceeds maxPulses.
func combineAndCheck(pulsesComb, pulsesIn []int, maxPulses, length int) int {
	for k := 0; k < length; k++ {
		sum := pulsesIn[2*k] + pulsesIn[2*k+1]
		if sum > maxPulses {
			return 1
		}
		pulsesComb[k] = sum
	}
	return 0
}

// encodePulses encodes the quantization indices of the excitation.
// pulses must be a buffer of at least maxFrameLength+shellCodecFrameLen
// entries (the C caller passes psEncC->pulses, which is MAX_FRAME_LENGTH).
func encodePulses(rc *celt.RangeEncoder, signalType, quantOffsetType int, pulses []int8, frameLength int) {
	var pulsesComb [8]int

	// Prepare for shell coding: number of shell blocks.
	iter := frameLength >> log2ShellCodecLen
	if iter*shellCodecFrameLen < frameLength {
		// Only happens for 10 ms @ 12 kHz: pad with zeros.
		iter++
		for k := 0; k < shellCodecFrameLen; k++ {
			pulses[frameLength+k] = 0
		}
	}

	// Absolute values of the pulses.
	absPulses := make([]int, iter*shellCodecFrameLen)
	for i := 0; i < iter*shellCodecFrameLen; i += 4 {
		absPulses[i+0] = absInt(int(pulses[i+0]))
		absPulses[i+1] = absInt(int(pulses[i+1]))
		absPulses[i+2] = absInt(int(pulses[i+2]))
		absPulses[i+3] = absInt(int(pulses[i+3]))
	}

	sumPulses := make([]int, iter)
	nRshifts := make([]int, iter)
	absPtr := 0
	for i := 0; i < iter; i++ {
		nRshifts[i] = 0
		block := absPulses[absPtr : absPtr+shellCodecFrameLen]
		for {
			scaleDown := 0
			scaleDown += combineAndCheck(pulsesComb[:], block, int(maxPulsesTable[0]), 8)
			scaleDown += combineAndCheck(pulsesComb[:], pulsesComb[:], int(maxPulsesTable[1]), 4)
			scaleDown += combineAndCheck(pulsesComb[:], pulsesComb[:], int(maxPulsesTable[2]), 2)
			scaleDown += combineAndCheck(sumPulses[i:i+1], pulsesComb[:], int(maxPulsesTable[3]), 1)
			if scaleDown != 0 {
				nRshifts[i]++
				for k := 0; k < shellCodecFrameLen; k++ {
					block[k] >>= 1
				}
			} else {
				break
			}
		}
		absPtr += shellCodecFrameLen
	}

	// Rate level: find the one with fewest bits.
	minSumBitsQ5 := int32(int32Max)
	rateLevelIndex := 0
	for k := 0; k < nRateLevels-1; k++ {
		nBitsPtr := pulsesPerBlockBITSQ5[k][:]
		sumBitsQ5 := int32(rateLevelsBITSQ5[signalType>>1][k])
		for i := 0; i < iter; i++ {
			if nRshifts[i] > 0 {
				sumBitsQ5 += int32(nBitsPtr[silkMaxPulses+1])
			} else {
				sumBitsQ5 += int32(nBitsPtr[sumPulses[i]])
			}
		}
		if sumBitsQ5 < minSumBitsQ5 {
			minSumBitsQ5 = sumBitsQ5
			rateLevelIndex = k
		}
	}
	rc.EncIcdf(rateLevelIndex, rateLevelsICDF[signalType>>1][:], 8)

	// Sum-weighted-pulses encoding.
	cdfPtr := pulsesPerBlockICDF[rateLevelIndex][:]
	for i := 0; i < iter; i++ {
		if nRshifts[i] == 0 {
			rc.EncIcdf(sumPulses[i], cdfPtr, 8)
		} else {
			rc.EncIcdf(silkMaxPulses+1, cdfPtr, 8)
			for k := 0; k < nRshifts[i]-1; k++ {
				rc.EncIcdf(silkMaxPulses+1, pulsesPerBlockICDF[nRateLevels-1][:], 8)
			}
			rc.EncIcdf(sumPulses[i], pulsesPerBlockICDF[nRateLevels-1][:], 8)
		}
	}

	// Shell encoding.
	for i := 0; i < iter; i++ {
		if sumPulses[i] > 0 {
			shellEncoder(rc, absPulses[i*shellCodecFrameLen:(i+1)*shellCodecFrameLen])
		}
	}

	// LSB encoding.
	for i := 0; i < iter; i++ {
		if nRshifts[i] > 0 {
			pulsesPtr := pulses[i*shellCodecFrameLen : (i+1)*shellCodecFrameLen]
			nLS := nRshifts[i] - 1
			for k := 0; k < shellCodecFrameLen; k++ {
				absQ := int8(absInt(int(pulsesPtr[k])))
				for j := nLS; j > 0; j-- {
					bit := (int(absQ) >> j) & 1
					rc.EncIcdf(bit, lsbICDF[:], 8)
				}
				rc.EncIcdf(int(absQ)&1, lsbICDF[:], 8)
			}
		}
	}

	// Encode signs.
	encodeSigns(rc, pulses, frameLength, signalType, quantOffsetType, sumPulses)
}

// encMap mirrors silk_enc_map: ((a) > 0 ? 1 : 0), computed via shift.
func encMap(a int) int { return (a >> 15) + 1 }

// encodeSigns mirrors silk_encode_signs (code_signs.c encoder side).
func encodeSigns(rc *celt.RangeEncoder, pulses []int8, length, signalType, quantOffsetType int, sumPulses []int) {
	var icdf [2]uint8
	icdf[1] = 0
	i := smulbb(7, int32(quantOffsetType+(signalType<<1)))
	icdfPtr := signICDF[i:]
	length = (length + shellCodecFrameLen/2) >> log2ShellCodecLen
	for i := 0; i < length; i++ {
		p := sumPulses[i]
		q := pulses[i*shellCodecFrameLen : (i+1)*shellCodecFrameLen]
		if p > 0 {
			icdf[0] = icdfPtr[minInt(p&0x1F, 6)]
			for j := 0; j < shellCodecFrameLen; j++ {
				if q[j] != 0 {
					rc.EncIcdf(encMap(int(q[j])), icdf[:], 8)
				}
			}
		}
	}
}

// combinePulses mirrors the static combine_pulses in shell_coder.c.
func combinePulses(out, in []int, length int) {
	for k := 0; k < length; k++ {
		out[k] = in[2*k] + in[2*k+1]
	}
}

// encodeSplit mirrors the static encode_split in shell_coder.c.
func encodeSplit(rc *celt.RangeEncoder, pChild1, p int, shellTable []uint8) {
	if p > 0 {
		rc.EncIcdf(pChild1, shellTable[shellCodeTableOffsets[p]:], 8)
	}
}

// shellEncoder mirrors silk_shell_encoder; operates on one shell code frame
// of 16 nonnegative pulse amplitudes.
func shellEncoder(rc *celt.RangeEncoder, pulses0 []int) {
	var pulses1 [8]int
	var pulses2 [4]int
	var pulses3 [2]int
	var pulses4 [1]int

	combinePulses(pulses1[:], pulses0, 8)
	combinePulses(pulses2[:], pulses1[:], 4)
	combinePulses(pulses3[:], pulses2[:], 2)
	combinePulses(pulses4[:], pulses3[:], 1)

	encodeSplit(rc, pulses3[0], pulses4[0], shellCodeTable3[:])

	encodeSplit(rc, pulses2[0], pulses3[0], shellCodeTable2[:])

	encodeSplit(rc, pulses1[0], pulses2[0], shellCodeTable1[:])
	encodeSplit(rc, pulses0[0], pulses1[0], shellCodeTable0[:])
	encodeSplit(rc, pulses0[2], pulses1[1], shellCodeTable0[:])

	encodeSplit(rc, pulses1[2], pulses2[1], shellCodeTable1[:])
	encodeSplit(rc, pulses0[4], pulses1[2], shellCodeTable0[:])
	encodeSplit(rc, pulses0[6], pulses1[3], shellCodeTable0[:])

	encodeSplit(rc, pulses2[2], pulses3[1], shellCodeTable2[:])

	encodeSplit(rc, pulses1[4], pulses2[2], shellCodeTable1[:])
	encodeSplit(rc, pulses0[8], pulses1[4], shellCodeTable0[:])
	encodeSplit(rc, pulses0[10], pulses1[5], shellCodeTable0[:])

	encodeSplit(rc, pulses1[6], pulses2[3], shellCodeTable1[:])
	encodeSplit(rc, pulses0[12], pulses1[6], shellCodeTable0[:])
	encodeSplit(rc, pulses0[14], pulses1[7], shellCodeTable0[:])
}
