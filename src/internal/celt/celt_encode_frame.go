// Port of the decision helpers that celt_encode_with_ec needs before the bit
// allocation stage: the transient patch-up, the spreading/tapset estimator, the
// hysteresis helper, the mid/side decision, the allocation trim and the
// bitrate-to-bits conversion. See celt/celt_encoder.c, celt/bands.c and
// celt/celt.h.

package celt

import "math"

// bitrateToBits mirrors bitrate_to_bits (celt/celt.h).
func bitrateToBits(bitrate, Fs, frameSize int32) int32 {
	return bitrate * 6 / (6 * Fs / frameSize)
}

// hysteresisDecision mirrors hysteresis_decision (celt/bands.c).
func hysteresisDecision(val float32, thresholds, hysteresis []float32, N, prev int) int {
	i := 0
	for ; i < N; i++ {
		if val < thresholds[i] {
			break
		}
	}
	if i > prev && val < thresholds[prev]+hysteresis[prev] {
		i = prev
	}
	if i < prev && val > thresholds[prev-1]-hysteresis[prev-1] {
		i = prev
	}
	return i
}

// patchTransientDecision mirrors patch_transient_decision: a last chance to
// catch transients on the band energies.
func patchTransientDecision(newE, oldE []float32, nbEBands, start, end, C int) bool {
	meanDiff := float32(0)
	spreadOld := make([]float32, 26)
	// Apply an aggressive (-6 dB/Bark) spreading function to the old frame to
	// avoid false detection caused by irrelevant bands.
	if C == 1 {
		spreadOld[start] = oldE[start]
		for i := start + 1; i < end; i++ {
			spreadOld[i] = fmax32(spreadOld[i-1]-1, oldE[i])
		}
	} else {
		spreadOld[start] = fmax32(oldE[start], oldE[start+nbEBands])
		for i := start + 1; i < end; i++ {
			spreadOld[i] = fmax32(spreadOld[i-1]-1, fmax32(oldE[i], oldE[i+nbEBands]))
		}
	}
	for i := end - 2; i >= start; i-- {
		spreadOld[i] = fmax32(spreadOld[i], spreadOld[i+1]-1)
	}
	// Compute mean increase.
	for c := 0; c < C; c++ {
		for i := imax(2, start); i < end-1; i++ {
			x1 := fmax32(0, newE[i+c*nbEBands])
			x2 := fmax32(0, spreadOld[i])
			meanDiff = meanDiff + fmax32(0, x1-x2)
		}
	}
	meanDiff = meanDiff / float32(C*(end-1-imax(2, start)))
	return meanDiff > 1
}

// spreadingDecision mirrors spreading_decision (celt/bands.c): estimates how
// much spreading (and which postfilter tapset) the frame needs.
func spreadingDecision(m *celtMode, X []float32, average *int, lastDecision int,
	hfAverage, tapsetDecision *int, updateHF, end, C, M int, spreadWeight []int) int {

	sum := 0
	nbBands := 0
	hfSum := 0
	N0 := M * m.shortMdctSize

	if M*(int(m.eBands[end])-int(m.eBands[end-1])) <= 8 {
		return spreadNone
	}
	for c := 0; c < C; c++ {
		for i := 0; i < end; i++ {
			var tcount [3]int
			x := X[M*int(m.eBands[i])+c*N0:]
			N := M * (int(m.eBands[i+1]) - int(m.eBands[i]))
			if N <= 8 {
				continue
			}
			// Compute rough CDF of |x[j]|.
			for j := 0; j < N; j++ {
				x2N := mulF32Celt(mulF32Celt(x[j], x[j]), float32(N))
				if x2N < 0.25 {
					tcount[0]++
				}
				if x2N < 0.0625 {
					tcount[1]++
				}
				if x2N < 0.015625 {
					tcount[2]++
				}
			}

			// Only include four last bands (8 kHz and up).
			if i > m.nbEBands-4 {
				hfSum += 32 * (tcount[1] + tcount[0]) / N
			}
			tmp := 0
			if 2*tcount[2] >= N {
				tmp++
			}
			if 2*tcount[1] >= N {
				tmp++
			}
			if 2*tcount[0] >= N {
				tmp++
			}
			sum += tmp * spreadWeight[i]
			nbBands += spreadWeight[i]
		}
	}

	if updateHF != 0 {
		if hfSum != 0 {
			hfSum /= C * (4 - m.nbEBands + end)
		}
		*hfAverage = (*hfAverage + hfSum) >> 1
		hfSum = *hfAverage
		if *tapsetDecision == 2 {
			hfSum += 4
		} else if *tapsetDecision == 0 {
			hfSum -= 4
		}
		if hfSum > 22 {
			*tapsetDecision = 2
		} else if hfSum > 18 {
			*tapsetDecision = 1
		} else {
			*tapsetDecision = 0
		}
	}
	sum = (sum << 8) / nbBands
	// Recursive averaging.
	sum = (sum + *average) >> 1
	*average = sum
	// Hysteresis.
	sum = (3*sum + (((3 - lastDecision) << 7) + 64) + 2) >> 2
	switch {
	case sum < 80:
		return spreadAggressive
	case sum < 256:
		return spreadNormal
	case sum < 384:
		return spreadLight
	default:
		return spreadNone
	}
}

// stereoAnalysis mirrors stereo_analysis: decides between L/R and M/S coding
// from the L1 norms.
func stereoAnalysis(m *celtMode, X []float32, LM, N0 int) int {
	// EPSILON from celt/arch.h.
	sumLR := float32(1e-15)
	sumMS := float32(1e-15)

	// Use the L1 norm to model the entropy of the L/R signal vs the M/S
	// signal.
	for i := 0; i < 13; i++ {
		for j := int(m.eBands[i]) << uint(LM); j < int(m.eBands[i+1])<<uint(LM); j++ {
			L := X[j]
			R := X[N0+j]
			m := L + R
			s := L - R
			sumLR = sumLR + (absF32(L) + absF32(R))
			sumMS = sumMS + (absF32(m) + absF32(s))
		}
	}
	sumMS = mulF32Celt(0.707107, sumMS)
	thetas := 13
	// We don't need thetas for lower bands with LM<=1.
	if LM <= 1 {
		thetas -= 8
	}
	n13 := int(m.eBands[13]) << uint(LM+1)
	return boolToInt(mulF32Celt(float32(n13+thetas), sumMS) > mulF32Celt(float32(n13), sumLR))
}

// allocTrimAnalysis mirrors alloc_trim_analysis.
func allocTrimAnalysis(m *celtMode, X []float32, bandLogE []float32, end, LM, C, N0 int,
	analysis *AnalysisInfo, stereoSaving *float32, tfEstimate float32, intensity int,
	surroundTrim float32, equivRate int32) int {

	diff := float32(0)
	trim := float32(5)
	// At low bitrate, reducing the trim seems to help. At higher bitrates,
	// it's less clear what's best, so we're keeping it as it was before.
	if equivRate < 64000 {
		trim = 4
	} else if equivRate < 80000 {
		frac := (equivRate - 64000) >> 10
		trim = 4 + mulF32Celt(1.0/16.0, float32(frac))
	}
	if C == 2 {
		sum := float32(0) // Q10
		// Compute inter-channel correlation for low frequencies.
		for i := 0; i < 8; i++ {
			n := (int(m.eBands[i+1]) - int(m.eBands[i])) << uint(LM)
			partial := celtInnerProdNormShift(X[int(m.eBands[i])<<uint(LM):],
				X[N0+int(m.eBands[i])<<uint(LM):], n)
			sum += partial
		}
		sum = mulF32Celt(1.0/8.0, sum)
		sum = fmin32(1, absF32(sum))
		minXC := sum
		for i := 8; i < intensity; i++ {
			n := (int(m.eBands[i+1]) - int(m.eBands[i])) << uint(LM)
			partial := celtInnerProdNormShift(X[int(m.eBands[i])<<uint(LM):],
				X[N0+int(m.eBands[i])<<uint(LM):], n)
			minXC = fmin32(minXC, absF32(partial))
		}
		minXC = fmin32(1, absF32(minXC))
		// Mid-side savings estimations based on the LF average, and then on
		// the min correlation.
		logXC := celtLog2(1.001 - mulF32Celt(sum, sum))
		logXC2 := fmax32(0.5*logXC, celtLog2(1.001-mulF32Celt(minXC, minXC)))
		trim += fmax32(-4, mulF32Celt(0.75, logXC))
		*stereoSaving = fmin32(*stereoSaving+0.25, -(0.5 * logXC2))
	}

	// Estimate spectral tilt.
	for c := 0; c < C; c++ {
		for i := 0; i < end-1; i++ {
			diff += mulF32Celt(bandLogE[i+c*m.nbEBands], float32(2+2*i-end))
		}
	}
	diff /= float32(C * (end - 1))
	trim -= fmax32(-2, fmin32(2, (diff+1)/6))
	trim -= surroundTrim
	trim -= 2 * tfEstimate
	if analysis.Valid != 0 {
		trim -= fmax32(-2, fmin32(2, mulF32Celt(2, analysis.TonalitySlope+0.05)))
	}
	trimIndex := int(math.Floor(float64(0.5 + trim)))
	return imax(0, imin(10, trimIndex))
}

// Error codes mirrored from opus_defines.h for the CELT encoder entry point.
const (
	celtBadArg        = -1
	celtInternalError = -3
)

// packetSizeCap mirrors packet_size_cap in celt_encode_with_ec.
const packetSizeCap = 1275

// iminI32 is the int32 counterpart of imin.
func iminI32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

// computeVbr mirrors compute_vbr (non-QEXT, float API enabled).
func computeVbr(m *celtMode, analysis *AnalysisInfo, baseTarget int32, LM int,
	bitrate int32, lastCodedBands, C, intensity, constrainedVbr int, stereoSaving float32,
	totBoost int, tfEstimate float32, pitchChange int, maxDepth float32, lfe, hasSurroundMask int,
	surroundMasking, temporalVbr float32) int32 {

	nbEBands := m.nbEBands
	eBands := m.eBands

	codedBands := lastCodedBands
	if codedBands == 0 {
		codedBands = nbEBands
	}
	codedBins := int(eBands[codedBands]) << uint(LM)
	if C == 2 {
		codedBins += int(eBands[imin(intensity, codedBands)]) << uint(LM)
	}

	target := baseTarget

	if analysis.Valid != 0 && analysis.Activity < 0.4 {
		target -= int32(float32(codedBins<<bitres) * (0.4 - analysis.Activity))
	}
	// Stereo savings.
	if C == 2 {
		codedStereoBands := imin(intensity, codedBands)
		codedStereoDof := (int(eBands[codedStereoBands]) << uint(LM)) - codedStereoBands
		// Maximum fraction of the bits we can save if the signal is mono.
		maxFrac := mulF32Celt(0.8, float32(codedStereoDof)) / float32(codedBins)
		stereoSaving = fmin32(stereoSaving, 1)
		target -= int32(fmin32(mulF32Celt(maxFrac, float32(target)),
			mulF32Celt(stereoSaving-0.1, float32(codedStereoDof<<bitres))))
	}
	// Boost the rate according to dynalloc (minus the dynalloc average for
	// calibration).
	target += int32(totBoost - (19 << uint(LM)))
	// Apply transient boost, compensating for average boost.
	tfCalibration := float32(0.044)
	target += int32(mulF32Celt(tfEstimate-tfCalibration, float32(target)))

	// Apply tonality boost.
	if analysis.Valid != 0 && lfe == 0 {
		// Tonality boost (compensating for the average).
		tonal := fmax32(0, analysis.Tonality-0.15) - 0.12
		tonalTarget := target + int32(float32(codedBins<<bitres)*1.2*tonal)
		if pitchChange != 0 {
			tonalTarget += int32(float32(codedBins<<bitres) * 0.8)
		}
		target = tonalTarget
	}

	if hasSurroundMask != 0 && lfe == 0 {
		surroundTarget := target + int32(surroundMasking*float32(codedBins<<bitres))
		target = imax32(target/4, surroundTarget)
	}

	{
		bins := int(eBands[nbEBands-2]) << uint(LM)
		floorDepth := int32(float32(C*bins<<bitres) * maxDepth)
		floorDepth = imax32(floorDepth, target>>2)
		target = iminI32(target, floorDepth)
	}

	// Make VBR less aggressive for constrained VBR because we can't keep a
	// higher bitrate for long.
	if (hasSurroundMask == 0 || lfe != 0) && constrainedVbr != 0 {
		target = baseTarget + int32(mulF32Celt(0.67, float32(target-baseTarget)))
	}

	if hasSurroundMask == 0 && tfEstimate < 0.2 {
		amount := mulF32Celt(0.0000031, float32(imax(0, imin(32000, 96000-int(bitrate)))))
		tvbrFactor := mulF32Celt(temporalVbr, amount)
		target += int32(mulF32Celt(tvbrFactor, float32(target)))
	}

	// Don't allow more than doubling the rate.
	return iminI32(2*baseTarget, target)
}

// celtEncodeWithEc mirrors celt_encode_with_ec for this fork's default
// configuration (float build, non-QEXT, no RESYNTH). pcm holds CC channels of
// frameSize samples; compressed must have room for nbCompressedBytes (at most
// 1275). It returns the number of bytes written or a negative opus error code.
func celtEncodeWithEc(st *celtEncoder, pcm []float32, frameSize int, compressed []byte, nbCompressedBytes int, enc *ecEnc) int {
	mode := st.mode
	nbEBands := mode.nbEBands
	overlap := mode.overlap
	eBands := mode.eBands
	start := st.start
	end := st.end
	hybrid := 0
	if start != 0 {
		hybrid = 1
	}
	tfEstimate := float32(0)
	if nbCompressedBytes < 2 || pcm == nil {
		return celtBadArg
	}

	frameSize *= st.upsample
	LM := 0
	for ; LM <= mode.maxLM; LM++ {
		if mode.shortMdctSize<<uint(LM) == frameSize {
			break
		}
	}
	if LM > mode.maxLM {
		return celtBadArg
	}
	M := 1 << uint(LM)
	N := M * mode.shortMdctSize
	CC := st.channels
	C := st.streamChannels

	prefilterMem := st.prefilterMem
	oldBandE := st.oldBandE
	oldLogE := st.oldLogE
	oldLogE2 := st.oldLogE2
	energyError := st.energyError

	var tell, tell0Frac int32
	var nbFilledBytes int
	if enc == nil {
		tell0Frac, tell = 1, 1
		nbFilledBytes = 0
	} else {
		tell0Frac = int32(enc.ecTellFrac())
		tell = int32(enc.ecTell())
		nbFilledBytes = int((tell + 4) >> 3)
	}

	// Can't produce more than 1275 output bytes for the main payload.
	nbCompressedBytes = imin(nbCompressedBytes, packetSizeCap)

	var vbrRate int32
	var effectiveBytes int
	if st.vbr != 0 && st.bitrate != opusBitrateMax {
		vbrRate = bitrateToBits(st.bitrate, mode.Fs, int32(frameSize)) << bitres
		effectiveBytes = int(vbrRate >> (3 + bitres))
	} else {
		vbrRate = 0
		tmp := st.bitrate * int32(frameSize)
		if tell > 1 {
			tmp += tell * mode.Fs
		}
		if st.bitrate != opusBitrateMax {
			nb := (tmp + 4*mode.Fs) / (8 * mode.Fs)
			if st.signalling != 0 {
				nb--
			}
			nbCompressedBytes = imax(2, imin(nbCompressedBytes, int(nb)))
			if enc != nil {
				enc.ecEncShrink(uint32(nbCompressedBytes))
			}
		}
		effectiveBytes = nbCompressedBytes - nbFilledBytes
	}
	nbAvailableBytes := nbCompressedBytes - nbFilledBytes
	equivRate := int32(nbCompressedBytes*8*50)<<uint(3-LM) - int32((40*C+20)*((400>>uint(LM))-50))
	if st.bitrate != opusBitrateMax {
		equivRate = iminI32(equivRate, st.bitrate-int32((40*C+20)*((400>>uint(LM))-50)))
	}

	if enc == nil {
		enc = &ecEnc{}
		enc.ecEncInit(compressed[:nbCompressedBytes])
	}

	if vbrRate > 0 && st.constrainedVbr != 0 {
		// Computes the max bit-rate allowed in VBR mode to avoid violating the
		// target rate and buffering.
		vbrBound := vbrRate
		minTell := int32(0)
		if tell == 1 {
			minTell = 2
		}
		maxAllowed := iminI32(imax32(minTell, (vbrRate+vbrBound-st.vbrReservoir)>>(bitres+3)), int32(nbAvailableBytes))
		if maxAllowed < int32(nbAvailableBytes) {
			nbCompressedBytes = nbFilledBytes + int(maxAllowed)
			nbAvailableBytes = int(maxAllowed)
			enc.ecEncShrink(uint32(nbCompressedBytes))
		}
	}
	totalBits := int32(nbCompressedBytes * 8)

	effEnd := end
	if effEnd > mode.effEBands {
		effEnd = mode.effEBands
	}

	sampleMax := fmax32(st.overlapMax, celtMaxAbs16(pcm, CC*(N-overlap)/st.upsample))
	st.overlapMax = celtMaxAbs16(pcm[CC*(N-overlap)/st.upsample:], CC*overlap/st.upsample)
	sampleMax = fmax32(sampleMax, st.overlapMax)
	silence := false
	{
		silence = sampleMax <= 1/float32(uint32(1)<<uint(st.lsbDepth))
		if tell == 1 {
			enc.ecEncBitLogp(boolToInt(silence), 15)
		} else {
			silence = false
		}
		if silence {
			// In VBR mode there is no need to send more than the minimum.
			if vbrRate > 0 {
				nbCompressedBytes = imin(nbCompressedBytes, nbFilledBytes+2)
				effectiveBytes = nbCompressedBytes
				totalBits = int32(nbCompressedBytes * 8)
				nbAvailableBytes = 2
				enc.ecEncShrink(uint32(nbCompressedBytes))
			}
			// Pretend we've filled all the remaining bits with zeros.
			tell = int32(nbCompressedBytes * 8)
			enc.nbitsTotal += int(tell) - enc.ecTell()
		}
	}

	in := make([]float32, CC*(N+overlap))
	needClip := 0
	if st.clip != 0 && sampleMax > 65536 {
		needClip = 1
	}
	for c := 0; c < CC; c++ {
		celtPreemphasis(pcm[c:], in[c*(N+overlap)+overlap:], N, CC, st.upsample,
			mode.preemph, &st.preemphMemE[c], needClip)
		copy(in[c*(N+overlap):c*(N+overlap)+overlap],
			prefilterMem[(1+c)*combFilterMaxPeriod-overlap:(1+c)*combFilterMaxPeriod])
	}

	toneFreq := float32(-1)
	toneishness := float32(0)
	toneFreq = toneDetect(in, CC, N+overlap, &toneishness, mode.Fs)
	isTransient := 0
	shortBlocks := 0
	pitchIndex := combFilterMinPeriod
	gain1 := float32(0)
	tfChan := 0
	weakTransient := 0
	if st.complexity >= 1 && st.lfe == 0 {
		// Reduces the likelihood of energy instability on fricatives at low
		// bitrate in hybrid mode. Real transients on vowels (small SILK
		// quantization offset value) are kept.
		allowWeakTransients := 0
		if hybrid != 0 && effectiveBytes < 15 && st.silkInfo.SignalType != 2 {
			allowWeakTransients = 1
		}
		isTransient = transientAnalysis(in, N+overlap, CC, &tfEstimate, &tfChan,
			allowWeakTransients, &weakTransient, toneFreq, toneishness)
	}
	toneishness = fmin32(toneishness, 1-tfEstimate)
	// Find pitch period and gain.
	prefilterTapset := st.tapsetDecision
	pitchChange := 0
	{
		enabled := 0
		if ((st.lfe != 0 && nbAvailableBytes > 3) || nbAvailableBytes > 12*C) &&
			hybrid == 0 && !silence && tell+16 <= totalBits && st.disablePf == 0 {
			enabled = 1
		}
		qg := 0
		pfOn := runPrefilter(st, in, prefilterMem, CC, N, prefilterTapset, &pitchIndex,
			&gain1, &qg, enabled, st.complexity, tfEstimate, nbAvailableBytes,
			&st.analysis, toneFreq, toneishness)
		if (gain1 > 0.4 || st.prefilterGain > 0.4) &&
			(st.analysis.Valid == 0 || st.analysis.Tonality > 0.3) &&
			(float32(pitchIndex) > 1.26*float32(st.prefilterPeriod) ||
				float32(pitchIndex) < 0.79*float32(st.prefilterPeriod)) {
			pitchChange = 1
		}
		if pfOn == 0 {
			if hybrid == 0 && tell+16 <= totalBits {
				enc.ecEncBitLogp(0, 1)
			}
		} else {
			// This block is not gated by a total bits check only because of
			// the nbAvailableBytes check above.
			enc.ecEncBitLogp(1, 1)
			pitchIndex++
			octave := ecIlog(uint32(pitchIndex)) - 5
			enc.ecEncUint(uint32(octave), 6)
			enc.ecEncBits(uint32(pitchIndex-(16<<uint(octave))), uint(4+octave))
			pitchIndex--
			enc.ecEncBits(uint32(qg), 3)
			enc.ecEncIcdf(prefilterTapset, tapsetIcdf[:], 2)
		}
	}
	transientGotDisabled := 0
	if LM > 0 && enc.ecTell()+3 <= int(totalBits) {
		if isTransient != 0 {
			shortBlocks = M
		}
	} else {
		isTransient = 0
		transientGotDisabled = 1
	}

	freq := make([]float32, CC*N) // interleaved signal MDCTs
	bandE := make([]float32, nbEBands*CC)
	bandLogE := make([]float32, nbEBands*CC)

	secondMdct := 0
	if shortBlocks != 0 && st.complexity >= 8 {
		secondMdct = shortBlocks
	}
	bandLogE2 := make([]float32, C*nbEBands)
	if secondMdct != 0 {
		computeMdcts(mode, 0, in, freq, C, CC, LM, st.upsample)
		computeBandEnergies(mode, freq, bandE, effEnd, C, LM)
		amp2Log2(mode, effEnd, end, bandE, bandLogE2, C)
		for c := 0; c < C; c++ {
			for i := 0; i < end; i++ {
				bandLogE2[nbEBands*c+i] += 0.5 * float32(LM)
			}
		}
	}

	computeMdcts(mode, shortBlocks, in, freq, C, CC, LM, st.upsample)
	if CC == 2 && C == 1 {
		tfChan = 0
	}
	computeBandEnergies(mode, freq, bandE, effEnd, C, LM)

	if st.lfe != 0 {
		for i := 2; i < end; i++ {
			bandE[i] = fmin32(bandE[i], mulF32Celt(1e-4, bandE[0]))
			bandE[i] = fmax32(bandE[i], 1e-15)
		}
	}
	amp2Log2(mode, effEnd, end, bandE, bandLogE, C)

	surroundDynalloc := make([]float32, C*nbEBands)
	surroundMasking := float32(0)
	surroundTrim := float32(0)
	// This computes how much masking takes place between surround channels.
	if hybrid == 0 && st.energyMask != nil && st.lfe == 0 {
		maskEnd := 2
		if st.lastCodedBands > maskEnd {
			maskEnd = st.lastCodedBands
		}
		maskAvg := float32(0)
		diff := float32(0)
		count := 0
		for c := 0; c < C; c++ {
			for i := 0; i < maskEnd; i++ {
				mask := fmax32(fmin32(st.energyMask[nbEBands*c+i], 0.25), -2.0)
				if mask > 0 {
					mask = 0.5 * mask
				}
				maskAvg += mask * float32(int(eBands[i+1])-int(eBands[i]))
				count += int(eBands[i+1]) - int(eBands[i])
				diff += mask * float32(1+2*i-maskEnd)
			}
		}
		maskAvg = maskAvg/float32(count) + 0.2
		diff = diff * 6 / float32(C*(maskEnd-1)*(maskEnd+1)*maskEnd)
		// Again, being conservative.
		diff = 0.5 * diff
		diff = fmax32(fmin32(diff, 0.031), -0.031)
		// Find the band that's in the middle of the coded spectrum.
		midband := 0
		for eBands[midband+1] < eBands[maskEnd]/2 {
			midband++
		}
		countDynalloc := 0
		for i := 0; i < maskEnd; i++ {
			lin := maskAvg + diff*float32(i-midband)
			var unmask float32
			if C == 2 {
				unmask = fmax32(st.energyMask[i], st.energyMask[nbEBands+i])
			} else {
				unmask = st.energyMask[i]
			}
			unmask = fmin32(unmask, 0)
			unmask -= lin
			if unmask > 0.25 {
				surroundDynalloc[i] = unmask - 0.25
				countDynalloc++
			}
		}
		if countDynalloc >= 3 {
			// If we need dynalloc in many bands, it's probably because our
			// initial masking rate was too low.
			maskAvg += 0.25
			if maskAvg > 0 {
				// Something went really wrong in the original calculations,
				// disabling masking.
				maskAvg = 0
				diff = 0
				clear(surroundDynalloc[:maskEnd])
			} else {
				for i := 0; i < maskEnd; i++ {
					surroundDynalloc[i] = fmax32(0, surroundDynalloc[i]-0.25)
				}
			}
		}
		maskAvg += 0.2
		// Convert to 1/64th units used for the trim.
		surroundTrim = 64 * diff
		surroundMasking = maskAvg
	}

	// Temporal VBR (but not for LFE).
	temporalVbr := float32(0)
	if st.lfe == 0 {
		follow := float32(-10)
		frameAvg := float32(0)
		offset := float32(0)
		if shortBlocks != 0 {
			offset = 0.5 * float32(LM)
		}
		for i := start; i < end; i++ {
			follow = fmax32(follow-1, bandLogE[i]-offset)
			if C == 2 {
				follow = fmax32(follow, bandLogE[i+nbEBands]-offset)
			}
			frameAvg += follow
		}
		frameAvg /= float32(end - start)
		temporalVbr = frameAvg - st.specAvg
		temporalVbr = fmin32(3, fmax32(-1.5, temporalVbr))
		st.specAvg += mulF32Celt(0.02, temporalVbr)
	}

	if secondMdct == 0 {
		copy(bandLogE2, bandLogE[:C*nbEBands])
	}

	// Last chance to catch any transient we might have missed in the time-domain
	// analysis.
	if LM > 0 && enc.ecTell()+3 <= int(totalBits) && isTransient == 0 &&
		st.complexity >= 5 && st.lfe == 0 && hybrid == 0 {
		if patchTransientDecision(bandLogE, oldBandE, nbEBands, start, end, C) {
			isTransient = 1
			shortBlocks = M
			computeMdcts(mode, shortBlocks, in, freq, C, CC, LM, st.upsample)
			computeBandEnergies(mode, freq, bandE, effEnd, C, LM)
			amp2Log2(mode, effEnd, end, bandE, bandLogE, C)
			// Compensate for the scaling of short vs long mdcts.
			for c := 0; c < C; c++ {
				for i := 0; i < end; i++ {
					bandLogE2[nbEBands*c+i] += 0.5 * float32(LM)
				}
			}
			tfEstimate = 0.2
		}
	}

	if LM > 0 && enc.ecTell()+3 <= int(totalBits) {
		enc.ecEncBitLogp(isTransient, 3)
	}

	X := make([]float32, C*N) // interleaved normalised MDCTs
	// Band normalisation.
	normaliseBands(mode, freq, X, bandE, effEnd, C, M)

	enableTfAnalysis := effectiveBytes >= 15*C && hybrid == 0 && st.complexity >= 2 &&
		st.lfe == 0 && toneishness < 0.98

	offsets := make([]int, nbEBands)
	importance := make([]int, nbEBands)
	spreadWeight := make([]int, nbEBands)

	var totBoost int32
	maxDepth := dynallocAnalysis(bandLogE, bandLogE2, oldBandE, nbEBands, start, end, C,
		offsets, st.lsbDepth, mode.logN, isTransient, st.vbr, st.constrainedVbr, eBands,
		LM, effectiveBytes, &totBoost, st.lfe, surroundDynalloc, &st.analysis, importance,
		spreadWeight, toneFreq, toneishness)

	tfRes := make([]int, nbEBands)
	tfSelect := 0
	// Disable variable tf resolution for hybrid and at very low bitrate.
	if enableTfAnalysis {
		lambda := imax(80, 20480/effectiveBytes+2)
		tfSelect = tfAnalysis(mode, effEnd, isTransient, tfRes, lambda, X, N, LM,
			tfEstimate, tfChan, importance)
		for i := effEnd; i < end; i++ {
			tfRes[i] = tfRes[effEnd-1]
		}
	} else if hybrid != 0 && weakTransient != 0 {
		for i := 0; i < end; i++ {
			tfRes[i] = 1
		}
		tfSelect = 0
	} else if hybrid != 0 && effectiveBytes < 15 && st.silkInfo.SignalType != 2 {
		// For low-bitrate hybrid, force temporal resolution to 5 ms rather
		// than 2.5 ms.
		for i := 0; i < end; i++ {
			tfRes[i] = 0
		}
		tfSelect = isTransient
	} else {
		for i := 0; i < end; i++ {
			tfRes[i] = isTransient
		}
		tfSelect = 0
	}

	errorE := make([]float32, C*nbEBands)
	for c := 0; c < C; c++ {
		for i := start; i < end; i++ {
			// When the energy is stable, slightly bias energy quantization
			// towards the previous error to make the gain more stable.
			if absF32(bandLogE[i+c*nbEBands]-oldBandE[i+c*nbEBands]) < 2 {
				bandLogE[i+c*nbEBands] -= mulF32Celt(0.25, energyError[i+c*nbEBands])
			}
		}
	}
	quantCoarseEnergy(mode, start, end, effEnd, bandLogE, oldBandE,
		uint32(totalBits), errorE, enc, C, LM, nbAvailableBytes, st.forceIntra,
		&st.delayedIntra, boolToInt(st.complexity >= 4), st.lossRate, st.lfe)

	tfEncode(start, end, isTransient, tfRes, LM, tfSelect, enc)

	if enc.ecTell()+4 <= int(totalBits) {
		if st.lfe != 0 {
			st.tapsetDecision = 0
			st.spreadDecision = spreadNormal
		} else if hybrid != 0 {
			if st.complexity == 0 {
				st.spreadDecision = spreadNone
			} else if isTransient != 0 {
				st.spreadDecision = spreadNormal
			} else {
				st.spreadDecision = spreadAggressive
			}
		} else if shortBlocks != 0 || st.complexity < 3 || nbAvailableBytes < 10*C {
			if st.complexity == 0 {
				st.spreadDecision = spreadNone
			} else {
				st.spreadDecision = spreadNormal
			}
		} else {
			st.spreadDecision = spreadingDecision(mode, X, &st.tonalAverage,
				st.spreadDecision, &st.hfAverage, &st.tapsetDecision,
				boolToInt(pitchIndex != 0 && shortBlocks == 0), effEnd, C, M, spreadWeight)
		}
		enc.ecEncIcdf(st.spreadDecision, spreadIcdf[:], 5)
	} else {
		st.spreadDecision = spreadNormal
	}
	_ = surroundMasking
	_ = surroundTrim

	// For LFE, everything interesting is in the first band.
	if st.lfe != 0 {
		offsets[0] = imin(8, effectiveBytes/3)
	}
	cap := make([]int, nbEBands)
	initCaps(mode, cap, LM, C)

	dynallocLogp := 6
	totalBits <<= bitres
	totalBoost := int32(0)
	tell = int32(enc.ecTellFrac())
	for i := start; i < end; i++ {
		width := C * (int(eBands[i+1]) - int(eBands[i])) << uint(LM)
		// quanta is 6 bits, but no more than 1 bit/sample and no less than
		// 1/8 bit/sample.
		quanta := imin(width<<bitres, imax(6<<bitres, width))
		dynallocLoopLogp := dynallocLogp
		boost := 0
		j := 0
		for tell+int32(dynallocLoopLogp<<bitres) < totalBits-totalBoost && boost < cap[i] {
			flag := 0
			if j < offsets[i] {
				flag = 1
			}
			enc.ecEncBitLogp(flag, uint32(dynallocLoopLogp))
			tell = int32(enc.ecTellFrac())
			if flag == 0 {
				break
			}
			boost += quanta
			totalBoost += int32(quanta)
			dynallocLoopLogp = 1
			j++
		}
		// Making dynalloc more likely.
		if j != 0 {
			dynallocLogp = imax(2, dynallocLogp-1)
		}
		offsets[i] = boost
	}

	dualStereo := 0
	if C == 2 {
		intensityThresholds := [21]float32{
			1, 2, 3, 4, 5, 6, 7, 8, 16, 24, 36, 44, 50, 56, 62, 67, 72, 79, 88, 106, 134}
		intensityHysteresis := [21]float32{
			1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 2, 2, 3, 3, 4, 5, 6, 8, 8}

		// Always use MS for 2.5 ms frames until we can do a better analysis.
		if LM != 0 {
			dualStereo = stereoAnalysis(mode, X, LM, N)
		}

		st.intensity = hysteresisDecision(float32(equivRate/1000), intensityThresholds[:],
			intensityHysteresis[:], 21, st.intensity)
		st.intensity = imin(end, imax(start, st.intensity))
	}

	allocTrim := 5
	if tell+int32(6<<bitres) <= totalBits-totalBoost {
		if start > 0 || st.lfe != 0 {
			st.stereoSaving = 0
			allocTrim = 5
		} else {
			allocTrim = allocTrimAnalysis(mode, X, bandLogE, end, LM, C, N,
				&st.analysis, &st.stereoSaving, tfEstimate, st.intensity, surroundTrim,
				equivRate)
		}
		enc.ecEncIcdf(allocTrim, trimIcdf[:], 7)
		tell = int32(enc.ecTellFrac())
	}

	// In VBR mode the frame size must not be reduced so much that it would
	// result in the encoder running out of bits. The margin of 2 bytes ensures
	// that none of the bust-prevention logic in the decoder has triggered so
	// far.
	minAllowed := ((tell + totalBoost + (1 << (bitres + 3)) - 1) >> (bitres + 3)) + 2
	if hybrid != 0 {
		minAllowed = imax32(minAllowed, (tell0Frac+(37<<bitres)+totalBoost+(1<<(bitres+3))-1)>>(bitres+3))
	}
	// Variable bitrate.
	if vbrRate > 0 {
		lmDiff := mode.maxLM - LM
		// Don't attempt to use more than 510 kb/s, even for frames smaller
		// than 20 ms.
		nbCompressedBytes = imin(nbCompressedBytes, packetSizeCap>>uint(3-LM))
		var baseTarget int32
		if hybrid == 0 {
			baseTarget = vbrRate - (int32(40*C+20) << bitres)
		} else {
			baseTarget = imax32(0, vbrRate-(int32(9*C+4)<<bitres))
		}

		if st.constrainedVbr != 0 {
			baseTarget += st.vbrOffset >> uint(lmDiff)
		}

		var target int32
		if hybrid == 0 {
			target = computeVbr(mode, &st.analysis, baseTarget, LM, equivRate,
				st.lastCodedBands, C, st.intensity, st.constrainedVbr, st.stereoSaving,
				int(totBoost), tfEstimate, pitchChange, maxDepth, st.lfe,
				boolToInt(st.energyMask != nil), surroundMasking, temporalVbr)
		} else {
			target = baseTarget
			// Tonal frames (offset<100) need more bits than noisy ones.
			if st.silkInfo.Offset < 100 {
				target += 12 << bitres >> uint(3-LM)
			}
			if st.silkInfo.Offset > 100 {
				target -= 18 << bitres >> uint(3-LM)
			}
			// Boost transients and vowels with significant temporal spikes.
			target += int32(mulF32Celt(tfEstimate-0.25, float32(50<<bitres)))
			// Make sure a strong transient has enough bits for the first two
			// bands so that it can use folding rather than noise.
			if tfEstimate > 0.7 && target < 50<<bitres {
				target = 50 << bitres
			}
		}
		// The current offset is removed from the target and the space used so
		// far is added.
		target = target + tell

		nbAvailableBytes = int((target + (1 << (bitres + 2))) >> (bitres + 3))
		nbAvailableBytes = imax(int(minAllowed), nbAvailableBytes)
		nbAvailableBytes = imin(nbCompressedBytes, nbAvailableBytes)

		// By how much did we "miss" the target on that frame.
		delta := target - vbrRate

		target = int32(nbAvailableBytes) << (bitres + 3)

		// If the frame is silent we don't adjust our drift, otherwise the
		// encoder will shoot to very high rates after hitting a span of
		// silence.
		if silence {
			nbAvailableBytes = 2
			target = 2 * 8 << bitres
			delta = 0
		}

		var alpha float32
		if st.vbrCount < 970 {
			st.vbrCount++
			alpha = 1 / float32(st.vbrCount+20)
		} else {
			alpha = 0.001
		}
		// How many bits have we used in excess of what we're allowed.
		if st.constrainedVbr != 0 {
			st.vbrReservoir += target - vbrRate
		}
		// Compute the offset we need to apply in order to reach the target.
		if st.constrainedVbr != 0 {
			inner := delta*int32(1<<uint(lmDiff)) - st.vbrOffset - st.vbrDrift
			st.vbrDrift += int32(mulF32Celt(alpha, float32(inner)))
			st.vbrOffset = -st.vbrDrift
		}

		if st.constrainedVbr != 0 && st.vbrReservoir < 0 {
			// We're under the min value -- increase rate.
			adjust := int(-st.vbrReservoir) / (8 << bitres)
			// Unless we're just coding silence.
			if !silence {
				nbAvailableBytes += adjust
			}
			st.vbrReservoir = 0
		}
		nbCompressedBytes = imin(nbCompressedBytes, nbAvailableBytes)
		// This moves the raw bits to take into account the new compressed size.
		enc.ecEncShrink(uint32(nbCompressedBytes))
	}

	// Bit allocation.
	bits := int32(nbCompressedBytes*8)<<bitres - int32(enc.ecTellFrac()) - 1
	var antiCollapseRsv int32
	if isTransient != 0 && LM >= 2 && bits >= int32((LM+2)<<bitres) {
		antiCollapseRsv = 1 << bitres
	}
	bits -= antiCollapseRsv
	signalBandwidth := end - 1
	if st.analysis.Valid != 0 {
		var minBandwidth int
		switch {
		case equivRate < int32(32000*C):
			minBandwidth = 13
		case equivRate < int32(48000*C):
			minBandwidth = 16
		case equivRate < int32(60000*C):
			minBandwidth = 18
		case equivRate < int32(80000*C):
			minBandwidth = 19
		default:
			minBandwidth = 20
		}
		signalBandwidth = imax(st.analysis.Bandwidth, minBandwidth)
	}
	if st.lfe != 0 {
		signalBandwidth = 1
	}
	fineQuant := make([]int, nbEBands)
	pulses := make([]int, nbEBands)
	finePriority := make([]int, nbEBands)
	var balance int32
	codedBands := cltComputeAllocation(mode, start, end, offsets, cap, allocTrim,
		&st.intensity, &dualStereo, bits, &balance, pulses, fineQuant, finePriority,
		C, LM, enc, true, st.lastCodedBands, signalBandwidth)
	if st.lastCodedBands != 0 {
		st.lastCodedBands = imin(st.lastCodedBands+1, imax(st.lastCodedBands-1, codedBands))
	} else {
		st.lastCodedBands = codedBands
	}

	quantFineEnergy(mode, start, end, oldBandE, errorE, nil, fineQuant, enc, C)
	for i := 0; i < nbEBands*CC; i++ {
		energyError[i] = 0
	}

	// Residual quantisation.
	collapseMasks := make([]byte, C*nbEBands)
	var Y []float32
	if C == 2 {
		Y = X[N:]
	}
	st.rng = quantAllBands(true, mode, start, end, X, Y, collapseMasks, bandE, pulses,
		shortBlocks, st.spreadDecision, dualStereo, st.intensity, tfRes,
		int32(nbCompressedBytes*(8<<bitres))-antiCollapseRsv, balance, enc, LM, codedBands,
		st.rng, st.complexity, st.disableInv)

	if antiCollapseRsv > 0 {
		antiCollapseOn := 0
		if st.consecTransient < 2 {
			antiCollapseOn = 1
		}
		enc.ecEncBits(uint32(antiCollapseOn), 1)
	}
	quantEnergyFinalise(mode, start, end, oldBandE, errorE, fineQuant, finePriority,
		nbCompressedBytes*8-enc.ecTell(), enc, C)
	for c := 0; c < C; c++ {
		for i := start; i < end; i++ {
			energyError[i+c*nbEBands] = fmax32(-0.5, fmin32(0.5, errorE[i+c*nbEBands]))
		}
	}
	if silence {
		for i := 0; i < C*nbEBands; i++ {
			oldBandE[i] = -28
		}
	}

	st.prefilterPeriod = pitchIndex
	st.prefilterGain = gain1
	st.prefilterTapset = prefilterTapset

	if CC == 2 && C == 1 {
		copy(oldBandE[nbEBands:], oldBandE[:nbEBands])
	}

	if isTransient == 0 {
		copy(oldLogE2, oldLogE[:CC*nbEBands])
		copy(oldLogE, oldBandE[:CC*nbEBands])
	} else {
		for i := 0; i < CC*nbEBands; i++ {
			oldLogE[i] = fmin32(oldLogE[i], oldBandE[i])
		}
	}
	// In case start or end were to change.
	for c := 0; c < CC; c++ {
		for i := 0; i < start; i++ {
			oldBandE[c*nbEBands+i] = 0
			oldLogE[c*nbEBands+i] = -28
			oldLogE2[c*nbEBands+i] = -28
		}
		for i := end; i < nbEBands; i++ {
			oldBandE[c*nbEBands+i] = 0
			oldLogE[c*nbEBands+i] = -28
			oldLogE2[c*nbEBands+i] = -28
		}
	}

	if isTransient != 0 || transientGotDisabled != 0 {
		st.consecTransient++
	} else {
		st.consecTransient = 0
	}
	st.rng = enc.rng

	// If there's any room left (can only happen for very high rates), it's
	// already filled with zeros.
	enc.ecEncDone()
	if enc.ecGetError() != 0 {
		return celtInternalError
	}
	return nbCompressedBytes
}
