// Mirrors the encoder part of silk/gain_quant.c.
package silk

const (
	// OFFSET = (MIN_QGAIN_DB * 128) / 6 + 16 * 128
	gainEncOffset = (minQGainDB * 128) / 6 + 16*128
	// SCALE_Q16 = (65536 * (N_LEVELS_QGAIN - 1)) / (((MAX_QGAIN_DB - MIN_QGAIN_DB) * 128) / 6)
	gainEncScaleQ16 = (65536 * (nLevelsQGain - 1)) / (((maxQGainDB - minQGainDB) * 128) / 6)
	// INV_SCALE_Q16 = (65536 * (((MAX_QGAIN_DB - MIN_QGAIN_DB) * 128) / 6)) / (N_LEVELS_QGAIN - 1)
	gainEncInvScaleQ16 = (65536 * (((maxQGainDB - minQGainDB) * 128) / 6)) / (nLevelsQGain - 1)
)

// gainsQuant mirrors silk_gains_quant: gain scalar quantization with
// hysteresis, uniform on a log scale.
func gainsQuant(ind []int8, gainQ16 []int32, prevInd *int8, conditional, nbSubfr int) {
	for k := 0; k < nbSubfr; k++ {
		// Convert to log scale, scale, floor().
		ind[k] = int8(smulwb(gainEncScaleQ16, lin2log(gainQ16[k])-gainEncOffset))

		// Round towards previous quantized gain (hysteresis).
		if ind[k] < *prevInd {
			ind[k]++
		}
		ind[k] = int8(limit32(int32(ind[k]), 0, nLevelsQGain-1))

		// Compute delta indices and limit.
		if k == 0 && conditional == 0 {
			// Full index.
			ind[k] = int8(limit32(int32(ind[k]), int32(*prevInd)+minDeltaGainQuant, nLevelsQGain-1))
			*prevInd = ind[k]
		} else {
			// Delta index.
			ind[k] = int8(int32(ind[k]) - int32(*prevInd))

			// Double the quantization step size for large gain increases, so
			// that the max gain level can be reached.
			doubleStepSizeThreshold := 2*maxDeltaGainQuant - nLevelsQGain + int(*prevInd)
			if int(ind[k]) > doubleStepSizeThreshold {
				ind[k] = int8(doubleStepSizeThreshold + ((int(ind[k]) - doubleStepSizeThreshold + 1) >> 1))
			}

			ind[k] = int8(limit32(int32(ind[k]), minDeltaGainQuant, maxDeltaGainQuant))

			// Accumulate deltas.
			if int(ind[k]) > doubleStepSizeThreshold {
				*prevInd = int8(int(*prevInd) + (int(ind[k])<<1 - doubleStepSizeThreshold))
				*prevInd = int8(minInt(int(*prevInd), nLevelsQGain-1))
			} else {
				*prevInd = int8(int(*prevInd) + int(ind[k]))
			}

			// Shift to make non-negative.
			ind[k] = int8(int32(ind[k]) - minDeltaGainQuant)
		}

		// Scale and convert to linear scale.
		gainQ16[k] = log2lin(min32(smulwb(gainEncInvScaleQ16, int32(*prevInd))+gainEncOffset, 3967))
	}
}

// gainsID mirrors silk_gains_ID: unique identifier of the gain indices vector.
func gainsID(ind []int8, nbSubfr int) int32 {
	var gainsID int32
	for k := 0; k < nbSubfr; k++ {
		gainsID = int32(uint32(int32(ind[k])) + (uint32(gainsID) << 8))
	}
	return gainsID
}
