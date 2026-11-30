// Mirrors silk/float/burg_modified_FLP.c.
package silk

import "math"

// maxFrameSizeBurg mirrors MAX_FRAME_SIZE in burg_modified_FLP.c
// (subfr_length * nb_subfr = (0.005 * 16000 + 16) * 4 = 384).
const maxFrameSizeBurg = 384

// burgModifiedFLP mirrors silk_burg_modified_FLP: computes the prediction
// coefficients (LPC) from the input signal and returns the residual energy.
//
// x holds nbSubfr*subfrLength samples, where each subframe of subfrLength
// samples starts with D preceding samples.
func burgModifiedFLP(a []float32, x []float32, minInvGain float32, subfrLength, nbSubfr, d int) float32 {
	var k, n, s int
	var reachedMaxGain int
	var c0, invGain, num, nrgF, nrgB, rc, atmp, tmp1, tmp2 float64

	var cFirstRow, cLastRow [silkMaxOrderLPC]float64
	var cAf, cAb [silkMaxOrderLPC + 1]float64
	var af [silkMaxOrderLPC]float64

	// Compute autocorrelations, added over subframes.
	c0 = energyFLP(x, nbSubfr*subfrLength)
	for s = 0; s < nbSubfr; s++ {
		xPtr := s * subfrLength
		for n = 1; n < d+1; n++ {
			cFirstRow[n-1] += innerProductFLP(x[xPtr:], x[xPtr+n:], subfrLength-n)
		}
	}
	cLastRow = cFirstRow

	// Initialize. Make sure the noise corresponds to at least a unit pulse.
	cAb[0] = c0 + float64(findLpcCondFac)*c0 + 1e-1
	cAf[0] = cAb[0]
	invGain = 1.0
	reachedMaxGain = 0
	for n = 0; n < d; n++ {
		// Update first row of correlation matrix (without first element).
		// Update last row of correlation matrix (without last element, stored in
		// reversed order). Update C * Af and C * flipud(Af) (stored reversed).
		for s = 0; s < nbSubfr; s++ {
			xPtr := s * subfrLength
			tmp1 = float64(x[xPtr+n])
			tmp2 = float64(x[xPtr+subfrLength-n-1])
			for k = 0; k < n; k++ {
				cFirstRow[k] -= float64(x[xPtr+n] * x[xPtr+n-k-1])
				cLastRow[k] -= float64(x[xPtr+subfrLength-n-1] * x[xPtr+subfrLength-n+k])
				atmp = af[k]
				tmp1 += float64(x[xPtr+n-k-1]) * atmp
				tmp2 += float64(x[xPtr+subfrLength-n+k]) * atmp
			}
			for k = 0; k <= n; k++ {
				cAf[k] -= tmp1 * float64(x[xPtr+n-k])
				cAb[k] -= tmp2 * float64(x[xPtr+subfrLength-n+k-1])
			}
		}
		tmp1 = cFirstRow[n]
		tmp2 = cLastRow[n]
		for k = 0; k < n; k++ {
			atmp = af[k]
			tmp1 += cLastRow[n-k-1] * atmp
			tmp2 += cFirstRow[n-k-1] * atmp
		}
		cAf[n+1] = tmp1
		cAb[n+1] = tmp2

		// Calculate nominator and denominator for the next order reflection
		// (parcor) coefficient.
		num = cAb[n+1]
		nrgB = cAb[0]
		nrgF = cAf[0]
		for k = 0; k < n; k++ {
			atmp = af[k]
			num += cAb[n-k] * atmp
			nrgB += cAb[k+1] * atmp
			nrgF += cAf[k+1] * atmp
		}

		// Calculate the next order reflection (parcor) coefficient.
		rc = -2.0 * num / (nrgF + nrgB)

		// Update inverse prediction gain.
		tmp1 = invGain * (1.0 - rc*rc)
		if tmp1 <= float64(minInvGain) {
			// Max prediction gain exceeded; set reflection coefficient such that
			// max prediction gain is exactly hit.
			rc = math.Sqrt(1.0 - float64(minInvGain)/invGain)
			if num > 0 {
				// Ensure adjusted reflection coefficients has the original sign.
				rc = -rc
			}
			invGain = float64(minInvGain)
			reachedMaxGain = 1
		} else {
			invGain = tmp1
		}

		// Update the AR coefficients.
		for k = 0; k < (n+1)>>1; k++ {
			tmp1 = af[k]
			tmp2 = af[n-k-1]
			af[k] = tmp1 + rc*tmp2
			af[n-k-1] = tmp2 + rc*tmp1
		}
		af[n] = rc

		if reachedMaxGain != 0 {
			// Reached max prediction gain; set remaining coefficients to zero
			// and exit loop.
			for k = n + 1; k < d; k++ {
				af[k] = 0.0
			}
			break
		}

		// Update C * Af and C * Ab.
		for k = 0; k <= n+1; k++ {
			tmp1 = cAf[k]
			cAf[k] += rc * cAb[n-k+1]
			cAb[n-k+1] += rc * tmp1
		}
	}

	if reachedMaxGain != 0 {
		// Convert to silk_float.
		for k = 0; k < d; k++ {
			a[k] = float32(-af[k])
		}
		// Subtract energy of preceding samples from C0.
		for s = 0; s < nbSubfr; s++ {
			c0 -= energyFLP(x[s*subfrLength:], d)
		}
		// Approximate residual energy.
		nrgF = c0 * invGain
	} else {
		// Compute residual energy and store coefficients as silk_float.
		nrgF = cAf[0]
		tmp1 = 1.0
		for k = 0; k < d; k++ {
			atmp = af[k]
			nrgF += cAf[k+1] * atmp
			tmp1 += atmp * atmp
			a[k] = float32(-atmp)
		}
		nrgF -= float64(findLpcCondFac) * c0 * tmp1
	}

	return float32(nrgF)
}
