// Mirrors silk/A2NLSF.c.
package silk

const (
	// binDivStepsA2NLSF must be no higher than 16 - log2(LSF_COS_TAB_SZ_FIX).
	binDivStepsA2NLSF   = 3
	maxIterationsA2NLSF = 16
)

// a2nlsfTransPoly mirrors silk_A2NLSF_trans_poly: transforms polynomials from
// cos(n*f) to cos(f)^n.
func a2nlsfTransPoly(p []int32, dd int) {
	for k := 2; k <= dd; k++ {
		for n := dd; n > k; n-- {
			p[n-2] -= p[n]
		}
		p[k-2] -= lshift32(p[k], 1)
	}
}

// a2nlsfEvalPoly mirrors silk_A2NLSF_eval_poly: polynomial evaluation in Q16.
func a2nlsfEvalPoly(p []int32, x int32, dd int) int32 {
	y32 := p[dd] // Q16
	xQ16 := lshift32(x, 4)
	if dd == 8 {
		for n := 7; n >= 0; n-- {
			y32 = smlaww(p[n], y32, xQ16)
		}
	} else {
		for n := dd - 1; n >= 0; n-- {
			y32 = smlaww(p[n], y32, xQ16)
		}
	}
	return y32
}

// a2nlsfInit mirrors silk_A2NLSF_init: converts filter coefficients to even and
// odd polynomials.
func a2nlsfInit(aQ16, p, q []int32, dd int) {
	// Convert filter coefs to even and odd polynomials.
	p[dd] = 1 << 16
	q[dd] = 1 << 16
	for k := 0; k < dd; k++ {
		p[k] = -aQ16[dd-k-1] - aQ16[dd+k] // Q16
		q[k] = -aQ16[dd-k-1] + aQ16[dd+k] // Q16
	}

	// Divide out zeros as we have that for even filter orders, z = 1 is always a
	// root in Q, and z = -1 is always a root in P.
	for k := dd; k > 0; k-- {
		p[k-1] -= p[k]
		q[k-1] += q[k]
	}

	// Transform polynomials from cos(n*f) to cos(f)^n.
	a2nlsfTransPoly(p, dd)
	a2nlsfTransPoly(q, dd)
}

// a2nlsf mirrors silk_A2NLSF: computes Normalized Line Spectral Frequencies
// (Q15) from monic whitening filter coefficients (Q16). aQ16 is bandwidth
// expanded in place if not all roots are found.
func a2nlsf(nlsf []int16, aQ16 []int32, d int) {
	var pPoly, qPoly [silkMaxOrderLPC/2 + 1]int32
	var dd, rootIx, k, i int
	var xlo, xhi, xmid int32
	var ylo, yhi int32
	var thr int32

	dd = d >> 1
	a2nlsfInit(aQ16, pPoly[:], qPoly[:], dd)

	// Polynomial pointer: index 0 selects P, index 1 selects Q.
	pq := [2][]int32{pPoly[:], qPoly[:]}
	pIdx := 0

	xlo = int32(lsfCosTabFIXQ12[0]) // Q12
	ylo = a2nlsfEvalPoly(pq[pIdx], xlo, dd)

	if ylo < 0 {
		// Set the first NLSF to zero and move on to the next.
		nlsf[0] = 0
		pIdx = 1
		ylo = a2nlsfEvalPoly(pq[pIdx], xlo, dd)
		rootIx = 1
	} else {
		rootIx = 0
	}
	k = 1
	i = 0
	thr = 0
	for {
		// Evaluate polynomial.
		xhi = int32(lsfCosTabFIXQ12[k]) // Q12
		yhi = a2nlsfEvalPoly(pq[pIdx], xhi, dd)

		// Detect zero crossing.
		if (ylo <= 0 && yhi >= thr) || (ylo >= 0 && yhi <= -thr) {
			if yhi == 0 {
				// If the root lies exactly at the end of the current interval,
				// look for the next root in the next interval.
				thr = 1
			} else {
				thr = 0
			}
			// Binary division.
			ffrac := int32(-256)
			for m := 0; m < binDivStepsA2NLSF; m++ {
				xmid = rshiftRound(xlo+xhi, 1)
				ymid := a2nlsfEvalPoly(pq[pIdx], xmid, dd)

				// Detect zero crossing.
				if (ylo <= 0 && ymid >= 0) || (ylo >= 0 && ymid <= 0) {
					// Reduce frequency.
					xhi = xmid
					yhi = ymid
				} else {
					// Increase frequency.
					xlo = xmid
					ylo = ymid
					ffrac = addRshift32(ffrac, 128, uint(m))
				}
			}

			// Interpolate.
			if abs32(ylo) < 65536 {
				// Avoid dividing by zero.
				den := ylo - yhi
				nom := lshift32(ylo, 8-binDivStepsA2NLSF) + (den >> 1)
				if den != 0 {
					ffrac += div32(nom, den)
				}
			} else {
				// No risk of dividing by zero because
				// abs(ylo - yhi) >= abs(ylo) >= 65536.
				ffrac += div32(ylo, (ylo-yhi)>>(8-binDivStepsA2NLSF))
			}
			nlsf[rootIx] = int16(min32(lshift32(int32(k), 8)+ffrac, int16Max))

			rootIx++ // Next root
			if rootIx >= d {
				// Found all roots.
				break
			}
			// Alternate pointer to polynomial.
			pIdx = rootIx & 1

			// Evaluate polynomial.
			xlo = int32(lsfCosTabFIXQ12[k-1]) // Q12
			ylo = lshift32(1-int32(rootIx&2), 12)
		} else {
			// Increment loop counter.
			k++
			xlo = xhi
			ylo = yhi
			thr = 0

			if k > lsfCosTabSzFix {
				i++
				if i > maxIterationsA2NLSF {
					// Set NLSFs to white spectrum and exit.
					nlsf[0] = int16(div32_16(1<<15, int32(d+1)))
					for kk := 1; kk < d; kk++ {
						nlsf[kk] = int16(int32(nlsf[kk-1]) + int32(nlsf[0]))
					}
					return
				}

				// Error: Apply progressively more bandwidth expansion and run again.
				bwexpander32(aQ16, d, 65536-lshift32(1, uint(i)))

				a2nlsfInit(aQ16, pPoly[:], qPoly[:], dd)
				pIdx = 0
				xlo = int32(lsfCosTabFIXQ12[0]) // Q12
				ylo = a2nlsfEvalPoly(pq[pIdx], xlo, dd)
				if ylo < 0 {
					// Set the first NLSF to zero and move on to the next.
					nlsf[0] = 0
					pIdx = 1
					ylo = a2nlsfEvalPoly(pq[pIdx], xlo, dd)
					rootIx = 1
				} else {
					rootIx = 0
				}
				k = 1
			}
		}
	}
}
