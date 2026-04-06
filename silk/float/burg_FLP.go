// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Floating-point modified Burg algorithm

package silk

// silk_burg_modified_FLP computes modified Burg algorithm for floating-point
// res_nrg: residual energy output
// A: prediction coefficients output (length order)
// x: input signal
// minInvGain: minimum inverse gain
// subfr_length: subframe length
// nb_subfr: number of subframes
// D: order
func silk_burg_modified_FLP(res_nrg *float32, A []float32, x []float32, minInvGain float32, subfr_length, nb_subfr, D int) {

	const (
		FIND_LPC_COND_FAC = 0.5e-3
	)

	// Compute energy C0
	C0 := float64(0)
	for i := 0; i < subfr_length*nb_subfr; i++ {
		C0 += float64(x[i]) * float64(x[i])
	}

	// Add regularization
	C0 += FIND_LPC_COND_FAC * C0

	// Compute first row of correlation matrix
	C_first_row := make([]float64, D)
	for s := 0; s < nb_subfr; s++ {
		x_ptr := x[s*subfr_length:]
		for n := 1; n <= D; n++ {
			var sum float64
			for i := 0; i < subfr_length-n; i++ {
				sum += float64(x_ptr[i]) * float64(x_ptr[i+n])
			}
			C_first_row[n-1] += sum
		}
	}

	// Initialize CAf and CAb
	CAf := make([]float64, D+1)
	CAb := make([]float64, D+1)
	CAf[0] = C0
	CAb[0] = C0

	// Copy first row
	for n := 1; n <= D; n++ {
		CAf[n] = float64(C_first_row[n-1])
		CAb[n] = float64(C_first_row[n-1])
	}

	// Initialize A
	for i := 0; i < D; i++ {
		A[i] = 0
	}

	// Burg recursion
	for n := 0; n < D; n++ {
		// Compute numerator
		var num float64
		for s := 0; s < nb_subfr; s++ {
			x_ptr := x[s*subfr_length:]
			for i := n + 1; i < subfr_length; i++ {
				num += float64(x_ptr[i]) * float64(x_ptr[i-n-1])
			}
		}

		// Denominator
		denom := CAf[n] + CAb[n]
		if denom <= 0 {
			denom = 1
		}

		// Reflection coefficient
		rc := -num / denom

		// Check for instability
		if rc >= 1 || rc <= -1 {
			break
		}

		// Update A coefficients
		for k := 0; k <= n; k++ {
			tmp1 := A[k]
			tmp2 := A[n-k]
			A[k] = tmp1 + float32(rc*float64(tmp2))
		}

		// Update CAf and CAb
		for k := 0; k <= n; k++ {
			CAf[k+1] += rc * CAb[n-k]
			CAb[k+1] += rc * CAf[n-k]
		}

		// Check against minInvGain
		if minInvGain > 0 {
			norm_A := float64(A[0])
			if norm_A < 0 {
				norm_A = -norm_A
			}
			for k := 1; k <= n; k++ {
				absAk := float64(A[k])
				if absAk < 0 {
					absAk = -absAk
				}
				if absAk > norm_A {
					norm_A = absAk
				}
			}

			// Check if gain exceeded
			if norm_A > 0 && norm_A*float64(minInvGain) > 1e9 {
				break
			}
		}
	}

	// Residual energy
	nrg := float32(CAf[0])
	if nrg <= 0 {
		nrg = 1
	}
	*res_nrg = nrg
}

// silk_LPC_analysis_filter_FLP applies LPC analysis filter
// r_LPC: output residual signal
// PredCoef: LPC coefficients
// s: input signal
// length: signal length
// order: LPC order
func silk_LPC_analysis_filter_FLP(r_LPC, PredCoef []float32, s []float32, length, order int) {
	for i := 0; i < length; i++ {
		var sum float32 = s[i]
		for j := 1; j <= order; j++ {
			if i-j >= 0 {
				sum -= PredCoef[j-1] * s[i-j]
			}
		}
		r_LPC[i] = sum
	}
}

// silk_residual_energy_FLP computes residual energy
// nrgs: output energies per subframe
// x: input signal
// a: AR coefficients [2][order]
// gains: quantization gains
// subfr_length: subframe length
// nb_subfr: number of subframes
// order: LPC order
func silk_residual_energy_FLP(nrgs []float32, x []float32, a [2][]float32, gains []float32, subfr_length, nb_subfr, order int) {
	for s := 0; s < nb_subfr; s++ {
		start := s * subfr_length
		end := start + subfr_length

		var energy float32 = 0
		for i := start; i < end; i++ {
			var pred float32 = 0
			for j := 1; j <= order; j++ {
				if i-j >= start {
					pred += a[s%2][j-1] * x[i-j]
				}
			}
			residual := x[i] - pred
			energy += residual * residual
		}

		// Scale by gain
		if s < len(gains) && gains[s] > 0 {
			energy *= gains[s] * gains[s]
		}

		nrgs[s] = energy
	}
}