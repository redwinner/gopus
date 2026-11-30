// Mirrors silk/decode_pulses.c, silk/shell_coder.c (decoder) and silk/code_signs.c (decoder).
package silk

import "github.com/redwinner/gopus/internal/celt"

// decodePulses decodes the quantization indices of the excitation.
// pulses must hold at least ceil(frameLength/16)*16 entries.
func decodePulses(rc *celt.RangeDecoder, pulses []int16, signalType, quantOffsetType, frameLength int) {
	var sumPulses, nLshifts [maxNbShellBlocks]int

	rateLevelIndex := rc.DecIcdf(rateLevelsICDF[signalType>>1][:], 8)

	iter := frameLength >> log2ShellCodecLen
	if iter*shellCodecFrameLen < frameLength {
		iter++
	}

	// Sum-weighted-pulses decoding
	cdfPtr := pulsesPerBlockICDF[rateLevelIndex][:]
	for i := 0; i < iter; i++ {
		nLshifts[i] = 0
		sumPulses[i] = rc.DecIcdf(cdfPtr, 8)
		for sumPulses[i] == silkMaxPulses+1 {
			nLshifts[i]++
			off := 0
			if nLshifts[i] == 10 {
				off = 1
			}
			sumPulses[i] = rc.DecIcdf(pulsesPerBlockICDF[nRateLevels-1][off:], 8)
		}
	}

	// Shell decoding
	for i := 0; i < iter; i++ {
		blk := pulses[i*shellCodecFrameLen : (i+1)*shellCodecFrameLen]
		if sumPulses[i] > 0 {
			shellDecoder(blk, rc, sumPulses[i])
		} else {
			for k := range blk {
				blk[k] = 0
			}
		}
	}

	// LSB decoding
	for i := 0; i < iter; i++ {
		if nLshifts[i] > 0 {
			nLS := nLshifts[i]
			ptr := pulses[i*shellCodecFrameLen : (i+1)*shellCodecFrameLen]
			for k := 0; k < shellCodecFrameLen; k++ {
				absQ := int(ptr[k])
				for j := 0; j < nLS; j++ {
					absQ <<= 1
					absQ += rc.DecIcdf(lsbICDF[:], 8)
				}
				ptr[k] = int16(absQ)
			}
			sumPulses[i] |= nLS << 5
		}
	}

	decodeSigns(rc, pulses, frameLength, signalType, quantOffsetType, sumPulses[:])
}

func shellDecodeSplit(child1, child2 *int16, rc *celt.RangeDecoder, p int, table []uint8) {
	if p > 0 {
		*child1 = int16(rc.DecIcdf(table[shellCodeTableOffsets[p]:], 8))
		*child2 = int16(p) - *child1
	} else {
		*child1 = 0
		*child2 = 0
	}
}

// shellDecoder decodes one shell code frame of 16 pulses.
func shellDecoder(pulses0 []int16, rc *celt.RangeDecoder, pulses4 int) {
	var pulses3 [2]int16
	var pulses2 [4]int16
	var pulses1 [8]int16
	t0, t1, t2, t3 := shellCodeTable0[:], shellCodeTable1[:], shellCodeTable2[:], shellCodeTable3[:]

	shellDecodeSplit(&pulses3[0], &pulses3[1], rc, pulses4, t3)
	shellDecodeSplit(&pulses2[0], &pulses2[1], rc, int(pulses3[0]), t2)
	shellDecodeSplit(&pulses1[0], &pulses1[1], rc, int(pulses2[0]), t1)
	shellDecodeSplit(&pulses0[0], &pulses0[1], rc, int(pulses1[0]), t0)
	shellDecodeSplit(&pulses0[2], &pulses0[3], rc, int(pulses1[1]), t0)
	shellDecodeSplit(&pulses1[2], &pulses1[3], rc, int(pulses2[1]), t1)
	shellDecodeSplit(&pulses0[4], &pulses0[5], rc, int(pulses1[2]), t0)
	shellDecodeSplit(&pulses0[6], &pulses0[7], rc, int(pulses1[3]), t0)
	shellDecodeSplit(&pulses2[2], &pulses2[3], rc, int(pulses3[1]), t2)
	shellDecodeSplit(&pulses1[4], &pulses1[5], rc, int(pulses2[2]), t1)
	shellDecodeSplit(&pulses0[8], &pulses0[9], rc, int(pulses1[4]), t0)
	shellDecodeSplit(&pulses0[10], &pulses0[11], rc, int(pulses1[5]), t0)
	shellDecodeSplit(&pulses1[6], &pulses1[7], rc, int(pulses2[3]), t1)
	shellDecodeSplit(&pulses0[12], &pulses0[13], rc, int(pulses1[6]), t0)
	shellDecodeSplit(&pulses0[14], &pulses0[15], rc, int(pulses1[7]), t0)
}

// decodeSigns decodes the signs of the excitation.
func decodeSigns(rc *celt.RangeDecoder, pulses []int16, length, signalType, quantOffsetType int, sumPulses []int) {
	var icdf [2]uint8
	i := 7 * (quantOffsetType + (signalType << 1))
	icdfPtr := signICDF[i:]
	length = (length + shellCodecFrameLen/2) >> log2ShellCodecLen
	for i := 0; i < length; i++ {
		p := sumPulses[i]
		q := pulses[i*shellCodecFrameLen : (i+1)*shellCodecFrameLen]
		if p > 0 {
			icdf[0] = icdfPtr[minInt(p&0x1F, 6)]
			for j := 0; j < shellCodecFrameLen; j++ {
				if q[j] > 0 {
					q[j] = int16(int(q[j]) * (rc.DecIcdf(icdf[:], 8)<<1 - 1))
				}
			}
		}
	}
}
