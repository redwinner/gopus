// Port of src/analysis.c in the float build (tonality analysis). The module
// runs the CELT FFT over a 30 ms window every 2.5 ms, derives per-band
// tonality/noisiness and loudness statistics, and feeds a small neural network
// (src/mlp.c, see mlp.go) that decides how likely the frame is music. The
// top-level encoder uses the result for the mode, bandwidth and leak-boost
// decisions.
//
// The reference library is built with -ffp-contract=off, so every product that
// the C compiler would not fuse is wrapped in mulF32Celt; otherwise Go's
// arm64 backend folds the multiply-add into an FMA and the last bits drift.

package opus

import (
	"math"

	"github.com/redwinner/gopus/internal/celt"
)

const (
	// analysisBufSize mirrors ANALYSIS_BUF_SIZE (30 ms at 24 kHz).
	analysisBufSize = 720
	// analysisCountMax mirrors ANALYSIS_COUNT_MAX.
	analysisCountMax = 10000
	// leakBands mirrors LEAK_BANDS (celt/celt.h).
	leakBands = 19
	// nbTonalSkipBands mirrors NB_TONAL_SKIP_BANDS.
	nbTonalSkipBands = 9
)

const (
	leakageOffset float32 = 2.5
	leakageSlope  float32 = 2
)

// analysisPi4 mirrors `const float pi4 = (float)(M_PI*M_PI*M_PI*M_PI)`.
// The C expression multiplies in double (left-associatively, rounding after
// every step) before the cast, so it is evaluated the same way here instead of
// with compile-time exact arithmetic.
var analysisPi4 = func() float32 {
	p := float64(math.Pi)
	t := p * p
	t = t * p
	t = t * p
	return float32(t)
}()

// analysisAngleScale mirrors `(float)(.5f/M_PI)`.
var analysisAngleScale = float32(0.5 / float64(math.Pi))

// halfLog2E mirrors `.5f*1.442695f`.
const halfLog2E float32 = 0.5 * 1.442695

// analysisInfo mirrors AnalysisInfo (celt/celt.h).
type analysisInfo struct {
	valid               int
	tonality            float32
	tonalitySlope       float32
	noisiness           float32
	activity            float32
	musicProb           float32
	musicProbMin        float32
	musicProbMax        float32
	bandwidth           int
	activityProbability float32
	maxPitchRatio       float32
	leakBoost           [leakBands]uint8
}

// tonalityAnalysisState mirrors TonalityAnalysisState (src/analysis.h).
type tonalityAnalysisState struct {
	arch        int
	application int
	Fs          int32

	angle            [240]float32
	dAngle           [240]float32
	d2Angle          [240]float32
	inmem            [analysisBufSize]float32
	memFill          int
	prevBandTonality [nbTBands]float32
	prevTonality     float32
	prevBandwidth    int
	E                [nbFrames][nbTBands]float32
	logE             [nbFrames][nbTBands]float32
	lowE             [nbTBands]float32
	highE            [nbTBands]float32
	meanE            [nbTBands + 1]float32
	mem              [32]float32
	cmean            [8]float32
	std              [9]float32
	Etracker         float32
	lowECount        float32
	eCount           int
	count            int
	analysisOffset   int
	writePos         int
	readPos          int
	readSubframe     int
	hpEnerAccum      float32
	initialized      int
	rnnState         [maxNeurons]float32
	downmixState     [3]float32
	info             [detectSize]analysisInfo
}

// tonalityAnalysisInit mirrors tonality_analysis_init.
func tonalityAnalysisInit(tonal *tonalityAnalysisState, Fs int32) {
	// opus_select_arch() has no effect on the scalar Go implementation.
	tonal.arch = 0
	tonal.Fs = Fs
	tonalityAnalysisReset(tonal)
}

// tonalityAnalysisReset mirrors tonality_analysis_reset: everything from the
// TONALITY_ANALYSIS_RESET_START marker (angle) to the end of the struct is
// cleared, while arch/application/Fs survive.
func tonalityAnalysisReset(tonal *tonalityAnalysisState) {
	arch, application, Fs := tonal.arch, tonal.application, tonal.Fs
	*tonal = tonalityAnalysisState{arch: arch, application: application, Fs: Fs}
}

// downmixFunc mirrors downmix_func: it writes subframe samples of the
// interleaved input starting at sample offset into y.
type downmixFunc func(x, y []float32, subframe, offset, c1, c2, C int)

// downmixRes mirrors downmix_float / downmix_int / downmix_int24 for the Go
// encoder, whose input is always the normalised opus_res buffer. Scaling by
// 2^15 is exact, so res*32768 reproduces the original 16-bit sample exactly
// and res*32768 the 24-bit sample divided by 256, matching INT16TOSIG /
// INT24TOSIG. floatAPI enables the float-input clamp and NaN handling of
// downmix_float.
func downmixRes(floatAPI bool) downmixFunc {
	return func(x, y []float32, subframe, offset, c1, c2, C int) {
		for j := 0; j < subframe; j++ {
			y[j] = x[(j+offset)*C+c1] * 32768
		}
		if c2 > -1 {
			for j := 0; j < subframe; j++ {
				y[j] += x[(j+offset)*C+c2] * 32768
			}
		} else if c2 == -2 {
			for c := 1; c < C; c++ {
				for j := 0; j < subframe; j++ {
					y[j] += x[(j+offset)*C+c] * 32768
				}
			}
		}
		if floatAPI {
			// Cap signal to +6 dBFS to avoid problems in the analysis.
			for j := 0; j < subframe; j++ {
				if y[j] < -65536 {
					y[j] = -65536
				}
				if y[j] > 65536 {
					y[j] = 65536
				}
				if y[j] != y[j] {
					y[j] = 0
				}
			}
		}
	}
}

// silkResamplerDown2Hp mirrors silk_resampler_down2_hp. s is the 3-element
// all-pass state, out receives len(in)/2 samples and the return value is the
// high-passed energy (SHR64 is an identity in the float build, so the energy
// is a plain float accumulation of the squared high-passed samples).
func silkResamplerDown2Hp(s *[3]float32, out, in []float32, inLen int) float32 {
	len2 := inLen / 2
	var hpEner float32
	for k := 0; k < len2; k++ {
		// All-pass section for the even input sample.
		in32 := in[2*k]
		y := in32 - s[0]
		x := mulF32Celt(0.6074371, y)
		out32 := s[0] + x
		s[0] = in32 + x
		out32Hp := out32

		// All-pass section for the odd input sample, added to the output of
		// the previous section.
		in32 = in[2*k+1]
		y = in32 - s[1]
		x = mulF32Celt(0.15063, y)
		out32 = out32 + s[1]
		out32 = out32 + x
		s[1] = in32 + x

		y = -in32 - s[2]
		x = mulF32Celt(0.15063, y)
		out32Hp = out32Hp + s[2]
		out32Hp = out32Hp + x
		s[2] = -in32 + x

		hpEner += mulF32Celt(out32Hp, out32Hp)
		out[k] = 0.5 * out32
	}
	return hpEner
}

// downmixAndResample mirrors downmix_and_resample. y must have room for at
// least the number of samples the resampler writes (subframe samples at
// 24 kHz). It returns the high-passed energy.
func downmixAndResample(downmix downmixFunc, x []float32, y []float32, S *[3]float32,
	subframe, offset, c1, c2, C, Fs int) float32 {
	var ret float32
	if subframe == 0 {
		return 0
	}
	if Fs == 48000 {
		subframe *= 2
		offset *= 2
	} else if Fs == 16000 {
		subframe = subframe * 2 / 3
		offset = offset * 2 / 3
	}
	tmp := make([]float32, subframe)

	downmix(x, tmp, subframe, offset, c1, c2, C)
	if (c2 == -2 && C == 2) || c2 > -1 {
		for j := 0; j < subframe; j++ {
			tmp[j] = 0.5 * tmp[j]
		}
	}
	if Fs == 48000 {
		ret = silkResamplerDown2Hp(S, y, tmp, subframe)
	} else if Fs == 24000 {
		copy(y[:subframe], tmp)
	} else if Fs == 16000 {
		tmp3x := make([]float32, 3*subframe)
		// Don't do this at home! This resampler is horrible and it's only
		// (barely) usable for the purpose of the analysis because we don't
		// care about all the aliasing between 8 kHz and 12 kHz.
		for j := 0; j < subframe; j++ {
			tmp3x[3*j] = tmp[j]
			tmp3x[3*j+1] = tmp[j]
			tmp3x[3*j+2] = tmp[j]
		}
		// The reference discards the high-passed energy here, so ret stays 0.
		silkResamplerDown2Hp(S, y, tmp3x, 3*subframe)
	}
	ret *= 1.0 / 32768 / 32768
	return ret
}

// fastAtan2f mirrors the static inline fast_atan2f (celt/mathops.h). The
// Horner-free polynomial products are wrapped so that no FMA contraction can
// change the last bit.
func fastAtan2f(y, x float32) float32 {
	const (
		cA = 0.43157974
		cB = 0.67848403
		cC = 0.08595542
		cE = float32(math.Pi / 2)
	)
	x2 := mulF32Celt(x, x)
	y2 := mulF32Celt(y, y)
	if x2+y2 < 1e-18 {
		return 0
	}
	if x2 < y2 {
		den := mulF32Celt(y2+mulF32Celt(cB, x2), y2+mulF32Celt(cC, x2))
		num := mulF32Celt(mulF32Celt(-x, y), y2+mulF32Celt(cA, x2))
		r := num/den + fnegIfNeg(cE, y)
		return r
	}
	den := mulF32Celt(x2+mulF32Celt(cB, y2), x2+mulF32Celt(cC, y2))
	num := mulF32Celt(mulF32Celt(x, y), x2+mulF32Celt(cA, y2))
	r := num/den + fnegIfNeg(cE, y) - fnegIfNeg(cE, mulF32Celt(x, y))
	return r
}

// fnegIfNeg returns -cE when v < 0 and cE otherwise, mirroring the
// `(v<0 ? -cE : cE)` terms of fast_atan2f.
func fnegIfNeg(cE, v float32) float32 {
	if v < 0 {
		return -cE
	}
	return cE
}

func fmax32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func fmin32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func fabsF32(x float32) float32 { return float32(math.Abs(float64(x))) }

// tonalityGetInfo mirrors tonality_get_info.
func tonalityGetInfo(tonal *tonalityAnalysisState, infoOut *analysisInfo, length int) {
	pos := tonal.readPos
	currLookahead := tonal.writePos - tonal.readPos
	if currLookahead < 0 {
		currLookahead += detectSize
	}

	tonal.readSubframe += length / (int(tonal.Fs) / 400)
	for tonal.readSubframe >= 8 {
		tonal.readSubframe -= 8
		tonal.readPos++
	}
	if tonal.readPos >= detectSize {
		tonal.readPos -= detectSize
	}

	// On long frames, look at the second analysis window rather than the first.
	if length > int(tonal.Fs)/50 && pos != tonal.writePos {
		pos++
		if pos == detectSize {
			pos = 0
		}
	}
	if pos == tonal.writePos {
		pos--
	}
	if pos < 0 {
		pos = detectSize - 1
	}
	pos0 := pos
	*infoOut = tonal.info[pos]
	if infoOut.valid == 0 {
		return
	}
	tonalityMax := infoOut.tonality
	tonalityAvg := infoOut.tonality
	tonalityCount := 1
	// Look at the neighbouring frames and pick largest bandwidth found (to be safe).
	bandwidthSpan := 6
	// If possible, look ahead for a tone to compensate for the delay in the tone detector.
	for i := 0; i < 3; i++ {
		pos++
		if pos == detectSize {
			pos = 0
		}
		if pos == tonal.writePos {
			break
		}
		tonalityMax = fmax32(tonalityMax, tonal.info[pos].tonality)
		tonalityAvg += tonal.info[pos].tonality
		tonalityCount++
		infoOut.bandwidth = imaxInt(infoOut.bandwidth, tonal.info[pos].bandwidth)
		bandwidthSpan--
	}
	pos = pos0
	// Look back in time to see if any has a wider bandwidth than the current frame.
	for i := 0; i < bandwidthSpan; i++ {
		pos--
		if pos < 0 {
			pos = detectSize - 1
		}
		if pos == tonal.writePos {
			break
		}
		infoOut.bandwidth = imaxInt(infoOut.bandwidth, tonal.info[pos].bandwidth)
	}
	infoOut.tonality = fmax32(tonalityAvg/float32(tonalityCount), tonalityMax-0.2)

	mpos := pos0
	vpos := pos0
	// If we have enough look-ahead, compensate for the ~5-frame delay in the
	// music prob and ~1 frame delay in the VAD prob.
	if currLookahead > 15 {
		mpos += 5
		if mpos >= detectSize {
			mpos -= detectSize
		}
		vpos++
		if vpos >= detectSize {
			vpos -= detectSize
		}
	}

	// The following calculations attempt to minimize a "badness function"
	// for the transition. When switching from speech to music, the badness
	// of switching at frame k is
	//   b_k = S*v_k + \sum_{i=0}^{k-1} v_i*(p_i - T)
	// where v_i is the activity probability (VAD) at frame i, p_i is the music
	// probability at frame i, T is the probability threshold for switching and
	// S is the penalty for switching during active audio rather than silence.
	// We compute the threshold for which the current frame is the optimal
	// switch point (music_prob_min used for speech->music, music_prob_max for
	// music->speech), and also consider the average music probability over the
	// window so that we do not switch when the threshold is higher than it.
	probMin := float32(1)
	probMax := float32(0)
	vadProb := tonal.info[vpos].activityProbability
	probCount := fmax32(0.1, vadProb)
	probAvg := fmax32(0.1, vadProb) * tonal.info[mpos].musicProb
	for {
		mpos++
		if mpos == detectSize {
			mpos = 0
		}
		if mpos == tonal.writePos {
			break
		}
		vpos++
		if vpos == detectSize {
			vpos = 0
		}
		if vpos == tonal.writePos {
			break
		}
		posVad := tonal.info[vpos].activityProbability
		probMin = fmin32((probAvg-mulF32Celt(transPenalty, vadProb-posVad))/probCount, probMin)
		probMax = fmax32((probAvg+mulF32Celt(transPenalty, vadProb-posVad))/probCount, probMax)
		probCount += fmax32(0.1, posVad)
		probAvg += mulF32Celt(fmax32(0.1, posVad), tonal.info[mpos].musicProb)
	}
	infoOut.musicProb = probAvg / probCount
	probMin = fmin32(probAvg/probCount, probMin)
	probMax = fmax32(probAvg/probCount, probMax)
	probMin = fmax32(probMin, 0)
	probMax = fmin32(probMax, 1)

	// If we don't have enough look-ahead, do our best to make a decent decision.
	if currLookahead < 10 {
		pmin := probMin
		pmax := probMax
		pos = pos0
		// Look for min/max in the past.
		n := tonal.count - 1
		if n > 15 {
			n = 15
		}
		for i := 0; i < n; i++ {
			pos--
			if pos < 0 {
				pos = detectSize - 1
			}
			pmin = fmin32(pmin, tonal.info[pos].musicProb)
			pmax = fmax32(pmax, tonal.info[pos].musicProb)
		}
		// Bias against switching on active audio.
		pmin = fmax32(0, pmin-mulF32Celt(0.1, vadProb))
		pmax = fmin32(1, pmax+mulF32Celt(0.1, vadProb))
		probMin += mulF32Celt(1-0.1*float32(currLookahead), pmin-probMin)
		probMax += mulF32Celt(1-0.1*float32(currLookahead), pmax-probMax)
	}
	infoOut.musicProbMin = probMin
	infoOut.musicProbMax = probMax
}

// analysisFeatureDebug, when non-nil, receives the MLP input vector. It exists
// so the golden test can pinpoint which feature diverged from the reference.
var analysisFeatureDebug func([]float32)

// tonalityAnalysis mirrors tonality_analysis.
func tonalityAnalysis(tonal *tonalityAnalysisState, x []float32, length, offset, c1, c2, C,
	lsbDepth int, downmix downmixFunc) {

	var (
		in  [480]celt.Cpx
		out [480]celt.Cpx
	)

	const (
		N  = 480
		N2 = 240
	)
	A := &tonal.angle
	dA := &tonal.dAngle
	d2A := &tonal.d2Angle

	var tonality [240]float32
	var noisiness [240]float32
	var bandTonality [nbTBands]float32
	var logE [nbTBands]float32
	var BFCC [8]float32
	var features [25]float32
	var frameTonality float32
	var maxFrameTonality float32
	var frameNoisiness float32
	var slope float32
	var frameStationarity float32
	var relativeE float32
	var frameProbs [2]float32
	var frameLoudness float32
	var bandwidthMask float32
	var isMasked [nbTBands + 1]bool
	bandwidth := 0
	var maxE float32
	var belowMaxPitch float32
	var aboveMaxPitch float32
	var tonality2 [240]float32
	var midE [8]float32
	var specVariability float32
	var bandLog2 [nbTBands + 1]float32
	var leakageFrom [nbTBands + 1]float32
	var leakageTo [nbTBands + 1]float32
	var layerOut [maxNeurons]float32

	if tonal.initialized == 0 {
		tonal.memFill = 240
		tonal.initialized = 1
	}
	alpha := 1 / float32(iminInt(10, 1+tonal.count))
	alphaE := 1 / float32(iminInt(25, 1+tonal.count))
	// Noise floor related decay for bandwidth detection: -2.2 dB/second
	alphaE2 := 1 / float32(iminInt(100, 1+tonal.count))
	if tonal.count <= 1 {
		alphaE2 = 1
	}

	if tonal.Fs == 48000 {
		// len and offset are now at 24 kHz.
		length /= 2
		offset /= 2
	} else if tonal.Fs == 16000 {
		length = 3 * length / 2
		offset = 3 * offset / 2
	}

	{
		n := iminInt(length, analysisBufSize-tonal.memFill)
		tonal.hpEnerAccum += downmixAndResample(downmix, x,
			tonal.inmem[tonal.memFill:], &tonal.downmixState,
			n, offset, c1, c2, C, int(tonal.Fs))
	}
	if tonal.memFill+length < analysisBufSize {
		tonal.memFill += length
		// Don't have enough to update the analysis.
		return
	}
	hpEner := tonal.hpEnerAccum
	info := &tonal.info[tonal.writePos]
	tonal.writePos++
	if tonal.writePos >= detectSize {
		tonal.writePos -= detectSize
	}

	isSilence := isDigitalSilence(tonal.inmem[:], analysisBufSize, 1, lsbDepth)

	for i := 0; i < N2; i++ {
		w := analysisWindow[i]
		in[i].R = w * tonal.inmem[i]
		in[i].I = w * tonal.inmem[N2+i]
		in[N-i-1].R = w * tonal.inmem[N-i-1]
		in[N-i-1].I = w * tonal.inmem[N+N2-i-1]
	}
	copy(tonal.inmem[:240], tonal.inmem[analysisBufSize-240:])
	remaining := length - (analysisBufSize - tonal.memFill)
	tonal.hpEnerAccum = downmixAndResample(downmix, x,
		tonal.inmem[240:], &tonal.downmixState, remaining,
		offset+analysisBufSize-tonal.memFill, c1, c2, C, int(tonal.Fs))
	tonal.memFill = 240 + remaining
	if isSilence {
		// On silence, copy the previous analysis.
		prevPos := tonal.writePos - 2
		if prevPos < 0 {
			prevPos += detectSize
		}
		*info = tonal.info[prevPos]
		return
	}
	celt.AnalysisFft(in[:], out[:])
	// If there's any NaN on the input, the entire output will be NaN, so we
	// only need to check one value.
	if out[0].R != out[0].R {
		info.valid = 0
		return
	}

	for i := 1; i < N2; i++ {
		X1r := out[i].R + out[N-i].R
		X1i := out[i].I - out[N-i].I
		X2r := out[i].I + out[N-i].I
		X2i := out[N-i].R - out[i].R

		angle := mulF32Celt(analysisAngleScale, fastAtan2f(X1i, X1r))
		dAngle := angle - A[i]
		d2Angle := dAngle - dA[i]

		angle2 := mulF32Celt(analysisAngleScale, fastAtan2f(X2i, X2r))
		dAngle2 := angle2 - angle
		d2Angle2 := dAngle2 - dAngle

		mod1 := d2Angle - float32(float2intNearest(d2Angle))
		noisiness[i] = fabsF32(mod1)
		mod1 = mulF32Celt(mod1, mod1)
		mod1 = mulF32Celt(mod1, mod1)

		mod2 := d2Angle2 - float32(float2intNearest(d2Angle2))
		noisiness[i] += fabsF32(mod2)
		mod2 = mulF32Celt(mod2, mod2)
		mod2 = mulF32Celt(mod2, mod2)

		avgMod := 0.25 * (d2A[i] + mod1 + 2*mod2)
		// This introduces an extra delay of 2 frames in the detection.
		tonality[i] = 1/(1+mulF32Celt(640*analysisPi4, avgMod)) - 0.015
		// No delay on this detection, but it's less reliable.
		tonality2[i] = 1/(1+mulF32Celt(640*analysisPi4, mod2)) - 0.015

		A[i] = angle2
		dA[i] = dAngle2
		d2A[i] = mod2
	}
	for i := 2; i < N2-1; i++ {
		tt := fmin32(tonality2[i], fmax32(tonality2[i-1], tonality2[i+1]))
		tonality[i] = 0.9 * fmax32(tonality[i], tt-0.1)
	}
	frameTonality = 0
	maxFrameTonality = 0
	info.activity = 0
	frameNoisiness = 0
	frameStationarity = 0
	if tonal.count == 0 {
		for b := 0; b < nbTBands; b++ {
			tonal.lowE[b] = 1e10
			tonal.highE[b] = -1e10
		}
	}
	relativeE = 0
	frameLoudness = 0

	// The energy of the very first band is special because of DC.
	{
		X1r := 2 * out[0].R
		X2r := 2 * out[0].I
		E := mulF32Celt(X1r, X1r) + mulF32Celt(X2r, X2r)
		for i := 1; i < 4; i++ {
			binE := mulF32Celt(out[i].R, out[i].R) + mulF32Celt(out[N-i].R, out[N-i].R) +
				mulF32Celt(out[i].I, out[i].I) + mulF32Celt(out[N-i].I, out[N-i].I)
			E += binE
		}
		E = scaleEner(E)
		bandLog2[0] = mulF32Celt(halfLog2E, float32(math.Log(float64(E+1e-10))))
	}
	for b := 0; b < nbTBands; b++ {
		var E, tE, nE float32
		for i := tbands[b]; i < tbands[b+1]; i++ {
			binE := mulF32Celt(out[i].R, out[i].R) + mulF32Celt(out[N-i].R, out[N-i].R) +
				mulF32Celt(out[i].I, out[i].I) + mulF32Celt(out[N-i].I, out[N-i].I)
			binE = scaleEner(binE)
			E += binE
			tE += mulF32Celt(binE, fmax32(0, tonality[i]))
			nE += mulF32Celt(binE*2, 0.5-noisiness[i])
		}
		// Check for extreme band energies that could cause NaNs later.
		if !(E < 1e9) || E != E {
			info.valid = 0
			return
		}

		tonal.E[tonal.eCount][b] = E
		frameNoisiness += nE / (1e-15 + E)

		frameLoudness += float32(math.Sqrt(float64(E + 1e-10)))
		logE[b] = float32(math.Log(float64(E + 1e-10)))
		bandLog2[b+1] = mulF32Celt(halfLog2E, logE[b])
		tonal.logE[tonal.eCount][b] = logE[b]
		if tonal.count == 0 {
			tonal.highE[b] = logE[b]
			tonal.lowE[b] = logE[b]
		}
		if tonal.highE[b] > tonal.lowE[b]+7.5 {
			if tonal.highE[b]-logE[b] > logE[b]-tonal.lowE[b] {
				tonal.highE[b] -= 0.01
			} else {
				tonal.lowE[b] += 0.01
			}
		}
		if logE[b] > tonal.highE[b] {
			tonal.highE[b] = logE[b]
			tonal.lowE[b] = fmax32(tonal.highE[b]-15, tonal.lowE[b])
		} else if logE[b] < tonal.lowE[b] {
			tonal.lowE[b] = logE[b]
			tonal.highE[b] = fmin32(tonal.lowE[b]+15, tonal.highE[b])
		}
		relativeE += (logE[b] - tonal.lowE[b]) / (1e-5 + (tonal.highE[b] - tonal.lowE[b]))

		var L1, L2 float32
		for i := 0; i < nbFrames; i++ {
			L1 += float32(math.Sqrt(float64(tonal.E[i][b])))
			L2 += tonal.E[i][b]
		}

		stationarity := fmin32(0.99, L1/float32(math.Sqrt(float64(1e-15)+float64(float32(nbFrames)*L2))))
		stationarity = mulF32Celt(stationarity, stationarity)
		stationarity = mulF32Celt(stationarity, stationarity)
		frameStationarity += stationarity
		bandTonality[b] = fmax32(tE/(1e-15+E), mulF32Celt(stationarity, tonal.prevBandTonality[b]))
		frameTonality += bandTonality[b]
		if b >= nbTBands-nbTonalSkipBands {
			frameTonality -= bandTonality[b-nbTBands+nbTonalSkipBands]
		}
		// 1.f+.03f*(b-NB_TBANDS) then multiplied by frame_tonality.
		toneWeight := 1 + mulF32Celt(0.03, float32(b-nbTBands))
		maxFrameTonality = fmax32(maxFrameTonality, mulF32Celt(toneWeight, frameTonality))
		slope += mulF32Celt(bandTonality[b], float32(b-8))
		tonal.prevBandTonality[b] = bandTonality[b]
	}

	leakageFrom[0] = bandLog2[0]
	leakageTo[0] = bandLog2[0] - leakageOffset
	for b := 1; b < nbTBands+1; b++ {
		leakSlope := leakageSlope * float32(tbands[b]-tbands[b-1]) / 4
		leakageFrom[b] = fmin32(leakageFrom[b-1]+leakSlope, bandLog2[b])
		leakageTo[b] = fmax32(leakageTo[b-1]-leakSlope, bandLog2[b]-leakageOffset)
	}
	for b := nbTBands - 2; b >= 0; b-- {
		leakSlope := leakageSlope * float32(tbands[b+1]-tbands[b]) / 4
		leakageFrom[b] = fmin32(leakageFrom[b+1]+leakSlope, leakageFrom[b])
		leakageTo[b] = fmax32(leakageTo[b+1]-leakSlope, leakageTo[b])
	}
	b := 0
	for ; b < nbTBands+1; b++ {
		// leakBoost[] is made up of two terms. The first, based on leakageTo[],
		// represents the boost needed to overcome the amount of analysis
		// leakage caused in a weaker band b by louder neighbouring bands. The
		// second, based on leakageFrom[], applies to a loud band b for which
		// the quantization noise causes synthesis leakage to the weaker
		// neighbouring bands.
		boost := fmax32(0, leakageTo[b]-bandLog2[b]) +
			fmax32(0, bandLog2[b]-(leakageFrom[b]+leakageOffset))
		info.leakBoost[b] = uint8(iminInt(255, int(math.Floor(0.5+float64(mulF32Celt(64, boost))))))
	}
	for ; b < leakBands; b++ {
		info.leakBoost[b] = 0
	}

	for i := 0; i < nbFrames; i++ {
		mindist := float32(1e15)
		for j := 0; j < nbFrames; j++ {
			var dist float32
			for k := 0; k < nbTBands; k++ {
				tmp := tonal.logE[i][k] - tonal.logE[j][k]
				dist += mulF32Celt(tmp, tmp)
			}
			if j != i {
				mindist = fmin32(mindist, dist)
			}
		}
		specVariability += mindist
	}
	specVariability = float32(math.Sqrt(float64(specVariability / nbFrames / nbTBands)))
	bandwidthMask = 0
	bandwidth = 0
	maxE = 0
	noiseFloor := 5.7e-4 / float32(int32(1)<<uint(imaxInt(0, lsbDepth-8)))
	noiseFloor = mulF32Celt(noiseFloor, noiseFloor)
	belowMaxPitch = 0
	aboveMaxPitch = 0
	for b = 0; b < nbTBands; b++ {
		var E float32
		// Keep a margin of 300 Hz for aliasing.
		bandStart := tbands[b]
		bandEnd := tbands[b+1]
		for i := bandStart; i < bandEnd; i++ {
			binE := mulF32Celt(out[i].R, out[i].R) + mulF32Celt(out[N-i].R, out[N-i].R) +
				mulF32Celt(out[i].I, out[i].I) + mulF32Celt(out[N-i].I, out[N-i].I)
			E += binE
		}
		E = scaleEner(E)
		maxE = fmax32(maxE, E)
		if bandStart < 64 {
			belowMaxPitch += E
		} else {
			aboveMaxPitch += E
		}
		tonal.meanE[b] = fmax32(mulF32Celt(1-alphaE2, tonal.meanE[b]), E)
		Em := fmax32(E, tonal.meanE[b])
		// Consider the band "active" only if all these conditions are met:
		//   1) less than 90 dB below the peak band (maximal masking possible
		//      considering both the ATH and the loudness-dependent slope of the
		//      spreading function)
		//   2) above the PCM quantization noise floor
		// We use b+1 because the first CELT band isn't included in tbands[].
		binCount := float32(bandEnd - bandStart)
		if mulF32Celt(E, 1e9) > maxE && (Em > 3*noiseFloor*binCount || E > noiseFloor*binCount) {
			bandwidth = b + 1
		}
		// Check if the band is masked (see below).
		maskedThresh := float32(0.05)
		if tonal.prevBandwidth >= b+1 {
			maskedThresh = 0.01
		}
		isMasked[b] = E < mulF32Celt(maskedThresh, bandwidthMask)
		// Use a simple follower with 13 dB/Bark slope for spreading function.
		bandwidthMask = fmax32(mulF32Celt(0.05, bandwidthMask), E)
	}
	// Special case for the last two bands, for which we don't have spectrum
	// but only the energy above 12 kHz. The difficulty here is that the
	// high-pass we use leaks some LF energy, so we need to increase the
	// threshold without accidentally cutting off the band.
	if tonal.Fs == 48000 {
		E := mulF32Celt(hpEner, 1.0/3600)
		noiseRatio := float32(30)
		if tonal.prevBandwidth == 20 {
			noiseRatio = 10
		}
		aboveMaxPitch += E
		tonal.meanE[b] = fmax32(mulF32Celt(1-alphaE2, tonal.meanE[b]), E)
		Em := fmax32(E, tonal.meanE[b])
		if Em > 3*noiseRatio*noiseFloor*160 || E > noiseRatio*noiseFloor*160 {
			bandwidth = 20
		}
		// Check if the band is masked (see below).
		maskedThresh := float32(0.05)
		if tonal.prevBandwidth == 20 {
			maskedThresh = 0.01
		}
		isMasked[b] = E < mulF32Celt(maskedThresh, bandwidthMask)
	}
	if aboveMaxPitch > belowMaxPitch {
		info.maxPitchRatio = belowMaxPitch / aboveMaxPitch
	} else {
		info.maxPitchRatio = 1
	}
	// In some cases, resampling aliasing can create a small amount of energy
	// in the first band being cut. So if the last band is masked, we don't
	// include it.
	if bandwidth == 20 && isMasked[nbTBands] {
		bandwidth -= 2
	} else if bandwidth > 0 && bandwidth <= nbTBands && isMasked[bandwidth-1] {
		bandwidth--
	}
	if tonal.count <= 2 {
		bandwidth = 20
	}
	frameLoudness = 20 * float32(math.Log10(float64(frameLoudness)))
	tonal.Etracker = fmax32(tonal.Etracker-0.003, frameLoudness)
	// Go fuses a multiply and the following add even across statements when
	// both stay in registers, so the product has to be pinned here.
	tonal.lowECount = mulF32Celt(tonal.lowECount, 1-alphaE)
	if frameLoudness < tonal.Etracker-30 {
		tonal.lowECount += alphaE
	}

	for i := 0; i < 8; i++ {
		var sum float32
		for b := 0; b < 16; b++ {
			sum += mulF32Celt(dctTable[i*16+b], logE[b])
		}
		BFCC[i] = sum
	}
	for i := 0; i < 8; i++ {
		var sum float32
		for b := 0; b < 16; b++ {
			sum += mulF32Celt(dctTable[i*16+b], 0.5*(tonal.highE[b]+tonal.lowE[b]))
		}
		midE[i] = sum
	}

	frameStationarity /= nbTBands
	relativeE /= nbTBands
	if tonal.count < 10 {
		relativeE = 0.5
	}
	frameNoisiness /= nbTBands
	info.activity = frameNoisiness + mulF32Celt(1-frameNoisiness, relativeE)

	frameTonality = maxFrameTonality / (nbTBands - nbTonalSkipBands)
	frameTonality = fmax32(frameTonality, mulF32Celt(tonal.prevTonality, 0.8))
	tonal.prevTonality = frameTonality

	slope /= 8 * 8
	info.tonalitySlope = slope

	tonal.eCount = (tonal.eCount + 1) % nbFrames
	tonal.count = iminInt(tonal.count+1, analysisCountMax)
	info.tonality = frameTonality

	for i := 0; i < 4; i++ {
		features[i] = mulF32Celt(-0.12299, BFCC[i]+tonal.mem[i+24]) +
			mulF32Celt(0.49195, tonal.mem[i]+tonal.mem[i+16]) +
			mulF32Celt(0.69693, tonal.mem[i+8]) -
			mulF32Celt(1.4349, tonal.cmean[i])
	}

	for i := 0; i < 4; i++ {
		tonal.cmean[i] = mulF32Celt(1-alpha, tonal.cmean[i]) + mulF32Celt(alpha, BFCC[i])
	}

	for i := 0; i < 4; i++ {
		features[4+i] = mulF32Celt(0.63246, BFCC[i]-tonal.mem[i+24]) +
			mulF32Celt(0.31623, tonal.mem[i]-tonal.mem[i+16])
	}
	for i := 0; i < 3; i++ {
		features[8+i] = mulF32Celt(0.53452, BFCC[i]+tonal.mem[i+24]) -
			mulF32Celt(0.26726, tonal.mem[i]+tonal.mem[i+16]) -
			mulF32Celt(0.53452, tonal.mem[i+8])
	}

	if tonal.count > 5 {
		for i := 0; i < 9; i++ {
			tonal.std[i] = mulF32Celt(1-alpha, tonal.std[i]) +
				mulF32Celt(mulF32Celt(alpha, features[i]), features[i])
		}
	}
	for i := 0; i < 4; i++ {
		features[i] = BFCC[i] - midE[i]
	}

	for i := 0; i < 8; i++ {
		tonal.mem[i+24] = tonal.mem[i+16]
		tonal.mem[i+16] = tonal.mem[i+8]
		tonal.mem[i+8] = tonal.mem[i]
		tonal.mem[i] = BFCC[i]
	}
	for i := 0; i < 9; i++ {
		features[11+i] = float32(math.Sqrt(float64(tonal.std[i]))) - stdFeatureBias[i]
	}
	features[18] = specVariability - 0.78
	features[20] = info.tonality - 0.154723
	features[21] = info.activity - 0.724643
	features[22] = frameStationarity - 0.743717
	features[23] = info.tonalitySlope + 0.069216
	features[24] = tonal.lowECount - 0.067930

	if analysisFeatureDebug != nil {
		analysisFeatureDebug(features[:])
	}
	analysisComputeDense(&layer0, layerOut[:], features[:])
	analysisComputeGRU(&layer1, tonal.rnnState[:], layerOut[:])
	analysisComputeDense(&layer2, frameProbs[:], tonal.rnnState[:])

	// Probability of speech or music vs noise.
	info.activityProbability = frameProbs[1]
	info.musicProb = frameProbs[0]

	info.bandwidth = bandwidth
	tonal.prevBandwidth = bandwidth
	info.noisiness = frameNoisiness
	info.valid = 1
}

// scaleEner mirrors `#define SCALE_ENER(e) ((1.f/32768/32768)*e)`.
func scaleEner(e float32) float32 { return mulF32Celt(1.0/32768/32768, e) }

// float2intNearest mirrors float2int on this platform: lrintf / vcvtns_s32_f32
// round to nearest (ties to even), unlike a Go int conversion which truncates.
func float2intNearest(x float32) int32 {
	return int32(math.RoundToEven(float64(x)))
}

// runAnalysis mirrors run_analysis. analysisPCM holds normalised opus_res
// samples; downmix converts them to the analysis domain.
func runAnalysis(analysis *tonalityAnalysisState, analysisPCM []float32,
	analysisFrameSize, frameSize, c1, c2, C int, Fs int32,
	lsbDepth int, downmix downmixFunc, analysisInfoOut *analysisInfo) {

	analysisFrameSize -= analysisFrameSize & 1
	if analysisPCM != nil {
		// Avoid overflow/wrap-around of the analysis buffer.
		limit := (detectSize - 5) * int(Fs) / 50
		if limit < analysisFrameSize {
			analysisFrameSize = limit
		}

		pcmLen := analysisFrameSize - analysis.analysisOffset
		offset := analysis.analysisOffset
		for pcmLen > 0 {
			n := int(Fs) / 50
			if pcmLen < n {
				n = pcmLen
			}
			tonalityAnalysis(analysis, analysisPCM, n, offset, c1, c2, C, lsbDepth, downmix)
			offset += int(Fs) / 50
			pcmLen -= int(Fs) / 50
		}
		analysis.analysisOffset = analysisFrameSize
		analysis.analysisOffset -= frameSize
	}

	tonalityGetInfo(analysis, analysisInfoOut, frameSize)
}
