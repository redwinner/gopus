package celt

// Port of celt/celt_lpc.c for the floating-point build. In this build the
// Q-scaling macros are identities, so the LPC/filter routines reduce to plain
// float arithmetic.

import "math"

// celtLpcOrder mirrors CELT_LPC_ORDER.
const celtLpcOrder = 24

// celtLpc mirrors _celt_lpc (float build): Levinson-Durbin on the
// autocorrelation values ac[0..p].
func celtLpc(lpc []float32, ac []float32, p int) {
	errorVal := ac[0]
	for i := 0; i < p; i++ {
		lpc[i] = 0
	}
	if ac[0] > 1e-10 {
		for i := 0; i < p; i++ {
			// Sum up this iteration's reflection coefficient.
			rr := float32(0)
			for j := 0; j < i; j++ {
				rr += mulF32Celt(lpc[j], ac[i-j])
			}
			rr += ac[i+1]
			r := -rr / errorVal
			// Update LPC coefficients and total error.
			lpc[i] = r
			for j := 0; j < (i+1)>>1; j++ {
				tmp1 := lpc[j]
				tmp2 := lpc[i-1-j]
				lpc[j] = tmp1 + mulF32Celt(r, tmp2)
				lpc[i-1-j] = tmp2 + mulF32Celt(r, tmp1)
			}
			errorVal = errorVal - mulF32Celt(mulF32Celt(r, r), errorVal)
			// Bail out once we get 30 dB gain.
			if errorVal <= 0.001*ac[0] {
				break
			}
		}
	}
}

// celtFir mirrors celt_fir_c (float build). xBase is the index in x of the
// first output sample, so C's `x[i+j-ord]` becomes `x[xBase+i+j-ord]`; callers
// must provide the ord history samples before xBase.
func celtFir(x []float32, xBase int, num []float32, y []float32, N, ord int) {
	rnum := make([]float32, ord)
	for i := 0; i < ord; i++ {
		rnum[i] = num[ord-i-1]
	}
	for i := 0; i < N; i++ {
		sum := x[xBase+i]
		for j := 0; j < ord; j++ {
			sum += float32(rnum[j] * x[xBase+i+j-ord])
		}
		y[i] = sum
	}
}

// celtIir mirrors celt_iir (float build, non-SMALL_FOOTPRINT path). The C
// code keeps the filter history negated in y (y = -output), so the FIR-style
// xcorr kernel accumulates `sum += rden*y`, i.e. subtracts den*output. The
// 4-way unrolled loop first accumulates against the history available at the
// start of the block, then patches in the block's own new samples (newest
// first), which fixes the float summation order.
func celtIir(x []float32, den []float32, y []float32, N, ord int, mem []float32) {
	rden := make([]float32, ord)
	for i := 0; i < ord; i++ {
		rden[i] = den[ord-i-1]
	}
	yy := make([]float32, N+ord)
	for i := 0; i < ord; i++ {
		yy[i] = -mem[ord-i-1]
	}
	// Remaining entries are already zero.
	i := 0
	for ; i < N-3; i += 4 {
		var sum [4]float32
		for k := 0; k < 4; k++ {
			s := x[i+k]
			for j := 0; j < ord; j++ {
				s += float32(rden[j] * yy[i+k+j])
			}
			sum[k] = s
		}
		yy[i+ord] = -sum[0]
		y[i] = sum[0]
		sum[1] += float32(yy[i+ord] * den[0])
		yy[i+ord+1] = -sum[1]
		y[i+1] = sum[1]
		sum[2] += float32(yy[i+ord+1] * den[0])
		sum[2] += float32(yy[i+ord] * den[1])
		yy[i+ord+2] = -sum[2]
		y[i+2] = sum[2]
		sum[3] += float32(yy[i+ord+2] * den[0])
		sum[3] += float32(yy[i+ord+1] * den[1])
		sum[3] += float32(yy[i+ord] * den[2])
		yy[i+ord+3] = -sum[3]
		y[i+3] = sum[3]
	}
	for ; i < N; i++ {
		// C stores +sum here (sign quirk of the reference, only reachable
		// for N not a multiple of 4); keep the mathematically consistent form.
		s := x[i]
		for j := 0; j < ord; j++ {
			s += float32(rden[j] * yy[i+j])
		}
		yy[i+ord] = -s
		y[i] = s
	}
	for i := 0; i < ord; i++ {
		mem[i] = y[N-i-1]
	}
}

// celtAutocorr mirrors _celt_autocorr (float build; returns shift, always 0).
func celtAutocorr(x []float32, ac []float32, window []float32, overlap, lag, n int) int {
	fastN := n - lag
	var xptr []float32
	xx := make([]float32, n)
	if overlap == 0 {
		xptr = x
	} else {
		copy(xx, x[:n])
		for i := 0; i < overlap; i++ {
			w := window[i]
			xx[i] = x[i] * w
			xx[n-i-1] = x[n-i-1] * w
		}
		xptr = xx
	}
	shift := 0
	celtPitchXcorr(xptr, xptr, ac, fastN, lag+1)
	for k := 0; k <= lag; k++ {
		d := float32(0)
		for i := k + fastN; i < n; i++ {
			d += mulF32Celt(xptr[i], xptr[i-k])
		}
		ac[k] += d
	}
	return shift
}

// celtInnerProd computes the inner product of x and y. mulF32Celt keeps the
// multiply-add pairs from being contracted into FMAs, which the
// -ffp-contract=off reference build does not do.
func celtInnerProd(x, y []float32, len int) float32 {
	var sum float32
	for i := 0; i < len; i++ {
		sum += mulF32Celt(x[i], y[i])
	}
	return sum
}

// celtMaxAbs32 mirrors celt_maxabs32.
func celtMaxAbs32(x []float32, len int) float32 {
	var max float32
	for i := 0; i < len; i++ {
		a := float32(math.Abs(float64(x[i])))
		if a > max {
			max = a
		}
	}
	return max
}

// celtMaxAbs16 mirrors celt_maxabs16.
func celtMaxAbs16(x []float32, len int) float32 {
	var max float32
	for i := 0; i < len; i++ {
		a := float32(math.Abs(float64(x[i])))
		if a > max {
			max = a
		}
	}
	return max
}
