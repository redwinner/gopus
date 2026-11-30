package celt

// Port of celt/vq.c for the floating-point build: exp_rotation, alg_unquant,
// renormalise_vector and the encoder-side PVQ search (op_pvq_search, alg_quant).

import "math"

// mulF32Celt forces a single-rounded float32 multiply so that a following
// addition cannot be contracted into an FMA. The encoder reference is built
// with -ffp-contract=off, while Go contracts a*b+c on arm64.
func mulF32Celt(a, b float32) float32 {
	return math.Float32frombits(math.Float32bits(a * b))
}

// expRotation1 mirrors exp_rotation1 in the float build (NORM_SHIFT=0, so
// the scale/descale calls vanish and the rotations are plain arithmetic).
// mulF32Celt keeps the two products from being contracted into an FMA, which
// the C reference (-ffp-contract=off) does not do.
func expRotation1(X []float32, len, stride int, c, s float32) {
	for i := 0; i < len-stride; i++ {
		x1 := X[i]
		x2 := X[i+stride]
		X[i+stride] = mulF32Celt(c, x2) + mulF32Celt(s, x1)
		X[i] = mulF32Celt(c, x1) - mulF32Celt(s, x2)
	}
	for i := len - 2*stride - 1; i >= 0; i-- {
		x1 := X[i]
		x2 := X[i+stride]
		X[i+stride] = mulF32Celt(c, x2) + mulF32Celt(s, x1)
		X[i] = mulF32Celt(c, x1) - mulF32Celt(s, x2)
	}
}

// expRotation mirrors exp_rotation.
func expRotation(X []float32, len, dir, stride, K, spread int) {
	if 2*K >= len || spread == spreadNone {
		return
	}
	factor := 0
	switch spread {
	case spreadLight:
		factor = 15
	case spreadNormal:
		factor = 10
	case spreadAggressive:
		factor = 5
	}
	gain := float32(len) / float32(len+factor*K)
	// theta = HALF16(MULT16_16_Q15(gain,gain)): a single rounding of gain*gain,
	// then a halving (exact).
	theta := 0.5 * mulF32Celt(gain, gain)
	c := float32(math.Cos(0.5 * math.Pi * float64(theta)))
	s := float32(math.Cos(0.5 * math.Pi * float64(1.0-theta)))

	stride2 := 0
	if len >= 8*stride {
		stride2 = 1
		for (stride2*stride2+stride2)*stride+(stride>>2) < len {
			stride2++
		}
	}
	length := len / stride
	for i := 0; i < stride; i++ {
		off := i * length
		if dir < 0 {
			if stride2 != 0 {
				expRotation1(X[off:off+length], length, stride2, s, c)
			}
			expRotation1(X[off:off+length], length, 1, c, s)
		} else {
			expRotation1(X[off:off+length], length, 1, c, -s)
			if stride2 != 0 {
				expRotation1(X[off:off+length], length, stride2, s, -c)
			}
		}
	}
}

// Spread factors (bands.h): SPREAD_NONE=0, LIGHT=1, NORMAL=2, AGGRESSIVE=3.
const (
	spreadNone       = 0
	spreadLight      = 1
	spreadNormal     = 2
	spreadAggressive = 3
)

// normaliseResidual mirrors normalise_residual in the float build.
func normaliseResidual(iy []int, X []float32, N int, Ryy float32, gain float32) {
	g := (1.0 / float32(math.Sqrt(float64(Ryy)))) * gain
	for i := 0; i < N; i++ {
		X[i] = float32(iy[i]) * g
	}
}

// extractCollapseMask mirrors extract_collapse_mask.
func extractCollapseMask(iy []int, N, B int) uint32 {
	if B <= 1 {
		return 1
	}
	N0 := N / B
	var collapseMask uint32
	for i := 0; i < B; i++ {
		var tmp uint32
		for j := 0; j < N0; j++ {
			tmp |= uint32(iy[i*N0+j])
		}
		if tmp != 0 {
			collapseMask |= 1 << uint(i)
		}
	}
	return collapseMask
}

// algUnquant mirrors alg_unquant (float build, no QEXT).
func algUnquant(X []float32, N, K, spread, B int, dec *ecDec, gain float32) uint32 {
	iy := make([]int, N)
	Ryy := decodePulses(iy, N, K, dec)
	normaliseResidual(iy, X, N, Ryy, gain)
	expRotation(X, N, -1, B, K, spread)
	return extractCollapseMask(iy, N, B)
}

// opPvqSearch mirrors op_pvq_search_c for the float build (opus_val16/32 are
// float, so SHR32/EXTRACT16/VSHR32 are identities and MULT16_16_Q15 is a plain
// product). Returns the resulting Ryy.
func opPvqSearch(X []float32, iy []int, K, N int) float32 {
	y := make([]float32, N)
	signx := make([]int, N)

	// Get rid of the sign.
	sum := float32(0)
	for j := 0; j < N; j++ {
		if X[j] < 0 {
			signx[j] = 1
		} else {
			signx[j] = 0
		}
		X[j] = float32(math.Abs(float64(X[j])))
		iy[j] = 0
		y[j] = 0
	}

	xy := float32(0)
	yy := float32(0)
	pulsesLeft := K

	// Do a pre-search by projecting on the pyramid.
	if K > (N >> 1) {
		for j := 0; j < N; j++ {
			sum += X[j]
		}
		// Prevents infinities and NaNs from causing too many pulses to be
		// allocated. 64 is an approximation of infinity here.
		if !(sum > Epsilon && sum < 64) {
			X[0] = 1
			for j := 1; j < N; j++ {
				X[j] = 0
			}
			sum = 1
		}
		// Using K+e with e < 1 guarantees we cannot get more than K pulses.
		rcp := (float32(K) + 0.8) * (1.0 / sum)
		for j := 0; j < N; j++ {
			// It's really important to round *towards zero* here.
			iy[j] = int(math.Floor(float64(rcp * X[j])))
			y[j] = float32(iy[j])
			yy += mulF32Celt(y[j], y[j])
			xy += mulF32Celt(X[j], y[j])
			y[j] *= 2
			pulsesLeft -= iy[j]
		}
	}

	// This should never happen, but just in case it does (e.g. on silence)
	// we fill the first bin with pulses.
	if pulsesLeft > N+3 {
		tmp := float32(pulsesLeft)
		yy += mulF32Celt(tmp, tmp)
		yy += mulF32Celt(tmp, y[0])
		iy[0] += pulsesLeft
		pulsesLeft = 0
	}

	for i := 0; i < pulsesLeft; i++ {
		bestID := 0

		// The squared magnitude term gets added anyway, so we might as well add
		// it outside the loop.
		yy += 1

		// Temporary sums of the new pulse(s): we're multiplying y[j] by two so
		// we don't have to do it here.
		Rxy := xy + X[0]
		Ryy := yy + y[0]

		// Approximate score: we maximise Rxy/sqrt(Ryy) (Rxy is positive because
		// the sign is pre-computed).
		Rxy = Rxy * Rxy
		bestDen := Ryy
		bestNum := Rxy

		for j := 1; j < N; j++ {
			Rxy = xy + X[j]
			Ryy = yy + y[j]
			Rxy = Rxy * Rxy
			// Check for num/den >= best_num/best_den without a division.
			if bestDen*Rxy > Ryy*bestNum {
				bestDen = Ryy
				bestNum = Rxy
				bestID = j
			}
		}

		// Updating the sums of the new pulse(s).
		xy += X[bestID]
		yy += y[bestID]

		// Only now that we've made the final choice, update y/iy. Multiplying
		// y[j] by 2 so we don't have to do it everywhere else.
		y[bestID] += 2
		iy[bestID]++
	}

	// Put the original sign back.
	for j := 0; j < N; j++ {
		iy[j] = (iy[j] ^ -signx[j]) + signx[j]
	}
	return yy
}

// algQuant mirrors alg_quant (float build, no QEXT): searches the PVQ codebook,
// codes the result and optionally re-synthesises X from it.
func algQuant(X []float32, N, K, spread, B int, enc *ecEnc, gain float32, resynth int) uint32 {
	iy := make([]int, N+3)

	expRotation(X, N, 1, B, K, spread)

	yy := opPvqSearch(X, iy, K, N)
	collapseMask := extractCollapseMask(iy, N, B)
	encodePulses(iy, N, K, enc)
	if resynth != 0 {
		normaliseResidual(iy, X, N, yy, gain)
		expRotation(X, N, -1, B, K, spread)
	}

	return collapseMask
}

// stereoItheta mirrors stereo_itheta: the angle of the (mid, side) pair in
// Q30-ish scale (itheta_q30 >> 16 is Q14).
func stereoItheta(X, Y []float32, stereo, N int) int32 {
	var emid, eside float32

	if stereo != 0 {
		for i := 0; i < N; i++ {
			m := X[i] + Y[i]
			s := X[i] - Y[i]
			emid += mulF32Celt(m, m)
			eside += mulF32Celt(s, s)
		}
	} else {
		// celt_inner_prod_norm_shift: 4x unrolled, float accumulation.
		emid = celtInnerProdNormShift(X, X, N)
		eside = celtInnerProdNormShift(Y, Y, N)
	}

	mid := celtSqrt(emid)
	side := celtSqrt(eside)
	return int32(math.Floor(float64(0.5 + 65536.0*16384.0*float64(celtAtan2pNorm(side, mid)))))
}

// celtInnerProdNormShift mirrors celt_inner_prod_norm_shift, which in the float
// build is celt_inner_prod_c (a plain accumulate loop; the unrolled variants are
// only used for the fixed-point build).
func celtInnerProdNormShift(x, y []float32, N int) float32 {
	var xy float32
	for i := 0; i < N; i++ {
		xy += mulF32Celt(x[i], y[i])
	}
	return xy
}

// renormaliseVector mirrors renormalise_vector in the float build.
func renormaliseVector(X []float32, N int, gain float32) {
	E := float32(Epsilon)
	for i := 0; i < N; i++ {
		E += mulF32Celt(X[i], X[i])
	}
	g := (1.0 / float32(math.Sqrt(float64(E)))) * gain
	for i := 0; i < N; i++ {
		X[i] = g * X[i]
	}
}
