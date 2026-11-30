// Encoder analysis, ported from the files the float build compiles for pitch
// lag finding and energy analysis:
//
//	silk/float/find_pitch_lags_FLP.c
//	silk/float/pitch_analysis_core_FLP.c
//	silk/float/apply_sine_window_FLP.c
//	silk/float/autocorrelation_FLP.c
//	silk/float/schur_FLP.c
//	silk/float/k2a_FLP.c
//	silk/float/bwexpander_FLP.c
//	silk/float/LPC_analysis_filter_FLP.c
//	silk/float/energy_FLP.c
//	silk/float/inner_product_FLP.c
//	silk/float/sort_FLP.c
//	silk/float/SigProc_FLP.h (silk_float2short_array, silk_short2float_array,
//	                          silk_float2int, silk_log2, silk_sigmoid)
//	celt/pitch.c (celt_pitch_xcorr_c / xcorr_kernel_c, used by the pitch
//	              estimator; the scalar build compiles the _c versions)
//
// The float build is compiled with -ffp-contract=off and silk_float is a plain
// C float, so every arithmetic operation below is a float32 operation in the
// same order as the C source. Go never fuses float32 multiply-add chains on its
// own, which keeps the rounding identical. Accumulators that are double in C
// (silk_energy_FLP, silk_inner_product_FLP, the pitch correlogram normalisers,
// the Schur recursion) are float64 here.

package silk

import "math"

// ---------------------------------------------------------------------------
// Small float helpers mirroring the SigProc_FLP.h inlines / macros.
// ---------------------------------------------------------------------------

// minFloat32 mirrors silk_min_float.
func minFloat32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// maxFloat32 mirrors silk_max_float.
func maxFloat32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// absFloat32 mirrors silk_abs_float.
func absFloat32(a float32) float32 { return float32(math.Abs(float64(a))) }

// silkSigmoid mirrors silk_sigmoid: (silk_float)(1.0 / (1.0 + exp(-x))).
func silkSigmoid(x float32) float32 {
	return float32(1.0 / (1.0 + math.Exp(-float64(x))))
}

// silkLog2 mirrors silk_log2: (silk_float)(3.32192809488736 * log10(x)).
func silkLog2(x float64) float32 {
	return float32(3.32192809488736 * math.Log10(x))
}

// silkFloat2Int mirrors silk_float2int / float2int from celt/float_cast.h: the
// value is rounded to nearest, ties to even (cvtss2si / vcvtns semantics).
func silkFloat2Int(x float32) int32 {
	if x != x || x >= 2147483648 || x < -2147483648 {
		return int32(x)
	}
	return int32(math.RoundToEven(float64(x)))
}

// float2shortArray mirrors silk_float2short_array.
func float2shortArray(out []int16, in []float32, length int) {
	for k := length - 1; k >= 0; k-- {
		out[k] = int16(sat16(silkFloat2Int(in[k])))
	}
}

// short2floatArray mirrors silk_short2float_array.
func short2floatArray(out []float32, in []int16, length int) {
	for k := length - 1; k >= 0; k-- {
		out[k] = float32(in[k])
	}
}

// ---------------------------------------------------------------------------
// Float DSP primitives.
// ---------------------------------------------------------------------------

// energyFLP mirrors silk_energy_FLP: 4x unrolled, accumulated in double.
func energyFLP(data []float32, dataSize int) float64 {
	result := 0.0
	i := 0
	for ; i < dataSize-3; i += 4 {
		result += float64(data[i+0])*float64(data[i+0]) +
			float64(data[i+1])*float64(data[i+1]) +
			float64(data[i+2])*float64(data[i+2]) +
			float64(data[i+3])*float64(data[i+3])
	}
	for ; i < dataSize; i++ {
		result += float64(data[i]) * float64(data[i])
	}
	return result
}

// innerProductFLP mirrors silk_inner_product_FLP_c: 4x unrolled, accumulated in
// double.
func innerProductFLP(data1, data2 []float32, dataSize int) float64 {
	result := 0.0
	i := 0
	for ; i < dataSize-3; i += 4 {
		result += float64(data1[i+0])*float64(data2[i+0]) +
			float64(data1[i+1])*float64(data2[i+1]) +
			float64(data1[i+2])*float64(data2[i+2]) +
			float64(data1[i+3])*float64(data2[i+3])
	}
	for ; i < dataSize; i++ {
		result += float64(data1[i]) * float64(data2[i])
	}
	return result
}

// applySineWindowFLP mirrors silk_apply_sine_window_FLP.
// Window types: 1 -> sine window from 0 to pi/2, 2 -> sine window from pi/2 to pi.
func applySineWindowFLP(pxWin []float32, px []float32, winType int, length int) {
	if winType != 1 && winType != 2 {
		panic("silk: applySineWindowFLP: invalid window type")
	}
	if length&3 != 0 {
		panic("silk: applySineWindowFLP: length must be a multiple of 4")
	}

	freq := piFLP / float32(length+1)
	// Approximation of 2 * cos(f)
	c := 2.0 - freq*freq

	var s0, s1 float32
	if winType < 2 {
		// Start from 0. Approximation of sin(f).
		s0 = 0.0
		s1 = freq
	} else {
		// Start from 1. Approximation of cos(f).
		s0 = 1.0
		s1 = 0.5 * c
	}

	// Uses the recursive equation:
	//   sin(n*f) = 2 * cos(f) * sin((n-1)*f) - sin((n-2)*f)
	// 4 samples at a time.
	for k := 0; k < length; k += 4 {
		pxWin[k+0] = px[k+0] * 0.5 * (s0 + s1)
		pxWin[k+1] = px[k+1] * s1
		s0 = c*s1 - s0
		pxWin[k+2] = px[k+2] * 0.5 * (s1 + s0)
		pxWin[k+3] = px[k+3] * s0
		s1 = c*s0 - s1
	}
}

// autocorrelationFLP mirrors silk_autocorrelation_FLP.
func autocorrelationFLP(results []float32, inputData []float32, inputDataSize, correlationCount int) {
	if correlationCount > inputDataSize {
		correlationCount = inputDataSize
	}
	for i := 0; i < correlationCount; i++ {
		results[i] = float32(innerProductFLP(inputData, inputData[i:], inputDataSize-i))
	}
}

// schurFLP mirrors silk_schur_FLP: returns the residual energy, the reflection
// coefficients are written to reflCoef.
func schurFLP(reflCoef []float32, autoCorr []float32, order int) float32 {
	var c [silkMaxOrderLPC + 1][2]float64
	var ctmp1, ctmp2, rcTmp float64

	if order < 0 || order > silkMaxOrderLPC {
		panic("silk: schurFLP: invalid order")
	}

	// Copy correlations.
	k := 0
	for {
		c[k][0] = float64(autoCorr[k])
		c[k][1] = c[k][0]
		k++
		if k > order {
			break
		}
	}

	for k := 0; k < order; k++ {
		// Get reflection coefficient. silk_max_float( C[0][1], 1e-9f ) promotes
		// the float literal to double.
		denom := c[0][1]
		if e := float64(float32(1e-9)); !(denom > e) {
			denom = e
		}
		rcTmp = -c[k+1][0] / denom

		// Save the output.
		reflCoef[k] = float32(rcTmp)

		// Update correlations.
		for n := 0; n < order-k; n++ {
			ctmp1 = c[n+k+1][0]
			ctmp2 = c[n][1]
			c[n+k+1][0] = ctmp1 + ctmp2*rcTmp
			c[n][1] = ctmp2 + ctmp1*rcTmp
		}
	}

	// Return residual energy.
	return float32(c[0][1])
}

// k2aFLP mirrors silk_k2a_FLP: step up function, converts reflection
// coefficients to prediction coefficients.
func k2aFLP(a []float32, rc []float32, order int) {
	for k := 0; k < order; k++ {
		rck := rc[k]
		for n := 0; n < (k+1)>>1; n++ {
			tmp1 := a[n]
			tmp2 := a[k-n-1]
			a[n] = tmp1 + tmp2*rck
			a[k-n-1] = tmp2 + tmp1*rck
		}
		a[k] = -rck
	}
}

// bwexpanderFLP mirrors silk_bwexpander_FLP: chirp (bandwidth expand) LP AR filter.
func bwexpanderFLP(ar []float32, d int, chirp float32) {
	cfac := chirp
	for i := 0; i < d-1; i++ {
		ar[i] *= cfac
		cfac *= chirp
	}
	ar[d-1] *= cfac
}

// lpcAnalysisFilterFLP mirrors silk_LPC_analysis_filter_FLP. The C code
// dispatches on the order (6/8/10/12/16) to specialized functions; they all
// evaluate the prediction error with the same left-to-right summation order, so
// the generic loop below is bit-exact.
func lpcAnalysisFilterFLP(rLPC, predCoef, s []float32, length, order int) {
	switch order {
	case 6, 8, 10, 12, 16:
	default:
		panic("silk: lpcAnalysisFilterFLP: unsupported order")
	}
	if order > length {
		panic("silk: lpcAnalysisFilterFLP: order larger than length")
	}

	for ix := order; ix < length; ix++ {
		p := ix - 1
		lpcPred := mulF32(s[p+0], predCoef[0])
		for j := 1; j < order; j++ {
			// mulF32 keeps the product from being contracted into an FMA; the
			// C reference build uses -ffp-contract=off.
			lpcPred = mulF32(s[p-j], predCoef[j]) + lpcPred
		}
		rLPC[ix] = s[p+1] - lpcPred
	}

	// Set first Order output samples to zero.
	for i := 0; i < order; i++ {
		rLPC[i] = 0
	}
}

// insertionSortDecreasingFLP mirrors silk_insertion_sort_decreasing_FLP.
func insertionSortDecreasingFLP(a []float32, idx []int, L, K int) {
	if K <= 0 || L <= 0 || L < K {
		panic("silk: insertionSortDecreasingFLP: invalid K/L")
	}

	// Write start indices in index vector.
	for i := 0; i < K; i++ {
		idx[i] = i
	}

	// Sort vector elements by value, decreasing order.
	for i := 1; i < K; i++ {
		value := a[i]
		j := i - 1
		for ; j >= 0 && value > a[j]; j-- {
			a[j+1] = a[j]
			idx[j+1] = idx[j]
		}
		a[j+1] = value
		idx[j+1] = i
	}

	// If less than L values are asked check the remaining values, but only spend
	// CPU to ensure that the K first values are correct.
	for i := K; i < L; i++ {
		value := a[i]
		if value > a[K-1] {
			j := K - 2
			for ; j >= 0 && value > a[j]; j-- {
				a[j+1] = a[j]
				idx[j+1] = idx[j]
			}
			a[j+1] = value
			idx[j+1] = i
		}
	}
}

// celtPitchXcorrFLP mirrors celt_pitch_xcorr_c for the scalar build:
// xcorr[i] = sum_j x[j] * y[i+j]. The scalar C code uses the 4-way unrolled
// xcorr_kernel_c for whole groups of four lags and celt_inner_prod_c for the
// remainder; both accumulate each lag in increasing sample order with float32
// multiply-accumulate, which is what the loop below does.
func celtPitchXcorrFLP(x, y []float32, xcorr []float32, length, maxPitch int) {
	for i := 0; i < maxPitch; i++ {
		var sum float32
		for j := 0; j < length; j++ {
			sum += x[j] * y[i+j]
		}
		xcorr[i] = sum
	}
}

// silkAddSat16Float mirrors silk_ADD_SAT16 applied to silk_float operands, as
// used by the low-pass stage of the pitch estimator: the first operand is cast
// to opus_int32, added to the second one in float, saturated to the int16 range
// and truncated back to an integer.
func silkAddSat16Float(a, b float32) float32 {
	v := float32(int32(a)) + b
	if v > int16Max {
		v = int16Max
	} else if v < int16Min {
		v = int16Min
	}
	return float32(int16(v))
}

// ---------------------------------------------------------------------------
// Pitch analysis.
// ---------------------------------------------------------------------------

// findPitchLagsFLP mirrors silk_find_pitch_lags_FLP. resPitch is the residual
// buffer (res_pitch in C) whose payload starts at index 0; xBuf is
// psEnc.xBuf (the C "x_buf" pointer, which is x_frame - ltp_mem_length).
func findPitchLagsFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP, resPitch []float32) {
	sCmn := &psEnc.sCmn

	// Set up buffer lengths etc based on Fs.
	bufLen := sCmn.laPitch + sCmn.frameLength + sCmn.ltpMemLength
	if bufLen < sCmn.pitchLPCWinLength {
		panic("silk: findPitchLagsFLP: pitch window longer than buffer")
	}

	xBuf := psEnc.xBuf[:]

	var autoCorr [maxFindPitchLPCOrder + 1]float32
	var a [maxFindPitchLPCOrder]float32
	var reflCoef [maxFindPitchLPCOrder]float32
	var wsig [findPitchLPCWinMax]float32

	// Calculate windowed signal.
	// First LA_LTP samples.
	xBufPtr := bufLen - sCmn.pitchLPCWinLength
	wsigPtr := 0
	applySineWindowFLP(wsig[wsigPtr:], xBuf[xBufPtr:], 1, sCmn.laPitch)

	// Middle non-windowed samples.
	wsigPtr += sCmn.laPitch
	xBufPtr += sCmn.laPitch
	n := sCmn.pitchLPCWinLength - (sCmn.laPitch << 1)
	copy(wsig[wsigPtr:wsigPtr+n], xBuf[xBufPtr:xBufPtr+n])

	// Last LA_LTP samples.
	wsigPtr += n
	xBufPtr += n
	applySineWindowFLP(wsig[wsigPtr:], xBuf[xBufPtr:], 2, sCmn.laPitch)

	// Calculate autocorrelation sequence.
	autocorrelationFLP(autoCorr[:], wsig[:], sCmn.pitchLPCWinLength, sCmn.pitchEstimationLPCOrder+1)

	// Add white noise, as a fraction of the energy.
	autoCorr[0] += autoCorr[0]*findPitchWhiteNoiseFraction + 1

	// Calculate the reflection coefficients using Schur.
	resNrg := schurFLP(reflCoef[:], autoCorr[:], sCmn.pitchEstimationLPCOrder)

	// Prediction gain.
	psEncCtrl.predGain = autoCorr[0] / maxFloat32(resNrg, 1.0)

	// Convert reflection coefficients to prediction coefficients.
	k2aFLP(a[:], reflCoef[:], sCmn.pitchEstimationLPCOrder)

	// Bandwidth expansion.
	bwexpanderFLP(a[:], sCmn.pitchEstimationLPCOrder, findPitchBandwidthExpansion)

	// LPC analysis filtering.
	lpcAnalysisFilterFLP(resPitch, a[:], xBuf, bufLen, sCmn.pitchEstimationLPCOrder)

	if sCmn.indices.SignalType != typeNoVoiceActivity && sCmn.firstFrameAfterReset == 0 {
		// Threshold for pitch estimator.
		thrhld := float32(0.6)
		thrhld -= 0.004 * float32(sCmn.pitchEstimationLPCOrder)
		thrhld -= 0.1 * float32(sCmn.speechActivityQ8) * (1.0 / 256.0)
		thrhld -= 0.15 * float32(sCmn.prevSignalType>>1)
		thrhld -= 0.1 * float32(sCmn.inputTiltQ15) * (1.0 / 32768.0)

		// Call Pitch estimator.
		if pitchAnalysisCoreFLP(resPitch, psEncCtrl.pitchL[:], &sCmn.indices.LagIndex,
			&sCmn.indices.ContourIndex, &psEnc.ltpCorr, sCmn.prevLag,
			float32(sCmn.pitchEstimationThresholdQ16)/65536.0, thrhld,
			sCmn.fsKHz, sCmn.pitchEstimationComplexity, sCmn.nbSubfr) == 0 {
			sCmn.indices.SignalType = typeVoiced
		} else {
			sCmn.indices.SignalType = typeUnvoiced
		}
	} else {
		psEncCtrl.pitchL = [maxNbSubfr]int{}
		sCmn.indices.LagIndex = 0
		sCmn.indices.ContourIndex = 0
		psEnc.ltpCorr = 0
	}
}

// lagCbStage2 / lagCbStage3 return matrix_ptr( codebook, i, j, stride ) for the
// stage 2 / stage 3 lag codebooks (20 ms and 10 ms variants).
func lagCbStage2(i, j, nbSubfr int) int {
	if nbSubfr == peMaxNbSubfr {
		return int(cbLagsStage2[i][j])
	}
	return int(cbLagsStage210Ms[i][j])
}

func lagCbStage3(i, j, nbSubfr int) int {
	if nbSubfr == peMaxNbSubfr {
		return int(cbLagsStage3[i][j])
	}
	return int(cbLagsStage310Ms[i][j])
}

// pAnaCalcCorrSt3 mirrors silk_P_Ana_calc_corr_st3: calculates the correlations
// used in the stage 3 search.
func pAnaCalcCorrSt3(crossCorrSt3 *[peMaxNbSubfr][peNbCbksStage3Max][peNbStage3Lags]float32,
	frame []float32, startLag, sfLength, nbSubfr, complexity int) {

	var nbCbkSearch int
	var lagRange [peMaxNbSubfr][2]int
	if nbSubfr == peMaxNbSubfr {
		for k := 0; k < peMaxNbSubfr; k++ {
			lagRange[k][0] = int(lagRangeStage3[complexity][k][0])
			lagRange[k][1] = int(lagRangeStage3[complexity][k][1])
		}
		nbCbkSearch = int(nbCbkSearchsStage3[complexity])
	} else {
		for k := 0; k < peMaxNbSubfr>>1; k++ {
			lagRange[k][0] = int(lagRangeStage310Ms[k][0])
			lagRange[k][1] = int(lagRangeStage310Ms[k][1])
		}
		nbCbkSearch = peNbCbksStage3_10Ms
	}

	var scratchMem [peScratchSize]float32
	var xcorr [peScratchSize]float32

	// Pointer to middle of frame.
	targetPtr := sfLength << 2
	for k := 0; k < nbSubfr; k++ {
		lagCounter := 0

		// Calculate the correlations for each subframe.
		lagLow := lagRange[k][0]
		lagHigh := lagRange[k][1]
		if lagHigh-lagLow+1 > peScratchSize {
			panic("silk: pAnaCalcCorrSt3: scratch buffer too small")
		}
		yOff := targetPtr - startLag - lagHigh
		celtPitchXcorrFLP(frame[targetPtr:], frame[yOff:], xcorr[:], sfLength, lagHigh-lagLow+1)
		for j := lagLow; j <= lagHigh; j++ {
			scratchMem[lagCounter] = xcorr[lagHigh-j]
			lagCounter++
		}

		delta := lagRange[k][0]
		for i := 0; i < nbCbkSearch; i++ {
			// Fill out the 3 dim array that stores the correlations for each
			// code_book vector for each start lag.
			idx := lagCbStage3(k, i, nbSubfr) - delta
			for j := 0; j < peNbStage3Lags; j++ {
				if idx+j >= peScratchSize || idx+j >= lagCounter {
					panic("silk: pAnaCalcCorrSt3: index out of range")
				}
				crossCorrSt3[k][i][j] = scratchMem[idx+j]
			}
		}
		targetPtr += sfLength
	}
}

// pAnaCalcEnergySt3 mirrors silk_P_Ana_calc_energy_st3: energies for the first
// two subframes, calculated recursively.
func pAnaCalcEnergySt3(energiesSt3 *[peMaxNbSubfr][peNbCbksStage3Max][peNbStage3Lags]float32,
	frame []float32, startLag, sfLength, nbSubfr, complexity int) {

	var nbCbkSearch int
	var lagRange [peMaxNbSubfr][2]int
	if nbSubfr == peMaxNbSubfr {
		for k := 0; k < peMaxNbSubfr; k++ {
			lagRange[k][0] = int(lagRangeStage3[complexity][k][0])
			lagRange[k][1] = int(lagRangeStage3[complexity][k][1])
		}
		nbCbkSearch = int(nbCbkSearchsStage3[complexity])
	} else {
		for k := 0; k < peMaxNbSubfr>>1; k++ {
			lagRange[k][0] = int(lagRangeStage310Ms[k][0])
			lagRange[k][1] = int(lagRangeStage310Ms[k][1])
		}
		nbCbkSearch = peNbCbksStage3_10Ms
	}

	var scratchMem [peScratchSize]float32

	targetPtr := sfLength << 2
	for k := 0; k < nbSubfr; k++ {
		lagCounter := 0

		// Calculate the energy for first lag.
		basisPtr := targetPtr - (startLag + lagRange[k][0])
		energy := energyFLP(frame[basisPtr:], sfLength) + 1e-3
		scratchMem[lagCounter] = float32(energy)
		lagCounter++

		lagDiff := lagRange[k][1] - lagRange[k][0] + 1
		for i := 1; i < lagDiff; i++ {
			// Remove part outside new window.
			energy -= float64(frame[basisPtr+sfLength-i]) * float64(frame[basisPtr+sfLength-i])

			// Add part that comes into window.
			energy += float64(frame[basisPtr-i]) * float64(frame[basisPtr-i])
			if lagCounter >= peScratchSize {
				panic("silk: pAnaCalcEnergySt3: scratch buffer too small")
			}
			scratchMem[lagCounter] = float32(energy)
			lagCounter++
		}

		delta := lagRange[k][0]
		for i := 0; i < nbCbkSearch; i++ {
			// Fill out the 3 dim array that stores the correlations for each
			// code_book vector for each start lag.
			idx := lagCbStage3(k, i, nbSubfr) - delta
			for j := 0; j < peNbStage3Lags; j++ {
				if idx+j >= peScratchSize || idx+j >= lagCounter {
					panic("silk: pAnaCalcEnergySt3: index out of range")
				}
				energiesSt3[k][i][j] = scratchMem[idx+j]
			}
		}
		targetPtr += sfLength
	}
}

func limitInt(a, l1, l2 int) int {
	if l1 > l2 {
		return limitInt(a, l2, l1)
	}
	if a > l2 {
		return l2
	}
	if a < l1 {
		return l1
	}
	return a
}

// pitchAnalysisCoreFLP mirrors silk_pitch_analysis_core_FLP. Returns 0 for a
// voiced estimate and 1 for unvoiced.
func pitchAnalysisCoreFLP(frame []float32, pitchOut []int, lagIndex *int16, contourIndex *int8,
	ltpCorr *float32, prevLag int, searchThres1, searchThres2 float32,
	fsKHz, complexity, nbSubfr int) int {

	if fsKHz != 8 && fsKHz != 12 && fsKHz != 16 {
		panic("silk: pitchAnalysisCoreFLP: invalid sampling rate")
	}
	if complexity < silkPEMinComplex || complexity > silkPEMaxComplex {
		panic("silk: pitchAnalysisCoreFLP: invalid complexity")
	}

	var frame8kHz [peMaxFrameLengthMs * 8]float32
	var frame4kHz [peMaxFrameLengthMs * 4]float32
	var frame8FIX [peMaxFrameLengthMs * 8]int16
	var frame4FIX [peMaxFrameLengthMs * 4]int16
	var filtState [6]int32
	var cc [peMaxNbSubfr][(peMaxLag >> 1) + 5]float32
	var xcorr [peMaxLagMs*4 - peMinLagMs*4 + 1]float32
	var ccStage2 [peNbCbksStage2Ext]float32
	var dSrch [peDSrchLength]int
	var dComp [(peMaxLag >> 1) + 5]int16
	var energiesSt3 [peMaxNbSubfr][peNbCbksStage3Max][peNbStage3Lags]float32
	var crossCorrSt3 [peMaxNbSubfr][peNbCbksStage3Max][peNbStage3Lags]float32

	// Set up frame lengths max / min lag for the sampling frequency.
	frameLength := (peLtpMemLengthMs + nbSubfr*peSubfrLengthMs) * fsKHz
	frameLength4kHz := (peLtpMemLengthMs + nbSubfr*peSubfrLengthMs) * 4
	frameLength8kHz := (peLtpMemLengthMs + nbSubfr*peSubfrLengthMs) * 8
	sfLength := peSubfrLengthMs * fsKHz
	sfLength4kHz := peSubfrLengthMs * 4
	sfLength8kHz := peSubfrLengthMs * 8
	minLag := peMinLagMs * fsKHz
	minLag4kHz := peMinLagMs * 4
	minLag8kHz := peMinLagMs * 8
	maxLag := peMaxLagMs*fsKHz - 1
	maxLag4kHz := peMaxLagMs * 4
	maxLag8kHz := peMaxLagMs*8 - 1

	// Resample from input sampled at Fs_kHz to 8 kHz.
	if fsKHz == 16 {
		// Resample to 16 -> 8 khz.
		var frame16FIX [16 * peMaxFrameLengthMs]int16
		float2shortArray(frame16FIX[:], frame, frameLength)
		filtState[0] = 0
		filtState[1] = 0
		resamplerDown2(filtState[:2], frame8FIX[:], frame16FIX[:], int32(frameLength))
		short2floatArray(frame8kHz[:], frame8FIX[:], frameLength8kHz)
	} else if fsKHz == 12 {
		// Resample to 12 -> 8 khz.
		var frame12FIX [12 * peMaxFrameLengthMs]int16
		float2shortArray(frame12FIX[:], frame, frameLength)
		filtState = [6]int32{}
		resamplerDown23(filtState[:], frame8FIX[:], frame12FIX[:], int32(frameLength))
		short2floatArray(frame8kHz[:], frame8FIX[:], frameLength8kHz)
	} else {
		float2shortArray(frame8FIX[:], frame, frameLength8kHz)
	}

	// Decimate again to 4 kHz.
	filtState[0] = 0
	filtState[1] = 0
	resamplerDown2(filtState[:2], frame4FIX[:], frame8FIX[:], int32(frameLength8kHz))
	short2floatArray(frame4kHz[:], frame4FIX[:], frameLength4kHz)

	// Low-pass filter.
	for i := frameLength4kHz - 1; i > 0; i-- {
		frame4kHz[i] = silkAddSat16Float(frame4kHz[i], frame4kHz[i-1])
	}

	// FIRST STAGE, operating in 4 kHz.
	// (silk_memset( C, 0, nb_subfr * ((PE_MAX_LAG >> 1) + 5) ) only clears the
	// rows that are used; the Go array starts zeroed.)
	targetPtr := sfLength4kHz << 2
	for k := 0; k < nbSubfr>>1; k++ {
		basisPtr := targetPtr - minLag4kHz
		celtPitchXcorrFLP(frame4kHz[targetPtr:], frame4kHz[targetPtr-maxLag4kHz:], xcorr[:],
			sfLength8kHz, maxLag4kHz-minLag4kHz+1)

		// Calculate first vector products before loop.
		crossCorr := float64(xcorr[maxLag4kHz-minLag4kHz])
		normalizer := energyFLP(frame4kHz[targetPtr:], sfLength8kHz) +
			energyFLP(frame4kHz[basisPtr:], sfLength8kHz) +
			float64(sfLength8kHz)*4000.0

		cc[0][minLag4kHz] += float32(2 * crossCorr / normalizer)

		// From now on normalizer is computed recursively.
		for d := minLag4kHz + 1; d <= maxLag4kHz; d++ {
			basisPtr--

			crossCorr = float64(xcorr[maxLag4kHz-d])

			// Add contribution of new sample and remove contribution from oldest
			// sample.
			normalizer += float64(frame4kHz[basisPtr])*float64(frame4kHz[basisPtr]) -
				float64(frame4kHz[basisPtr+sfLength8kHz])*float64(frame4kHz[basisPtr+sfLength8kHz])
			cc[0][d] += float32(2 * crossCorr / normalizer)
		}
		// Update target pointer.
		targetPtr += sfLength8kHz
	}

	// Apply short-lag bias.
	for i := maxLag4kHz; i >= minLag4kHz; i-- {
		cc[0][i] -= cc[0][i] * float32(i) / 4096.0
	}

	// Sort.
	lengthDSrch := 4 + 2*complexity
	if 3*lengthDSrch > peDSrchLength {
		panic("silk: pitchAnalysisCoreFLP: d_srch too short")
	}
	insertionSortDecreasingFLP(cc[0][minLag4kHz:], dSrch[:], maxLag4kHz-minLag4kHz+1, lengthDSrch)

	// Escape if correlation is very low already here.
	cmax := cc[0][minLag4kHz]
	if cmax < 0.2 {
		for i := 0; i < nbSubfr; i++ {
			pitchOut[i] = 0
		}
		*ltpCorr = 0
		*lagIndex = 0
		*contourIndex = 0
		return 1
	}

	threshold := searchThres1 * cmax
	for i := 0; i < lengthDSrch; i++ {
		// Convert to 8 kHz indices for the sorted correlation that exceeds the
		// threshold.
		if cc[0][minLag4kHz+i] > threshold {
			dSrch[i] = (dSrch[i] + minLag4kHz) << 1
		} else {
			lengthDSrch = i
			break
		}
	}
	if lengthDSrch <= 0 {
		panic("silk: pitchAnalysisCoreFLP: no pitch candidates")
	}

	for i := minLag8kHz - 5; i < maxLag8kHz+5; i++ {
		dComp[i] = 0
	}
	for i := 0; i < lengthDSrch; i++ {
		dComp[dSrch[i]] = 1
	}

	// Convolution.
	for i := maxLag8kHz + 3; i >= minLag8kHz; i-- {
		dComp[i] += dComp[i-1] + dComp[i-2]
	}

	lengthDSrch = 0
	for i := minLag8kHz; i < maxLag8kHz+1; i++ {
		if dComp[i+1] > 0 {
			dSrch[lengthDSrch] = i
			lengthDSrch++
		}
	}

	// Convolution.
	for i := maxLag8kHz + 3; i >= minLag8kHz; i-- {
		dComp[i] += dComp[i-1] + dComp[i-2] + dComp[i-3]
	}

	lengthDComp := 0
	for i := minLag8kHz; i < maxLag8kHz+4; i++ {
		if dComp[i] > 0 {
			dComp[lengthDComp] = int16(i - 2)
			lengthDComp++
		}
	}

	// SECOND STAGE, operating at 8 kHz, on lag sections with high correlation.
	// Find energy of each subframe projected onto its history, for a range of
	// delays.
	cc = [peMaxNbSubfr][(peMaxLag >> 1) + 5]float32{}

	// target_ptr = &frame[ PE_LTP_MEM_LENGTH_MS * 8 ] for Fs_kHz == 8 and
	// &frame_8kHz[ PE_LTP_MEM_LENGTH_MS * 8 ] otherwise.
	base := frame
	if fsKHz != 8 {
		base = frame8kHz[:]
	}
	baseIdx := peLtpMemLengthMs * 8
	for k := 0; k < nbSubfr; k++ {
		t0 := baseIdx + k*sfLength8kHz
		energyTmp := energyFLP(base[t0:], sfLength8kHz) + 1.0
		for j := 0; j < lengthDComp; j++ {
			d := int(dComp[j])
			bIdx := t0 - d
			crossCorr := innerProductFLP(base[bIdx:], base[t0:], sfLength8kHz)
			if crossCorr > 0.0 {
				energy := energyFLP(base[bIdx:], sfLength8kHz)
				cc[k][d] = float32(2 * crossCorr / (energy + energyTmp))
			} else {
				cc[k][d] = 0
			}
		}
	}

	// Search over lag range and lags codebook.
	ccmax := float32(0) // This value doesn't matter
	ccmaxB := float32(-1000)

	cbimax := 0 // To avoid returning undefined lag values
	lag := -1  // To check if lag with strong enough correlation has been found

	var prevLagLog2 float32
	if prevLag > 0 {
		if fsKHz == 12 {
			prevLag = (prevLag << 1) / 3
		} else if fsKHz == 16 {
			prevLag = prevLag >> 1
		}
		prevLagLog2 = silkLog2(float64(float32(prevLag)))
	} else {
		prevLagLog2 = 0
	}

	// Set up stage 2 codebook based on number of subframes.
	var nbCbkSearch int
	if nbSubfr == peMaxNbSubfr {
		if fsKHz == 8 && complexity > silkPEMinComplex {
			// If input is 8 khz use a larger codebook here because it is last
			// stage.
			nbCbkSearch = peNbCbksStage2Ext
		} else {
			nbCbkSearch = peNbCbksStage2
		}
	} else {
		nbCbkSearch = peNbCbksStage2_10Ms
	}

	for k := 0; k < lengthDSrch; k++ {
		d := dSrch[k]
		for j := 0; j < nbCbkSearch; j++ {
			ccStage2[j] = 0
			for i := 0; i < nbSubfr; i++ {
				// Try all codebooks.
				ccStage2[j] += cc[i][d+lagCbStage2(i, j, nbSubfr)]
			}
		}
		// Find best codebook.
		ccmaxNew := float32(-1000)
		cbimaxNew := 0
		for i := 0; i < nbCbkSearch; i++ {
			if ccStage2[i] > ccmaxNew {
				ccmaxNew = ccStage2[i]
				cbimaxNew = i
			}
		}

		// Bias towards shorter lags.
		lagLog2 := silkLog2(float64(float32(d)))
		ccmaxNewB := ccmaxNew - peShortlagBias*float32(nbSubfr)*lagLog2

		// Bias towards previous lag.
		if prevLag > 0 {
			deltaLagLog2Sqr := lagLog2 - prevLagLog2
			deltaLagLog2Sqr *= deltaLagLog2Sqr
			ccmaxNewB -= pePrevlagBias * float32(nbSubfr) * (*ltpCorr) * deltaLagLog2Sqr /
				(deltaLagLog2Sqr + 0.5)
		}

		if ccmaxNewB > ccmaxB && // Find maximum biased correlation
			ccmaxNew > float32(nbSubfr)*searchThres2 { // Correlation needs to be high enough to be voiced
			ccmaxB = ccmaxNewB
			ccmax = ccmaxNew
			lag = d
			cbimax = cbimaxNew
		}
	}

	if lag == -1 {
		// No suitable candidate found.
		for i := 0; i < nbSubfr; i++ {
			pitchOut[i] = 0
		}
		*ltpCorr = 0
		*lagIndex = 0
		*contourIndex = 0
		return 1
	}

	// Output normalized correlation.
	*ltpCorr = ccmax / float32(nbSubfr)

	if fsKHz > 8 {
		// Search in original signal.

		// Compensate for decimation.
		if fsKHz == 12 {
			lag = int(rshiftRound(smulbb(int32(lag), 3), 1))
		} else { // Fs_kHz == 16
			lag = int(lshift32(int32(lag), 1))
		}

		lag = limitInt(lag, minLag, maxLag)
		startLag := maxInt(lag-2, minLag)
		endLag := minInt(lag+2, maxLag)
		lagNew := lag // to avoid undefined lag
		cbimax = 0    // to avoid undefined lag

		ccmax = -1000

		// Calculate the correlations and energies needed in stage 3.
		pAnaCalcCorrSt3(&crossCorrSt3, frame, startLag, sfLength, nbSubfr, complexity)
		pAnaCalcEnergySt3(&energiesSt3, frame, startLag, sfLength, nbSubfr, complexity)

		lagCounter := 0
		contourBias := peFlatcontourBias / float32(lag)

		// Set up cbk parameters according to complexity setting and frame length.
		var nbCbkSearch3 int
		if nbSubfr == peMaxNbSubfr {
			nbCbkSearch3 = int(nbCbkSearchsStage3[complexity])
		} else {
			nbCbkSearch3 = peNbCbksStage3_10Ms
		}

		targetIdx := peLtpMemLengthMs * fsKHz
		energyTmp := energyFLP(frame[targetIdx:], nbSubfr*sfLength) + 1.0
		for d := startLag; d <= endLag; d++ {
			for j := 0; j < nbCbkSearch3; j++ {
				crossCorr := 0.0
				energy := energyTmp
				for k := 0; k < nbSubfr; k++ {
					crossCorr += float64(crossCorrSt3[k][j][lagCounter])
					energy += float64(energiesSt3[k][j][lagCounter])
				}
				var ccmaxNew float32
				if crossCorr > 0.0 {
					ccmaxNew = float32(2 * crossCorr / energy)
					// Reduce depending on flatness of contour.
					ccmaxNew *= 1.0 - contourBias*float32(j)
				} else {
					ccmaxNew = 0
				}

				if ccmaxNew > ccmax && (d+int(cbLagsStage3[0][j])) <= maxLag {
					ccmax = ccmaxNew
					lagNew = d
					cbimax = j
				}
			}
			lagCounter++
		}

		for k := 0; k < nbSubfr; k++ {
			pitchOut[k] = lagNew + lagCbStage3(k, cbimax, nbSubfr)
			pitchOut[k] = limitInt(pitchOut[k], minLag, peMaxLagMs*fsKHz)
		}
		*lagIndex = int16(lagNew - minLag)
		*contourIndex = int8(cbimax)
	} else { // Fs_kHz == 8
		// Save Lags.
		for k := 0; k < nbSubfr; k++ {
			pitchOut[k] = lag + lagCbStage2(k, cbimax, nbSubfr)
			pitchOut[k] = limitInt(pitchOut[k], minLag8kHz, peMaxLagMs*8)
		}
		*lagIndex = int16(lag - minLag8kHz)
		*contourIndex = int8(cbimax)
	}
	if *lagIndex < 0 {
		panic("silk: pitchAnalysisCoreFLP: negative lag index")
	}
	// Return as voiced.
	return 0
}
