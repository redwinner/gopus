// Mirrors silk/float/encode_frame_FLP.c (silk_encode_do_VAD_FLP,
// silk_encode_frame_FLP and the file-local silk_LBRR_encode_FLP) plus the
// float helpers it needs that are not part of another ported translation unit:
// silk/float/process_gains_FLP.c, silk/float/regularize_correlations_FLP.c,
// silk/float/LTP_analysis_filter_FLP.c, silk/float/noise_shape_analysis_FLP.c,
// silk/float/warped_autocorrelation_FLP.c and silk/NSQ_wrapper_FLP from
// silk/float/wrappers_FLP.c.
//
// silk/float/prefilter_FLP.c is not part of the float build of libopus 1.6.1
// (no prefilter step exists there), so nothing is ported for it.
package silk

import (
	"math"

	"github.com/redwinner/gopus/internal/celt"
)

// ---------------------------------------------------------------------------
// silk/float/LTP_analysis_filter_FLP.c
// ---------------------------------------------------------------------------

// ltpAnalysisFilterFLP mirrors silk_LTP_analysis_filter_FLP.
//
// x mirrors the C pointer x: sample j of the filter input is x[xOff+j], which
// allows the negative offsets the C code uses (x - pitchL[k]) without changing
// the caller's buffer.
func ltpAnalysisFilterFLP(ltpRes []float32, x []float32, xOff int, b []float32, pitchL []int,
	invGains []float32, subfrLength, nbSubfr, preLength int) {

	var btmp [ltpOrder]float32
	var xLagPtr, resPtr int
	xPtr := xOff
	resPtr = 0
	for k := 0; k < nbSubfr; k++ {
		xLagPtr = xPtr - pitchL[k]
		invGain := invGains[k]
		for i := 0; i < ltpOrder; i++ {
			btmp[i] = b[k*ltpOrder+i]
		}

		// LTP analysis FIR filter
		for i := 0; i < subfrLength+preLength; i++ {
			ltpRes[resPtr+i] = x[xPtr+i]
			// Subtract long-term prediction
			for j := 0; j < ltpOrder; j++ {
				ltpRes[resPtr+i] -= btmp[j] * x[xLagPtr+ltpOrder/2-j]
			}
			ltpRes[resPtr+i] *= invGain
			xLagPtr++
		}

		// Update pointers
		resPtr += subfrLength + preLength
		xPtr += subfrLength
	}
}

// ---------------------------------------------------------------------------
// silk/float/regularize_correlations_FLP.c
// ---------------------------------------------------------------------------

// regularizeCorrelationsFLP mirrors silk_regularize_correlations_FLP: add noise
// to the matrix diagonal.
func regularizeCorrelationsFLP(xx []float32, x []float32, noise float32, d int) {
	for i := 0; i < d; i++ {
		xx[i*d+i] += noise
	}
	x[0] += noise
}

// ---------------------------------------------------------------------------
// silk/float/process_gains_FLP.c
// ---------------------------------------------------------------------------

// processGainsFLP mirrors silk_process_gains_FLP.
func processGainsFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP, condCoding int) {
	psShapeSt := &psEnc.sShape
	sCmn := &psEnc.sCmn
	var pGainsQ16 [maxNbSubfr]int32

	// Gain reduction when LTP coding gain is high
	if int(sCmn.indices.SignalType) == typeVoiced {
		t := float32(psEncCtrl.ltpRedCodGain - 12.0)
		t = float32(0.25 * t)
		sig := silkSigmoid(t)
		s := float32(1.0 - float32(0.5*sig))
		for k := 0; k < sCmn.nbSubfr; k++ {
			psEncCtrl.gains[k] *= s
		}
	}

	// Limit the quantized signal
	snr := float32(float32(sCmn.snrDBQ7) * (1.0 / 128.0))
	inner := float32(21.0 - snr)
	exponent := float32(0.33 * inner)
	pw := math.Pow(2.0, float64(exponent))
	invMaxSqrVal := float32(pw / float64(sCmn.subfrLength))

	for k := 0; k < sCmn.nbSubfr; k++ {
		// Soft limit on ratio residual energy and squared gains
		gain := psEncCtrl.gains[k]
		gg := float32(gain * gain)
		rr := float32(psEncCtrl.resNrg[k] * invMaxSqrVal)
		sum := float32(gg + rr)
		gain = float32(math.Sqrt(float64(sum)))
		psEncCtrl.gains[k] = minFloat32(gain, 32767.0)
	}

	// Prepare gains for noise shaping quantization
	for k := 0; k < sCmn.nbSubfr; k++ {
		pGainsQ16[k] = int32(psEncCtrl.gains[k] * 65536.0)
	}

	// Save unquantized gains and gain Index
	copy(psEncCtrl.gainsUnqQ16[:sCmn.nbSubfr], pGainsQ16[:sCmn.nbSubfr])
	psEncCtrl.lastGainIndexPrev = psShapeSt.lastGainIndex

	// Quantize gains
	conditional := 0
	if condCoding == codeConditionally {
		conditional = 1
	}
	gainsQuant(sCmn.indices.GainsIndices[:], pGainsQ16[:], &psShapeSt.lastGainIndex,
		conditional, sCmn.nbSubfr)

	// Overwrite unquantized gains with quantized gains and convert back to Q0 from Q16
	for k := 0; k < sCmn.nbSubfr; k++ {
		psEncCtrl.gains[k] = float32(float32(pGainsQ16[k]) / 65536.0)
	}

	// Set quantizer offset for voiced signals. Larger offset when LTP coding
	// gain is low or tilt is high (ie low-pass)
	if int(sCmn.indices.SignalType) == typeVoiced {
		tiltTerm := float32(float32(sCmn.inputTiltQ15) * (1.0 / 32768.0))
		if float32(psEncCtrl.ltpRedCodGain+tiltTerm) > 1.0 {
			sCmn.indices.QuantOffsetType = 0
		} else {
			sCmn.indices.QuantOffsetType = 1
		}
	}

	// Quantizer boundary adjustment
	quantOffset := float32(float32(quantizationOffsetsQ10[sCmn.indices.SignalType>>1][sCmn.indices.QuantOffsetType]) / 1024.0)
	term0 := lambdaOffset
	term1 := float32(lambdaDelayedDecisions * float32(sCmn.nStatesDelayedDecision))
	term2 := float32(lambdaSpeechAct * float32(float32(sCmn.speechActivityQ8)*(1.0/256.0)))
	term3 := float32(lambdaInputQuality * psEncCtrl.inputQuality)
	term4 := float32(lambdaCodingQuality * psEncCtrl.codingQuality)
	term5 := float32(lambdaQuantOffset * quantOffset)
	lambda := term0
	lambda += term1
	lambda += term2
	lambda += term3
	lambda += term4
	lambda += term5
	psEncCtrl.lambda = lambda

	if !(lambda > 0.0) || !(lambda < 2.0) {
		panic("silk: processGainsFLP: lambda out of range")
	}
}

// ---------------------------------------------------------------------------
// silk/float/warped_autocorrelation_FLP.c
// ---------------------------------------------------------------------------

// warpedAutocorrelationFLP mirrors silk_warped_autocorrelation_FLP.
func warpedAutocorrelationFLP(corr []float32, input []float32, warping float32, length, order int) {
	var state [maxShapeLPCOrder + 1]float64
	var c [maxShapeLPCOrder + 1]float64

	// Order must be even
	if order&1 != 0 {
		panic("silk: warpedAutocorrelationFLP: order must be even")
	}

	w := float64(warping)

	// Loop over samples
	for n := 0; n < length; n++ {
		tmp1 := float64(input[n])
		// Loop over allpass sections
		for i := 0; i < order; i += 2 {
			// Output of allpass section
			// We voluntarily use two multiples instead of factoring the expression
			// to reduce the length of the dependency chain.
			p1 := w * state[i+1]
			p2 := w * tmp1
			tmp2 := float64(state[i] + p1)
			tmp2 -= p2
			state[i] = tmp1
			m := state[0] * tmp1
			c[i] += m
			// Output of allpass section
			p1 = w * state[i+2]
			p2 = w * tmp2
			tmp1 = float64(state[i+1] + p1)
			tmp1 -= p2
			state[i+1] = tmp2
			m = state[0] * tmp2
			c[i+1] += m
		}
		state[order] = tmp1
		m := state[0] * tmp1
		c[order] += m
	}

	// Copy correlations in silk_float output format
	for i := 0; i < order+1; i++ {
		corr[i] = float32(c[i])
	}
}

// ---------------------------------------------------------------------------
// silk/float/noise_shape_analysis_FLP.c
// ---------------------------------------------------------------------------

// warpedGain: compute gain to make warped filter coefficients have a zero mean
// log frequency response on a non-warped frequency scale.
func warpedGain(coefs []float32, lambda float32, order int) float32 {
	lambda = -lambda
	gain := coefs[order-1]
	for i := order - 2; i >= 0; i-- {
		lg := float32(lambda * gain)
		gain = float32(lg + coefs[i])
	}
	lg := float32(lambda * gain)
	return float32(1.0 / float32(1.0-lg))
}

// warpedTrue2monicCoefs converts warped filter coefficients to monic
// pseudo-warped coefficients and limits the maximum amplitude of monic warped
// coefficients by using bandwidth expansion on the true coefficients.
func warpedTrue2monicCoefs(coefs []float32, lambda, limit float32, order int) {
	ind := 0

	// Convert to monic coefficients
	for i := order - 1; i > 0; i-- {
		t := float32(lambda * coefs[i])
		coefs[i-1] -= t
	}
	num := float32(1.0 - float32(lambda*lambda))
	den := float32(1.0 + float32(lambda*coefs[0]))
	gain := float32(num / den)
	for i := 0; i < order; i++ {
		coefs[i] *= gain
	}

	// Limit
	for iter := 0; iter < 10; iter++ {
		// Find maximum absolute value
		maxabs := float32(-1.0)
		for i := 0; i < order; i++ {
			tmp := absFloat32(coefs[i])
			if tmp > maxabs {
				maxabs = tmp
				ind = i
			}
		}
		if maxabs <= limit {
			// Coefficients are within range - done
			return
		}

		// Convert back to true warped coefficients
		for i := 1; i < order; i++ {
			t := float32(lambda * coefs[i])
			coefs[i-1] += t
		}
		gain = float32(1.0 / gain)
		for i := 0; i < order; i++ {
			coefs[i] *= gain
		}

		// Apply bandwidth expansion
		// chirp = 0.99f - ( 0.8f + 0.1f * iter ) * ( maxabs - limit ) / ( maxabs * ( ind + 1 ) )
		a := float32(0.8 + float32(0.1*float32(iter)))
		b := float32(maxabs - limit)
		d := float32(maxabs * float32(ind+1))
		chirp := float32(0.99 - float32(float32(a*b)/d))
		bwexpanderFLP(coefs, order, chirp)

		// Convert to monic warped coefficients
		for i := order - 1; i > 0; i-- {
			t := float32(lambda * coefs[i])
			coefs[i-1] -= t
		}
		num = float32(1.0 - float32(lambda*lambda))
		den = float32(1.0 + float32(lambda*coefs[0]))
		gain = float32(num / den)
		for i := 0; i < order; i++ {
			coefs[i] *= gain
		}
	}
	panic("silk: warpedTrue2monicCoefs: coefficients could not be limited")
}

// limitCoefs limits the maximum amplitude of the monic prediction coefficients.
func limitCoefs(coefs []float32, limit float32, order int) {
	ind := 0

	for iter := 0; iter < 10; iter++ {
		// Find maximum absolute value
		maxabs := float32(-1.0)
		for i := 0; i < order; i++ {
			tmp := absFloat32(coefs[i])
			if tmp > maxabs {
				maxabs = tmp
				ind = i
			}
		}
		if maxabs <= limit {
			// Coefficients are within range - done
			return
		}

		// Apply bandwidth expansion
		a := float32(0.8 + float32(0.1*float32(iter)))
		b := float32(maxabs - limit)
		d := float32(maxabs * float32(ind+1))
		chirp := float32(0.99 - float32(float32(a*b)/d))
		bwexpanderFLP(coefs, order, chirp)
	}
	panic("silk: limitCoefs: coefficients could not be limited")
}

// noiseShapeAnalysisFLP mirrors silk_noise_shape_analysis_FLP. pitchRes is the
// res_pitch buffer whose frame start is at psEnc.sCmn.ltpMemLength (the C
// res_pitch_frame pointer); the analysis input x is psEnc.xBuf, the C x_frame
// being xBuf[ltp_mem_length].
func noiseShapeAnalysisFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP, pitchRes []float32) {
	psShapeSt := &psEnc.sShape
	sCmn := &psEnc.sCmn

	var xWindowed [shapeLPCWinMax]float32
	var autoCorr [maxShapeLPCOrder + 1]float32
	var rc [maxShapeLPCOrder + 1]float32

	// Point to start of first LPC analysis block
	xPtr := sCmn.ltpMemLength - sCmn.laShape

	// GAIN CONTROL
	snrAdjDB := float32(float32(sCmn.snrDBQ7) * (1.0 / 128.0))

	// Input quality is the average of the quality in the lowest two VAD bands
	iqSum := asFloat(sCmn.inputQualityBandsQ15[0] + sCmn.inputQualityBandsQ15[1])
	psEncCtrl.inputQuality = float32(float32(0.5*iqSum) * (1.0 / 32768.0))

	// Coding quality level, between 0.0 and 1.0
	cqArg := float32(0.25 * float32(snrAdjDB-20.0))
	psEncCtrl.codingQuality = silkSigmoid(cqArg)

	if sCmn.useCBR == 0 {
		// Reduce coding SNR during low speech activity
		sa := float32(float32(sCmn.speechActivityQ8) * (1.0 / 256.0))
		b := float32(1.0 - sa)
		inner := float32(0.5 + float32(0.5*psEncCtrl.inputQuality))
		t := float32(bgSNRDecrdB * psEncCtrl.codingQuality)
		t = float32(t * inner)
		t = float32(t * b)
		t = float32(t * b)
		snrAdjDB = float32(snrAdjDB - t)
	}

	if int(sCmn.indices.SignalType) == typeVoiced {
		// Reduce gains for periodic signals
		t := float32(harmSNRIncrdB * psEnc.ltpCorr)
		snrAdjDB = float32(snrAdjDB + t)
	} else {
		// For unvoiced signals and low-quality input, adjust the quality slower
		// than SNR_dB setting
		t := float32(float32(-0.4*float32(sCmn.snrDBQ7)) * (1.0 / 128.0))
		t = float32(t + 6.0)
		t = float32(t * float32(1.0-psEncCtrl.inputQuality))
		snrAdjDB = float32(snrAdjDB + t)
	}

	// SPARSENESS PROCESSING
	// Set quantizer offset
	if int(sCmn.indices.SignalType) == typeVoiced {
		// Initially set to 0; may be overruled in process_gains(..)
		sCmn.indices.QuantOffsetType = 0
	} else {
		// Sparseness measure, based on relative fluctuations of energy per 2 ms
		nSamples := 2 * sCmn.fsKHz
		energyVariation := float32(0.0)
		logEnergyPrev := float32(0.0)
		pitchResPtr := sCmn.ltpMemLength
		nSegs := (subFrameLengthMs * sCmn.nbSubfr) / 2
		for k := 0; k < nSegs; k++ {
			e := float32(energyFLP(pitchRes[pitchResPtr:], nSamples))
			nrg := float32(float32(nSamples) + e)
			logEnergy := silkLog2(float64(nrg))
			if k > 0 {
				d := float32(logEnergy - logEnergyPrev)
				energyVariation = float32(energyVariation + absFloat32(d))
			}
			logEnergyPrev = logEnergy
			pitchResPtr += nSamples
		}

		// Set quantization offset depending on sparseness measure
		thr := float32(energyVariationThreshQntOff * float32(nSegs-1))
		if energyVariation > thr {
			sCmn.indices.QuantOffsetType = 0
		} else {
			sCmn.indices.QuantOffsetType = 1
		}
	}

	// Control bandwidth expansion
	// More BWE for signals with high prediction gain
	strength := float32(findPitchWhiteNoiseFraction * psEncCtrl.predGain)
	bwExp := float32(bandwidthExpansion / float32(1.0+float32(strength*strength)))

	// Slightly more warping in analysis will move quantization noise up in
	// frequency, where it's better masked
	warping := float32(float32(float32(sCmn.warpingQ16)/65536.0) + float32(0.01*psEncCtrl.codingQuality))

	// Compute noise shaping AR coefs and gains
	for k := 0; k < sCmn.nbSubfr; k++ {
		// Apply window: sine slope followed by flat part followed by cosine slope
		flatPart := sCmn.fsKHz * 3
		slopePart := (sCmn.shapeWinLength - flatPart) / 2

		applySineWindowFLP(xWindowed[:], psEnc.xBuf[xPtr:], 1, slopePart)
		shift := slopePart
		copy(xWindowed[shift:shift+flatPart], psEnc.xBuf[xPtr+shift:xPtr+shift+flatPart])
		shift += flatPart
		applySineWindowFLP(xWindowed[shift:], psEnc.xBuf[xPtr+shift:], 2, slopePart)

		// Update pointer: next LPC analysis block
		xPtr += sCmn.subfrLength

		if sCmn.warpingQ16 > 0 {
			// Calculate warped auto correlation
			warpedAutocorrelationFLP(autoCorr[:], xWindowed[:], warping, sCmn.shapeWinLength,
				sCmn.shapingLPCOrder)
		} else {
			// Calculate regular auto correlation
			autocorrelationFLP(autoCorr[:], xWindowed[:], sCmn.shapeWinLength, sCmn.shapingLPCOrder+1)
		}

		// Add white noise, as a fraction of energy
		wn := float32(autoCorr[0] * shapeWhiteNoiseFraction)
		autoCorr[0] = float32(autoCorr[0] + float32(wn+1.0))

		// Convert correlations to prediction coefficients, and compute residual energy
		nrg := schurFLP(rc[:], autoCorr[:], sCmn.shapingLPCOrder)
		arRow := psEncCtrl.ar[k*maxShapeLPCOrder:]
		k2aFLP(arRow, rc[:], sCmn.shapingLPCOrder)
		psEncCtrl.gains[k] = float32(math.Sqrt(float64(nrg)))

		if sCmn.warpingQ16 > 0 {
			// Adjust gain for warping
			wg := warpedGain(arRow, warping, sCmn.shapingLPCOrder)
			psEncCtrl.gains[k] *= wg
		}

		// Bandwidth expansion for synthesis filter shaping
		bwexpanderFLP(arRow, sCmn.shapingLPCOrder, bwExp)

		if sCmn.warpingQ16 > 0 {
			// Convert to monic warped prediction coefficients and limit absolute values
			warpedTrue2monicCoefs(arRow, warping, 3.999, sCmn.shapingLPCOrder)
		} else {
			// Limit absolute values
			limitCoefs(arRow, 3.999, sCmn.shapingLPCOrder)
		}
	}

	// Gain tweaking
	// Increase gains during low speech activity
	gm := float32(-0.16 * snrAdjDB)
	gainMult := float32(math.Pow(2.0, float64(gm)))
	ga := float32(0.16 * float32(minQGainDB))
	gainAdd := float32(math.Pow(2.0, float64(ga)))
	for k := 0; k < sCmn.nbSubfr; k++ {
		psEncCtrl.gains[k] *= gainMult
		psEncCtrl.gains[k] += gainAdd
	}

	// Control low-frequency shaping and noise tilt
	// Less low frequency shaping for noisy inputs
	band0 := float32(float32(sCmn.inputQualityBandsQ15[0]) * (1.0 / 32768.0))
	inner := float32(band0 - 1.0)
	inner = float32(lowQualityLowFreqShapingDecr * inner)
	strength = float32(lowFreqShaping * float32(1.0+inner))
	sa := float32(float32(sCmn.speechActivityQ8) * (1.0 / 256.0))
	strength = float32(strength * sa)

	var tilt float32
	if int(sCmn.indices.SignalType) == typeVoiced {
		// Reduce low frequencies quantization noise for periodic signals,
		// depending on pitch lag
		for k := 0; k < sCmn.nbSubfr; k++ {
			b := float32(float32(0.2/float32(sCmn.fsKHz)) + float32(3.0/float32(psEncCtrl.pitchL[k])))
			psEncCtrl.lfMAShp[k] = float32(-1.0 + b)
			bs := float32(b * strength)
			psEncCtrl.lfARShp[k] = float32(1.0 - b - bs)
		}
		t := float32(float32(1-float32(hpNoiseCoef)) * harmHPNoiseCoef)
		t = float32(t * float32(sCmn.speechActivityQ8))
		t = float32(t * (1.0 / 256.0))
		tilt = float32(-hpNoiseCoef - t)
	} else {
		b := float32(1.3 / float32(sCmn.fsKHz))
		psEncCtrl.lfMAShp[0] = float32(-1.0 + b)
		t := float32(b * strength)
		t = float32(t * 0.6)
		psEncCtrl.lfARShp[0] = float32(1.0 - b - t)
		for k := 1; k < sCmn.nbSubfr; k++ {
			psEncCtrl.lfMAShp[k] = psEncCtrl.lfMAShp[0]
			psEncCtrl.lfARShp[k] = psEncCtrl.lfARShp[0]
		}
		tilt = -hpNoiseCoef
	}

	// HARMONIC SHAPING CONTROL
	var harmShapeGain float32
	if useHarmShaping != 0 && int(sCmn.indices.SignalType) == typeVoiced {
		// Harmonic noise shaping
		harmShapeGain = harmonicShaping

		// More harmonic noise shaping for high bitrates or noisy input
		inner := float32(float32(1.0-psEncCtrl.codingQuality) * psEncCtrl.inputQuality)
		inner = float32(1.0 - inner)
		add := float32(highRateOrLowQualityHarm * inner)
		harmShapeGain = float32(harmShapeGain + add)

		// Less harmonic noise shaping for less periodic signals
		sq := float32(math.Sqrt(float64(psEnc.ltpCorr)))
		harmShapeGain = float32(harmShapeGain * sq)
	} else {
		harmShapeGain = 0.0
	}

	// Smooth over subframes
	for k := 0; k < sCmn.nbSubfr; k++ {
		d := float32(harmShapeGain - psShapeSt.harmShapeGainSmth)
		t := float32(subfrSmthCoef * d)
		psShapeSt.harmShapeGainSmth = float32(psShapeSt.harmShapeGainSmth + t)
		psEncCtrl.harmShapeGain[k] = psShapeSt.harmShapeGainSmth
		d = float32(tilt - psShapeSt.tiltSmth)
		t = float32(subfrSmthCoef * d)
		psShapeSt.tiltSmth = float32(psShapeSt.tiltSmth + t)
		psEncCtrl.tilt[k] = psShapeSt.tiltSmth
	}
}

// asFloat converts an opus_int to silk_float.
func asFloat(v int) float32 { return float32(v) }

// ---------------------------------------------------------------------------
// silk/float/wrappers_FLP.c: silk_NSQ_wrapper_FLP
// ---------------------------------------------------------------------------

// nsqWrapperFLP mirrors silk_NSQ_wrapper_FLP: convert the float controls to
// the fixed-point NSQ interface and run the quantizer.
func nsqWrapperFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP, psIndices *SideInfoIndices,
	psNSQ *nsqState, pulses []int8, x []float32) {

	sCmn := &psEnc.sCmn

	var x16 [maxFrameLength]int16
	var gainsQ16 [maxNbSubfr]int32
	var predCoefQ12 [2][maxLPCOrder]int16
	var ltpCoefQ14 [ltpOrder * maxNbSubfr]int16
	var ltpScaleQ14 int
	var arQ13 [maxNbSubfr * maxShapeLPCOrder]int16
	var lfShpQ14 [maxNbSubfr]int32
	var lambdaQ10 int
	var tiltQ14 [maxNbSubfr]int
	var harmShapeGainQ14 [maxNbSubfr]int

	// Convert control struct to fix control struct
	// Noise shape parameters
	for i := 0; i < sCmn.nbSubfr; i++ {
		for j := 0; j < sCmn.shapingLPCOrder; j++ {
			arQ13[i*maxShapeLPCOrder+j] = int16(silkFloat2Int(
				float32(psEncCtrl.ar[i*maxShapeLPCOrder+j] * 8192.0)))
		}
	}

	for i := 0; i < sCmn.nbSubfr; i++ {
		hi := silkFloat2Int(float32(psEncCtrl.lfARShp[i] * 16384.0))
		lo := silkFloat2Int(float32(psEncCtrl.lfMAShp[i] * 16384.0))
		lfShpQ14[i] = lshift32(hi, 16) | int32(uint16(lo))
		tiltQ14[i] = int(silkFloat2Int(float32(psEncCtrl.tilt[i] * 16384.0)))
		harmShapeGainQ14[i] = int(silkFloat2Int(float32(psEncCtrl.harmShapeGain[i] * 16384.0)))
	}
	lambdaQ10 = int(silkFloat2Int(float32(psEncCtrl.lambda * 1024.0)))

	// prediction and coding parameters
	for i := 0; i < sCmn.nbSubfr*ltpOrder; i++ {
		ltpCoefQ14[i] = int16(silkFloat2Int(float32(psEncCtrl.ltpCoef[i] * 16384.0)))
	}

	for j := 0; j < 2; j++ {
		for i := 0; i < sCmn.predictLPCOrder; i++ {
			predCoefQ12[j][i] = int16(silkFloat2Int(float32(psEncCtrl.predCoef[j][i] * 4096.0)))
		}
	}

	for i := 0; i < sCmn.nbSubfr; i++ {
		gainsQ16[i] = silkFloat2Int(float32(psEncCtrl.gains[i] * 65536.0))
		if gainsQ16[i] <= 0 {
			panic("silk: nsqWrapperFLP: non-positive gain")
		}
	}

	if int(psIndices.SignalType) == typeVoiced {
		ltpScaleQ14 = int(ltpScalesTableQ14[psIndices.LTPScaleIndex])
	} else {
		ltpScaleQ14 = 0
	}

	// Convert input to fix
	for i := 0; i < sCmn.frameLength; i++ {
		x16[i] = int16(silkFloat2Int(x[i]))
	}

	// prefCoefQ12 is passed as a flat 2 * MAX_LPC_ORDER array (C passes
	// PredCoef_Q12[0]).
	predFlat := make([]int16, 2*maxLPCOrder)
	copy(predFlat, predCoefQ12[0][:])
	copy(predFlat[maxLPCOrder:], predCoefQ12[1][:])

	// Call NSQ
	if sCmn.nStatesDelayedDecision > 1 || sCmn.warpingQ16 > 0 {
		nsqDelDec(sCmn, psNSQ, psIndices, x16[:], pulses, predFlat, ltpCoefQ14[:], arQ13[:],
			harmShapeGainQ14[:], tiltQ14[:], lfShpQ14[:], gainsQ16[:], psEncCtrl.pitchL[:],
			lambdaQ10, ltpScaleQ14)
	} else {
		nsq(sCmn, psNSQ, psIndices, x16[:], pulses, predFlat, ltpCoefQ14[:], arQ13[:],
			harmShapeGainQ14[:], tiltQ14[:], lfShpQ14[:], gainsQ16[:], psEncCtrl.pitchL[:],
			lambdaQ10, ltpScaleQ14)
	}
}

// ---------------------------------------------------------------------------
// silk/float/encode_frame_FLP.c
// ---------------------------------------------------------------------------

// encodeDoVADFLP mirrors silk_encode_do_VAD_FLP (also the DTX decision).
func encodeDoVADFLP(psEnc *encoderStateFLP, activity int) {
	sCmn := &psEnc.sCmn
	activityThreshold := int(silkFixConst(float64(speechActivityDTXThres), 8))

	// Voice Activity Detection
	vadGetSAQ8(sCmn, sCmn.inputBuf[1:])
	// If Opus VAD is inactive and Silk VAD is active: lower Silk VAD to just under the threshold
	if activity == vadNoActivity && sCmn.speechActivityQ8 >= activityThreshold {
		sCmn.speechActivityQ8 = activityThreshold - 1
	}

	// Convert speech activity into VAD and DTX flags
	if sCmn.speechActivityQ8 < activityThreshold {
		sCmn.indices.SignalType = typeNoVoiceActivity
		sCmn.noSpeechCounter++
		if sCmn.noSpeechCounter <= nbSpeechFramesBeforeDTX {
			sCmn.inDTX = 0
		} else if sCmn.noSpeechCounter > maxConsecutiveDTX+nbSpeechFramesBeforeDTX {
			sCmn.noSpeechCounter = nbSpeechFramesBeforeDTX
			sCmn.inDTX = 0
		}
		sCmn.vadFlags[sCmn.nFramesEncoded] = 0
	} else {
		sCmn.noSpeechCounter = 0
		sCmn.inDTX = 0
		sCmn.indices.SignalType = typeUnvoiced
		sCmn.vadFlags[sCmn.nFramesEncoded] = 1
	}
}

// encodeFrameFLP mirrors silk_encode_frame_FLP (silk_encode_frame_Fxx in the
// float build).
func encodeFrameFLP(psEnc *encoderStateFLP, pnBytesOut *int32, psRangeEnc *celt.RangeEncoder,
	condCoding int, maxBits int, useCBR int) int {

	var sEncCtrl encoderControlFLP
	var resPitch [2*maxFrameLength + laPitchMax]float32
	var sRangeEncCopy, sRangeEncCopy2 celt.RangeEncoder
	var sNSQCopy [2]nsqState

	sCmn := &psEnc.sCmn
	ret := 0

	iter, maxIter := 0, 0
	foundUpper, foundLower := 0, 0
	var seedCopy int32
	var nBits int
	nBitsLower, nBitsUpper := 0, 0
	var gainMultLower, gainMultUpper int32
	var gainsIDCur, gainsIDLower, gainsIDUpper int32
	gainMultQ8 := int16(0)
	var ecPrevLagIndexCopy int16
	ecPrevSignalTypeCopy := 0
	lastGainIndexCopy2 := int8(0)
	var pGainsQ16 [maxNbSubfr]int32
	var gainLock [maxNbSubfr]int
	var bestGainMult [maxNbSubfr]int16
	var bestSum [maxNbSubfr]int

	// For CBR, 5 bits below budget is close enough. For VBR, allow up to 25%
	// below the cap if we initially busted the budget.
	bitsMargin := 5
	if useCBR == 0 {
		bitsMargin = maxBits / 4
	}

	sCmn.indices.Seed = int8(sCmn.frameCounter & 3)
	sCmn.frameCounter++

	// Set up input pointers, and insert frame in input buffer
	xFrame := sCmn.ltpMemLength // x_frame = x_buf + ltp_mem_length

	// Ensure smooth bandwidth transitions
	lpVariableCutoff(&sCmn.sLP, sCmn.inputBuf[1:], sCmn.frameLength)

	// Copy new frame to front of input buffer
	short2floatArray(psEnc.xBuf[xFrame+laShapeMs*sCmn.fsKHz:], sCmn.inputBuf[1:], sCmn.frameLength)

	// Add tiny signal to avoid high CPU load from denormalized floating point numbers
	for i := 0; i < 8; i++ {
		idx := xFrame + laShapeMs*sCmn.fsKHz + i*(sCmn.frameLength>>3)
		psEnc.xBuf[idx] += float32(1-(i&2)) * 1e-6
	}

	if sCmn.prefillFlag == 0 {
		// Find pitch lags, initial LPC analysis
		findPitchLagsFLP(psEnc, &sEncCtrl, resPitch[:])

		// Noise shape analysis
		noiseShapeAnalysisFLP(psEnc, &sEncCtrl, resPitch[:])

		// Find linear prediction coefficients (LPC + LTP)
		findPredCoefsFLP(psEnc, &sEncCtrl, resPitch[:], condCoding)

		// Process gains
		processGainsFLP(psEnc, &sEncCtrl, condCoding)

		// Low Bitrate Redundant Encoding
		lbrrEncodeFLP(psEnc, &sEncCtrl, psEnc.xBuf[xFrame:], condCoding)

		// Loop over quantizer and entroy coding to control bitrate
		maxIter = 6
		gainMultQ8 = int16(silkFixConst(1.0, 8))
		foundLower = 0
		foundUpper = 0
		gainsIDCur = gainsID(sCmn.indices.GainsIndices[:], sCmn.nbSubfr)
		gainsIDLower = -1
		gainsIDUpper = -1
		// Copy part of the input state
		sRangeEncCopy = *psRangeEnc
		sNSQCopy[0] = sCmn.sNSQ
		seedCopy = int32(sCmn.indices.Seed)
		ecPrevLagIndexCopy = sCmn.ecPrevLagIndex
		ecPrevSignalTypeCopy = sCmn.ecPrevSignalType
		ecBufCopy := make([]uint8, 1275)
		for iter = 0; ; iter++ {
			if gainsIDCur == gainsIDLower {
				nBits = nBitsLower
			} else if gainsIDCur == gainsIDUpper {
				nBits = nBitsUpper
			} else {
				// Restore part of the input state
				if iter > 0 {
					*psRangeEnc = sRangeEncCopy
					sCmn.sNSQ = sNSQCopy[0]
					sCmn.indices.Seed = int8(seedCopy)
					sCmn.ecPrevLagIndex = ecPrevLagIndexCopy
					sCmn.ecPrevSignalType = ecPrevSignalTypeCopy
				}

				// Noise shaping quantization
				nsqWrapperFLP(psEnc, &sEncCtrl, &sCmn.indices, &sCmn.sNSQ, sCmn.pulses[:],
					psEnc.xBuf[xFrame:])

				if iter == maxIter && foundLower == 0 {
					sRangeEncCopy2 = *psRangeEnc
				}

				// Encode Parameters
				encodeIndices(sCmn, psRangeEnc, sCmn.nFramesEncoded, 0, condCoding)

				// Encode Excitation Signal
				encodePulses(psRangeEnc, int(sCmn.indices.SignalType),
					int(sCmn.indices.QuantOffsetType), sCmn.pulses[:], sCmn.frameLength)

				nBits = psRangeEnc.Tell()

				// If we still bust after the last iteration, do some damage control.
				if iter == maxIter && foundLower == 0 && nBits > maxBits {
					*psRangeEnc = sRangeEncCopy2

					// Keep gains the same as the last frame.
					psEnc.sShape.lastGainIndex = sEncCtrl.lastGainIndexPrev
					for i := 0; i < sCmn.nbSubfr; i++ {
						sCmn.indices.GainsIndices[i] = 4
					}
					if condCoding != codeConditionally {
						sCmn.indices.GainsIndices[0] = sEncCtrl.lastGainIndexPrev
					}
					sCmn.ecPrevLagIndex = ecPrevLagIndexCopy
					sCmn.ecPrevSignalType = ecPrevSignalTypeCopy
					// Clear all pulses.
					for i := 0; i < sCmn.frameLength; i++ {
						sCmn.pulses[i] = 0
					}

					encodeIndices(sCmn, psRangeEnc, sCmn.nFramesEncoded, 0, condCoding)

					encodePulses(psRangeEnc, int(sCmn.indices.SignalType),
						int(sCmn.indices.QuantOffsetType), sCmn.pulses[:], sCmn.frameLength)

					nBits = psRangeEnc.Tell()
				}

				if useCBR == 0 && iter == 0 && nBits <= maxBits {
					break
				}
			}

			if iter == maxIter {
				if foundLower != 0 && (gainsIDCur == gainsIDLower || nBits > maxBits) {
					// Restore output state from earlier iteration that did meet the bitrate budget
					*psRangeEnc = sRangeEncCopy2
					offs := int(sRangeEncCopy2.RangeBytes())
					if offs > 1275 {
						panic("silk: encodeFrameFLP: range coder offset out of range")
					}
					copy(psRangeEnc.EncBuf()[:offs], ecBufCopy[:offs])
					sCmn.sNSQ = sNSQCopy[1]
					psEnc.sShape.lastGainIndex = lastGainIndexCopy2
				}
				break
			}

			if nBits > maxBits {
				if foundLower == 0 && iter >= 2 {
					// Adjust the quantizer's rate/distortion tradeoff and discard
					// previous "upper" results
					sEncCtrl.lambda = maxFloat32(float32(sEncCtrl.lambda*1.5), 1.5)
					// Reducing dithering can help us hit the target.
					sCmn.indices.QuantOffsetType = 0
					foundUpper = 0
					gainsIDUpper = -1
				} else {
					foundUpper = 1
					nBitsUpper = nBits
					gainMultUpper = int32(gainMultQ8)
					gainsIDUpper = gainsIDCur
				}
			} else if nBits < maxBits-bitsMargin {
				foundLower = 1
				nBitsLower = nBits
				gainMultLower = int32(gainMultQ8)
				if gainsIDCur != gainsIDLower {
					gainsIDLower = gainsIDCur
					// Copy part of the output state
					sRangeEncCopy2 = *psRangeEnc
					offs := int(psRangeEnc.RangeBytes())
					if offs > 1275 {
						panic("silk: encodeFrameFLP: range coder offset out of range")
					}
					copy(ecBufCopy[:offs], psRangeEnc.EncBuf()[:offs])
					sNSQCopy[1] = sCmn.sNSQ
					lastGainIndexCopy2 = psEnc.sShape.lastGainIndex
				}
			} else {
				// Close enough
				break
			}

			if foundLower == 0 && nBits > maxBits {
				for i := 0; i < sCmn.nbSubfr; i++ {
					sum := 0
					for j := i * sCmn.subfrLength; j < (i+1)*sCmn.subfrLength; j++ {
						v := int(sCmn.pulses[j])
						if v < 0 {
							v = -v
						}
						sum += v
					}
					if iter == 0 || (sum < bestSum[i] && gainLock[i] == 0) {
						bestSum[i] = sum
						bestGainMult[i] = gainMultQ8
					} else {
						gainLock[i] = 1
					}
				}
			}
			if foundLower&foundUpper == 0 {
				// Adjust gain according to high-rate rate/distortion curve
				if nBits > maxBits {
					gainMultQ8 = int16(min32(1024, int32(gainMultQ8)*3/2))
				} else {
					gainMultQ8 = int16(max32(64, int32(gainMultQ8)*4/5))
				}
			} else {
				// Adjust gain by interpolating
				prod := int32(gainMultUpper-gainMultLower) * int32(maxBits-nBitsLower)
				gainMultQ8 = int16(gainMultLower + prod/int32(nBitsUpper-nBitsLower))
				// New gain multiplier must be between 25% and 75% of old range
				// (note that gainMult_upper < gainMult_lower)
				hi := gainMultLower + (gainMultUpper-gainMultLower)>>2
				if int32(gainMultQ8) > hi {
					gainMultQ8 = int16(hi)
				} else if lo := gainMultUpper - (gainMultUpper-gainMultLower)>>2; int32(gainMultQ8) < lo {
					gainMultQ8 = int16(lo)
				}
			}

			for i := 0; i < sCmn.nbSubfr; i++ {
				var tmp int16
				if gainLock[i] != 0 {
					tmp = bestGainMult[i]
				} else {
					tmp = gainMultQ8
				}
				pGainsQ16[i] = lshiftSat32(smulwb(sEncCtrl.gainsUnqQ16[i], int32(tmp)), 8)
			}

			// Quantize gains
			psEnc.sShape.lastGainIndex = sEncCtrl.lastGainIndexPrev
			conditional := 0
			if condCoding == codeConditionally {
				conditional = 1
			}
			gainsQuant(sCmn.indices.GainsIndices[:], pGainsQ16[:], &psEnc.sShape.lastGainIndex,
				conditional, sCmn.nbSubfr)

			// Unique identifier of gains vector
			gainsIDCur = gainsID(sCmn.indices.GainsIndices[:], sCmn.nbSubfr)

			// Overwrite unquantized gains with quantized gains and convert back to Q0 from Q16
			for i := 0; i < sCmn.nbSubfr; i++ {
				sEncCtrl.gains[i] = float32(float32(pGainsQ16[i]) / 65536.0)
			}
		}
	}

	// Update input buffer
	mvLen := sCmn.ltpMemLength + laShapeMs*sCmn.fsKHz
	copy(psEnc.xBuf[:mvLen], psEnc.xBuf[sCmn.frameLength:sCmn.frameLength+mvLen])

	// Exit without entropy coding
	if sCmn.prefillFlag != 0 {
		// No payload
		*pnBytesOut = 0
		return ret
	}

	// Parameters needed for next frame
	sCmn.prevLag = sEncCtrl.pitchL[sCmn.nbSubfr-1]
	sCmn.prevSignalType = sCmn.indices.SignalType

	// Finalize payload
	sCmn.firstFrameAfterReset = 0
	// Payload size
	*pnBytesOut = int32((psRangeEnc.Tell() + 7) >> 3)

	_ = iter
	return ret
}

// lbrrEncodeFLP mirrors the file-local silk_LBRR_encode_FLP: low bitrate
// redundancy encoding. Reuse all parameters but encode with lower bitrate.
func lbrrEncodeFLP(psEnc *encoderStateFLP, psEncCtrl *encoderControlFLP, xfw []float32, condCoding int) {
	sCmn := &psEnc.sCmn
	var gainsQ16 [maxNbSubfr]int32
	var tempGains [maxNbSubfr]float32

	psIndicesLBRR := &sCmn.indicesLBRR[sCmn.nFramesEncoded]

	// Control use of inband LBRR
	if sCmn.lbrrEnabled != 0 && sCmn.speechActivityQ8 > int(silkFixConst(float64(lbrrSpeechActivityThres), 8)) {
		var sNSQLBRR nsqState

		sCmn.lbrrFlags[sCmn.nFramesEncoded] = 1

		// Copy noise shaping quantizer state and quantization indices from
		// regular encoding
		sNSQLBRR = sCmn.sNSQ
		*psIndicesLBRR = sCmn.indices

		// Save original gains
		copy(tempGains[:sCmn.nbSubfr], psEncCtrl.gains[:sCmn.nbSubfr])

		if sCmn.nFramesEncoded == 0 || sCmn.lbrrFlags[sCmn.nFramesEncoded-1] == 0 {
			// First frame in packet or previous frame not LBRR coded
			sCmn.lbrrPrevLastGainIndex = psEnc.sShape.lastGainIndex

			// Increase Gains to get target LBRR rate
			psIndicesLBRR.GainsIndices[0] += int8(sCmn.lbrrGainIncreases)
			if int(psIndicesLBRR.GainsIndices[0]) > nLevelsQGain-1 {
				psIndicesLBRR.GainsIndices[0] = int8(nLevelsQGain - 1)
			}
		}

		// Decode to get gains in sync with decoder
		conditional := 0
		if condCoding == codeConditionally {
			conditional = 1
		}
		gainsDequant(gainsQ16[:], psIndicesLBRR.GainsIndices[:], &sCmn.lbrrPrevLastGainIndex,
			conditional, sCmn.nbSubfr)

		// Overwrite unquantized gains with quantized gains and convert back to Q0 from Q16
		for k := 0; k < sCmn.nbSubfr; k++ {
			psEncCtrl.gains[k] = float32(float32(gainsQ16[k]) * (1.0 / 65536.0))
		}

		// Noise shaping quantization
		nsqWrapperFLP(psEnc, psEncCtrl, psIndicesLBRR, &sNSQLBRR,
			sCmn.pulsesLBRR[sCmn.nFramesEncoded][:], xfw)

		// Restore original gains
		copy(psEncCtrl.gains[:sCmn.nbSubfr], tempGains[:sCmn.nbSubfr])
	}
}
