// Mirrors silk/stereo_decode_pred.c and silk/stereo_MS_to_LR.c.
package silk

import "github.com/redwinner/gopus/internal/celt"

// stereoDecodePred decodes the mid/side predictors.
func stereoDecodePred(rc *celt.RangeDecoder, predQ13 []int32) {
	var ix [2][3]int
	n := rc.DecIcdf(stereoPredJointICDF[:], 8)
	ix[0][2] = n / 5
	ix[1][2] = n - 5*ix[0][2]
	for n = 0; n < 2; n++ {
		ix[n][0] = rc.DecIcdf(uniform3ICDF[:], 8)
		ix[n][1] = rc.DecIcdf(uniform5ICDF[:], 8)
	}
	for n = 0; n < 2; n++ {
		ix[n][0] += 3 * ix[n][2]
		lowQ13 := int32(stereoPredQuantQ13[ix[n][0]])
		// SILK_FIX_CONST(0.5/STEREO_QUANT_SUB_STEPS, 16) = 6554
		stepQ13 := smulwb(int32(stereoPredQuantQ13[ix[n][0]+1])-lowQ13, 6554)
		predQ13[n] = smlabb(lowQ13, stepQ13, int32(2*ix[n][1]+1))
	}
	predQ13[0] -= predQ13[1]
}

// stereoDecodeMidOnly decodes the flag signalling that only the mid channel was coded.
func stereoDecodeMidOnly(rc *celt.RangeDecoder) int {
	return rc.DecIcdf(stereoOnlyCodeMidICDF[:], 8)
}

// stereoMSToLR converts adaptive mid/side to left/right. x1 and x2 hold
// frameLength+2 samples each (two leading samples of buffering).
func stereoMSToLR(state *stereoDecState, x1, x2 []int16, predQ13 []int32, fsKHz int, frameLength int) {
	x1[0], x1[1] = state.sMid[0], state.sMid[1]
	x2[0], x2[1] = state.sSide[0], state.sSide[1]
	state.sMid[0], state.sMid[1] = x1[frameLength], x1[frameLength+1]
	state.sSide[0], state.sSide[1] = x2[frameLength], x2[frameLength+1]

	pred0 := int32(state.predPrevQ13[0])
	pred1 := int32(state.predPrevQ13[1])
	denomQ16 := int32((1 << 16) / (stereoInterpLenMs * fsKHz))
	delta0 := rshiftRound(smulbb(predQ13[0]-int32(state.predPrevQ13[0]), denomQ16), 16)
	delta1 := rshiftRound(smulbb(predQ13[1]-int32(state.predPrevQ13[1]), denomQ16), 16)
	interp := stereoInterpLenMs * fsKHz
	for n := 0; n < interp; n++ {
		pred0 += delta0
		pred1 += delta1
		sum := lshift32(int32(x1[n])+int32(x1[n+2])+lshift32(int32(x1[n+1]), 1), 9)
		sum = smlawb(lshift32(int32(x2[n+1]), 8), sum, pred0)
		sum = smlawb(sum, lshift32(int32(x1[n+1]), 11), pred1)
		x2[n+1] = int16(sat16(rshiftRound(sum, 8)))
	}
	pred0 = predQ13[0]
	pred1 = predQ13[1]
	for n := interp; n < frameLength; n++ {
		sum := lshift32(int32(x1[n])+int32(x1[n+2])+lshift32(int32(x1[n+1]), 1), 9)
		sum = smlawb(lshift32(int32(x2[n+1]), 8), sum, pred0)
		sum = smlawb(sum, lshift32(int32(x1[n+1]), 11), pred1)
		x2[n+1] = int16(sat16(rshiftRound(sum, 8)))
	}
	state.predPrevQ13[0] = int16(predQ13[0])
	state.predPrevQ13[1] = int16(predQ13[1])

	for n := 0; n < frameLength; n++ {
		sum := int32(x1[n+1]) + int32(x2[n+1])
		diff := int32(x1[n+1]) - int32(x2[n+1])
		x1[n+1] = int16(sat16(sum))
		x2[n+1] = int16(sat16(diff))
	}
}
