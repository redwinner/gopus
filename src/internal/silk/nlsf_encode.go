// Mirrors the encoder parts of silk/NLSF_encode.c (NLSF_encode),
// silk/NLSF_VQ.c, silk/NLSF_VQ_weights_laroia.c and
// silk/NLSF_del_dec_quant.c.
package silk

// Encoder-side NLSF constants from silk/define.h.
const (
	// NLSF_W_Q is the Q domain of the Laroia weights.
	nlsfWQ                    = 2
	nlsfQuantDelDecStates     = 4
	nlsfQuantDelDecStatesLog2 = 2
)

// nlsfVQWeightsLaroia mirrors silk_NLSF_VQ_weights_laroia: Laroia low
// complexity NLSF weights (increasing, Q9).
func nlsfVQWeightsLaroia(outQ []int16, nlsfQ15 []int16, d int) {
	div := func(v int32) int32 { return div32_16(int32(1)<<(15+nlsfWQ), max32(v, 1)) }

	tmp1 := div(int32(nlsfQ15[0]))
	tmp2 := div(int32(nlsfQ15[1]) - int32(nlsfQ15[0]))
	outQ[0] = int16(min32(tmp1+tmp2, int16Max))

	for k := 1; k < d-1; k += 2 {
		tmp1 = div(int32(nlsfQ15[k+1]) - int32(nlsfQ15[k]))
		outQ[k] = int16(min32(tmp1+tmp2, int16Max))
		tmp2 = div(int32(nlsfQ15[k+2]) - int32(nlsfQ15[k+1]))
		outQ[k+1] = int16(min32(tmp1+tmp2, int16Max))
	}

	tmp1 = div((int32(1) << 15) - int32(nlsfQ15[d-1]))
	outQ[d-1] = int16(min32(tmp1+tmp2, int16Max))
}

// nlsfVQ mirrors silk_NLSF_VQ: quantization errors (weighted predictive
// absolute error, Q24) of the input vector against a VQ codebook.
func nlsfVQ(errQ24 []int32, inQ15 []int16, cbQ8 []uint8, wghtQ9 []int16, k, order int) {
	for i := 0; i < k; i++ {
		sumErrorQ24 := int32(0)
		predQ24 := int32(0)
		base := i * order
		for m := order - 2; m >= 0; m -= 2 {
			// Weighted absolute predictive error for index m + 1.
			diffQ15 := subLshift32(int32(inQ15[m+1]), int32(cbQ8[base+m+1]), 7)
			diffwQ24 := smulbb(diffQ15, int32(wghtQ9[base+m+1]))
			sumErrorQ24 = add32Ovflw(sumErrorQ24, abs32(subRshift32(diffwQ24, predQ24, 1)))
			predQ24 = diffwQ24

			// Weighted absolute predictive error for index m.
			diffQ15 = subLshift32(int32(inQ15[m]), int32(cbQ8[base+m]), 7)
			diffwQ24 = smulbb(diffQ15, int32(wghtQ9[base+m]))
			sumErrorQ24 = add32Ovflw(sumErrorQ24, abs32(subRshift32(diffwQ24, predQ24, 1)))
			predQ24 = diffwQ24
		}
		errQ24[i] = sumErrorQ24
	}
}

// nlsfDelDecQuant mirrors silk_NLSF_del_dec_quant: delayed-decision quantizer
// for the NLSF residuals. Returns the RD value in Q25.
func nlsfDelDecQuant(indices []int8, xQ10, wQ5 []int16, predCoefQ8 []uint8, ecIx []int16,
	ecRatesQ5 []uint8, quantStepSizeQ16 int32, invQuantStepSizeQ6 int16, muQ20 int32, order int) int32 {
	var (
		ind                      [nlsfQuantDelDecStates][maxLPCOrder]int8
		indSort                  [nlsfQuantDelDecStates]int
		prevOutQ10               [2 * nlsfQuantDelDecStates]int16
		rdQ25                    [2 * nlsfQuantDelDecStates]int32
		rdMinQ25, rdMaxQ25       [nlsfQuantDelDecStates]int32
		out0Q10Table, out1Q10Tab [2 * nlsfQuantMaxAmplEx]int32
	)

	for i := -nlsfQuantMaxAmplEx; i <= nlsfQuantMaxAmplEx-1; i++ {
		out0Q10 := int16(lshift32(int32(i), 10))
		out1Q10 := int16(int32(out0Q10) + 1024) // silk_ADD16
		if i > 0 {
			out0Q10 = int16(int32(out0Q10) - nlsfLevelAdjQ10) // silk_SUB16
			out1Q10 = int16(int32(out1Q10) - nlsfLevelAdjQ10)
		} else if i == 0 {
			out1Q10 = int16(int32(out1Q10) - nlsfLevelAdjQ10)
		} else if i == -1 {
			out0Q10 = int16(int32(out0Q10) + nlsfLevelAdjQ10)
		} else {
			out0Q10 = int16(int32(out0Q10) + nlsfLevelAdjQ10)
			out1Q10 = int16(int32(out1Q10) + nlsfLevelAdjQ10)
		}
		out0Q10Table[i+nlsfQuantMaxAmplEx] = smulbb(int32(out0Q10), quantStepSizeQ16) >> 16
		out1Q10Tab[i+nlsfQuantMaxAmplEx] = smulbb(int32(out1Q10), quantStepSizeQ16) >> 16
	}

	nStates := 1
	rdQ25[0] = 0
	prevOutQ10[0] = 0
	for i := order - 1; i >= 0; i-- {
		ratesQ5 := ecRatesQ5[int(ecIx[i]):]
		inQ10 := int32(xQ10[i])
		for j := 0; j < nStates; j++ {
			predQ10 := smulbb(int32(predCoefQ8[i]), int32(prevOutQ10[j])) >> 8
			resQ10 := int16(inQ10 - predQ10)
			indTmp := int(smulbb(int32(invQuantStepSizeQ6), int32(resQ10)) >> 16)
			indTmp = int(limit32(int32(indTmp), -nlsfQuantMaxAmplEx, nlsfQuantMaxAmplEx-1))
			ind[j][i] = int8(indTmp)

			// Compute outputs for ind_tmp and ind_tmp + 1.
			out0Q10 := int16(out0Q10Table[indTmp+nlsfQuantMaxAmplEx])
			out1Q10 := int16(out1Q10Tab[indTmp+nlsfQuantMaxAmplEx])
			out0Q10 = int16(int32(out0Q10) + predQ10)
			out1Q10 = int16(int32(out1Q10) + predQ10)
			prevOutQ10[j] = out0Q10
			prevOutQ10[j+nStates] = out1Q10

			// Compute RD for ind_tmp and ind_tmp + 1.
			var rate0Q5, rate1Q5 int32
			if indTmp+1 >= nlsfQuantMaxAmpl {
				if indTmp+1 == nlsfQuantMaxAmpl {
					rate0Q5 = int32(ratesQ5[indTmp+nlsfQuantMaxAmpl])
					rate1Q5 = 280
				} else {
					rate0Q5 = smlabb(280-43*nlsfQuantMaxAmpl, 43, int32(indTmp))
					rate1Q5 = int32(int16(rate0Q5 + 43)) // silk_ADD16
				}
			} else if indTmp <= -nlsfQuantMaxAmpl {
				if indTmp == -nlsfQuantMaxAmpl {
					rate0Q5 = 280
					rate1Q5 = int32(ratesQ5[indTmp+1+nlsfQuantMaxAmpl])
				} else {
					rate0Q5 = smlabb(280-43*nlsfQuantMaxAmpl, -43, int32(indTmp))
					rate1Q5 = int32(int16(rate0Q5 - 43)) // silk_SUB16
				}
			} else {
				rate0Q5 = int32(ratesQ5[indTmp+nlsfQuantMaxAmpl])
				rate1Q5 = int32(ratesQ5[indTmp+1+nlsfQuantMaxAmpl])
			}

			rdTmpQ25 := rdQ25[j]
			diffQ10 := int16(inQ10 - int32(out0Q10))
			rdQ25[j] = smlabb(mla(rdTmpQ25, smulbb(int32(diffQ10), int32(diffQ10)), int32(wQ5[i])), muQ20, rate0Q5)
			diffQ10 = int16(inQ10 - int32(out1Q10))
			rdQ25[j+nStates] = smlabb(mla(rdTmpQ25, smulbb(int32(diffQ10), int32(diffQ10)), int32(wQ5[i])), muQ20, rate1Q5)
		}

		if nStates <= nlsfQuantDelDecStates/2 {
			// Double number of states and copy.
			for j := 0; j < nStates; j++ {
				ind[j+nStates][i] = ind[j][i] + 1
			}
			nStates <<= 1
			for j := nStates; j < nlsfQuantDelDecStates; j++ {
				ind[j][i] = ind[j-nStates][i]
			}
		} else {
			// Sort lower and upper half of RD_Q25, pairwise.
			for j := 0; j < nlsfQuantDelDecStates; j++ {
				if rdQ25[j] > rdQ25[j+nlsfQuantDelDecStates] {
					rdMaxQ25[j] = rdQ25[j]
					rdMinQ25[j] = rdQ25[j+nlsfQuantDelDecStates]
					rdQ25[j] = rdMinQ25[j]
					rdQ25[j+nlsfQuantDelDecStates] = rdMaxQ25[j]
					// Swap prev_out values.
					out0Q10 := prevOutQ10[j]
					prevOutQ10[j] = prevOutQ10[j+nlsfQuantDelDecStates]
					prevOutQ10[j+nlsfQuantDelDecStates] = out0Q10
					indSort[j] = j + nlsfQuantDelDecStates
				} else {
					rdMinQ25[j] = rdQ25[j]
					rdMaxQ25[j] = rdQ25[j+nlsfQuantDelDecStates]
					indSort[j] = j
				}
			}
			// Compare the highest RD values of the winning half with the lowest
			// one in the losing half, and copy if necessary. Afterwards indSort[]
			// contains the indices of the winning RD values.
			for {
				minMaxQ25 := int32(int32Max)
				maxMinQ25 := int32(0)
				indMinMax := 0
				indMaxMin := 0
				for j := 0; j < nlsfQuantDelDecStates; j++ {
					if minMaxQ25 > rdMaxQ25[j] {
						minMaxQ25 = rdMaxQ25[j]
						indMinMax = j
					}
					if maxMinQ25 < rdMinQ25[j] {
						maxMinQ25 = rdMinQ25[j]
						indMaxMin = j
					}
				}
				if minMaxQ25 >= maxMinQ25 {
					break
				}
				// Copy indMinMax to indMaxMin.
				indSort[indMaxMin] = indSort[indMinMax] ^ nlsfQuantDelDecStates
				rdQ25[indMaxMin] = rdQ25[indMinMax+nlsfQuantDelDecStates]
				prevOutQ10[indMaxMin] = prevOutQ10[indMinMax+nlsfQuantDelDecStates]
				rdMinQ25[indMaxMin] = 0
				rdMaxQ25[indMinMax] = int32(int32Max)
				copy(ind[indMaxMin][:], ind[indMinMax][:])
			}
			// Increment index if it comes from the upper half.
			for j := 0; j < nlsfQuantDelDecStates; j++ {
				ind[j][i] += int8(indSort[j] >> nlsfQuantDelDecStatesLog2)
			}
		}
	}

	// Last sample: find winner, copy indices and return RD value.
	indTmp := 0
	minQ25 := int32(int32Max)
	for j := 0; j < 2*nlsfQuantDelDecStates; j++ {
		if minQ25 > rdQ25[j] {
			minQ25 = rdQ25[j]
			indTmp = j
		}
	}
	for j := 0; j < order; j++ {
		indices[j] = ind[indTmp&(nlsfQuantDelDecStates-1)][j]
	}
	indices[0] += int8(indTmp >> nlsfQuantDelDecStatesLog2)
	return minQ25
}

// nlsfEncode mirrors silk_NLSF_encode: entropy-constrained VQ of the NLSF
// vector. Returns the RD value in Q25. pNLSFQ15 is updated with the quantized
// NLSFs.
func nlsfEncode(nlsfIndices []int8, pNLSFQ15 []int16, cb *NLSFCB, pWQ2 []int16,
	nlsfMuQ20, nSurvivors, signalType int) int32 {
	order := int(cb.Order)
	nVectors := int(cb.NVectors)

	// NLSF stabilization.
	nlsfStabilize(pNLSFQ15, cb.DeltaMinQ15, order)

	// First stage: VQ.
	errQ24 := make([]int32, nVectors)
	nlsfVQ(errQ24, pNLSFQ15, cb.CB1NLSFQ8, cb.CB1WghtQ9, nVectors, order)

	// Sort the quantization errors.
	tempIndices1 := make([]int, nSurvivors)
	insertionSortIncreasing(errQ24, tempIndices1, nVectors, nSurvivors)

	rdQ25 := make([]int32, nSurvivors)
	tempIndices2 := make([]int8, nSurvivors*maxLPCOrder)

	// Loop over survivors.
	var resQ10 [maxLPCOrder]int16
	var wAdjQ5 [maxLPCOrder]int16
	var predQ8 [maxLPCOrder]uint8
	var ecIx [maxLPCOrder]int16
	for s := 0; s < nSurvivors; s++ {
		ind1 := tempIndices1[s]

		// Residual after first stage.
		for i := 0; i < order; i++ {
			nlsfTmpQ15 := int32(cb.CB1NLSFQ8[ind1*order+i]) << 7
			wTmpQ9 := int32(cb.CB1WghtQ9[ind1*order+i])
			resQ10[i] = int16(smulbb(int32(pNLSFQ15[i])-nlsfTmpQ15, wTmpQ9) >> 14)
			wAdjQ5[i] = int16(div32varQ(int32(pWQ2[i]), smulbb(wTmpQ9, wTmpQ9), 21))
		}

		// Unpack entropy table indices and predictor for current CB1 index.
		nlsfUnpack(ecIx[:], predQ8[:], cb, ind1)

		// Trellis quantizer.
		rdQ25[s] = nlsfDelDecQuant(tempIndices2[s*maxLPCOrder:], resQ10[:], wAdjQ5[:], predQ8[:], ecIx[:],
			cb.ECRatesQ5, int32(cb.QuantStepSizeQ16), cb.InvQuantStepSizeQ6, int32(nlsfMuQ20), order)

		// Add rate for first stage.
		iCDFPtr := cb.CB1ICDF[(signalType>>1)*nVectors:]
		var probQ8 int32
		if ind1 == 0 {
			probQ8 = 256 - int32(iCDFPtr[ind1])
		} else {
			probQ8 = int32(iCDFPtr[ind1-1]) - int32(iCDFPtr[ind1])
		}
		bitsQ7 := int32(8<<7) - lin2log(probQ8)
		rdQ25[s] = smlabb(rdQ25[s], bitsQ7, int32(nlsfMuQ20)>>2)
	}

	// Find the lowest rate-distortion error.
	bestIndex := make([]int, 1)
	insertionSortIncreasing(rdQ25, bestIndex, nSurvivors, 1)

	nlsfIndices[0] = int8(tempIndices1[bestIndex[0]])
	copy(nlsfIndices[1:1+order], tempIndices2[bestIndex[0]*maxLPCOrder:])

	// Decode.
	nlsfDecode(pNLSFQ15, nlsfIndices, cb)

	return rdQ25[0]
}
