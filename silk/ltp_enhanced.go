// Copyright (c) 2026
// Pure Go Opus Implementation
// Enhanced SILK LTP (Long-Term Prediction) analysis

package silk

// LTPAnalysis holds enhanced LTP analysis results
type LTPAnalysis struct {
	PitchLag     int
	PitchLagFrac int        // Fractional pitch (0-3 for 1/4 sample precision)
	PitchGains   [5]float32 // 5-tap LTP coefficients
	Periodicity  float32
}

// SubSamplePitchSearch performs sub-sample precision pitch search
func SubSamplePitchSearch(signal []float32, minLag, maxLag int) (int, int, float32) {
	bestLag := minLag
	bestCorr := float32(-1e30)

	signalEnergy := float32(0)
	for _, v := range signal {
		signalEnergy += v * v
	}
	if signalEnergy < 1e-10 {
		return minLag, 0, 0
	}

	for lag := minLag; lag <= maxLag && lag < len(signal); lag++ {
		corr := float32(0)
		lagEnergy := float32(0)
		for i := lag; i < len(signal); i++ {
			corr += signal[i] * signal[i-lag]
			lagEnergy += signal[i-lag] * signal[i-lag]
		}
		if lagEnergy > 1e-10 {
			normCorr := corr / Sqrt(signalEnergy*lagEnergy)
			if normCorr > bestCorr {
				bestCorr = normCorr
				bestLag = lag
			}
		}
	}

	// Sub-sample refinement
	if bestLag > minLag && bestLag < maxLag {
		corrPrev := computeCorr(signal, bestLag-1)
		corrCurr := computeCorr(signal, bestLag)
		corrNext := computeCorr(signal, bestLag+1)

		den := corrPrev + corrNext - 2*corrCurr
		if den > 1e-10 {
			frac := (corrPrev - corrNext) / (2 * den)
			if frac < -0.5 {
				frac += 1.0
				bestLag--
			} else if frac > 0.5 {
				frac -= 1.0
				bestLag++
			}
			fracInt := int((frac + 0.5) * 4)
			if fracInt < 0 {
				fracInt = 0
			}
			if fracInt > 3 {
				fracInt = 3
			}
			return bestLag, fracInt, bestCorr
		}
	}

	return bestLag, 0, bestCorr
}

func computeCorr(signal []float32, lag int) float32 {
	if lag >= len(signal) {
		return 0
	}
	signalEnergy := float32(0)
	for _, v := range signal {
		signalEnergy += v * v
	}
	if signalEnergy < 1e-10 {
		return 0
	}
	corr := float32(0)
	lagEnergy := float32(0)
	for i := lag; i < len(signal); i++ {
		corr += signal[i] * signal[i-lag]
		lagEnergy += signal[i-lag] * signal[i-lag]
	}
	if lagEnergy > 1e-10 {
		return corr / Sqrt(signalEnergy*lagEnergy)
	}
	return 0
}

// QuantizeLTPGains quantizes 5-tap LTP coefficients
func QuantizeLTPGains(gains [5]float32) ([5]int, float32) {
	quantized := [5]int{}
	reconstructed := [5]float32{}

	for i := 0; i < 5; i++ {
		val := (gains[i] + 1.0) * 3.5
		if val < 0 {
			val = 0
		}
		if val > 7 {
			val = 7
		}
		quantized[i] = int(val + 0.5)
		reconstructed[i] = float32(quantized[i])/3.5 - 1.0
	}

	err := float32(0)
	for i := 0; i < 5; i++ {
		diff := gains[i] - reconstructed[i]
		err += diff * diff
	}

	return quantized, err
}

// DequantizeLTPGains dequantizes 5-tap LTP coefficients
func DequantizeLTPGains(quantized [5]int) [5]float32 {
	gains := [5]float32{}
	for i := 0; i < 5; i++ {
		gains[i] = float32(quantized[i])/3.5 - 1.0
	}
	return gains
}

// ComputeLTPGains computes 5-tap LTP coefficients
func ComputeLTPGains(signal []float32, pitchLag int, pitchFrac int) [5]float32 {
	gains := [5]float32{0, 0.5, 1.0, 0.5, 0}

	if pitchLag+2 >= len(signal) {
		return gains
	}

	fracDelay := float32(pitchFrac) / 4.0

	for i := 0; i < 5; i++ {
		dist := float32(absInt(i - 2))
		gains[i] = (1.0 - dist*0.3) * (1.0 - fracDelay*0.1)
	}

	sum := float32(0)
	for i := 0; i < 5; i++ {
		sum += gains[i]
	}
	if sum > 0 {
		for i := 0; i < 5; i++ {
			gains[i] /= sum
		}
	}

	return gains
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// EnhancedPitchEstimator provides enhanced pitch estimation
type EnhancedPitchEstimator struct {
	BaseEstimator *PitchEstimator
}

// NewEnhancedPitchEstimator creates enhanced pitch estimator
func NewEnhancedPitchEstimator(sampleRate int) *EnhancedPitchEstimator {
	return &EnhancedPitchEstimator{
		BaseEstimator: NewPitchEstimator(sampleRate),
	}
}

// Estimate performs enhanced pitch estimation
func (epe *EnhancedPitchEstimator) Estimate(signal []float32) *LTPAnalysis {
	analysis := &LTPAnalysis{}

	lag, frac, corr := SubSamplePitchSearch(signal, epe.BaseEstimator.MinLag, epe.BaseEstimator.MaxLag)

	analysis.PitchLag = lag
	analysis.PitchLagFrac = frac
	analysis.Periodicity = corr
	analysis.PitchGains = ComputeLTPGains(signal, lag, frac)

	return analysis
}
