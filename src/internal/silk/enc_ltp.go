// Mirrors silk/quant_LTP_gains.c and silk/VQ_WMat_EC.c (encoder side).
package silk

// quantLTPGains mirrors silk_quant_LTP_gains: iterates over the LTP codebooks
// with different rates/distortions and chooses the best.
//
// xxQ17 holds nbSubfr*ltpOrder*ltpOrder correlation-matrix entries; xXQ17
// holds nbSubfr*ltpOrder correlation-vector entries.
func quantLTPGains(bQ14 []int16, cbkIndex []int8, periodicityIndex *int8,
	sumLogGainQ7 *int32, predGainDBQ7 *int, xxQ17, xXQ17 []int32, subfrLen, nbSubfr int) {
	var tempIdx [maxNbSubfr]int8

	minRateDistQ7 := int32(int32Max)
	bestSumLogGainQ7 := int32(0)
	// NOTE: like the C code, resNrgQ15 below keeps the value from the last
	// codebook iteration (k == nbLTPCbks-1), not the selected one.
	var resNrgQ15 int32
	for k := 0; k < nbLTPCbks; k++ {
		// Safety margin for pitch gain control, to take into account factors
		// such as state rescaling/rewhitening.
		gainSafety := int32(51) // SILK_FIX_CONST(0.4, 7)

		clPtrQ5 := ltpGainBITSQ5Ptrs[k]
		cbkPtrQ7 := ltpVqPtrsQ7[k]
		cbkGainPtrQ7 := ltpVqGainPtrsQ7[k]
		cbkSize := int(ltpVqSizes[k])

		// Set up pointers to first subframe.
		xxPtr := 0
		xXPtr := 0

		resNrgQ15 = 0
		rateDistQ7 := int32(0)
		sumLogGainTmpQ7 := *sumLogGainQ7
		for j := 0; j < nbSubfr; j++ {
			// SILK_FIX_CONST(MAX_SUM_LOG_GAIN_DB/6.0, 7) = 5333,
			// SILK_FIX_CONST(7, 7) = 896.
			maxGainQ7 := log2lin((5333-sumLogGainTmpQ7)+896) - gainSafety

			var resNrgQ15Subfr, rateDistQ7Subfr int32
			var gainQ7 int
			vqWMatEC(&tempIdx[j], &resNrgQ15Subfr, &rateDistQ7Subfr, &gainQ7,
				xxQ17[xxPtr:xxPtr+ltpOrder*ltpOrder], xXQ17[xXPtr:xXPtr+ltpOrder],
				cbkPtrQ7, cbkGainPtrQ7, clPtrQ5, subfrLen, maxGainQ7, cbkSize)

			resNrgQ15 = addPosSat32(resNrgQ15, resNrgQ15Subfr)
			rateDistQ7 = addPosSat32(rateDistQ7, rateDistQ7Subfr)
			sumLogGainTmpQ7 = max32(0, sumLogGainTmpQ7+lin2log(gainSafety+int32(gainQ7))-896)

			xxPtr += ltpOrder * ltpOrder
			xXPtr += ltpOrder
		}

		if rateDistQ7 <= minRateDistQ7 {
			minRateDistQ7 = rateDistQ7
			*periodicityIndex = int8(k)
			copy(cbkIndex, tempIdx[:nbSubfr])
			bestSumLogGainQ7 = sumLogGainTmpQ7
		}
	}

	cbkPtrQ7 := ltpVqPtrsQ7[*periodicityIndex]
	for j := 0; j < nbSubfr; j++ {
		for k := 0; k < ltpOrder; k++ {
			bQ14[j*ltpOrder+k] = int16(cbkPtrQ7[int(cbkIndex[j])*ltpOrder+k]) << 7
		}
	}

	if nbSubfr == 2 {
		resNrgQ15 >>= 1
	} else {
		resNrgQ15 >>= 2
	}

	*sumLogGainQ7 = bestSumLogGainQ7
	// SMULBB(-3, ...): int16(-3) * int16(lin2log(res) - (15<<7))
	*predGainDBQ7 = int(smulbb(-3, lin2log(resNrgQ15)-(15<<7)))
}

// vqWMatEC mirrors silk_VQ_WMat_EC_c: entropy constrained matrix-weighted VQ,
// hard-coded to 5-element vectors, for a single input data vector.
func vqWMatEC(ind *int8, resNrgQ15, rateDistQ8 *int32, gainQ7 *int,
	xxQ17, xXQ17 []int32, cbQ7 []int8, cbGainQ7, clQ5 []uint8, subfrLen int,
	maxGainQ7 int32, l int) {
	var negXXQ24 [5]int32

	// Negate and convert to new Q domain.
	for k := 0; k < 5; k++ {
		negXXQ24[k] = -lshift32(xXQ17[k], 7)
	}

	// Loop over codebook.
	*rateDistQ8 = int32Max
	*resNrgQ15 = int32Max
	cbRow := 0
	// If things go really bad, at least *ind is set to something safe.
	*ind = 0
	for k := 0; k < l; k++ {
		gainTmpQ7 := int(cbGainQ7[k])

		// Weighted rate.
		// Quantization error: 1 - 2 * xX * cb + cb' * XX * cb.
		sum1Q15 := int32(32801) // SILK_FIX_CONST(1.001, 15)

		// Penalty for too large gain.
		penalty := lshift32(max32(int32(gainTmpQ7)-maxGainQ7, 0), 11)

		// First row of XX_Q17.
		sum2Q24 := mla(negXXQ24[0], xxQ17[1], int32(cbQ7[cbRow+1]))
		sum2Q24 = mla(sum2Q24, xxQ17[2], int32(cbQ7[cbRow+2]))
		sum2Q24 = mla(sum2Q24, xxQ17[3], int32(cbQ7[cbRow+3]))
		sum2Q24 = mla(sum2Q24, xxQ17[4], int32(cbQ7[cbRow+4]))
		sum2Q24 = lshift32(sum2Q24, 1)
		sum2Q24 = mla(sum2Q24, xxQ17[0], int32(cbQ7[cbRow]))
		sum1Q15 = smlawb(sum1Q15, sum2Q24, int32(cbQ7[cbRow]))

		// Second row of XX_Q17.
		sum2Q24 = mla(negXXQ24[1], xxQ17[7], int32(cbQ7[cbRow+2]))
		sum2Q24 = mla(sum2Q24, xxQ17[8], int32(cbQ7[cbRow+3]))
		sum2Q24 = mla(sum2Q24, xxQ17[9], int32(cbQ7[cbRow+4]))
		sum2Q24 = lshift32(sum2Q24, 1)
		sum2Q24 = mla(sum2Q24, xxQ17[6], int32(cbQ7[cbRow+1]))
		sum1Q15 = smlawb(sum1Q15, sum2Q24, int32(cbQ7[cbRow+1]))

		// Third row of XX_Q17.
		sum2Q24 = mla(negXXQ24[2], xxQ17[13], int32(cbQ7[cbRow+3]))
		sum2Q24 = mla(sum2Q24, xxQ17[14], int32(cbQ7[cbRow+4]))
		sum2Q24 = lshift32(sum2Q24, 1)
		sum2Q24 = mla(sum2Q24, xxQ17[12], int32(cbQ7[cbRow+2]))
		sum1Q15 = smlawb(sum1Q15, sum2Q24, int32(cbQ7[cbRow+2]))

		// Fourth row of XX_Q17.
		sum2Q24 = mla(negXXQ24[3], xxQ17[19], int32(cbQ7[cbRow+4]))
		sum2Q24 = lshift32(sum2Q24, 1)
		sum2Q24 = mla(sum2Q24, xxQ17[18], int32(cbQ7[cbRow+3]))
		sum1Q15 = smlawb(sum1Q15, sum2Q24, int32(cbQ7[cbRow+3]))

		// Last row of XX_Q17.
		sum2Q24 = lshift32(negXXQ24[4], 1)
		sum2Q24 = mla(sum2Q24, xxQ17[24], int32(cbQ7[cbRow+4]))
		sum1Q15 = smlawb(sum1Q15, sum2Q24, int32(cbQ7[cbRow+4]))

		// Find best.
		if sum1Q15 >= 0 {
			// Translate residual energy to bits using high-rate assumption
			// (6 dB ==> 1 bit/sample).
			bitsResQ8 := smulbb(int32(subfrLen), lin2log(sum1Q15+penalty)-(15<<7))
			// Reduce the codelength component by half ("-1").
			bitsTotQ8 := bitsResQ8 + lshift32(int32(clQ5[k]), 3-1)
			if bitsTotQ8 <= *rateDistQ8 {
				*rateDistQ8 = bitsTotQ8
				*resNrgQ15 = sum1Q15 + penalty
				*ind = int8(k)
				*gainQ7 = gainTmpQ7
			}
		}

		// Go to next cbk vector.
		cbRow += ltpOrder
	}
}
