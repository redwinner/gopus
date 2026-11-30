// Mirrors the decoder part of silk/gain_quant.c (plus silk/log2lin.c).
package silk

const (
	gainOffset      = (2*128)/6 + 16*128                                    // OFFSET
	gainInvScaleQ16 = (65536 * (((88 - 2) * 128) / 6)) / (nLevelsQGain - 1) // INV_SCALE_Q16
)

// gainsDequant converts gain indices to quantized Q16 gains.
func gainsDequant(gainQ16 []int32, ind []int8, prevInd *int8, conditional int, nbSubfr int) {
	for k := 0; k < nbSubfr; k++ {
		if k == 0 && conditional == 0 {
			*prevInd = int8(maxInt(int(ind[k]), int(*prevInd)-16))
		} else {
			indTmp := int(ind[k]) + minDeltaGainQuant
			thr := 2*maxDeltaGainQuant - nLevelsQGain + int(*prevInd)
			if indTmp > thr {
				*prevInd = int8(int(*prevInd) + (indTmp<<1 - thr))
			} else {
				*prevInd = int8(int(*prevInd) + indTmp)
			}
		}
		*prevInd = int8(limit32(int32(*prevInd), 0, nLevelsQGain-1))
		gainQ16[k] = log2lin(min32(smulwb(gainInvScaleQ16, int32(*prevInd))+gainOffset, 3967))
	}
}
