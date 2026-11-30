// Mirrors the encoder-side signal conditioning parts of celt/celt_encoder.c
// and celt/bands.c: pre-emphasis, the forward MDCT bank, band energies,
// normalisation, the log-energy conversion, the pitch prefilter and TF
// decisions.

package celt

import "math"

// AnalysisInfo mirrors the fields of AnalysisInfo (celt/celt.h) that the CELT
// encoder reads. It is filled in by the tonality analysis (src/analysis.go) and
// handed over through CELT_SET_ANALYSIS.
type AnalysisInfo struct {
	Valid         int
	Tonality      float32
	TonalitySlope float32
	Activity      float32
	Bandwidth     int
	MaxPitchRatio float32
	LeakBoost     [leakBands]uint8
}

// SILKInfo mirrors SILKInfo (celt/celt.h): what SILK told CELT about the frame
// in hybrid mode.
type SILKInfo struct {
	SignalType int
	Offset     int
}

// celtEncoder mirrors struct OpusCustomEncoder (non-QEXT, float build).
type celtEncoder struct {
	mode           *celtMode
	overlap        int
	channels       int
	streamChannels int

	forceIntra     int
	clip           int
	disablePf      int
	complexity     int
	upsample       int
	start, end     int
	bitrate        int32
	vbr            int
	signalling     int
	constrainedVbr int
	lossRate       int
	lsbDepth       int
	lfe            int
	disableInv     int
	arch           int

	// Cleared on reset.
	rng             uint32
	spreadDecision  int
	delayedIntra    float32
	tonalAverage    int
	lastCodedBands  int
	hfAverage       int
	tapsetDecision  int
	prefilterPeriod int
	prefilterGain   float32
	prefilterTapset int
	consecTransient int
	analysis        AnalysisInfo
	silkInfo        SILKInfo
	preemphMemE     [2]float32
	vbrReservoir    int32
	vbrDrift        int32
	vbrOffset       int32
	vbrCount        int32
	overlapMax      float32
	stereoSaving    float32
	intensity       int
	energyMask      []float32 // channels*nbEBands, nil unless the surround path is used
	specAvg         float32

	inMem        []float32 // channels*overlap
	prefilterMem []float32 // channels*combFilterMaxPeriod
	oldBandE     []float32 // channels*nbEBands
	oldLogE      []float32 // channels*nbEBands
	oldLogE2     []float32 // channels*nbEBands
	energyError  []float32 // channels*nbEBands
}

// opusBitrateMax mirrors OPUS_BITRATE_MAX.
const opusBitrateMax = -1

// celtEncoderInit mirrors opus_custom_encoder_init_arch plus celt_encoder_init
// for the 48 kHz float mode. It allocates the state buffers.
func celtEncoderInit(st *celtEncoder, samplingRate, channels int) int {
	if channels < 0 || channels > 2 {
		return -1 // OPUS_BAD_ARG
	}
	st.mode = staticMode48000_960_120
	st.upsample = resamplingFactor(samplingRate)
	st.overlap = st.mode.overlap
	st.channels = channels
	st.streamChannels = channels
	st.start = 0
	st.end = st.mode.effEBands
	st.signalling = 1
	st.arch = 0
	st.constrainedVbr = 1
	st.clip = 1
	st.bitrate = opusBitrateMax
	st.vbr = 0
	st.forceIntra = 0
	st.complexity = 5
	st.lsbDepth = 24
	st.lfe = 0
	st.disablePf = 0
	st.disableInv = 0
	st.lossRate = 0

	nb := st.mode.nbEBands
	st.inMem = make([]float32, channels*st.mode.overlap)
	st.prefilterMem = make([]float32, channels*combFilterMaxPeriod)
	st.oldBandE = make([]float32, channels*nb)
	st.oldLogE = make([]float32, channels*nb)
	st.oldLogE2 = make([]float32, channels*nb)
	st.energyError = make([]float32, channels*nb)

	celtEncoderReset(st)
	return 0
}

// celtEncoderReset mirrors the OPUS_RESET_STATE ctl: it clears everything from
// ENCODER_RESET_START onwards.
func celtEncoderReset(st *celtEncoder) {
	st.rng = 0
	st.spreadDecision = 0
	st.delayedIntra = 0
	st.tonalAverage = 0
	st.lastCodedBands = 0
	st.hfAverage = 0
	st.tapsetDecision = 0
	st.prefilterPeriod = 0
	st.prefilterGain = 0
	st.prefilterTapset = 0
	st.consecTransient = 0
	st.analysis = AnalysisInfo{}
	st.silkInfo = SILKInfo{}
	st.preemphMemE = [2]float32{}
	st.vbrReservoir = 0
	st.vbrDrift = 0
	st.vbrOffset = 0
	st.vbrCount = 0
	st.overlapMax = 0
	st.stereoSaving = 0
	st.intensity = 0
	st.energyMask = nil
	st.specAvg = 0
	for i := range st.inMem {
		st.inMem[i] = 0
	}
	for i := range st.prefilterMem {
		st.prefilterMem[i] = 0
	}
	for i := range st.oldBandE {
		st.oldBandE[i] = 0
	}
	for i := range st.oldLogE {
		st.oldLogE[i] = -28
		st.oldLogE2[i] = -28
	}
	for i := range st.energyError {
		st.energyError[i] = 0
	}
	st.vbrOffset = 0
	st.delayedIntra = 1
	st.spreadDecision = spreadNormal
	st.tonalAverage = 256
	st.hfAverage = 0
	st.tapsetDecision = 0
}

// runPrefilter mirrors run_prefilter (non-QEXT, float build). in holds CC
// channels of N+overlap celt_sig samples laid out as in[c*(N+overlap)+i]; its
// first `overlap` samples per channel are the prefilter history the caller
// copied from prefilterMem, the rest is pre-emphasised audio. The samples are
// filtered in place, st.inMem/prefilterMem are advanced, and pf_on is
// returned.
func runPrefilter(st *celtEncoder, in, prefilterMem []float32, CC, N, prefilterTapset int,
	pitch *int, gain *float32, qgain *int, enabled, complexity int, tfEstimate float32,
	nbAvailableBytes int, analysis *AnalysisInfo, toneFreq, toneishness float32) int {

	maxPeriod := combFilterMaxPeriod
	minPeriod := combFilterMinPeriod
	mode := st.mode
	overlap := mode.overlap
	pre := make([]float32, CC*(N+maxPeriod))
	preCh := make([][]float32, CC)

	var pitchIndex int
	var gain1 float32
	var pfOn, qg int
	var before, after [2]float32

	for c := 0; c < CC; c++ {
		preCh[c] = pre[c*(N+maxPeriod) : (c+1)*(N+maxPeriod)]
		copy(preCh[c][:maxPeriod], prefilterMem[c*maxPeriod:c*maxPeriod+maxPeriod])
		copy(preCh[c][maxPeriod:maxPeriod+N], in[c*(N+overlap)+overlap:c*(N+overlap)+overlap+N])
	}

	// If we detect that the signal is dominated by a single tone, don't rely
	// on the standard pitch estimator, as it can become unreliable.
	if enabled != 0 && toneishness > 0.99 {
		multiple := 1
		// Using an aliased version of the postfilter above 24 kHz. The first
		// value is purposely slightly above pi to avoid triggering for
		// Fs=48kHz.
		if toneFreq >= 3.1416 {
			toneFreq = 3.141593 - toneFreq
		}
		// If the pitch is too high for our post-filter, apply pitch doubling
		// until we can get something that fits (not ideal, but better than
		// nothing).
		for toneFreq >= float32(multiple)*0.39 {
			multiple++
		}
		if toneFreq > 0.006148 {
			pitchIndex = imin(int(math.Floor(float64(0.5+2*math.Pi*float64(multiple)/float64(toneFreq)))), combFilterMaxPeriod-2)
		} else {
			// A very low pitch gives an improvement through the filter's DC
			// component; better than nothing.
			pitchIndex = combFilterMinPeriod
		}
		gain1 = 0.75
	} else if enabled != 0 && complexity >= 5 {
		pitchBuf := make([]float32, (maxPeriod+N)>>1)

		pitchDownsample(preCh, pitchBuf, (maxPeriod+N)>>1, CC, 2)
		// Don't search for the fir last 1.5 octave of the range because
		// there's too many false-positives due to short-term correlation.
		pitchSearch(pitchBuf[maxPeriod>>1:], pitchBuf, N, maxPeriod-3*minPeriod, &pitchIndex)
		pitchIndex = maxPeriod - pitchIndex

		gain1 = removeDoubling(pitchBuf, maxPeriod, minPeriod, N, &pitchIndex,
			st.prefilterPeriod, st.prefilterGain)
		if pitchIndex > maxPeriod-2 {
			pitchIndex = maxPeriod - 2
		}
		gain1 = mulF32Celt(0.7, gain1)
		if st.lossRate > 2 {
			gain1 = 0.5 * gain1
		}
		if st.lossRate > 4 {
			gain1 = 0.5 * gain1
		}
		if st.lossRate > 8 {
			gain1 = 0
		}
	} else {
		gain1 = 0
		pitchIndex = combFilterMinPeriod
	}
	if analysis.Valid != 0 {
		gain1 = mulF32Celt(gain1, analysis.MaxPitchRatio)
	}
	// Gain threshold for enabling the prefilter/postfilter.
	pfThreshold := float32(0.2)

	// Adjusting the threshold based on rate and continuity.
	if abs(pitchIndex-st.prefilterPeriod)*10 > pitchIndex {
		pfThreshold += 0.2
		// Completely disable the prefilter on strong transients without
		// continuity.
		if tfEstimate > 0.98 {
			gain1 = 0
		}
	}
	if nbAvailableBytes < 25 {
		pfThreshold += 0.1
	}
	if nbAvailableBytes < 35 {
		pfThreshold += 0.1
	}
	if st.prefilterGain > 0.4 {
		pfThreshold -= 0.1
	}
	if st.prefilterGain > 0.55 {
		pfThreshold -= 0.1
	}

	// Hard threshold at 0.2.
	pfThreshold = fmax32(pfThreshold, 0.2)
	if gain1 < pfThreshold {
		gain1 = 0
		pfOn = 0
		qg = 0
	} else {
		if absF32(gain1-st.prefilterGain) < 0.1 {
			gain1 = st.prefilterGain
		}
		qg = int(math.Floor(float64(float32(0.5)+gain1*32/3))) - 1
		qg = imax(0, imin(7, qg))
		gain1 = 0.09375 * float32(qg+1)
		pfOn = 1
	}

	for c := 0; c < CC; c++ {
		base := c * (N + overlap)
		offset := mode.shortMdctSize - overlap
		st.prefilterPeriod = imax(st.prefilterPeriod, combFilterMinPeriod)
		copy(in[base:base+overlap], st.inMem[c*overlap:c*overlap+overlap])
		for i := 0; i < N; i++ {
			before[c] += absF32(in[base+overlap+i])
		}
		if offset != 0 {
			combFilter(in[base+overlap:], preCh[c], maxPeriod,
				st.prefilterPeriod, st.prefilterPeriod, offset,
				-st.prefilterGain, -st.prefilterGain,
				st.prefilterTapset, st.prefilterTapset, nil, 0)
		}
		combFilter(in[base+overlap+offset:], preCh[c], maxPeriod+offset,
			st.prefilterPeriod, pitchIndex, N-offset,
			-st.prefilterGain, -gain1,
			st.prefilterTapset, prefilterTapset, mode.window, overlap)
		for i := 0; i < N; i++ {
			after[c] += absF32(in[base+overlap+i])
		}
	}

	cancelPitch := 0
	if CC == 2 {
		var thresh [2]float32
		thresh[0] = mulF32Celt(mulF32Celt(0.25, gain1), before[0]) + mulF32Celt(0.01, before[1])
		thresh[1] = mulF32Celt(mulF32Celt(0.25, gain1), before[1]) + mulF32Celt(0.01, before[0])
		// Don't use the filter if one channel gets significantly worse.
		if after[0]-before[0] > thresh[0] || after[1]-before[1] > thresh[1] {
			cancelPitch = 1
		}
		// Use the filter only if at least one channel gets significantly
		// better.
		if before[0]-after[0] < thresh[0] && before[1]-after[1] < thresh[1] {
			cancelPitch = 1
		}
	} else {
		// Check that the mono channel actually got better.
		if after[0] > before[0] {
			cancelPitch = 1
		}
	}
	// If needed, revert to a gain of zero.
	if cancelPitch != 0 {
		for c := 0; c < CC; c++ {
			base := c * (N + overlap)
			offset := mode.shortMdctSize - overlap
			copy(in[base+overlap:base+overlap+N], preCh[c][maxPeriod:maxPeriod+N])
			combFilter(in[base+overlap+offset:], preCh[c], maxPeriod+offset,
				st.prefilterPeriod, pitchIndex, overlap,
				-st.prefilterGain, 0,
				st.prefilterTapset, prefilterTapset, mode.window, overlap)
		}
		gain1 = 0
		pfOn = 0
		qg = 0
	}

	for c := 0; c < CC; c++ {
		base := c * (N + overlap)
		copy(st.inMem[c*overlap:(c+1)*overlap], in[base+N:base+N+overlap])

		if N > maxPeriod {
			copy(prefilterMem[c*maxPeriod:(c+1)*maxPeriod], preCh[c][N:N+maxPeriod])
		} else {
			copy(prefilterMem[c*maxPeriod:], prefilterMem[c*maxPeriod+N:(c+1)*maxPeriod])
			copy(prefilterMem[c*maxPeriod+maxPeriod-N:(c+1)*maxPeriod], preCh[c][maxPeriod:maxPeriod+N])
		}
	}

	*gain = gain1
	*pitch = pitchIndex
	*qgain = qg
	return pfOn
}

// Pre-emphasis filter coefficient index 1 is zero in every supported mode, so
// the "fast path" of celt_preemphasis is the one that matters here.
//
// celtPreemphasis mirrors celt_preemphasis for the float build. pcm holds
// CC-interleaved normalised samples; inp receives N samples (the upsampled
// signal). mem carries the filter state between calls.
func celtPreemphasis(pcm []float32, inp []float32, N, CC, upsample int, coef [4]float32, mem *float32, clip int) {
	coef0 := coef[0]
	m := *mem

	// Fast path for the normal 48kHz case and no clipping.
	if coef[1] == 0 && upsample == 1 && clip == 0 {
		for i := 0; i < N; i++ {
			// RES2SIG(pcmp[CC*i]) = CELT_SIG_SCALE * pcm (a power of two, so
			// exact).
			x := 32768.0 * pcm[CC*i]
			// Apply pre-emphasis.
			inp[i] = x - m
			m = mulF32Celt(coef0, x)
		}
		*mem = m
		return
	}

	Nu := N / upsample
	if upsample != 1 {
		for i := 0; i < N; i++ {
			inp[i] = 0
		}
	}
	for i := 0; i < Nu; i++ {
		inp[i*upsample] = 32768.0 * pcm[CC*i]
	}

	if clip != 0 {
		// Clip input to avoid encoding non-portable files.
		for i := 0; i < Nu; i++ {
			v := inp[i*upsample]
			if v < -65536 {
				v = -65536
			} else if v > 65536 {
				v = 65536
			}
			inp[i*upsample] = v
		}
	}

	// The reference runs this over all N samples, not just the Nu input ones:
	// the zero-stuffed positions therefore receive -m and reset the filter
	// state. That only differs from a Nu-bounded loop when upsample != 1.
	for i := 0; i < N; i++ {
		x := inp[i]
		// Apply pre-emphasis.
		inp[i] = x - m
		m = mulF32Celt(coef0, x)
	}
	*mem = m
}

// computeMdcts mirrors compute_mdcts: applies the window and computes the MDCT
// for all sub-frames and channels of a frame. in holds CC channels of
// B*N+overlap samples; out receives C channels of B*N bins.
func computeMdcts(m *celtMode, shortBlocks int, in []float32, out []float32, C, CC, LM, upsample int) {
	overlap := m.overlap

	var B, N, shift int
	if shortBlocks != 0 {
		B = shortBlocks
		N = m.shortMdctSize
		shift = m.maxLM
	} else {
		B = 1
		N = m.shortMdctSize << uint(LM)
		shift = m.maxLM - LM
	}

	for c := 0; c < CC; c++ {
		for b := 0; b < B; b++ {
			// Interleaving the sub-frames while doing the MDCTs.
			cltMdctForward(&m.mdct, in[c*(B*N+overlap)+b*N:], out[b+c*N*B:], m.window, overlap, shift, B)
		}
	}
	if CC == 2 && C == 1 {
		for i := 0; i < B*N; i++ {
			out[i] = 0.5*out[i] + 0.5*out[B*N+i]
		}
	}
	if upsample != 1 {
		for c := 0; c < C; c++ {
			bound := B * N / upsample
			for i := 0; i < bound; i++ {
				out[c*B*N+i] *= float32(upsample)
			}
			for i := bound; i < B*N; i++ {
				out[c*B*N+i] = 0
			}
		}
	}
}

// computeBandEnergies mirrors compute_band_energies (float build).
func computeBandEnergies(m *celtMode, X []float32, bandE []float32, end, C, LM int) {
	eBands := m.eBands
	N := m.shortMdctSize << uint(LM)
	for c := 0; c < C; c++ {
		for i := 0; i < end; i++ {
			base := c*N + int(eBands[i])<<uint(LM)
			n := int(eBands[i+1]-eBands[i]) << uint(LM)
			sum := float32(1e-27) + celtInnerProdNormShift(X[base:], X[base:], n)
			bandE[i+c*m.nbEBands] = celtSqrt(sum)
		}
	}
}

// normaliseBands mirrors normalise_bands (float build): normalises each band
// such that its energy is one.
func normaliseBands(m *celtMode, freq, X, bandE []float32, end, C, M int) {
	eBands := m.eBands
	N := M * m.shortMdctSize
	for c := 0; c < C; c++ {
		for i := 0; i < end; i++ {
			g := 1 / (1e-27 + bandE[i+c*m.nbEBands])
			for j := M * int(eBands[i]); j < M*int(eBands[i+1]); j++ {
				X[j+c*N] = freq[j+c*N] * g
			}
		}
	}
}

// amp2Log2 mirrors amp2Log2: converts band energies to log2 domain, removing
// the mean energy.
func amp2Log2(m *celtMode, effEnd, end int, bandE, bandLogE []float32, C int) {
	for c := 0; c < C; c++ {
		for i := 0; i < effEnd; i++ {
			bandLogE[i+c*m.nbEBands] = celtLog2Db(bandE[i+c*m.nbEBands]) - eMeans[i]
		}
		for i := effEnd; i < end; i++ {
			bandLogE[c*m.nbEBands+i] = -14
		}
	}
}

// tfEncode mirrors tf_encode: codes the per-band time-frequency resolution
// decisions and folds tf_select into tf_res.
func tfEncode(start, end, isTransient int, tfRes []int, LM, tfSelect int, enc *ecEnc) {
	budget := enc.storage * 8
	tell := uint32(enc.ecTell())
	logp := 4
	if isTransient != 0 {
		logp = 2
	}
	// Reserve space to code the tf_select decision.
	tfSelectRsv := 0
	if LM > 0 && tell+uint32(logp)+1 <= budget {
		tfSelectRsv = 1
	}
	budget -= uint32(tfSelectRsv)

	curr := 0
	tfChanged := 0
	for i := start; i < end; i++ {
		if tell+uint32(logp) <= budget {
			enc.ecEncBitLogp(tfRes[i]^curr, uint32(logp))
			tell = uint32(enc.ecTell())
			curr = tfRes[i]
			tfChanged |= curr
		} else {
			tfRes[i] = curr
		}
		logp = 5
		if isTransient != 0 {
			logp = 4
		}
	}
	// Only code tf_select if it would actually make a difference.
	if tfSelectRsv != 0 &&
		tfSelectTable[LM][4*isTransient+0+tfChanged] != tfSelectTable[LM][4*isTransient+2+tfChanged] {
		enc.ecEncBitLogp(tfSelect, 1)
	} else {
		tfSelect = 0
	}
	for i := start; i < end; i++ {
		tfRes[i] = int(tfSelectTable[LM][4*isTransient+2*tfSelect+tfRes[i]])
	}
}

// transientInvTable mirrors the inv_table (6*64/x, trained on real data) used
// by transient_analysis.
var transientInvTable = [128]uint8{
	255, 255, 156, 110, 86, 70, 59, 51, 45, 40, 37, 33, 31, 28, 26, 25,
	23, 22, 21, 20, 19, 18, 17, 16, 16, 15, 15, 14, 13, 13, 12, 12,
	12, 12, 11, 11, 11, 10, 10, 10, 9, 9, 9, 9, 9, 9, 8, 8,
	8, 8, 8, 7, 7, 7, 7, 7, 7, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 5, 5, 5, 5, 5, 5, 5,
	5, 5, 5, 5, 5, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4,
	4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 3, 3,
	3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 2,
}

// transientAnalysis mirrors transient_analysis (float build). in holds C
// channels of `length` samples. It returns is_transient and fills tfEstimate,
// tfChan (the channel driving the decision) and weakTransient.
func transientAnalysis(in []float32, length, C int, tfEstimate *float32, tfChan *int,
	allowWeakTransients int, weakTransient *int, toneFreq, toneishness float32) int {

	// Forward masking: 6.7 dB/ms.
	forwardDecay := float32(0.0625)
	tmp := make([]float32, length)

	*weakTransient = 0
	// For lower bitrates, let's be more conservative and have a forward
	// masking decay of 3.3 dB/ms. This avoids having to code transients at
	// very low bitrate (mostly for hybrid), which can result in unstable
	// energy and/or partial collapse.
	if allowWeakTransients != 0 {
		forwardDecay = 0.03125
	}
	len2 := length / 2
	isTransient := 0
	maskMetric := int32(0)
	for c := 0; c < C; c++ {
		var mean float32
		var unmask int32
		var maxE float32
		mem0 := float32(0)
		mem1 := float32(0)
		// High-pass filter: (1 - 2*z^-1 + z^-2) / (1 - z^-1 + .5*z^-2)
		for i := 0; i < length; i++ {
			x := in[i+c*length]
			y := mem0 + x
			// Shortened dependency chains.
			mem00 := mem0
			mem0 = mem0 - x + mulF32Celt(0.5, mem1)
			mem1 = x - mem00
			tmp[i] = y
		}
		// First few samples are bad because we don't propagate the memory.
		for i := 0; i < 12; i++ {
			tmp[i] = 0
		}

		mean = 0
		mem0 = 0
		// Grouping by two to reduce complexity.
		// Forward pass to compute the post-echo threshold.
		for i := 0; i < len2; i++ {
			x2 := mulF32Celt(tmp[2*i], tmp[2*i]) + mulF32Celt(tmp[2*i+1], tmp[2*i+1])
			mean += x2
			mem0 = x2 + mulF32Celt(1-forwardDecay, mem0)
			tmp[i] = mulF32Celt(forwardDecay, mem0)
		}

		mem0 = 0
		maxE = 0
		// Backward pass to compute the pre-echo threshold (13.9 dB/ms).
		for i := len2 - 1; i >= 0; i-- {
			mem0 = tmp[i] + mulF32Celt(0.875, mem0)
			tmp[i] = mulF32Celt(0.125, mem0)
			maxE = fmax32(maxE, mulF32Celt(0.125, mem0))
		}

		// Compute the ratio of the "frame energy" over the harmonic mean of
		// the energy (a bitrate-normalized temporal noise-to-mask ratio).
		// Frame energy is the geometric mean of the energy and half the max.
		mean = celtSqrt(mulF32Celt(mulF32Celt(mulF32Celt(mean, maxE), 0.5), float32(len2)))
		// Inverse of the mean energy.
		norm := float32(len2) / (1e-15 + mean)
		// Compute harmonic mean discarding the unreliable boundaries. The
		// data is smooth, so we only take 1/4th of the samples.
		unmask = 0
		for i := 12; i < len2-5; i += 4 {
			id := math.Floor(float64((64 * norm) * (tmp[i] + 1e-15)))
			id = math.Max(0, math.Min(127, id))
			unmask += int32(transientInvTable[int(id)])
		}
		// Normalize, compensate for the 1/4th of the samples and the factor
		// of 6 in the inverse table.
		unmask = 64 * unmask * 4 / int32(6*(len2-17))
		if unmask > maskMetric {
			*tfChan = c
			maskMetric = unmask
		}
	}
	if maskMetric > 200 {
		isTransient = 1
	}
	// Prevent the transient detector from confusing the partial cycle of a
	// very low frequency tone with a transient.
	if toneishness > 0.98 && toneFreq < 0.026 {
		isTransient = 0
		maskMetric = 0
	}
	// For low bitrates, define "weak transients" that need to be handled
	// differently to avoid partial collapse.
	if allowWeakTransients != 0 && isTransient != 0 && maskMetric < 600 {
		isTransient = 0
		*weakTransient = 1
	}
	// Arbitrary metric for VBR boost.
	tfMax := fmax32(0, celtSqrt(float32(27*maskMetric))-42)
	*tfEstimate = celtSqrt(fmax32(0, mulF32Celt(0.0069, fmin32(163, tfMax))-0.139))
	return isTransient
}

// l1Metric mirrors l1_metric.
func l1Metric(tmp []float32, N, LM int, bias float32) float32 {
	var L1 float32
	for i := 0; i < N; i++ {
		L1 += absF32(tmp[i])
	}
	// When in doubt, prefer good freq resolution.
	L1 = L1 + mulF32Celt(float32(LM)*bias, L1)
	return L1
}

// tfAnalysis mirrors tf_analysis. X holds the normalised spectrum of the
// coding channels (C*N0 values, C in {1,2}), tfChan selects which one drives
// the decision. It fills tfRes[start:end] and returns tf_select.
func tfAnalysis(m *celtMode, length, isTransient int, tfRes []int, lambda int,
	X []float32, N0, LM int, tfEstimate float32, tfChan int, importance []int) int {

	bias := mulF32Celt(0.04, fmax32(-0.25, 0.5-tfEstimate))
	metric := make([]int, length)
	path0 := make([]int, length)
	path1 := make([]int, length)
	// tmp/tmp_1 are sized like the widest band; C sizes them after the last
	// one, which is the widest in this mode.
	maxN := 0
	for i := 0; i < length; i++ {
		if n := (int(m.eBands[i+1]) - int(m.eBands[i])) << uint(LM); n > maxN {
			maxN = n
		}
	}
	tmp := make([]float32, maxN)
	tmp1 := make([]float32, maxN)

	for i := 0; i < length; i++ {
		N := (int(m.eBands[i+1]) - int(m.eBands[i])) << uint(LM)
		// Band is too narrow to be split down to LM=-1.
		narrow := 0
		if int(m.eBands[i+1])-int(m.eBands[i]) == 1 {
			narrow = 1
		}
		copy(tmp[:N], X[tfChan*N0+int(m.eBands[i])<<uint(LM):])
		LMb := 0
		if isTransient != 0 {
			LMb = LM
		}
		L1 := l1Metric(tmp, N, LMb, bias)
		bestL1 := L1
		bestLevel := 0
		// Check the -1 case for transients.
		if isTransient != 0 && narrow == 0 {
			copy(tmp1[:N], tmp[:N])
			haar1(tmp1, N>>uint(LM), 1<<uint(LM))
			L1 = l1Metric(tmp1, N, LM+1, bias)
			if L1 < bestL1 {
				bestL1 = L1
				bestLevel = -1
			}
		}
		lim := LM
		if isTransient == 0 && narrow == 0 {
			lim = LM + 1
		}
		for k := 0; k < lim; k++ {
			var B int
			if isTransient != 0 {
				B = LM - k - 1
			} else {
				B = k + 1
			}
			haar1(tmp, N>>uint(k), 1<<uint(k))
			L1 = l1Metric(tmp, N, B, bias)
			if L1 < bestL1 {
				bestL1 = L1
				bestLevel = k + 1
			}
		}
		// The metric is in Q1 to be able to select the mid-point (-0.5) for
		// narrower bands.
		if isTransient != 0 {
			metric[i] = 2 * bestLevel
		} else {
			metric[i] = -2 * bestLevel
		}
		// For bands that can't be split to -1, set the metric to the
		// half-way point to avoid biasing the decision.
		if narrow != 0 && (metric[i] == 0 || metric[i] == -2*LM) {
			metric[i]--
		}
	}

	// Search for the optimal tf resolution, including tf_select.
	tfSelect := 0
	var selcost [2]int
	isTransientCost := 0
	if isTransient == 0 {
		isTransientCost = lambda
	}
	for sel := 0; sel < 2; sel++ {
		cost0 := importance[0] * abs(metric[0]-2*int(tfSelectTable[LM][4*isTransient+2*sel+0]))
		cost1 := importance[0]*abs(metric[0]-2*int(tfSelectTable[LM][4*isTransient+2*sel+1])) + isTransientCost
		for i := 1; i < length; i++ {
			curr0 := imin(cost0, cost1+lambda)
			curr1 := imin(cost0+lambda, cost1)
			cost0 = curr0 + importance[i]*abs(metric[i]-2*int(tfSelectTable[LM][4*isTransient+2*sel+0]))
			cost1 = curr1 + importance[i]*abs(metric[i]-2*int(tfSelectTable[LM][4*isTransient+2*sel+1]))
		}
		cost0 = imin(cost0, cost1)
		selcost[sel] = cost0
	}
	// For now, we're conservative and only allow tf_select=1 for transients.
	if selcost[1] < selcost[0] && isTransient != 0 {
		tfSelect = 1
	}
	cost0 := importance[0] * abs(metric[0]-2*int(tfSelectTable[LM][4*isTransient+2*tfSelect+0]))
	cost1 := importance[0]*abs(metric[0]-2*int(tfSelectTable[LM][4*isTransient+2*tfSelect+1])) + isTransientCost
	// Viterbi forward pass.
	for i := 1; i < length; i++ {
		var curr0, curr1 int
		from0 := cost0
		from1 := cost1 + lambda
		if from0 < from1 {
			curr0 = from0
			path0[i] = 0
		} else {
			curr0 = from1
			path0[i] = 1
		}
		from0 = cost0 + lambda
		from1 = cost1
		if from0 < from1 {
			curr1 = from0
			path1[i] = 0
		} else {
			curr1 = from1
			path1[i] = 1
		}
		cost0 = curr0 + importance[i]*abs(metric[i]-2*int(tfSelectTable[LM][4*isTransient+2*tfSelect+0]))
		cost1 = curr1 + importance[i]*abs(metric[i]-2*int(tfSelectTable[LM][4*isTransient+2*tfSelect+1]))
	}
	if cost0 < cost1 {
		tfRes[length-1] = 0
	} else {
		tfRes[length-1] = 1
	}
	// Viterbi backward pass to check the decisions.
	for i := length - 2; i >= 0; i-- {
		if tfRes[i+1] == 1 {
			tfRes[i] = path1[i+1]
		} else {
			tfRes[i] = path0[i+1]
		}
	}
	return tfSelect
}

// toneLpc mirrors tone_lpc (float build): a 2-pole covariance LPC fit at a
// fixed delay. It returns 1 when the system is too ill-conditioned to solve.
func toneLpc(x []float32, length, delay int, lpc []float32) int {
	var r00, r01, r11, r02, r12, r22 float32
	// Correlations as if using the forward prediction covariance method.
	for i := 0; i < length-2*delay; i++ {
		r00 += mulF32Celt(x[i], x[i])
		r01 += mulF32Celt(x[i], x[i+delay])
		r02 += mulF32Celt(x[i], x[i+2*delay])
	}
	var edges float32
	for i := 0; i < delay; i++ {
		edges += mulF32Celt(x[length+i-2*delay], x[length+i-2*delay]) - mulF32Celt(x[i], x[i])
	}
	r11 = r00 + edges
	edges = 0
	for i := 0; i < delay; i++ {
		edges += mulF32Celt(x[length+i-delay], x[length+i-delay]) - mulF32Celt(x[i+delay], x[i+delay])
	}
	r22 = r11 + edges
	edges = 0
	for i := 0; i < delay; i++ {
		edges += mulF32Celt(x[length+i-2*delay], x[length+i-delay]) - mulF32Celt(x[i], x[i+delay])
	}
	r12 = r01 + edges
	// Reverse and sum to get the backward contribution.
	{
		R00 := r00 + r22
		R01 := r01 + r12
		R11 := 2 * r11
		R02 := 2 * r02
		R12 := r12 + r01
		R22 := r00 + r22
		r00, r01, r11, r02, r12, r22 = R00, R01, R11, R02, R12, R22
	}
	// Solve A*x=b, where A=[r00, r01; r01, r11] and b=[r02; r12].
	den := mulF32Celt(r00, r11) - mulF32Celt(r01, r01)
	if den < mulF32Celt(0.001, mulF32Celt(r00, r11)) {
		return 1
	}
	num1 := mulF32Celt(r02, r11) - mulF32Celt(r01, r12)
	if num1 >= den {
		lpc[1] = 1
	} else if num1 <= -den {
		lpc[1] = -1
	} else {
		lpc[1] = num1 / den
	}
	num0 := mulF32Celt(r00, r12) - mulF32Celt(r02, r01)
	halfNum0 := 0.5 * num0
	if halfNum0 >= den {
		lpc[0] = 1.999999
	} else if halfNum0 <= -den {
		lpc[0] = -1.999999
	} else {
		lpc[0] = num0 / den
	}
	return 0
}

// toneDetect mirrors tone_detect: it estimates the frequency of a nearly pure
// tone and how tone-like (the squared pole radius) the input is, so that the
// encoder can avoid misinterpreting a tone cycle as a transient.
func toneDetect(in []float32, CC, N int, toneishness *float32, Fs int32) float32 {
	delay := 1
	x := make([]float32, N)
	// Pre-emphasis has an HF gain, compensated only in the fixed-point build.
	if CC == 2 {
		for i := 0; i < N; i++ {
			x[i] = in[i] + in[i+N]
		}
	} else {
		for i := 0; i < N; i++ {
			x[i] = in[i]
		}
	}

	var lpc [2]float32
	fail := toneLpc(x, N, delay, lpc[:])
	// If our LPC filter resonates too close to DC, retry the analysis with
	// down-sampling.
	for delay <= int(Fs/3000) && (fail != 0 || (lpc[0] > 1 && lpc[1] < 0)) {
		delay *= 2
		fail = toneLpc(x, N, delay, lpc[:])
	}
	var freq float32
	// Check that our filter has complex roots.
	if fail == 0 && mulF32Celt(lpc[0], lpc[0])+mulF32Celt(3.999999, lpc[1]) < 0 {
		// Squared radius of the poles.
		*toneishness = -lpc[1]
		freq = float32(math.Acos(float64(mulF32Celt(0.5, lpc[0]))) / float64(delay))
	} else {
		freq = -1
		*toneishness = 0
	}
	return freq
}

// leakBands mirrors LEAK_BANDS.
const leakBands = 19

// medianOf5 mirrors median_of_5.
func medianOf5(x []float32) float32 {
	t2 := x[2]
	var t0, t1, t3, t4 float32
	if x[0] > x[1] {
		t0 = x[1]
		t1 = x[0]
	} else {
		t0 = x[0]
		t1 = x[1]
	}
	if x[3] > x[4] {
		t3 = x[4]
		t4 = x[3]
	} else {
		t3 = x[3]
		t4 = x[4]
	}
	if t0 > t3 {
		t0, t3 = t3, t0
		t1, t4 = t4, t1
	}
	if t2 > t1 {
		if t1 < t3 {
			return fmin32(t2, t3)
		}
		return fmin32(t4, t1)
	}
	if t2 < t3 {
		return fmin32(t1, t3)
	}
	return fmin32(t2, t4)
}

// medianOf3 mirrors median_of_3.
func medianOf3(x []float32) float32 {
	var t0, t1 float32
	if x[0] > x[1] {
		t0 = x[1]
		t1 = x[0]
	} else {
		t0 = x[0]
		t1 = x[1]
	}
	t2 := x[2]
	if t1 < t2 {
		return t1
	} else if t0 < t2 {
		return t2
	}
	return t0
}

// dynallocAnalysis mirrors dynalloc_analysis (float build, non-QEXT). It fills
// offsets, importance and spreadWeight, returns maxDepth and reports the total
// boost in totBoost. surroundDynalloc is zero unless the surround path is in
// use.
func dynallocAnalysis(bandLogE, bandLogE2, oldBandE []float32, nbEBands, start, end, C int,
	offsets []int, lsbDepth int, logN []int16, isTransient, vbr, constrainedVbr int,
	eBands []int16, LM, effectiveBytes int, totBoost *int32, lfe int,
	surroundDynalloc []float32, analysis *AnalysisInfo, importance, spreadWeight []int,
	toneFreq, toneishness float32) float32 {

	tot := int32(0)
	follower := make([]float32, C*nbEBands)
	noiseFloor := make([]float32, C*nbEBands)
	bandLogE3 := make([]float32, nbEBands)
	for i := range offsets {
		offsets[i] = 0
	}
	// Dynamic allocation code.
	maxDepth := float32(-31.9)
	for i := 0; i < end; i++ {
		// Noise floor must take into account eMeans, the depth, the width of
		// the bands and the preemphasis filter (approx. square of bark band
		// ID).
		noiseFloor[i] = mulF32Celt(0.0625, float32(logN[i])) +
			0.5 +
			float32(9-lsbDepth) -
			eMeans[i] +
			mulF32Celt(mulF32Celt(0.0062, float32(i+5)), float32(i+5))
	}
	for c := 0; c < C; c++ {
		for i := 0; i < end; i++ {
			maxDepth = fmax32(maxDepth, bandLogE[c*nbEBands+i]-noiseFloor[i])
		}
	}
	{
		// A really simple masking model, to avoid taking completely masked
		// bands into account when computing the spreading decision.
		mask := make([]float32, nbEBands)
		sig := make([]float32, nbEBands)
		for i := 0; i < end; i++ {
			mask[i] = bandLogE[i] - noiseFloor[i]
		}
		if C == 2 {
			for i := 0; i < end; i++ {
				mask[i] = fmax32(mask[i], bandLogE[nbEBands+i]-noiseFloor[i])
			}
		}
		copy(sig[:end], mask[:end])
		for i := 1; i < end; i++ {
			mask[i] = fmax32(mask[i], mask[i-1]-2)
		}
		for i := end - 2; i >= 0; i-- {
			mask[i] = fmax32(mask[i], mask[i+1]-3)
		}
		for i := 0; i < end; i++ {
			// SMR: mask is never more than 72 dB below the peak and never
			// below the noise floor.
			smr := sig[i] - fmax32(fmax32(0, maxDepth-12), mask[i])
			// Clamp SMR to make sure we're not shifting by something negative
			// or too large.
			shift := imin(5, imax(0, -int(math.Floor(float64(0.5+smr)))))
			spreadWeight[i] = 32 >> uint(shift)
		}
	}
	// Make sure that dynamic allocation can't make us bust the budget. We
	// enable the feature starting at 24 kb/s for 20-ms frames and 96 kb/s for
	// 2.5 ms frames.
	if effectiveBytes >= 30+5*LM && lfe == 0 {
		last := 0
		for c := 0; c < C; c++ {
			copy(bandLogE3[:end], bandLogE2[c*nbEBands:c*nbEBands+end])
			if LM == 0 {
				// For 2.5 ms frames, the first 8 bands have just one bin, so
				// the energy is highly unreliable (high variance). For that
				// reason, we take the max with the previous energy so that at
				// least 2 bins are getting used.
				for i := 0; i < imin(8, end); i++ {
					bandLogE3[i] = fmax32(bandLogE2[c*nbEBands+i], oldBandE[c*nbEBands+i])
				}
			}
			f := follower[c*nbEBands : (c+1)*nbEBands]
			f[0] = bandLogE3[0]
			for i := 1; i < end; i++ {
				// The last band to be at least 3 dB higher than the previous
				// one is the last we'll consider. Otherwise, we run into
				// problems on bandlimited signals.
				if bandLogE3[i] > bandLogE3[i-1]+0.5 {
					last = i
				}
				f[i] = fmin32(f[i-1]+1.5, bandLogE3[i])
			}
			for i := last - 1; i >= 0; i-- {
				f[i] = fmin32(f[i], fmin32(f[i+1]+2, bandLogE3[i]))
			}

			// Combine with a median filter to avoid dynalloc triggering
			// unnecessarily. A higher offset reduces the impact of the median
			// filter and makes dynalloc use more bits.
			offset := float32(1)
			for i := 2; i < end-2; i++ {
				f[i] = fmax32(f[i], medianOf5(bandLogE3[i-2:i+3])-offset)
			}
			tmp := medianOf3(bandLogE3[0:3]) - offset
			f[0] = fmax32(f[0], tmp)
			f[1] = fmax32(f[1], tmp)
			tmp = medianOf3(bandLogE3[end-3:end]) - offset
			f[end-2] = fmax32(f[end-2], tmp)
			f[end-1] = fmax32(f[end-1], tmp)

			for i := 0; i < end; i++ {
				f[i] = fmax32(f[i], noiseFloor[i])
			}
		}
		if C == 2 {
			for i := start; i < end; i++ {
				// Consider 24 dB "cross-talk".
				follower[nbEBands+i] = fmax32(follower[nbEBands+i], follower[i]-4)
				follower[i] = fmax32(follower[i], follower[nbEBands+i]-4)
				follower[i] = 0.5 * (fmax32(0, bandLogE[i]-follower[i]) + fmax32(0, bandLogE[nbEBands+i]-follower[nbEBands+i]))
			}
		} else {
			for i := start; i < end; i++ {
				follower[i] = fmax32(0, bandLogE[i]-follower[i])
			}
		}
		for i := start; i < end; i++ {
			follower[i] = fmax32(follower[i], surroundDynalloc[i])
		}
		for i := start; i < end; i++ {
			importance[i] = int(math.Floor(float64(0.5 + 13*celtExp2(fmin32(follower[i], 4)))))
		}
		// For non-transient CBR/CVBR frames, halve the dynalloc contribution.
		if (vbr == 0 || constrainedVbr != 0) && isTransient == 0 {
			for i := start; i < end; i++ {
				follower[i] = 0.5 * follower[i]
			}
		}
		for i := start; i < end; i++ {
			if i < 8 {
				follower[i] *= 2
			}
			if i >= 12 {
				follower[i] = 0.5 * follower[i]
			}
		}
		// Compensate for Opus' under-allocation on tones.
		if toneishness > 0.98 {
			freqBin := int(math.Floor(0.5 + float64(mulF32Celt(toneFreq, 120))/math.Pi))
			for i := start; i < end; i++ {
				if freqBin >= int(eBands[i]) && freqBin <= int(eBands[i+1]) {
					follower[i] += 2
				}
				if freqBin >= int(eBands[i])-1 && freqBin <= int(eBands[i+1])+1 {
					follower[i] += 1
				}
				if freqBin >= int(eBands[i])-2 && freqBin <= int(eBands[i+1])+2 {
					follower[i] += 1
				}
				if freqBin >= int(eBands[i])-3 && freqBin <= int(eBands[i+1])+3 {
					follower[i] += 0.5
				}
			}
			if freqBin >= int(eBands[end]) {
				follower[end-1] += 2
				follower[end-2] += 1
			}
		}
		if analysis.Valid != 0 {
			for i := start; i < imin(leakBands, end); i++ {
				follower[i] = follower[i] + mulF32Celt(1.0/64.0, float32(analysis.LeakBoost[i]))
			}
		}
		if effectiveBytes > 320 {
			follower[0] += fmin32(1.5, mulF32Celt(1e-3, float32(effectiveBytes-320)))
		}
		for i := start; i < end; i++ {
			follower[i] = fmin32(follower[i], 4)
			// SHR32(follower[i], 8) is an identity in the float build.
			width := C * (int(eBands[i+1]) - int(eBands[i])) << uint(LM)
			var boost, boostBits int
			if width < 6 {
				boost = int(follower[i])
				boostBits = boost * width << bitres
			} else if width > 48 {
				boost = int(follower[i] * 8)
				boostBits = (boost * width << bitres) / 8
			} else {
				boost = int(follower[i] * float32(width) / 6)
				boostBits = boost * 6 << bitres
			}
			// For CBR and non-transient CVBR frames, limit dynalloc to 2/3 of
			// the bits.
			if (vbr == 0 || (constrainedVbr != 0 && isTransient == 0)) &&
				(tot+int32(boostBits))>>bitres>>3 > int32(2*effectiveBytes/3) {
				cap := int32(2*effectiveBytes/3) << bitres << 3
				offsets[i] = int(cap - tot)
				tot = cap
				break
			}
			offsets[i] = boost
			tot += int32(boostBits)
		}
	} else {
		for i := start; i < end; i++ {
			importance[i] = 13
		}
	}
	*totBoost = tot
	return maxDepth
}
