// Ported from silk/NLSF2A.c.

package silk

const nlsf2AQA = 16

var nlsf2AOrdering16 = [16]uint8{0, 15, 8, 7, 4, 11, 12, 3, 2, 13, 10, 5, 6, 9, 14, 1}
var nlsf2AOrdering10 = [10]uint8{0, 9, 6, 3, 4, 5, 8, 1, 2, 7}

// nlsf2AFindPoly mirrors silk_NLSF2A_find_poly.
func nlsf2AFindPoly(out []int32, cLSF []int32, dd int) {
	out[0] = lshift32(1, nlsf2AQA)
	out[1] = -cLSF[0]
	for k := 1; k < dd; k++ {
		ftmp := cLSF[2*k]
		out[k+1] = lshift32(out[k-1], 1) - int32(rshiftRound64(smull(ftmp, out[k]), nlsf2AQA))
		for n := k; n > 1; n-- {
			out[n] += out[n-2] - int32(rshiftRound64(smull(ftmp, out[n-1]), nlsf2AQA))
		}
		out[1] -= ftmp
	}
}

// nlsf2A mirrors silk_NLSF2A.
func nlsf2A(aQ12 []int16, nlsf []int16, d int) {
	var cosLSFQA [24]int32
	var P, Q [13]int32
	var a32QA1 [24]int32

	ordering := nlsf2AOrdering10[:]
	if d == 16 {
		ordering = nlsf2AOrdering16[:]
	}
	for k := 0; k < d; k++ {
		fInt := int32(nlsf[k]) >> (15 - 7)
		fFrac := int32(nlsf[k]) - lshift32(fInt, 15-7)
		cosVal := int32(lsfCosTabFIXQ12[fInt])
		delta := int32(lsfCosTabFIXQ12[fInt+1]) - cosVal
		cosLSFQA[ordering[k]] = rshiftRound(lshift32(cosVal, 8)+delta*fFrac, 20-nlsf2AQA)
	}

	dd := d >> 1
	nlsf2AFindPoly(P[:], cosLSFQA[0:], dd)
	nlsf2AFindPoly(Q[:], cosLSFQA[1:], dd)

	for k := 0; k < dd; k++ {
		ptmp := P[k+1] + P[k]
		qtmp := Q[k+1] - Q[k]
		a32QA1[k] = -qtmp - ptmp
		a32QA1[d-k-1] = qtmp - ptmp
	}

	lpcFit(aQ12, a32QA1[:], 12, nlsf2AQA+1, d)

	for i := 0; lpcInversePredGain(aQ12, d) == 0 && i < maxLPCStabilizeIt; i++ {
		bwexpander32(a32QA1[:], d, 65536-lshift32(2, uint(i)))
		for k := 0; k < d; k++ {
			aQ12[k] = int16(rshiftRound(a32QA1[k], nlsf2AQA+1-12))
		}
	}
}
