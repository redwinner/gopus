package celt

// Port of the decoder-side packet loss concealment from celt/celt_decoder.c
// (celt_plc_pitch_search, celt_decode_lost) for the floating-point build,
// excluding the DEEP_PLC / DRED / QEXT paths.
//
// Note on the fixed-point macros used by the C code: in the float build
// SHR32/SHL32/PSHR32/MULT16_16_Q15/Q15ONE/GCONST are identities, so the
// expressions below reduce to plain float arithmetic. In particular
// `frac_div32(SHR32(E1,1), E2)` is E1/E2, not E1/(2*E2).

// Frame types (FRAME_*).
const (
	frameNone        = 0
	frameNormal      = 1
	framePlcNoise    = 2
	framePlcPeriodic = 3
)

// celtPlcPitchSearch mirrors celt_plc_pitch_search.
func celtPlcPitchSearch(decodeMem [][]float32, C int) int {
	lp := make([]float32, decPitchBufSize>>1)
	pitchDownsample(decodeMem, lp, decPitchBufSize>>1, C, 2)
	pitchIndex := 0
	pitchSearch(lp[plcPitchLagMax>>1:], lp,
		decPitchBufSize-plcPitchLagMax, plcPitchLagMax-plcPitchLagMin, &pitchIndex)
	return plcPitchLagMax - pitchIndex
}

// celtDecodeLost mirrors celt_decode_lost: fills the current frame in the
// decode memory using either noise-based or pitch-based concealment.
func celtDecodeLost(st *celtDecoder, N, LM int) {
	C := st.channels
	decodeBufSize := decPitchBufSize
	mode := st.mode
	nbEBands := mode.nbEBands
	overlap := mode.overlap
	eBands := mode.eBands
	start := st.start
	end := st.end

	decodeMem := make([][]float32, C)
	outSyn := make([][]float32, C)
	for c := 0; c < C; c++ {
		decodeMem[c] = st.decodeMem[c*(decodeBufSize+overlap):]
		outSyn[c] = decodeMem[c][decodeBufSize-N:]
	}

	lossDuration := st.lossDuration
	currFrameType := framePlcPeriodic
	if st.plcDuration >= 40 || start != 0 || st.skipPlc != 0 {
		currFrameType = framePlcNoise
	}

	if currFrameType == framePlcNoise {
		// Noise-based PLC/CNG.
		X := make([]float32, C*N)
		effEnd := imax(start, imin(end, mode.effEBands))
		for c := 0; c < C; c++ {
			copy(decodeMem[c][:decodeBufSize-N+overlap],
				decodeMem[c][N:decodeBufSize-N+overlap+N])
		}

		if st.prefilterAndFold != 0 {
			prefilterAndFold(st, N)
		}

		// Energy decay.
		decay := float32(uint(1)<<uint(LM)) * 0.0625
		if st.lastFrameType != framePlcNoise {
			decay += fmax32(1.0, float32(imin(160, lossDuration))*0.0625)
		}
		for c := 0; c < C; c++ {
			for i := start; i < end; i++ {
				idx := c*nbEBands + i
				st.oldBandE[idx] = fmax32(st.backgroundLogE[idx], st.oldBandE[idx]-decay)
			}
		}
		seed := st.rng
		for c := 0; c < C; c++ {
			for i := start; i < effEnd; i++ {
				boffs := N*c + int(eBands[i])<<uint(LM)
				blen := (int(eBands[i+1]) - int(eBands[i])) << uint(LM)
				for j := 0; j < blen; j++ {
					seed = celtLcgRand(seed)
					// C: SHL32((celt_norm)((opus_int32)seed>>20), NORM_SHIFT-14)
					// — arithmetic shift on the signed value, shift is a no-op.
					X[boffs+j] = float32(int32(seed) >> 20)
				}
				renormaliseVector(X[boffs:boffs+blen], blen, 1.0)
			}
		}
		st.rng = seed

		celtSynthesis(mode, X, outSyn, st.oldBandE, start, effEnd, C, C, 0, LM, st.downsample, false)

		// Run the postfilter with the last parameters.
		for c := 0; c < C; c++ {
			st.postfilterPeriod = imax(st.postfilterPeriod, combFilterMinPeriod)
			st.postfilterPeriodOld = imax(st.postfilterPeriodOld, combFilterMinPeriod)
			combFilter(outSyn[c], decodeMem[c], decodeBufSize-N,
				st.postfilterPeriodOld, st.postfilterPeriod, mode.shortMdctSize,
				st.postfilterGainOld, st.postfilterGain, st.postfilterTapsetOld, st.postfilterTapset,
				mode.window, overlap)
			if LM != 0 {
				combFilter(outSyn[c][mode.shortMdctSize:], decodeMem[c], decodeBufSize-N+mode.shortMdctSize,
					st.postfilterPeriod, st.postfilterPeriod, N-mode.shortMdctSize,
					st.postfilterGain, st.postfilterGain, st.postfilterTapset, st.postfilterTapset,
					mode.window, overlap)
			}
		}
		st.postfilterPeriodOld = st.postfilterPeriod
		st.postfilterGainOld = st.postfilterGain
		st.postfilterTapsetOld = st.postfilterTapset

		st.prefilterAndFold = 0
		// Skip regular PLC until we get two consecutive packets.
		st.skipPlc = 1
	} else {
		// Pitch-based PLC.
		window := mode.window
		fade := float32(1.0) // Q15ONE
		pitchIndex := 0
		if st.lastFrameType != framePlcPeriodic {
			st.lastPitchIndex = celtPlcPitchSearch(decodeMem, C)
			pitchIndex = st.lastPitchIndex
		} else {
			pitchIndex = st.lastPitchIndex
			if st.plcDuration*mode.shortMdctSize >= pitchIndex {
				fade = 0.8
			}
		}

		// We want the excitation for 2 pitch periods in order to look for a
		// decaying signal, and at least max_period to search for pitch multiples.
		excLength := imax(maxPeriod, 2*pitchIndex)

		exc := make([]float32, excLength)
		oldOverlap := make([]float32, overlap>>1)
		etmp := make([]float32, overlap)

		for c := 0; c < C; c++ {
			pitchIndex = st.lastPitchIndex
			buf := decodeMem[c]

			// sigFull holds CELT_LPC_ORDER history samples before sigBase,
			// mirroring C's `sig = _sig + CELT_LPC_ORDER`.
			sigFull := make([]float32, excLength+celtLpcOrder)
			for i := 0; i < excLength+celtLpcOrder; i++ {
				sigFull[i] = buf[decodeBufSize-excLength-celtLpcOrder+i]
			}
			sigBase := celtLpcOrder

			if st.lastFrameType != framePlcPeriodic {
				ac := make([]float32, celtLpcOrder+1)
				// Compute LPC coefficients for the last max_period samples before
				// the first loss so we can work in the excitation-filter domain.
				celtAutocorr(sigFull[sigBase+excLength-maxPeriod:], ac, window, overlap, celtLpcOrder, maxPeriod)
				// Add a noise floor of -40 dB.
				ac[0] *= 1.0001
				// Use lag windowing to stabilize the Levinson-Durbin recursion.
				for i := 1; i <= celtLpcOrder; i++ {
					ac[i] -= float32(float32(ac[i]*(0.008*0.008))*float32(i)) * float32(i)
				}
				celtLpc(st.lpc[c*celtLpcOrder:], ac, celtLpcOrder)
			}
			// Convert to the excitation domain using the LPC history.
			celtFir(sigFull, sigBase, st.lpc[c*celtLpcOrder:], exc, excLength, celtLpcOrder)

			var decay float32
			if st.lastFrameType != framePlcPeriodic {
				// Check if the waveform is decaying, and if so how fast.
				E1 := float32(1)
				E2 := float32(1)
				for i := 0; i < pitchIndex; i++ {
					e := exc[excLength-pitchIndex+i]
					E1 += float32(e * e)
					e = exc[excLength-2*pitchIndex+i]
					E2 += float32(e * e)
				}
				E1 = fmin32(E1, E2)
				decay = celtSqrt(E1 / E2)
				st.plcDecay[c] = decay
			} else {
				decay = st.plcDecay[c]
			}

			// Use a large integer multiple of the pitch period to avoid repeating
			// a short sequence too many times, stopping before any >6 dB change.
			{
				E0 := float32(1)
				K := excLength / pitchIndex
				for i := 0; i < pitchIndex; i++ {
					e := exc[excLength-pitchIndex+i]
					E0 += float32(e * e)
				}
				k := 0
				for k = 2; k <= K; k++ {
					Ek := float32(1)
					for i := 0; i < pitchIndex; i++ {
						e := exc[excLength-k*pitchIndex+i]
						Ek += float32(e * e)
					}
					if Ek < 0.25*E0 || E0 < 0.25*Ek {
						break
					}
				}
				pitchIndex *= k - 1
			}

			// Save the folded right-overlap tail from the previous MDCT frame
			// before moving the decoder memory one frame to the left.
			if st.lastFrameType == frameNormal {
				copy(oldOverlap, buf[decodeBufSize:decodeBufSize+(overlap>>1)])
			}
			copy(buf[:decodeBufSize-N], buf[N:decodeBufSize-N+N])

			// Extrapolate from the end of the excitation with a period of
			// "pitchIndex", scaling down each period by "decay".
			extrapolationOffset := excLength - pitchIndex
			// Cover a complete MDCT window (including overlap/2 on both sides).
			extrapolationLen := N + overlap
			attenuation := fade * decay
			S1 := float32(0)
			j := 0
			for i := 0; i < extrapolationLen; i++ {
				if j >= pitchIndex {
					j -= pitchIndex
					attenuation *= decay
				}
				buf[decodeBufSize-N+i] = attenuation * exc[extrapolationOffset+j]
				tmp := attenuation * sigFull[sigBase+extrapolationOffset+j]
				S1 += float32(tmp * tmp)
				j++
			}
			{
				var lpcMem [celtLpcOrder]float32
				// Copy the last decoded samples (prior to the overlap region) to
				// the synthesis filter memory so we have a continuous signal.
				for i := 0; i < celtLpcOrder; i++ {
					lpcMem[i] = buf[decodeBufSize-N-1-i]
				}
				// Apply the synthesis filter to convert the excitation back into
				// the signal domain.
				region := buf[decodeBufSize-N : decodeBufSize-N+extrapolationLen]
				celtIir(region, st.lpc[c*celtLpcOrder:], region, extrapolationLen, celtLpcOrder, lpcMem[:])
			}

			// Check if the synthesis energy is higher than expected, which can
			// happen with signal changes during our window. If so, attenuate.
			{
				S2 := float32(0)
				for i := 0; i < extrapolationLen; i++ {
					tmp := buf[decodeBufSize-N+i]
					S2 += float32(tmp * tmp)
				}
				// This checks for an "explosion" in the synthesis (and catches
				// NaNs from the IIR filter at the same time).
				if !(S1 > 0.2*S2) {
					for i := 0; i < extrapolationLen; i++ {
						buf[decodeBufSize-N+i] = 0
					}
				} else if S1 < S2 {
					// C: frac_div32(SHR32(S1,1)+1, S2+1) == (S1+1)/(S2+1) in float.
					ratio := celtSqrt((S1 + 1) / (S2 + 1))
					for i := 0; i < overlap; i++ {
						tmpG := float32(1.0) - window[i]*(float32(1.0)-ratio)
						buf[decodeBufSize-N+i] *= tmpG
					}
					for i := overlap; i < extrapolationLen; i++ {
						buf[decodeBufSize-N+i] *= ratio
					}
				}
			}

			if st.lastFrameType == frameNormal {
				combFilter(etmp, buf, decodeBufSize-N,
					st.postfilterPeriodOld, st.postfilterPeriodOld, overlap,
					-st.postfilterGainOld, -st.postfilterGainOld,
					st.postfilterTapsetOld, st.postfilterTapsetOld, nil, 0)
				for i := 0; i < overlap/2; i++ {
					w1 := window[i]
					w2 := window[overlap-1-i]
					x2 := oldOverlap[i]
					x1 := w2*etmp[overlap-1-i] - w1*etmp[i]
					buf[decodeBufSize-N+i] = w2*x2 - w1*x1
					buf[decodeBufSize-N+overlap-1-i] = w1*x2 + w2*x1
				}
				combFilter(buf[decodeBufSize-N:], buf, decodeBufSize-N,
					st.postfilterPeriodOld, st.postfilterPeriodOld, overlap,
					st.postfilterGainOld, st.postfilterGainOld,
					st.postfilterTapsetOld, st.postfilterTapsetOld, nil, 0)
			}
		}

		st.prefilterAndFold = 1
	}

	// Saturate to something large to avoid wrap-around.
	st.lossDuration = imin(10000, lossDuration+(1<<uint(LM)))
	st.plcDuration = imin(10000, st.plcDuration+(1<<uint(LM)))
	st.lastFrameType = currFrameType
}
