// Ported from silk/NLSF_unpack.c and silk/NLSF_decode.c.

package silk

// nlsfLevelAdjQ10 is SILK_FIX_CONST(NLSF_QUANT_LEVEL_ADJ = 0.1, 10).
const nlsfLevelAdjQ10 = 102

// nlsfUnpack mirrors silk_NLSF_unpack.
func nlsfUnpack(ecIx []int16, predQ8 []uint8, cb *NLSFCB, cb1Index int) {
	order := int(cb.Order)
	sel := cb.ECSel[cb1Index*order/2:]
	for i := 0; i < order; i += 2 {
		entry := int32(sel[i/2])
		ecIx[i] = int16(smulbb((entry>>1)&7, 2*nlsfQuantMaxAmpl+1))
		predQ8[i] = cb.PredQ8[i+int(entry&1)*(order-1)]
		ecIx[i+1] = int16(smulbb((entry>>5)&7, 2*nlsfQuantMaxAmpl+1))
		predQ8[i+1] = cb.PredQ8[i+int((entry>>4)&1)*(order-1)+1]
	}
}

// nlsfResidualDequant mirrors silk_NLSF_residual_dequant.
func nlsfResidualDequant(xQ10 []int16, indices []int8, predCoefQ8 []uint8, quantStepSizeQ16 int32, order int) {
	var outQ10 int32
	for i := order - 1; i >= 0; i-- {
		predQ10 := smulbb(outQ10, int32(int16(predCoefQ8[i]))) >> 8
		outQ10 = int32(indices[i]) << 10
		if outQ10 > 0 {
			outQ10 = int32(int16(outQ10 - nlsfLevelAdjQ10))
		} else if outQ10 < 0 {
			outQ10 = int32(int16(outQ10 + nlsfLevelAdjQ10))
		}
		outQ10 = smlawb(predQ10, outQ10, quantStepSizeQ16)
		xQ10[i] = int16(outQ10)
	}
}

// nlsfDecode mirrors silk_NLSF_decode.
func nlsfDecode(pNLSFQ15 []int16, nlsfIndices []int8, cb *NLSFCB) {
	var predQ8 [maxLPCOrder]uint8
	var ecIx [maxLPCOrder]int16
	var resQ10 [maxLPCOrder]int16
	order := int(cb.Order)

	nlsfUnpack(ecIx[:], predQ8[:], cb, int(nlsfIndices[0]))
	nlsfResidualDequant(resQ10[:], nlsfIndices[1:], predQ8[:], int32(cb.QuantStepSizeQ16), order)

	base := int(nlsfIndices[0]) * order
	el := cb.CB1NLSFQ8[base:]
	wg := cb.CB1WghtQ9[base:]
	for i := 0; i < order; i++ {
		tmp := (int32(resQ10[i])<<14)/int32(wg[i]) + int32(el[i])<<7
		pNLSFQ15[i] = int16(limit32(tmp, 0, 32767))
	}
	nlsfStabilize(pNLSFQ15, cb.DeltaMinQ15, order)
}
