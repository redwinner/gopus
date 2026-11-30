package celt

// Port of celt/pitch.c for the floating-point build (decoder-side pitch
// processing: pitch_downsample, pitch_search, celt_pitch_xcorr) and of the
// encoder-side remove_doubling.

// celtPitchXcorr mirrors celt_pitch_xcorr_c (float build).
func celtPitchXcorr(x, y []float32, xcorr []float32, len, maxPitch int) {
	for i := 0; i < maxPitch; i++ {
		xcorr[i] = celtInnerProd(x, y[i:], len)
	}
}

// findBestPitch mirrors find_best_pitch (float build).
func findBestPitch(xcorr []float32, y []float32, len, maxPitch int, bestPitch *[2]int) {
	syy := float32(1)
	var bestNum [2]float32
	var bestDen [2]float32
	bestNum[0] = -1
	bestNum[1] = -1
	bestDen[0] = 0
	bestDen[1] = 0
	bestPitch[0] = 0
	bestPitch[1] = 1
	for j := 0; j < len; j++ {
		syy += mulF32Celt(y[j], y[j])
	}
	for i := 0; i < maxPitch; i++ {
		if xcorr[i] > 0 {
			num := xcorr[i] * 1e-12
			num = num * num
			if num*bestDen[1] > bestNum[1]*syy {
				if num*bestDen[0] > bestNum[0]*syy {
					bestNum[1] = bestNum[0]
					bestDen[1] = bestDen[0]
					bestPitch[1] = bestPitch[0]
					bestNum[0] = num
					bestDen[0] = syy
					bestPitch[0] = i
				} else {
					bestNum[1] = num
					bestDen[1] = syy
					bestPitch[1] = i
				}
			}
		}
		syy += mulF32Celt(y[i+len], y[i+len]) - mulF32Celt(y[i], y[i])
		if syy < 1 {
			syy = 1
		}
	}
}

// pitchDownsample mirrors pitch_downsample (float build).
func pitchDownsample(x [][]float32, xLp []float32, len, C, factor int) {
	offset := factor / 2
	for i := 1; i < len; i++ {
		xLp[i] = mulF32Celt(0.25, x[0][factor*i-offset]) + mulF32Celt(0.25, x[0][factor*i+offset]) + mulF32Celt(0.5, x[0][factor*i])
	}
	xLp[0] = mulF32Celt(0.25, x[0][offset]) + mulF32Celt(0.5, x[0][0])
	if C == 2 {
		for i := 1; i < len; i++ {
			xLp[i] += mulF32Celt(0.25, x[1][factor*i-offset]) + mulF32Celt(0.25, x[1][factor*i+offset]) + mulF32Celt(0.5, x[1][factor*i])
		}
		xLp[0] += mulF32Celt(0.25, x[1][offset]) + mulF32Celt(0.5, x[1][0])
	}

	ac := make([]float32, 5)
	celtAutocorr(xLp, ac, nil, 0, 4, len)

	// Noise floor -40 dB.
	ac[0] *= 1.0001
	// Lag windowing.
	for i := 1; i <= 4; i++ {
		c := 0.008 * float32(i)
		ac[i] -= mulF32Celt(mulF32Celt(ac[i], c), c)
	}

	lpc := make([]float32, 4)
	celtLpc(lpc, ac, 4)
	tmp := float32(1)
	for i := 0; i < 4; i++ {
		tmp = 0.9 * tmp
		lpc[i] = lpc[i] * tmp
	}
	// Add a zero.
	var lpc2 [5]float32
	c1 := float32(0.8)
	lpc2[0] = lpc[0] + 0.8
	lpc2[1] = lpc[1] + mulF32Celt(c1, lpc[0])
	lpc2[2] = lpc[2] + mulF32Celt(c1, lpc[1])
	lpc2[3] = lpc[3] + mulF32Celt(c1, lpc[2])
	lpc2[4] = mulF32Celt(c1, lpc[3])
	celtFir5(xLp, lpc2[:], len)
}

// celtFir5 mirrors celt_fir5 (float build).
func celtFir5(x []float32, num []float32, N int) {
	num0, num1, num2, num3, num4 := num[0], num[1], num[2], num[3], num[4]
	var mem0, mem1, mem2, mem3, mem4 float32
	for i := 0; i < N; i++ {
		sum := x[i]
		sum += mulF32Celt(num0, mem0)
		sum += mulF32Celt(num1, mem1)
		sum += mulF32Celt(num2, mem2)
		sum += mulF32Celt(num3, mem3)
		sum += mulF32Celt(num4, mem4)
		mem4 = mem3
		mem3 = mem2
		mem2 = mem1
		mem1 = mem0
		mem0 = x[i]
		x[i] = sum
	}
}

// pitchSearch mirrors pitch_search (float build).
func pitchSearch(xLp, y []float32, len, maxPitch int, pitch *int) {
	var bestPitch [2]int
	lag := len + maxPitch
	len4 := len >> 2
	lag4 := lag >> 2
	xLp4 := make([]float32, len4)
	yLp4 := make([]float32, lag4)
	xcorr := make([]float32, maxPitch>>1)

	for j := 0; j < len4; j++ {
		xLp4[j] = xLp[2*j]
	}
	for j := 0; j < lag4; j++ {
		yLp4[j] = y[2*j]
	}

	// Coarse search with 4x decimation.
	celtPitchXcorr(xLp4, yLp4, xcorr, len4, maxPitch>>2)
	findBestPitch(xcorr, yLp4, len4, maxPitch>>2, &bestPitch)

	// Finer search with 2x decimation.
	for i := 0; i < maxPitch>>1; i++ {
		xcorr[i] = 0
		if abs(i-2*bestPitch[0]) > 2 && abs(i-2*bestPitch[1]) > 2 {
			continue
		}
		xcorr[i] = fmax32(-1, celtInnerProd(xLp, y[i:], len>>1))
	}
	findBestPitch(xcorr, y, len>>1, maxPitch>>1, &bestPitch)

	// Refine by pseudo-interpolation.
	offset := 0
	if bestPitch[0] > 0 && bestPitch[0] < (maxPitch>>1)-1 {
		a := xcorr[bestPitch[0]-1]
		b := xcorr[bestPitch[0]]
		c := xcorr[bestPitch[0]+1]
		if (c - a) > 0.7*(b-a) {
			offset = 1
		} else if (a - c) > 0.7*(b-c) {
			offset = -1
		} else {
			offset = 0
		}
	}
	*pitch = 2*bestPitch[0] - offset
}

// secondCheck mirrors the second_check table used by remove_doubling.
var secondCheck = [16]int{0, 0, 3, 2, 3, 2, 5, 2, 3, 2, 3, 2, 5, 2, 3, 2}

// dualInnerProd mirrors dual_inner_prod_c (float build).
func dualInnerProd(x, y01, y02 []float32, N int, xy1, xy2 *float32) {
	var a, b float32
	for i := 0; i < N; i++ {
		a += mulF32Celt(x[i], y01[i])
		b += mulF32Celt(x[i], y02[i])
	}
	*xy1 = a
	*xy2 = b
}

// computePitchGain mirrors the float-build compute_pitch_gain.
func computePitchGain(xy, xx, yy float32) float32 {
	return xy / celtSqrt(1+mulF32Celt(xx, yy))
}

// removeDoubling mirrors remove_doubling (float build). x is the pitch buffer
// (pitch_buf in run_prefilter); C's `x += maxperiod` after halving is expressed
// as xBase below, so x[-T] becomes x[xBase-T]. T0 is updated in place and the
// pitch gain is returned.
func removeDoubling(x []float32, maxPeriod, minPeriod, N int, T0 *int, prevPeriod int, prevGain float32) float32 {
	minPeriod0 := minPeriod
	maxPeriod /= 2
	minPeriod /= 2
	*T0 /= 2
	prevPeriod /= 2
	N /= 2
	xBase := maxPeriod
	if *T0 >= maxPeriod {
		*T0 = maxPeriod - 1
	}

	T := *T0
	T0c := T
	yyLookup := make([]float32, maxPeriod+1)
	var xx, xy, xy2, yy float32
	dualInnerProd(x[xBase:xBase+N], x[xBase:xBase+N], x[xBase-T0c:xBase-T0c+N], N, &xx, &xy)
	yyLookup[0] = xx
	yy = xx
	for i := 1; i <= maxPeriod; i++ {
		yy = yy + mulF32Celt(x[xBase-i], x[xBase-i]) - mulF32Celt(x[xBase+N-i], x[xBase+N-i])
		yyLookup[i] = fmax32(0, yy)
	}
	yy = yyLookup[T0c]
	bestXY := xy
	bestYY := yy
	g := computePitchGain(xy, xx, yy)
	g0 := g
	// Look for any pitch at T/k.
	for k := 2; k <= 15; k++ {
		T1 := (2*T0c + k) / (2 * k)
		if T1 < minPeriod {
			break
		}
		// Look for another strong correlation at T1b.
		var T1b int
		if k == 2 {
			if T1+T0c > maxPeriod {
				T1b = T0c
			} else {
				T1b = T0c + T1
			}
		} else {
			T1b = (2*secondCheck[k]*T0c + k) / (2 * k)
		}
		dualInnerProd(x[xBase:xBase+N], x[xBase-T1:xBase-T1+N], x[xBase-T1b:xBase-T1b+N], N, &xy, &xy2)
		xy = 0.5 * (xy + xy2)
		yy = 0.5 * (yyLookup[T1] + yyLookup[T1b])
		g1 := computePitchGain(xy, xx, yy)
		var cont float32
		if abs(T1-prevPeriod) <= 1 {
			cont = prevGain
		} else if abs(T1-prevPeriod) <= 2 && 5*k*k < T0c {
			cont = 0.5 * prevGain
		} else {
			cont = 0
		}
		thresh := fmax32(0.3, mulF32Celt(0.7, g0)-cont)
		// Bias against very high pitch (very short period) to avoid
		// false-positives due to short-term correlation.
		if T1 < 3*minPeriod {
			thresh = fmax32(0.4, mulF32Celt(0.85, g0)-cont)
		} else if T1 < 2*minPeriod {
			thresh = fmax32(0.5, mulF32Celt(0.9, g0)-cont)
		}
		if g1 > thresh {
			bestXY = xy
			bestYY = yy
			T = T1
			g = g1
		}
	}
	if T < minPeriod*2 {
		T1 := T * 5 / 8
		T2 := T * 6 / 8
		dualInnerProd(x[xBase:xBase+N], x[xBase-T1:xBase-T1+N], x[xBase-T2:xBase-T2+N], N, &xy, &xy2)
		g1 := computePitchGain(xy, xx, yyLookup[T1])
		g2 := computePitchGain(xy2, xx, yyLookup[T2])
		if g1 >= g || g2 >= g {
			g = 0
		}
	}
	bestXY = fmax32(0, bestXY)
	var pg float32
	if bestYY <= bestXY {
		pg = 1
	} else {
		// SHR32(frac_div32(...),16) is an identity in the float build.
		pg = bestXY / (bestYY + 1)
	}

	var xcorr [3]float32
	for k := 0; k < 3; k++ {
		off := xBase - (T + k - 1)
		xcorr[k] = celtInnerProd(x[xBase:xBase+N], x[off:off+N], N)
	}
	var offset int
	if (xcorr[2] - xcorr[0]) > mulF32Celt(0.7, xcorr[1]-xcorr[0]) {
		offset = 1
	} else if (xcorr[0] - xcorr[2]) > mulF32Celt(0.7, xcorr[1]-xcorr[2]) {
		offset = -1
	} else {
		offset = 0
	}
	if pg > g {
		pg = g
	}
	*T0 = 2*T + offset
	if *T0 < minPeriod0 {
		*T0 = minPeriod0
	}
	return pg
}
