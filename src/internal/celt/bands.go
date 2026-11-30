package celt

// Port of celt/bands.c for the floating-point build: the decoder-side band
// processing (energy de-normalisation, stereo, PVQ band decode, folding,
// anti-collapse) and the shared band-quantization control flow. Encoder-only
// sub-functions (alg_quant / op_pvq_search / stereo_itheta) are stubbed and
// will be ported in milestone P4.

import (
	"math"
	"math/bits"
)

// celtLcgRand mirrors celt_lcg_rand.
func celtLcgRand(seed uint32) uint32 {
	return 1664525*seed + 1013904223
}

// fracMul16 mirrors FRAC_MUL16.
func fracMul16(a, b int) int {
	return (16384 + int(int16(a))*int(int16(b))) >> 15
}

// bitexactCos mirrors bitexact_cos.
func bitexactCos(x int) int16 {
	tmp := (4096 + x*x) >> 13
	x2 := tmp
	x2 = (32767 - x2) + fracMul16(x2, (-7651+fracMul16(x2, (8277+fracMul16(-626, x2)))))
	return int16(1 + x2)
}

// bitexactLog2tan mirrors bitexact_log2tan.
func bitexactLog2tan(isin, icos int) int {
	lc := bitsLen32(uint32(icos))
	ls := bitsLen32(uint32(isin))
	icos <<= 15 - lc
	isin <<= 15 - ls
	return (ls-lc)*(1<<11) +
		fracMul16(isin, fracMul16(isin, -2597)+7932) -
		fracMul16(icos, fracMul16(icos, -2597)+7932)
}

// celtExp2Db mirrors celt_exp2_db in the float build (2^x via exp).
func celtExp2Db(x float32) float32 {
	return float32(math.Exp(0.6931471805599453094 * float64(x)))
}

// denormaliseBands mirrors denormalise_bands in the float build.
func denormaliseBands(m *celtMode, X, freq []float32, bandLogE []float32, start, end, M, downsample int, silence bool) {
	N := M * m.shortMdctSize
	bound := M * int(m.eBands[end])
	if downsample != 1 {
		bound = imin(bound, N/downsample)
	}
	if silence {
		bound = 0
		start = 0
		end = 0
	}
	xi := M * int(m.eBands[start])
	fi := 0
	if start != 0 {
		for i := 0; i < M*int(m.eBands[start]); i++ {
			freq[fi] = 0
			fi++
		}
	} else {
		fi += M * int(m.eBands[start])
	}
	for i := start; i < end; i++ {
		j := M * int(m.eBands[i])
		bandEnd := M * int(m.eBands[i+1])
		lg := bandLogE[i] + eMeans[i]
		g := celtExp2Db(fmin32(32.0, lg))
		for ; j < bandEnd; j++ {
			freq[fi] = X[xi] * g
			xi++
			fi++
		}
	}
	for i := bound; i < N; i++ {
		freq[i] = 0
	}
}

// antiCollapse mirrors anti_collapse in the float build.
func antiCollapse(m *celtMode, X_ []float32, collapseMasks []byte, LM, C, size, start, end int,
	logE, prev1logE, prev2logE []float32, pulses []int, seed uint32, encode bool) uint32 {

	for i := start; i < end; i++ {
		N0 := int(m.eBands[i+1]) - int(m.eBands[i])
		depth := (1 + pulses[i]) / N0 >> LM
		thresh := 0.5 * celtExp2Db(-0.125*float32(depth))
		sqrt1 := 1.0 / float32(math.Sqrt(float64(N0<<LM)))
		for c := 0; c < C; c++ {
			prev1 := prev1logE[c*m.nbEBands+i]
			prev2 := prev2logE[c*m.nbEBands+i]
			if !encode && C == 1 {
				prev1 = fmax32(prev1, prev1logE[m.nbEBands+i])
				prev2 = fmax32(prev2, prev2logE[m.nbEBands+i])
			}
			ediff := logE[c*m.nbEBands+i] - fmin32(prev1, prev2)
			ediff = fmax32(0, ediff)
			// r needs to be multiplied by 2 or 2*sqrt(2) depending on LM.
			r := 2.0 * celtExp2Db(-ediff)
			if LM == 3 {
				r *= 1.41421356
			}
			r = fmin32(thresh, r)
			r = r * sqrt1
			X := X_[c*size+int(m.eBands[i])<<LM:]
			renormalize := false
			for k := 0; k < 1<<LM; k++ {
				if collapseMasks[i*C+c]&(1<<uint(k)) == 0 {
					// Fill with noise.
					for j := 0; j < N0; j++ {
						seed = celtLcgRand(seed)
						val := r
						if seed&0x8000 == 0 {
							val = -r
						}
						X[(j<<LM)+k] = val
					}
					renormalize = true
				}
			}
			if renormalize {
				renormaliseVector(X, N0<<LM, 1.0)
			}
			if debugCelt != 0 && i >= 17 {
				println("DBG anticollapse band", i, " r=", r, " thresh=", thresh, " sqrt1=", sqrt1, " renorm=", renormalize, " mask=", int(collapseMasks[i*C+c]), " X5=", X[5])
			}
		}
	}
	return seed
}

// intensityStereo mirrors intensity_stereo in the float build.
func intensityStereo(m *celtMode, X, Y []float32, bandE []float32, bandID, N int) {
	i := bandID
	left := bandE[i]
	right := bandE[i+m.nbEBands]
	e := float32(Epsilon) + mulF32Celt(left, left) + mulF32Celt(right, right)
	norm := float32(Epsilon) + celtSqrt(e)
	a1 := left / norm
	a2 := right / norm
	for j := 0; j < N; j++ {
		X[j] = mulF32Celt(a1, X[j]) + mulF32Celt(a2, Y[j])
	}
}

// stereoSplit mirrors stereo_split. Note that the side channel is r - l (not
// l - r), as in this fork's bands.c.
func stereoSplit(X, Y []float32, N int) {
	for j := 0; j < N; j++ {
		l := mulF32Celt(0.70710678, X[j])
		r := mulF32Celt(0.70710678, Y[j])
		X[j] = l + r
		Y[j] = r - l
	}
}

// stereoMerge mirrors stereo_merge in the float build.
func stereoMerge(X, Y []float32, mid float32, N int) {
	// Compute the norm of X+Y and X-Y as |X|^2 + |Y|^2 +/- sum(xy).
	xp := celtInnerProdNormShift(Y, X, N)
	side := celtInnerProdNormShift(Y, Y, N)
	// Compensating for the mid normalization.
	xp = mulF32Celt(mid, xp)
	midSq := mulF32Celt(mid, mid)
	El := midSq + side - 2*xp
	Er := midSq + side + 2*xp
	if Er < 6e-4 || El < 6e-4 {
		copy(Y[:N], X[:N])
		return
	}
	lgain := celtRsqrt(El)
	rgain := celtRsqrt(Er)
	for j := 0; j < N; j++ {
		// Apply mid scaling (side is already scaled).
		l := mulF32Celt(mid, X[j])
		r := Y[j]
		X[j] = mulF32Celt(lgain, l-r)
		Y[j] = mulF32Celt(rgain, l+r)
	}
}

// orderyTable mirrors ordery_table: converts from natural Hadamard to
// "ordery" Hadamard ordering (bit-reversed Gray with inverted order, so the
// DC is at the end). Rows are for N=2, 4, 8, 16.
var orderyTable = []int{
	1, 0,
	3, 0, 2, 1,
	7, 0, 4, 3, 6, 1, 5, 2,
	15, 0, 8, 7, 12, 3, 11, 4, 14, 1, 9, 6, 13, 2, 10, 5,
}

// interleaveHadamard mirrors interleave_hadamard.
func interleaveHadamard(X []float32, N0, stride, hadamard int) {
	N := N0 * stride
	tmp := make([]float32, N)
	if hadamard != 0 {
		ordery := orderyTable[stride-2:]
		for i := 0; i < stride; i++ {
			for j := 0; j < N0; j++ {
				tmp[j*stride+i] = X[ordery[i]*N0+j]
			}
		}
	} else {
		for i := 0; i < stride; i++ {
			for j := 0; j < N0; j++ {
				tmp[j*stride+i] = X[i*N0+j]
			}
		}
	}
	copy(X, tmp)
}

// deinterleaveHadamard mirrors deinterleave_hadamard.
func deinterleaveHadamard(X []float32, N0, stride, hadamard int) {
	N := N0 * stride
	tmp := make([]float32, N)
	if hadamard != 0 {
		ordery := orderyTable[stride-2:]
		for i := 0; i < stride; i++ {
			for j := 0; j < N0; j++ {
				tmp[ordery[i]*N0+j] = X[j*stride+i]
			}
		}
	} else {
		for i := 0; i < stride; i++ {
			for j := 0; j < N0; j++ {
				tmp[i*N0+j] = X[j*stride+i]
			}
		}
	}
	copy(X, tmp)
}

// haar1 mirrors haar1 (float build: tmp = sqrt(1/2) * x).
func haar1(X []float32, N0, stride int) {
	N0 >>= 1
	for i := 0; i < stride; i++ {
		for j := 0; j < N0; j++ {
			a := stride*2*j + i
			b := stride*(2*j+1) + i
			tmp1 := mulF32Celt(0.70710678, X[a])
			tmp2 := mulF32Celt(0.70710678, X[b])
			X[a] = tmp1 + tmp2
			X[b] = tmp1 - tmp2
		}
	}
}

// computeQn mirrors compute_qn.
func computeQn(N, b, offset, pulseCap int, stereo bool) int {
	var exp2Table8 = [8]int{16384, 17866, 19483, 21247, 23170, 25267, 27554, 30048}
	var qn, qb int
	N2 := 2*N - 1
	if stereo && N == 2 {
		N2--
	}
	qb = celtSudiv(b+N2*offset, N2)
	qb = imin(b-pulseCap-(4<<bitres), qb)
	qb = imin(8<<bitres, qb)
	if qb < (1 << bitres >> 1) {
		qn = 1
	} else {
		qn = exp2Table8[qb&0x7] >> (14 - (qb >> bitres))
		qn = (qn + 1) >> 1 << 1
	}
	return qn
}

// celtSudiv mirrors celt_sudiv (signed division).
func celtSudiv(n, d int) int {
	if n < 0 {
		return -int(uint32(-n) / uint32(d))
	}
	return int(uint32(n) / uint32(d))
}

func bitsLen32(v uint32) int {
	return bits.Len32(v)
}

// bandCtx mirrors struct band_ctx (float build, no QEXT).
type bandCtx struct {
	encode          bool
	resynth         bool
	thetaRound      int
	avoidSplitNoise bool
	m               *celtMode
	i               int
	intensity       int
	tfChange        int
	remainingBits   int32
	seed            uint32
	arch            int
	spread          int
	ec              *ecCtx
	bandE           []float32
	disableInv      bool
}

// splitCtx mirrors struct split_ctx.
type splitCtx struct {
	inv    int
	imid   int
	iside  int
	delta  int
	itheta int
	qalloc int
}

// computeTheta mirrors compute_theta (both directions).
func computeTheta(ctx *bandCtx, sctx *splitCtx, X, Y []float32, N int, b *int, B, B0, LM int, stereo bool, fill *int) {
	var qn, delta int
	var imid, iside int
	itheta := 0
	var qalloc int
	var tell uint32
	inv := 0

	m := ctx.m
	i := ctx.i
	intensity := ctx.intensity
	ec := ctx.ec

	// Decide on the resolution to give to the split parameter theta.
	pulseCap := int(m.logN[i]) + LM*(1<<bitres)
	offset := (pulseCap >> 1)
	if stereo && N == 2 {
		offset -= qthetaOffsetTwophase
	} else {
		offset -= qthetaOffset
	}
	qn = computeQn(N, *b, offset, pulseCap, stereo)
	if stereo && i >= intensity {
		qn = 1
	}
	if ctx.encode {
		ithetaQ30 := stereoItheta(X, Y, boolToInt(stereo), N)
		itheta = int(ithetaQ30 >> 16)
	}
	tell = ec.ecTellFrac()
	if debugCelt != 0 {
		println("DBG theta_pre: i=", i, " N=", N, " qn=", qn, " rng=", ec.rng, " val=", ec.val, " offs=", ec.offs, " nbt=", ec.nbitsTotal, " tell=", tell)
	}
	if qn != 1 {
		fs := 0
		if ctx.encode {
			if !stereo || ctx.thetaRound == 0 {
				itheta = int((int32(itheta)*int32(qn) + 8192) >> 14)
				if !stereo && ctx.avoidSplitNoise && itheta > 0 && itheta < qn {
					// Check if the selected value of theta will cause the bit
					// allocation to inject noise on one side. If so, make sure
					// the energy of that side is zero.
					unquantized := itheta * 16384 / qn
					imid = int(bitexactCos(unquantized))
					iside = int(bitexactCos(16384 - unquantized))
					delta = fracMul16((N-1)<<7, bitexactLog2tan(iside, imid))
					if delta > *b {
						itheta = qn
					} else if delta < -*b {
						itheta = 0
					}
				}
			} else {
				// Bias quantization towards itheta=0 and itheta=16384.
				bias := -(32767 / qn)
				if itheta > 8192 {
					bias = 32767 / qn
				}
				down := imin(qn-1, imax(0, int((int32(itheta)*int32(qn)+int32(bias))>>14)))
				if ctx.thetaRound < 0 {
					itheta = down
				} else {
					itheta = down + 1
				}
			}
		}
		// Entropy coding of the angle. We use a uniform pdf for the time split,
		// a step for stereo, and a triangular one for the rest.
		if stereo && N > 2 {
			p0 := 3
			x := itheta
			x0 := qn / 2
			ft := p0*(x0+1) + x0
			// Use a probability of p0 up to itheta=8192 and then use 1 after.
			if ctx.encode {
				fl, fh := 0, 0
				if x <= x0 {
					fl = p0 * x
					fh = p0 * (x + 1)
				} else {
					fl = (x - 1 - x0) + (x0+1)*p0
					fh = (x - x0) + (x0+1)*p0
				}
				ec.ecEncode(uint32(fl), uint32(fh), uint32(ft))
			} else {
				fs = int(ec.ecDecode(uint32(ft)))
				if fs < (x0+1)*p0 {
					x = fs / p0
				} else {
					x = x0 + 1 + (fs - (x0+1)*p0)
				}
				fl, fh := 0, 0
				if x <= x0 {
					fl = p0 * x
					fh = p0 * (x + 1)
				} else {
					fl = (x - 1 - x0) + (x0+1)*p0
					fh = (x - x0) + (x0+1)*p0
				}
				ec.ecDecUpdate(uint32(fl), uint32(fh), uint32(ft))
				itheta = x
			}
		} else if B0 > 1 || stereo {
			// Uniform pdf.
			if ctx.encode {
				ec.ecEncUint(uint32(itheta), uint32(qn+1))
			} else {
				itheta = int(ec.ecDecUint(uint32(qn + 1)))
			}
		} else {
			// Triangular pdf.
			ft := ((qn >> 1) + 1) * ((qn >> 1) + 1)
			if ctx.encode {
				fs = qn + 1 - itheta
				if itheta <= (qn >> 1) {
					fs = itheta + 1
				}
				fl := 0
				if itheta <= (qn >> 1) {
					fl = itheta * (itheta + 1) >> 1
				} else {
					fl = ft - ((qn + 1 - itheta) * (qn + 2 - itheta) >> 1)
				}
				ec.ecEncode(uint32(fl), uint32(fl+fs), uint32(ft))
			} else {
				var fl int
				var fm int
				fm = int(ec.ecDecode(uint32(ft)))
				if fm < ((qn >> 1) * ((qn >> 1) + 1) >> 1) {
					itheta = (int(isqrt32(uint32(8*fm+1))) - 1) >> 1
					fs = itheta + 1
					fl = itheta * (itheta + 1) >> 1
				} else {
					itheta = (2*(qn+1) - int(isqrt32(uint32(8*(ft-fm-1)+1)))) >> 1
					fs = qn + 1 - itheta
					fl = ft - ((qn + 1 - itheta) * (qn + 2 - itheta) >> 1)
				}
				ec.ecDecUpdate(uint32(fl), uint32(fl+fs), uint32(ft))
			}
		}
		itheta = itheta * 16384 / qn
		if ctx.encode && stereo {
			if itheta == 0 {
				intensityStereo(m, X, Y, ctx.bandE, i, N)
			} else {
				stereoSplit(X, Y, N)
			}
		}
	} else if stereo {
		if ctx.encode {
			inv = 0
			if itheta > 8192 && !ctx.disableInv {
				inv = 1
			}
			if inv != 0 {
				for j := 0; j < N; j++ {
					Y[j] = -Y[j]
				}
			}
			intensityStereo(m, X, Y, ctx.bandE, i, N)
		}
		if *b > 2<<bitres && ctx.remainingBits > 2<<bitres {
			if ctx.encode {
				ec.ecEncBitLogp(inv, 2)
			} else {
				inv = int(ec.ecDecBitLogp(2))
			}
		} else {
			inv = 0
		}
		// inv flag override to avoid problems with downmixing.
		if ctx.disableInv {
			inv = 0
		}
		itheta = 0
	}
	qalloc = int(ec.ecTellFrac() - tell)

	if debugCelt != 0 {
		println("DBG theta: i=", i, " N=", N, " LM=", LM, " b_in=", *b, " qn=", qn, " itheta=", itheta, " qalloc=", qalloc, " stereo=", stereo, " B=", B, " B0=", B0)
	}
	*b -= qalloc

	if itheta == 0 {
		imid = 32767
		iside = 0
		*fill &= (1 << B) - 1
		delta = -16384
	} else if itheta == 16384 {
		imid = 0
		iside = 32767
		*fill &= ((1 << B) - 1) << B
		delta = 16384
	} else {
		imid = int(bitexactCos(itheta))
		iside = int(bitexactCos(16384 - itheta))
		// This is the mid vs side allocation that minimizes squared error.
		delta = fracMul16((N-1)<<7, bitexactLog2tan(iside, imid))
	}

	sctx.inv = inv
	sctx.imid = imid
	sctx.iside = iside
	sctx.delta = delta
	sctx.itheta = itheta
	sctx.qalloc = qalloc
}

// quantBandN1 mirrors quant_band_n1.
func quantBandN1(ctx *bandCtx, X, Y []float32, lowbandOut []float32) uint32 {
	stereo := Y != nil
	x := X
	for c := 0; c < 1+boolToInt(stereo); c++ {
		sign := 0
		if ctx.remainingBits >= 1<<bitres {
			if ctx.encode {
				if x[0] < 0 {
					sign = 1
				}
				ctx.ec.ecEncBits(uint32(sign), 1)
			} else {
				sign = int(ctx.ec.ecDecBits(1))
			}
			ctx.remainingBits -= 1 << bitres
		}
		if ctx.resynth {
			val := float32(1)
			if sign != 0 {
				val = -1
			}
			x[0] = val
		}
		if stereo {
			x = Y
		}
	}
	if lowbandOut != nil {
		// Float build: SHR32 is an identity.
		lowbandOut[0] = X[0]
	}
	return 1
}

// quantPartition mirrors quant_partition.
func quantPartition(ctx *bandCtx, X []float32, N, b, B int, lowband []float32, LM int, gain float32, fill int) uint32 {
	m := ctx.m
	i := ctx.i
	spread := ctx.spread
	ec := ctx.ec
	// B0 is the B as passed in (before the split halves it), matching the C
	// local `int B0=B;` at the top of quant_partition.
	B0 := B

	var q, currBits int
	cm := uint32(0)
	Y := []float32(nil)

	// If we need 1.5 more bit than we can produce, split the band in two.
	cache := m.cache.bits[m.cache.index[(LM+1)*m.nbEBands+i]:]
	if debugCelt != 0 {
		println("DBG splitcheck: i=", i, " N=", N, " LM=", LM, " b=", b, " cacheidx=", m.cache.index[(LM+1)*m.nbEBands+i], " cache0=", cache[0], " cache0val=", cache[cache[0]])
	}
	if LM != -1 && b > int(cache[cache[0]])+12 && N > 2 {
		var mbits, sbits, delta int
		var sctx splitCtx
		N0 := N
		N >>= 1
		Y = X[N:]
		LM -= 1
		if B == 1 {
			fill = (fill & 1) | (fill << 1)
		}
		B = (B + 1) >> 1

		computeTheta(ctx, &sctx, X, Y, N, &b, B, B0, LM, false, &fill)
		imid := sctx.imid
		iside := sctx.iside
		delta = sctx.delta
		itheta := sctx.itheta
		qalloc := sctx.qalloc
		mid := (1.0 / 32768.0) * float32(imid)
		side := (1.0 / 32768.0) * float32(iside)

		// Give more bits to low-energy MDCTs than they would otherwise deserve.
		if B0 > 1 && (itheta&0x3fff) != 0 {
			if itheta > 8192 {
				delta -= delta >> (4 - LM)
			} else {
				delta = imin(0, delta+(N<<bitres>>(5-LM)))
			}
		}
		mbits = imax(0, imin(b, (b-delta)/2))
		sbits = b - mbits
		if debugCelt != 0 {
			println("DBG split: i=", ctx.i, " N=", N0, " LM=", LM+1, " B=", B, " B0=", B0, " b=", b, " delta=", delta, " itheta=", itheta, " mbits=", mbits, " sbits=", sbits)
		}
		ctx.remainingBits -= int32(qalloc)

		var nextLowband2 []float32
		if lowband != nil {
			nextLowband2 = lowband[N:]
		}
		rebalance := ctx.remainingBits
		B0half := B0 >> 1
		if mbits >= sbits {
			cm = quantPartition(ctx, X, N, mbits, B, lowband, LM, gain*mid, fill)
			rebalance = int32(mbits) - (rebalance - ctx.remainingBits)
			if rebalance > 3<<bitres && itheta != 0 {
				sbits += int(rebalance) - (3 << bitres)
			}
			cm |= quantPartition(ctx, Y, N, sbits, B, nextLowband2, LM, gain*side, fill>>B) << uint(B0half)
		} else {
			cm = quantPartition(ctx, Y, N, sbits, B, nextLowband2, LM, gain*side, fill>>B) << uint(B0half)
			rebalance = int32(sbits) - (rebalance - ctx.remainingBits)
			if rebalance > 3<<bitres && itheta != 16384 {
				mbits += int(rebalance) - (3 << bitres)
			}
			cm |= quantPartition(ctx, X, N, mbits, B, lowband, LM, gain*mid, fill)
		}
		return cm
	}

	// This is the basic no-split case.
	q = bits2pulses(m, i, LM, b)
	currBits = pulses2bits(m, i, LM, q)
	ctx.remainingBits -= int32(currBits)

	// Ensures we can never bust the budget.
	for ctx.remainingBits < 0 && q > 0 {
		ctx.remainingBits += int32(currBits)
		q--
		currBits = pulses2bits(m, i, LM, q)
		ctx.remainingBits -= int32(currBits)
	}

	if q != 0 {
		K := getPulses(q)
		if debugCelt != 0 {
			println("DBG alg_unquant: N=", N, " K=", K, " b=", b, " LM=", LM, " B=", B, " i=", ctx.i)
		}
		if ctx.encode {
			cm = algQuant(X, N, K, spread, B, ec, gain, boolToInt(ctx.resynth))
		} else {
			cm = algUnquant(X, N, K, spread, B, ec, gain)
		}
	} else {
		// If there's no pulse, fill the band anyway.
		if debugCelt != 0 && ctx.i >= 17 {
			lb0, lb1, lb2 := float32(0), float32(0), float32(0)
			if lowband != nil && len(lowband) >= 3 {
				lb0, lb1, lb2 = lowband[0], lowband[1], lowband[2]
			}
			println("DBG nofill: i=", ctx.i, " N=", N, " hasLowband=", lowband != nil, " fill=", fill, " lb0=", lb0, " lb1=", lb1, " lb2=", lb2)
		}
		if ctx.resynth {
			cmMask := uint32(1)<<uint(B) - 1
			fill &= int(cmMask)
			if fill == 0 {
				for j := 0; j < N; j++ {
					X[j] = 0
				}
			} else {
				if lowband == nil {
					// Noise.
					for j := 0; j < N; j++ {
						ctx.seed = celtLcgRand(ctx.seed)
						X[j] = float32(int32(ctx.seed) >> 20)
					}
					cm = cmMask
				} else {
					// Folded spectrum.
					for j := 0; j < N; j++ {
						ctx.seed = celtLcgRand(ctx.seed)
						tmp := float32(1.0 / 256.0)
						if ctx.seed&0x8000 == 0 {
							tmp = -tmp
						}
						X[j] = lowband[j] + tmp
					}
					cm = uint32(fill)
				}
				renormaliseVector(X, N, gain)
			}
		}
	}
	return cm
}

// B0Of returns the original B passed to a split (tracked through recursion
// via a closure-free approximation). We recompute it as the caller's B*2 for
// the split branch.
func B0Of(n int) int { return n }

// quantBand mirrors quant_band for the decoder path (mono).
func quantBand(ctx *bandCtx, X []float32, N, b, B int, lowband []float32, LM int,
	lowbandOut []float32, gain float32, lowbandScratch []float32, fill int) uint32 {

	N0 := N
	N_B := N
	var B0 int
	timeDivide := 0
	recombine := 0
	longBlocks := B == 1
	var cm uint32
	tfChange := ctx.tfChange

	N_B = N_B / B

	// Special case for one sample.
	if N == 1 {
		return quantBandN1(ctx, X, nil, lowbandOut)
	}

	if tfChange > 0 {
		recombine = tfChange
	}
	// Band recombining to increase frequency resolution.
	if lowbandScratch != nil && lowband != nil && (recombine != 0 || (N_B&1) == 0 && tfChange < 0 || B > 1) {
		copy(lowbandScratch, lowband[:N])
		lowband = lowbandScratch
	}

	bitInterleaveTable := [16]uint8{0, 1, 1, 1, 2, 3, 3, 3, 2, 3, 3, 3, 2, 3, 3, 3}
	for k := 0; k < recombine; k++ {
		if ctx.encode {
			haar1(X, N>>uint(k), 1<<uint(k))
		}
		if lowband != nil {
			haar1(lowband, N>>uint(k), 1<<uint(k))
		}
		fill = int(bitInterleaveTable[fill&0xF]) | int(bitInterleaveTable[fill>>4])<<2
	}
	B >>= uint(recombine)
	N_B <<= uint(recombine)

	// Increasing the time resolution.
	for (N_B&1) == 0 && tfChange < 0 {
		if ctx.encode {
			haar1(X, N_B, B)
		}
		if lowband != nil {
			haar1(lowband, N_B, B)
		}
		fill |= fill << B
		B <<= 1
		N_B >>= 1
		timeDivide++
		tfChange++
	}
	B0 = B
	N_B0 := N_B

	// Reorganize the samples in time order instead of frequency order.
	if B0 > 1 {
		if ctx.encode {
			deinterleaveHadamard(X, N_B>>uint(recombine), B0<<uint(recombine), boolToInt(longBlocks))
		}
		if lowband != nil {
			deinterleaveHadamard(lowband, N_B>>uint(recombine), B0<<uint(recombine), boolToInt(longBlocks))
		}
	}

	cm = quantPartition(ctx, X, N, b, B, lowband, LM, gain, fill)

	// This code is used by the decoder and by the resynthesis-enabled encoder.
	if ctx.resynth {
		// Undo the sample reorganization going from time order to frequency order.
		if B0 > 1 {
			interleaveHadamard(X, N_B>>uint(recombine), B0<<uint(recombine), boolToInt(longBlocks))
		}
		// Undo time-freq changes that we did earlier.
		N_B = N_B0
		B = B0
		for k := 0; k < timeDivide; k++ {
			B >>= 1
			N_B <<= 1
			cm |= cm >> uint(B)
			haar1(X, N_B, B)
		}
		bitDeinterleaveTable := [16]uint8{
			0x00, 0x03, 0x0C, 0x0F, 0x30, 0x33, 0x3C, 0x3F,
			0xC0, 0xC3, 0xCC, 0xCF, 0xF0, 0xF3, 0xFC, 0xFF,
		}
		for k := 0; k < recombine; k++ {
			cm = uint32(bitDeinterleaveTable[cm])
			haar1(X, N0>>uint(k), 1<<uint(k))
		}
		B <<= uint(recombine)

		// Scale output for later folding.
		if lowbandOut != nil {
			// Float build: SHL32/EXTEND32 are identities, so n = celt_sqrt(N0).
			n := float32(math.Sqrt(float64(N0)))
			for j := 0; j < N0; j++ {
				lowbandOut[j] = n * X[j]
			}
		}
		cm &= uint32(1)<<uint(B) - 1
	}
	return cm
}

// quantBandStereo mirrors quant_band_stereo.
func quantBandStereo(ctx *bandCtx, X, Y []float32, N, b, B int, lowband []float32, LM int,
	lowbandOut []float32, lowbandScratch []float32, fill int) uint32 {

	var sctx splitCtx
	var mbits, sbits, delta int
	var mid, side float32
	cm := uint32(0)
	var origFill int

	// Special case for one sample.
	if N == 1 {
		return quantBandN1(ctx, X, Y, lowbandOut)
	}

	origFill = fill

	if ctx.encode {
		if ctx.bandE[ctx.i] < minStereoEnergy || ctx.bandE[ctx.m.nbEBands+ctx.i] < minStereoEnergy {
			if ctx.bandE[ctx.i] > ctx.bandE[ctx.m.nbEBands+ctx.i] {
				copy(Y[:N], X[:N])
			} else {
				copy(X[:N], Y[:N])
			}
		}
	}

	computeTheta(ctx, &sctx, X, Y, N, &b, B, B, LM, true, &fill)
	inv := sctx.inv
	imid := sctx.imid
	iside := sctx.iside
	delta = sctx.delta
	itheta := sctx.itheta
	qalloc := sctx.qalloc
	mid = (1.0 / 32768.0) * float32(imid)
	side = (1.0 / 32768.0) * float32(iside)

	// This is a special case for N=2 that only works for stereo.
	if N == 2 {
		var sign int
		x2 := X
		y2 := Y
		mbits = b
		sbits = 0
		// Only need one bit for the side.
		if itheta != 0 && itheta != 16384 {
			sbits = 1 << bitres
		}
		mbits -= sbits
		c := itheta > 8192
		ctx.remainingBits -= int32(qalloc + sbits)
		if c {
			x2 = Y
			y2 = X
		}
		if sbits != 0 {
			if ctx.encode {
				// Here we only need to encode a sign for the side.
				if mulF32Celt(x2[0], y2[1])-mulF32Celt(x2[1], y2[0]) < 0 {
					sign = 1
				}
				ctx.ec.ecEncBits(uint32(sign), 1)
			} else {
				sign = int(ctx.ec.ecDecBits(1))
			}
		}
		sign = 1 - 2*sign
		cm = quantBand(ctx, x2, N, mbits, B, lowband, LM, lowbandOut, 1.0, lowbandScratch, origFill)
		y2[0] = -float32(sign) * x2[1]
		y2[1] = float32(sign) * x2[0]
		if ctx.resynth {
			X[0] = mulF32Celt(mid, X[0])
			X[1] = mulF32Celt(mid, X[1])
			Y[0] = mulF32Celt(side, Y[0])
			Y[1] = mulF32Celt(side, Y[1])
			tmp := X[0]
			X[0] = tmp - Y[0]
			Y[0] = tmp + Y[0]
			tmp = X[1]
			X[1] = tmp - Y[1]
			Y[1] = tmp + Y[1]
		}
	} else {
		// "Normal" split code.
		mbits = imax(0, imin(b, (b-delta)/2))
		sbits = b - mbits
		ctx.remainingBits -= int32(qalloc)

		rebalance := ctx.remainingBits
		if mbits >= sbits {
			cm = quantBand(ctx, X, N, mbits, B, lowband, LM, lowbandOut, 1.0, lowbandScratch, fill)
			rebalance = int32(mbits) - (rebalance - ctx.remainingBits)
			if rebalance > 3<<bitres && itheta != 0 {
				sbits += int(rebalance) - (3 << bitres)
			}
			cm |= quantBand(ctx, Y, N, sbits, B, nil, LM, nil, side, nil, fill>>B)
		} else {
			cm = quantBand(ctx, Y, N, sbits, B, nil, LM, nil, side, nil, fill>>B)
			rebalance = int32(sbits) - (rebalance - ctx.remainingBits)
			if rebalance > 3<<bitres && itheta != 16384 {
				mbits += int(rebalance) - (3 << bitres)
			}
			cm |= quantBand(ctx, X, N, mbits, B, lowband, LM, lowbandOut, 1.0, lowbandScratch, fill)
		}
	}

	// This code is used by the decoder and by the resynthesis-enabled encoder.
	if ctx.resynth {
		if N != 2 {
			stereoMerge(X, Y, mid, N)
		}
		if inv != 0 {
			for j := 0; j < N; j++ {
				Y[j] = -Y[j]
			}
		}
	}
	return cm
}

// quantAllBands mirrors quant_all_bands for the decoder path (encode=false).
func quantAllBands(encode bool, m *celtMode, start, end int, X_, Y_ []float32, collapseMasks []byte,
	bandE []float32, pulses []int, shortBlocks, spread, dualStereo, intensity int,
	tfRes []int, totalBits, balance int32, ec *ecCtx, LM, codedBands int, seed uint32,
	complexity int, disableInv int) uint32 {

	var remainingBits int32
	eBands := m.eBands
	M := 1 << uint(LM)
	B := 1
	if shortBlocks != 0 {
		B = M
	}
	normOffset := M * int(eBands[start])
	C := 1
	if Y_ != nil {
		C = 2
	}
	normLen := C * (M*int(eBands[m.nbEBands-1]) - normOffset)
	norm := make([]float32, normLen)
	norm2 := norm[M*int(eBands[m.nbEBands-1])-normOffset:]

	// theta RDO is only used by the encoder in stereo, at high complexity.
	thetaRdo := encode && Y_ != nil && dualStereo == 0 && complexity >= 8
	resynth := !encode || thetaRdo

	var lowbandScratch []float32
	if encode && resynth {
		// The encoder needs real scratch space; the decoder reuses the tail of X.
		lowbandScratch = make([]float32, M*(int(eBands[m.nbEBands])-int(eBands[m.nbEBands-1])))
	} else {
		lowbandScratch = X_[M*int(eBands[m.effEBands-1]):]
	}

	lowbandOffset := 0
	updateLowband := 1 // C: int update_lowband = 1
	ctx := bandCtx{
		bandE:           bandE,
		ec:              ec,
		encode:          encode,
		intensity:       intensity,
		m:               m,
		seed:            seed,
		spread:          spread,
		disableInv:      disableInv != 0,
		resynth:         resynth,
		thetaRound:      0,
		avoidSplitNoise: B > 1,
	}

	for i := start; i < end; i++ {
		var b int
		var currBalance int32
		tell := uint32(0)
		effectiveLowband := -1
		ctx.i = i
		X := X_[M*int(eBands[i]):]
		var Y []float32
		if Y_ != nil {
			Y = Y_[M*int(eBands[i]):]
		}
		N := M*int(eBands[i+1]) - M*int(eBands[i])
		tell = ec.ecTellFrac()

		// Compute how many bits we want to allocate to this band.
		if i != start {
			balance -= int32(tell)
		}
		remainingBits = totalBits - int32(tell) - 1
		ctx.remainingBits = remainingBits

		if i <= codedBands-1 {
			currBalance = int32(celtSudiv(int(balance), imin(3, codedBands-i)))
			b = imax(0, imin(16383, imin(int(remainingBits)+1, pulses[i]+int(currBalance))))
			if debugCelt != 0 {
				println("DBG band", i, "top: tell=", tell, " balance=", balance, " curr_balance=", currBalance, " b=", b)
			}
		} else {
			b = 0
		}

		if resynth && (M*int(eBands[i])-N >= M*int(eBands[start]) || i == start+1) && (updateLowband != 0 || lowbandOffset == 0) {
			lowbandOffset = i
		}
		if i == start+1 {
			// special_hybrid_folding
			n1 := M * (int(eBands[start+1]) - int(eBands[start]))
			n2 := M * (int(eBands[start+2]) - int(eBands[start+1]))
			if n2 > n1 {
				copy(norm[n1:n2], norm[2*n1-n2:n1])
				if dualStereo != 0 {
					copy(norm2[n1:n2], norm2[2*n1-n2:n1])
				}
			}
		}

		tfChange := tfRes[i]
		ctx.tfChange = tfChange
		if i >= m.effEBands {
			X = norm
			if Y_ != nil {
				Y = norm2
			}
			lowbandScratch = nil
		}
		if i == end-1 {
			lowbandScratch = nil
		}

		// Get a conservative estimate of the collapse masks.
		var xCm, yCm uint32
		if debugCelt != 0 && i >= 16 {
			println("DBG fold: i=", i, " lowbandOffset=", lowbandOffset, " updateLowband=", updateLowband, " spread=", spread, " B=", B, " tfChange=", tfChange)
		}
		if lowbandOffset != 0 && (spread != spreadAggressive || B > 1 || tfChange < 0) {
			foldStart := lowbandOffset
			effectiveLowband = imax(0, M*int(eBands[lowbandOffset])-normOffset-N)
			for {
				foldStart--
				if M*int(eBands[foldStart]) <= effectiveLowband+normOffset {
					break
				}
			}
			foldEnd := lowbandOffset - 1
			for {
				foldEnd++
				if foldEnd >= i || M*int(eBands[foldEnd]) >= effectiveLowband+normOffset+N {
					break
				}
			}
			xCm = 0
			yCm = 0
			for foldI := foldStart; foldI < foldEnd; foldI++ {
				xCm |= uint32(collapseMasks[foldI*C+0])
				yCm |= uint32(collapseMasks[foldI*C+C-1])
			}
		} else {
			xCm = uint32(1)<<uint(B) - 1
			yCm = xCm
		}

		if dualStereo != 0 && i == intensity {
			dualStereo = 0
			if resynth {
				for j := 0; j < M*int(eBands[i])-normOffset; j++ {
					norm[j] = 0.5 * (norm[j] + norm2[j])
				}
			}
		}

		var xCmOut uint32
		var yCmOut uint32
		if dualStereo != 0 {
			// Dual stereo: encode each channel independently.
			xCmOut = quantBand(&ctx, X, N, b/2, B,
				lowbandOf(effectiveLowband, norm), LM,
				normOut(lastOf(end, i), norm, M, int(eBands[i]), normOffset), 1.0, lowbandScratch, int(xCm))
			yCmOut = quantBand(&ctx, Y, N, b/2, B,
				lowbandOf(effectiveLowband, norm2), LM,
				normOut(lastOf(end, i), norm2, M, int(eBands[i]), normOffset), 1.0, lowbandScratch, int(yCm))
		} else if Y != nil {
			lowbandPtr := lowbandOf(effectiveLowband, norm)
			lowbandOutPtr := normOut(lastOf(end, i), norm, M, int(eBands[i]), normOffset)
			if thetaRdo && i < intensity {
				// Try both theta rounding directions and keep the one with the
				// lower distortion.
				ecSave := *ec
				ctxSave := ctx
				cm := xCm | yCm
				w := computeChannelWeights(bandE[i], bandE[i+m.nbEBands])

				xSave := make([]float32, N)
				ySave := make([]float32, N)
				copy(xSave, X[:N])
				copy(ySave, Y[:N])

				// Encode and round down.
				ctx.thetaRound = -1
				xCmOut = quantBandStereo(&ctx, X, Y, N, b, B, lowbandPtr, LM, lowbandOutPtr, lowbandScratch, int(cm))
				dist0 := mulF32Celt(w[0], celtInnerProdNormShift(xSave, X, N)) +
					mulF32Celt(w[1], celtInnerProdNormShift(ySave, Y, N))

				// Save first result.
				cm2 := xCmOut
				ecSave2 := *ec
				ctxSave2 := ctx
				xSave2 := make([]float32, N)
				ySave2 := make([]float32, N)
				copy(xSave2, X[:N])
				copy(ySave2, Y[:N])
				var normSave2 []float32
				if !lastOf(end, i) {
					normSave2 = make([]float32, N)
					copy(normSave2, norm[M*int(eBands[i])-normOffset:])
				}
				nstartBytes := ecSave.offs
				nendBytes := ecSave.storage
				bytesBuf := ecSave.buf[nstartBytes:nendBytes]
				bytesSave := make([]byte, len(bytesBuf))
				copy(bytesSave, bytesBuf)

				// Restore.
				*ec = ecSave
				ctx = ctxSave
				copy(X[:N], xSave)
				copy(Y[:N], ySave)
				if i == start+1 {
					specialHybridFolding(m, norm, norm2, start, M, dualStereo)
				}

				// Encode and round up.
				ctx.thetaRound = 1
				xCmOut = quantBandStereo(&ctx, X, Y, N, b, B, lowbandPtr, LM, lowbandOutPtr, lowbandScratch, int(cm))
				dist1 := mulF32Celt(w[0], celtInnerProdNormShift(xSave, X, N)) +
					mulF32Celt(w[1], celtInnerProdNormShift(ySave, Y, N))
				if dist0 >= dist1 {
					xCmOut = cm2
					*ec = ecSave2
					ctx = ctxSave2
					copy(X[:N], xSave2)
					copy(Y[:N], ySave2)
					if !lastOf(end, i) {
						copy(norm[M*int(eBands[i])-normOffset:], normSave2)
					}
					copy(bytesBuf, bytesSave)
				}
			} else {
				ctx.thetaRound = 0
				xCmOut = quantBandStereo(&ctx, X, Y, N, b, B, lowbandPtr, LM, lowbandOutPtr, lowbandScratch, int(xCm|yCm))
			}
			yCmOut = xCmOut
		} else {
			xCmOut = quantBand(&ctx, X, N, b, B,
				lowbandOf(effectiveLowband, norm), LM,
				normOut(lastOf(end, i), norm, M, int(eBands[i]), normOffset), 1.0, lowbandScratch, int(xCm|yCm))
			yCmOut = xCmOut
		}
		collapseMasks[i*C+0] = byte(xCmOut)
		collapseMasks[i*C+C-1] = byte(yCmOut)
		balance += int32(pulses[i]) + int32(tell)
		if debugCelt != 0 {
			println("DBG band", i, "after quant: tell=", ec.ecTell(), " pulses=", pulses[i], " b=", b)
		}

		// Update the folding position only as long as we have 1 bit/sample depth.
		if b > N<<bitres {
			updateLowband = 1
		} else {
			updateLowband = 0
		}
		ctx.avoidSplitNoise = false
	}
	return ctx.seed
}

// minStereoEnergy mirrors MIN_STEREO_ENERGY (bands.c, float build).
const minStereoEnergy = 1e-10

// computeChannelWeights mirrors compute_channel_weights.
func computeChannelWeights(ex, ey float32) [2]float32 {
	minE := ex
	if ey < minE {
		minE = ey
	}
	// Adjustment to make the weights a bit more conservative.
	ex += minE / 3
	ey += minE / 3
	return [2]float32{ex, ey}
}

// specialHybridFolding mirrors special_hybrid_folding: duplicates enough of the
// first band folding data to be able to fold the second band.
func specialHybridFolding(m *celtMode, norm, norm2 []float32, start, M, dualStereo int) {
	eBands := m.eBands
	n1 := M * int(eBands[start+1]-eBands[start])
	n2 := M * int(eBands[start+2]-eBands[start+1])
	copy(norm[n1:], norm[2*n1-n2:n1])
	if dualStereo != 0 {
		copy(norm2[n1:], norm2[2*n1-n2:n1])
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func updateLowbandState(offset int) bool { return offset != 0 }

func lowbandOf(effectiveLowband int, norm []float32) []float32 {
	if effectiveLowband != -1 {
		return norm[effectiveLowband:]
	}
	return nil
}

func lastOf(end, i int) bool { return i == end-1 }

// normOut returns norm + M*eBands[i] - normOffset (or nil for the last band),
// mirroring C's `last?NULL:norm+M*eBands[i]-norm_offset`.
func normOut(last bool, norm []float32, M, bandStart, normOffset int) []float32 {
	if last {
		return nil
	}
	return norm[M*bandStart-normOffset:]
}

const (
	qthetaOffset         = 4
	qthetaOffsetTwophase = 16
)
