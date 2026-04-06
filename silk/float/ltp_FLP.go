// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Floating-point LTP analysis

package silk

// silk_find_LTP_FLP finds LTP coefficients for floating-point
// XX: correlation matrix output
// xX: correlation vector output
// r_ptr: LPC residual
// lag: pitch lags for each subframe
// subfr_length: subframe length
// nb_subfr: number of subframes
func silk_find_LTP_FLP(XX []float32, xX []float32, r_ptr []float32, lag []int, subfr_length, nb_subfr int) {

	const LTP_ORDER = 5

	// For each subframe
	for s := 0; s < nb_subfr; s++ {
		r_start := s * subfr_length
		pitch_lag := lag[s]

		// Limit pitch lag
		if pitch_lag < 2 {
			pitch_lag = 2
		}
		if pitch_lag > subfr_length-2 {
			pitch_lag = subfr_length - 2
		}

		// Compute correlation matrix XX
		xx_offset := s * LTP_ORDER * LTP_ORDER
		for i := 0; i < LTP_ORDER; i++ {
			for j := 0; j < LTP_ORDER; j++ {
				var sum float32 = 0
				for k := 0; k < subfr_length; k++ {
					if r_start+k-pitch_lag-i >= 0 && r_start+k-pitch_lag-j >= 0 {
						sum += r_ptr[r_start+k-pitch_lag-i] * r_ptr[r_start+k-pitch_lag-j]
					}
				}
				XX[xx_offset+i*LTP_ORDER+j] = sum
			}
		}

		// Compute correlation vector xX
		xX_offset := s * LTP_ORDER
		for i := 0; i < LTP_ORDER; i++ {
			var sum float32 = 0
			for k := 0; k < subfr_length; k++ {
				if r_start+k-pitch_lag-i >= 0 {
					sum += r_ptr[r_start+k-pitch_lag-i] * r_ptr[r_start+k]
				}
			}
			xX[xX_offset+i] = sum
		}
	}
}

// silk_LTP_analysis_filter_FLP applies LTP analysis filter
// LTP_res: output LTP residual
// x: input signal
// B: LTP coefficients [LTP_ORDER * MAX_NB_SUBFR]
// pitchL: pitch lags
// invGains: inverse quantization gains
// subfr_length: subframe length
// nb_subfr: number of subframes
// pre_length: preceding samples length
func silk_LTP_analysis_filter_FLP(LTP_res []float32, x []float32, B []float32, pitchL []int, invGains []float32, subfr_length, nb_subfr, pre_length int) {

	const LTP_ORDER = 5

	for s := 0; s < nb_subfr; s++ {
		pitch_lag := pitchL[s]
		inv_gain := invGains[s]

		// Limit pitch lag
		if pitch_lag < 2 {
			pitch_lag = 2
		}
		if pitch_lag > pre_length+subfr_length-2 {
			pitch_lag = pre_length + subfr_length - 2
		}

		B_ptr := B[s*LTP_ORDER:]

		// Apply LTP filter: y[n] = x[n] - sum(b[i] * x[n-lag-i])
		for n := 0; n < subfr_length; n++ {
			x_idx := pre_length + n
			var ltp_pred float32 = 0
			for i := 0; i < LTP_ORDER; i++ {
				ref_idx := x_idx - pitch_lag - i
				if ref_idx >= 0 && ref_idx < len(x) {
					ltp_pred += B_ptr[i] * x[ref_idx]
				}
			}
			// Scale by inverse gain
			LTP_res[s*subfr_length+n] = (x[x_idx] - ltp_pred) * inv_gain
		}
	}
}

// silk_LTP_scale_ctrl_FLP controls LTP scaling
func silk_LTP_scale_ctrl_FLP(nbSubframes int, invGain []float32) {
	// Compute LTP scaling based on conditions
	// This is a simplified version
	for s := 0; s < nbSubframes; s++ {
		// Default inverse gain
		if invGain[s] == 0 {
			invGain[s] = 1.0
		}
	}
}

// silk_residual_energy_covar_FLP computes residual energy from covariance
// c: filter coefficients
// wXX: weighted correlation matrix (modified in place)
// wXx: weighted correlation vector
// wxx: weighted correlation value
// D: dimension
func silk_residual_energy_covar_FLP(c []float32, wXX []float32, wXx []float32, wxx float32, D int) float32 {
	// nrg = wxx - 2 * wXx * c + c' * wXX * c
	result := wxx

	// -2 * wXx * c
	for i := 0; i < D; i++ {
		result -= 2 * wXx[i] * c[i]
	}

	// c' * wXX * c
	for i := 0; i < D; i++ {
		var sum float32 = 0
		for j := 0; j < D; j++ {
			sum += wXX[i*D+j] * c[j]
		}
		result += c[i] * sum
	}

	return result
}

// silk_corrMatrix_FLP computes correlation matrix
// x: input vector [L + order - 1]
// L: vector length
// Order: max lag
// XX: output matrix [order x order]
func silk_corrMatrix_FLP(x []float32, L, Order int, XX []float32) {
	for i := 0; i < Order; i++ {
		for j := 0; j < Order; j++ {
			var sum float32 = 0
			for k := 0; k < L; k++ {
				sum += x[k+i] * x[k+j]
			}
			XX[i*Order+j] = sum
		}
	}
}

// silk_corrVector_FLP computes correlation vector
// x: input vector [L + order - 1]
// t: target vector [L]
// L: vector length
// Order: max lag
// Xt: output vector [order]
func silk_corrVector_FLP(x, t []float32, L, Order int, Xt []float32) {
	for i := 0; i < Order; i++ {
		var sum float32 = 0
		for k := 0; k < L; k++ {
			sum += x[k+i] * t[k]
		}
		Xt[i] = sum
	}
}