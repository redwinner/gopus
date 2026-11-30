// Ported from silk/LPC_inv_pred_gain.c.

package silk

const (
	lpcInvQA     = 24
	lpcInvALimit = 16773022 // SILK_FIX_CONST(0.99975, 24)
	// SILK_FIX_CONST(1.0f / MAX_PREDICTION_POWER_GAIN, 30)
	lpcInvMinGainQ30 = 107374
)

func mul32FracQ(a, b int32, q uint) int32 {
	return int32(rshiftRound64(smull(a, b), q))
}

func lpcInversePredGainQA(aQA []int32, order int) int32 {
	invGainQ30 := int32(1 << 30)
	k := order - 1
	for ; k > 0; k-- {
		if aQA[k] > lpcInvALimit || aQA[k] < -lpcInvALimit {
			return 0
		}
		rcQ31 := -lshift32(aQA[k], 31-lpcInvQA)
		rcMult1Q30 := sub32Ovflw(1<<30, smmul(rcQ31, rcQ31))
		invGainQ30 = lshift32(smmul(invGainQ30, rcMult1Q30), 2)
		if invGainQ30 < lpcInvMinGainQ30 {
			return 0
		}
		mult2Q := 32 - clz32(abs32(rcMult1Q30))
		rcMult2 := inverse32varQ(rcMult1Q30, mult2Q+30)
		for n := 0; n < (k+1)>>1; n++ {
			tmp1 := aQA[n]
			tmp2 := aQA[k-n-1]
			tmp64 := rshiftRound64(smull(subSat32(tmp1, mul32FracQ(tmp2, rcQ31, 31)), rcMult2), uint(mult2Q))
			if tmp64 > 2147483647 || tmp64 < -2147483648 {
				return 0
			}
			aQA[n] = int32(tmp64)
			tmp64 = rshiftRound64(smull(subSat32(tmp2, mul32FracQ(tmp1, rcQ31, 31)), rcMult2), uint(mult2Q))
			if tmp64 > 2147483647 || tmp64 < -2147483648 {
				return 0
			}
			aQA[k-n-1] = int32(tmp64)
		}
	}
	if aQA[k] > lpcInvALimit || aQA[k] < -lpcInvALimit {
		return 0
	}
	rcQ31 := -lshift32(aQA[0], 31-lpcInvQA)
	rcMult1Q30 := sub32Ovflw(1<<30, smmul(rcQ31, rcQ31))
	invGainQ30 = lshift32(smmul(invGainQ30, rcMult1Q30), 2)
	if invGainQ30 < lpcInvMinGainQ30 {
		return 0
	}
	return invGainQ30
}

// lpcInversePredGain mirrors silk_LPC_inverse_pred_gain_c.
func lpcInversePredGain(aQ12 []int16, order int) int32 {
	var atmp [24]int32
	var dc int32
	for k := 0; k < order; k++ {
		dc += int32(aQ12[k])
		atmp[k] = lshift32(int32(aQ12[k]), lpcInvQA-12)
	}
	if dc >= 4096 {
		return 0
	}
	return lpcInversePredGainQA(atmp[:], order)
}
