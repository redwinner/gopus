// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK pitch estimation

package silk

// PitchEstimator performs pitch estimation
type PitchEstimator struct {
	MinLag      int
	MaxLag      int
	SampleRate  int
}

// NewPitchEstimator creates pitch estimator
func NewPitchEstimator(sampleRate int) *PitchEstimator {
	var minLag, maxLag int

	switch sampleRate {
	case FsKHz8 * 1000:
		minLag = PitchEstMinLag8KHz
		maxLag = PitchEstMaxLag8KHz
	case FsKHz12 * 1000:
		minLag = PitchEstMinLag12KHz
		maxLag = PitchEstMaxLag12KHz
	case FsKHz16 * 1000:
		minLag = PitchEstMinLag16KHz
		maxLag = PitchEstMaxLag16KHz
	default:
		minLag = PitchEstMinLag8KHz
		maxLag = PitchEstMaxLag8KHz
	}

	return &PitchEstimator{
		MinLag:     minLag,
		MaxLag:     maxLag,
		SampleRate: sampleRate,
	}
}

// OpenLoopEstimate performs open-loop pitch estimation
func (pe *PitchEstimator) OpenLoopEstimate(signal []float32) int {
	bestLag := pe.MinLag
	bestCorr := float32(-1e30)

	// Normalize signal energy using SIMD
	signalEnergy := simdEnergy(signal, len(signal))
	if signalEnergy < 1e-10 {
		return pe.MinLag
	}

	// Search for best lag
	for lag := pe.MinLag; lag <= pe.MaxLag && lag < len(signal); lag++ {
		// Compute normalized correlation using SIMD
		corr := simdDotProduct(signal[lag:], signal[:len(signal)-lag], len(signal)-lag)
		lagEnergy := simdEnergy(signal[:len(signal)-lag], len(signal)-lag)

		if lagEnergy > 1e-10 {
			// Normalized correlation
			normCorr := corr / Sqrt(signalEnergy*lagEnergy)
			if normCorr > bestCorr {
				bestCorr = normCorr
				bestLag = lag
			}
		}
	}

	return bestLag
}

// RefinedEstimate refines pitch estimate using parabolic interpolation
func (pe *PitchEstimator) RefinedEstimate(signal []float32, coarseLag int) float32 {
	if coarseLag <= pe.MinLag || coarseLag >= pe.MaxLag {
		return float32(coarseLag)
	}

	// Compute correlations at neighboring lags
	var corr [3]float32
	lags := [3]int{coarseLag - 1, coarseLag, coarseLag + 1}

	signalEnergy := simdEnergy(signal, len(signal))
	if signalEnergy < 1e-10 {
		return float32(coarseLag)
	}

	for i, lag := range lags {
		if lag >= len(signal) {
			continue
		}
		corr[i] = 0
		lagEnergy := float32(0.0)
		for j := lag; j < len(signal); j++ {
			corr[i] += signal[j] * signal[j-lag]
			lagEnergy += signal[j-lag] * signal[j-lag]
		}
		if lagEnergy > 1e-10 {
			corr[i] /= Sqrt(signalEnergy * lagEnergy)
		}
	}

	// Parabolic interpolation
	if corr[0]+corr[2]-2*corr[1] > 1e-10 {
		shift := (corr[0] - corr[2]) / (2 * (corr[0] + corr[2] - 2*corr[1]))
		return float32(coarseLag) + shift
	}

	return float32(coarseLag)
}

// EstimatePitchGain estimates pitch gain for a given lag
func (pe *PitchEstimator) EstimatePitchGain(signal []float32, lag int) float32 {
	if lag >= len(signal) {
		return 0
	}

	// Compute correlation using SIMD
	corr := simdDotProduct(signal[lag:], signal[:len(signal)-lag], len(signal)-lag)
	signalEnergy := simdEnergy(signal[lag:], len(signal)-lag)
	lagEnergy := simdEnergy(signal[:len(signal)-lag], len(signal)-lag)

	if lagEnergy > 1e-10 && signalEnergy > 1e-10 {
		// Gain = correlation / lag_energy
		gain := corr / lagEnergy
		// Limit gain to reasonable range
		if gain > 1.0 {
			gain = 1.0
		}
		if gain < -1.0 {
			gain = -1.0
		}
		return gain
	}

	return 0
}

// CloseLoopSearch performs closed-loop pitch search
func (pe *PitchEstimator) CloseLoopSearch(target []float32, swBuf []float32, lag []int) {
	// Closed-loop search around open-loop estimate
	for i := 0; i < len(lag); i++ {
		if i >= len(target) {
			break
		}

		bestLag := lag[i]
		bestDist := float32(1e30)

		// Search range around open-loop estimate
		searchStart := lag[i] - 2
		searchEnd := lag[i] + 2

		if searchStart < pe.MinLag {
			searchStart = pe.MinLag
		}
		if searchEnd > pe.MaxLag {
			searchEnd = pe.MaxLag
		}

		for l := searchStart; l <= searchEnd && l < len(swBuf); l++ {
			// Compute synthesis error
			dist := float32(0.0)
			for j := 0; j < len(target) && j < len(swBuf)-l; j++ {
				err := target[j] - swBuf[l+j]
				dist += err * err
			}

			if dist < bestDist {
				bestDist = dist
				bestLag = l
			}
		}

		lag[i] = bestLag
	}
}

// EstimatePitchAndGain estimates both pitch and gain
func (pe *PitchEstimator) EstimatePitchAndGain(signal []float32) (int, float32) {
	// Open-loop estimate
	lag := pe.OpenLoopEstimate(signal)

	// Estimate gain
	gain := pe.EstimatePitchGain(signal, lag)

	return lag, gain
}

// PitchQuantizer quantizes pitch lags
type PitchQuantizer struct {
	MinLag      int
	MaxLag      int
}

// NewPitchQuantizer creates pitch quantizer
func NewPitchQuantizer(minLag, maxLag int) *PitchQuantizer {
	return &PitchQuantizer{
		MinLag: minLag,
		MaxLag: maxLag,
	}
}

// Quantize quantizes a pitch lag
func (pq *PitchQuantizer) Quantize(lag float32) int {
	// Quantize to integer lag
	quantized := int(lag + 0.5)

	// Clamp to valid range
	if quantized < pq.MinLag {
		quantized = pq.MinLag
	}
	if quantized > pq.MaxLag {
		quantized = pq.MaxLag
	}

	return quantized
}

// QuantizeGain quantizes pitch gain
func QuantizeGain(gain float32) int {
	// Quantize gain to 3 bits (0-7)
	quantized := int((gain + 1.0) * 3.5 + 0.5)
	if quantized < 0 {
		quantized = 0
	}
	if quantized > 7 {
		quantized = 7
	}
	return quantized
}

// DequantizeGain dequantizes pitch gain
func DequantizeGain(quantized int) float32 {
	// Dequantize from 3 bits
	if quantized < 0 {
		quantized = 0
	}
	if quantized > 7 {
		quantized = 7
	}
	return float32(quantized)/3.5 - 1.0
}

// PreFilter applies pitch pre-filter
func PreFilter(signal []float32, pitchLag int, pitchGain float32) {
	if pitchLag >= len(signal) || pitchGain == 0 {
		return
	}

	// Simple pitch enhancement
	for i := pitchLag; i < len(signal); i++ {
		signal[i] += pitchGain * signal[i-pitchLag]
	}
}

// PostFilter applies pitch post-filter
func PostFilter(signal []float32, pitchLag int, pitchGain float32) {
	if pitchLag >= len(signal) || pitchGain == 0 {
		return
	}

	// Short-term pitch post-filter
	for i := pitchLag; i < len(signal); i++ {
		signal[i] = signal[i] + 0.5*pitchGain*signal[i-pitchLag]
	}
}

// HarmonicNoiseShaping applies harmonic noise shaping
func HarmonicNoiseShaping(signal []float32, pitchLag int, strength float32) {
	if pitchLag >= len(signal) {
		return
	}

	// Apply harmonic shaping based on pitch
	for i := pitchLag; i < len(signal); i++ {
		// Reduce noise between harmonics
		harmonic := (signal[i] + signal[i-pitchLag]) / 2
		signal[i] = harmonic*strength + signal[i]*(1-strength)
	}
}
