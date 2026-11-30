// Mirrors silk/stereo_LR_to_MS.c, silk/stereo_find_predictor.c,
// silk/stereo_quant_pred.c and silk/stereo_encode_pred.c (encoder side).
package silk

import "github.com/redwinner/gopus/internal/celt"

// stereoFindPredictor mirrors silk_stereo_find_predictor: finds the
// least-squares prediction gain for one signal based on another and
// quantizes it. Returns the predictor in Q13.
func stereoFindPredictor(ratioQ14 *int32, x, y []int16, midResAmpQ0 []int32, length int, smoothCoefQ16 int32) int32 {
	var nrgx, nrgy, corr, predQ13, pred2Q10 int32
	var scale, scale1, scale2 int

	// Find predictor.
	nrgx, scale1 = sumSqrShift(x, length)
	nrgy, scale2 = sumSqrShift(y, length)
	scale = maxInt(scale1, scale2)
	scale = scale + (scale & 1) // make even
	nrgy >>= uint(scale - scale2)
	nrgx >>= uint(scale - scale1)
	nrgx = max32(nrgx, 1)
	corr = innerProdAlignedScale(x, y, uint(scale), length)
	predQ13 = div32varQ(corr, nrgx, 13)
	predQ13 = limit32(predQ13, -(1 << 14), 1 << 14)
	pred2Q10 = smulwb(predQ13, predQ13)

	// Faster update for signals with large prediction parameters.
	smoothCoefQ16 = int32(maxInt(int(smoothCoefQ16), int(abs32(pred2Q10))))

	// Smoothed mid and residual norms.
	scale >>= 1
	midResAmpQ0[0] = smlawb(midResAmpQ0[0], lshift32(sqrtApprox(nrgx), uint(scale))-midResAmpQ0[0], smoothCoefQ16)
	// Residual energy = nrgy - 2 * pred * corr + pred^2 * nrgx
	nrgy = nrgy - lshift32(smulwb(corr, predQ13), 3+1)
	nrgy = nrgy + lshift32(smulwb(nrgx, pred2Q10), 6)
	midResAmpQ0[1] = smlawb(midResAmpQ0[1], lshift32(sqrtApprox(nrgy), uint(scale))-midResAmpQ0[1], smoothCoefQ16)

	// Ratio of smoothed residual and mid norms.
	*ratioQ14 = div32varQ(midResAmpQ0[1], max32(midResAmpQ0[0], 1), 14)
	*ratioQ14 = limit32(*ratioQ14, 0, 32767)

	return predQ13
}

// stereoQuantPred mirrors silk_stereo_quant_pred: quantizes mid/side
// predictors.
func stereoQuantPred(predQ13 []int32, ix *[2][3]int8) {
	for n := 0; n < 2; n++ {
		errMinQ13 := int32(int32Max)
		quantPredQ13 := int32(0)
		// Brute-force search over quantization levels.
	loop:
		for i := 0; i < stereoQuantTabSize-1; i++ {
			lowQ13 := int32(stereoPredQuantQ13[i])
			stepQ13 := smulwb(int32(stereoPredQuantQ13[i+1])-lowQ13, 6554) // SILK_FIX_CONST(0.5/STEREO_QUANT_SUB_STEPS,16)
			for j := 0; j < stereoQuantSubSteps; j++ {
				lvlQ13 := smlabb(lowQ13, stepQ13, int32(2*j+1))
				errQ13 := abs32(predQ13[n] - lvlQ13)
				if errQ13 < errMinQ13 {
					errMinQ13 = errQ13
					quantPredQ13 = lvlQ13
					ix[n][0] = int8(i)
					ix[n][1] = int8(j)
				} else {
					// Error increasing, so we're past the optimum.
					break loop
				}
			}
		}
		ix[n][2] = int8(div32_16(int32(ix[n][0]), 3))
		ix[n][0] -= ix[n][2] * 3
		predQ13[n] = quantPredQ13
	}
	// Subtract second from first predictor (helps when actually applying these).
	predQ13[0] -= predQ13[1]
}

// stereoEncodePred mirrors silk_stereo_encode_pred: entropy codes the
// mid/side quantization indices.
func stereoEncodePred(rc *celt.RangeEncoder, ix *[2][3]int8) {
	n := 5*int(ix[0][2]) + int(ix[1][2])
	rc.EncIcdf(n, stereoPredJointICDF[:], 8)
	for n = 0; n < 2; n++ {
		rc.EncIcdf(int(ix[n][0]), uniform3ICDF[:], 8)
		rc.EncIcdf(int(ix[n][1]), uniform5ICDF[:], 8)
	}
}

// stereoEncodeMidOnly mirrors silk_stereo_encode_mid_only.
func stereoEncodeMidOnly(rc *celt.RangeEncoder, midOnlyFlag int8) {
	rc.EncIcdf(int(midOnlyFlag), stereoOnlyCodeMidICDF[:], 8)
}

// stereoLRToMS mirrors silk_stereo_LR_to_MS: converts Left/Right stereo
// signal to an adaptive Mid/Side representation.
//
// x1 and x2 are the left and right input buffers (each frameLength+2 samples;
// the two leading samples are the buffered history). mid aliases x1 so that
// mid[n] == x1[n] mirrors the C mid = &x1[-2] convention.
func stereoLRToMS(state *stereoEncState, x1, x2 []int16, ix *[2][3]int8, midOnlyFlag *int8,
	midSideRatesBps []int32, totalRateBps int32, prevSpeechActQ8, toMono, fsKHz, frameLength int) {
	var n int
	var sum, diff, smoothCoefQ16 int32
	var predQ13 [2]int32
	var lpRatioQ14, hpRatioQ14, fracQ16, frac3Q16, minMidRateBps, widthQ14, wQ24, deltawQ24 int32
	var denomQ16, delta0Q13, delta1Q13 int32

	mid := x1 // mid[n] == x1[n] (C: mid = &x1[-2])
	side := make([]int16, frameLength+2)

	// Convert to basic mid/side signals.
	for n = 0; n < frameLength+2; n++ {
		sum = int32(x1[n]) + int32(x2[n])
		diff = int32(x1[n]) - int32(x2[n])
		mid[n] = int16(rshiftRound(sum, 1))
		side[n] = int16(sat16(rshiftRound(diff, 1)))
	}

	// Buffering.
	copy(mid[0:2], state.sMid[:])
	copy(side[0:2], state.sSide[:])
	copy(state.sMid[:], mid[frameLength:frameLength+2])
	copy(state.sSide[:], side[frameLength:frameLength+2])

	// LP and HP filter mid signal.
	lpMid := make([]int16, frameLength)
	hpMid := make([]int16, frameLength)
	for n = 0; n < frameLength; n++ {
		sum = rshiftRound(int32(mid[n])+int32(mid[n+2])+lshift32(int32(mid[n+1]), 1), 2)
		lpMid[n] = int16(sum)
		hpMid[n] = int16(int32(mid[n+1]) - sum)
	}

	// LP and HP filter side signal.
	lpSide := make([]int16, frameLength)
	hpSide := make([]int16, frameLength)
	for n = 0; n < frameLength; n++ {
		sum = rshiftRound(int32(side[n])+int32(side[n+2])+lshift32(int32(side[n+1]), 1), 2)
		lpSide[n] = int16(sum)
		hpSide[n] = int16(int32(side[n+1]) - sum)
	}

	// Find energies and predictors.
	is10msFrame := frameLength == 10*fsKHz
	smoothCoefQ16 = 655 // SILK_FIX_CONST(STEREO_RATIO_SMOOTH_COEF, 16)
	if is10msFrame {
		smoothCoefQ16 = 328 // SILK_FIX_CONST(STEREO_RATIO_SMOOTH_COEF/2, 16)
	}
	smoothCoefQ16 = smulwb(smulbb(int32(prevSpeechActQ8), int32(prevSpeechActQ8)), smoothCoefQ16)

	predQ13[0] = stereoFindPredictor(&lpRatioQ14, lpMid, lpSide, state.midSideAmpQ0[0:2], frameLength, smoothCoefQ16)
	predQ13[1] = stereoFindPredictor(&hpRatioQ14, hpMid, hpSide, state.midSideAmpQ0[2:4], frameLength, smoothCoefQ16)
	// Ratio of the norms of residual and mid signals.
	fracQ16 = smlabb(hpRatioQ14, lpRatioQ14, 3)
	fracQ16 = min32(fracQ16, 65536) // SILK_FIX_CONST(1, 16)

	// Determine bitrate distribution between mid and side, and possibly
	// reduce stereo width.
	if is10msFrame {
		totalRateBps -= 1200
	} else {
		totalRateBps -= 600
	}
	if totalRateBps < 1 {
		totalRateBps = 1
	}
	minMidRateBps = smlabb(2000, int32(fsKHz), 600)
	// Default bitrate distribution: 8 parts for Mid and (5+3*frac) parts for
	// Side. mid_rate = (8 / (13 + 3*frac)) * total_rate.
	frac3Q16 = 3 * fracQ16
	midSideRatesBps[0] = div32varQ(totalRateBps, 851968+frac3Q16, 16+3) // SILK_FIX_CONST(8+5,16)=851968
	// If Mid bitrate below minimum, reduce stereo width.
	if midSideRatesBps[0] < minMidRateBps {
		midSideRatesBps[0] = minMidRateBps
		midSideRatesBps[1] = totalRateBps - midSideRatesBps[0]
		// width = 4 * (2 * side_rate - min_rate) / ((1 + 3 * frac) * min_rate)
		widthQ14 = div32varQ(lshift32(midSideRatesBps[1], 1)-minMidRateBps,
			smulwb(65536+frac3Q16, minMidRateBps), 14+2)
		widthQ14 = limit32(widthQ14, 0, 16384) // SILK_FIX_CONST(1, 14)
	} else {
		midSideRatesBps[1] = totalRateBps - midSideRatesBps[0]
		widthQ14 = 16384 // SILK_FIX_CONST(1, 14)
	}

	// Smoother.
	state.smthWidthQ14 = int16(smlawb(int32(state.smthWidthQ14), widthQ14-int32(state.smthWidthQ14), smoothCoefQ16))

	// At very low bitrates or for inputs that are nearly amplitude panned,
	// switch to panned-mono coding.
	*midOnlyFlag = 0
	if toMono != 0 {
		// Last frame before stereo->mono transition; collapse stereo width.
		widthQ14 = 0
		predQ13[0] = 0
		predQ13[1] = 0
		stereoQuantPred(predQ13[:], ix)
	} else if state.widthPrevQ14 == 0 &&
		(8*totalRateBps < 13*minMidRateBps || smulwb(fracQ16, int32(state.smthWidthQ14)) < 819) { // SILK_FIX_CONST(0.05,14)=819
		// Code as panned-mono; previous frame already had zero width.
		// Scale down and quantize predictors.
		predQ13[0] = smulbb(int32(state.smthWidthQ14), predQ13[0]) >> 14
		predQ13[1] = smulbb(int32(state.smthWidthQ14), predQ13[1]) >> 14
		stereoQuantPred(predQ13[:], ix)
		// Collapse stereo width.
		widthQ14 = 0
		predQ13[0] = 0
		predQ13[1] = 0
		midSideRatesBps[0] = totalRateBps
		midSideRatesBps[1] = 0
		*midOnlyFlag = 1
	} else if state.widthPrevQ14 != 0 &&
		(8*totalRateBps < 11*minMidRateBps || smulwb(fracQ16, int32(state.smthWidthQ14)) < 328) { // SILK_FIX_CONST(0.02,14)=328
		// Transition to zero-width stereo.
		// Scale down and quantize predictors.
		predQ13[0] = smulbb(int32(state.smthWidthQ14), predQ13[0]) >> 14
		predQ13[1] = smulbb(int32(state.smthWidthQ14), predQ13[1]) >> 14
		stereoQuantPred(predQ13[:], ix)
		// Collapse stereo width.
		widthQ14 = 0
		predQ13[0] = 0
		predQ13[1] = 0
	} else if state.smthWidthQ14 > 15565 { // SILK_FIX_CONST(0.95,14)=15565
		// Full-width stereo coding.
		stereoQuantPred(predQ13[:], ix)
		widthQ14 = 16384
	} else {
		// Reduced-width stereo coding; scale down and quantize predictors.
		predQ13[0] = smulbb(int32(state.smthWidthQ14), predQ13[0]) >> 14
		predQ13[1] = smulbb(int32(state.smthWidthQ14), predQ13[1]) >> 14
		stereoQuantPred(predQ13[:], ix)
		widthQ14 = int32(state.smthWidthQ14)
	}

	// Make sure to keep on encoding until the tapered output has been
	// transmitted.
	if *midOnlyFlag == 1 {
		state.silentSideLen += int16(frameLength - stereoInterpLenMs*fsKHz)
		if state.silentSideLen < int16(laShapeMs*fsKHz) {
			*midOnlyFlag = 0
		} else {
			// Limit to avoid wrapping around.
			state.silentSideLen = 10000
		}
	} else {
		state.silentSideLen = 0
	}

	if *midOnlyFlag == 0 && midSideRatesBps[1] < 1 {
		midSideRatesBps[1] = 1
		midSideRatesBps[0] = max32(1, totalRateBps-midSideRatesBps[1])
	}

	// Interpolate predictors and subtract prediction from side channel.
	pred0Q13 := -int32(state.predPrevQ13[0])
	pred1Q13 := -int32(state.predPrevQ13[1])
	wQ24 = lshift32(int32(state.widthPrevQ14), 10)
	denomQ16 = div32_16(1<<16, int32(stereoInterpLenMs*fsKHz))
	delta0Q13 = -rshiftRound(smulbb(predQ13[0]-int32(state.predPrevQ13[0]), denomQ16), 16)
	delta1Q13 = -rshiftRound(smulbb(predQ13[1]-int32(state.predPrevQ13[1]), denomQ16), 16)
	deltawQ24 = lshift32(smulwb(widthQ14-int32(state.widthPrevQ14), denomQ16), 10)
	for n = 0; n < stereoInterpLenMs*fsKHz; n++ {
		pred0Q13 += delta0Q13
		pred1Q13 += delta1Q13
		wQ24 += deltawQ24
		sum = lshift32(int32(mid[n])+int32(mid[n+2])+lshift32(int32(mid[n+1]), 1), 9) // Q11
		sum = smlawb(smulwb(wQ24, int32(side[n+1])), sum, pred0Q13)                    // Q8
		sum = smlawb(sum, lshift32(int32(mid[n+1]), 11), pred1Q13)                     // Q8
		x2[n+1] = int16(sat16(rshiftRound(sum, 8)))
	}

	pred0Q13 = -predQ13[0]
	pred1Q13 = -predQ13[1]
	wQ24 = lshift32(widthQ14, 10)
	for n = stereoInterpLenMs * fsKHz; n < frameLength; n++ {
		sum = lshift32(int32(mid[n])+int32(mid[n+2])+lshift32(int32(mid[n+1]), 1), 9) // Q11
		sum = smlawb(smulwb(wQ24, int32(side[n+1])), sum, pred0Q13)                    // Q8
		sum = smlawb(sum, lshift32(int32(mid[n+1]), 11), pred1Q13)                     // Q8
		x2[n+1] = int16(sat16(rshiftRound(sum, 8)))
	}
	state.predPrevQ13[0] = int16(predQ13[0])
	state.predPrevQ13[1] = int16(predQ13[1])
	state.widthPrevQ14 = int16(widthQ14)
}
