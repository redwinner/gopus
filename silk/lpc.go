// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK LPC analysis and quantization

package silk

import (
	"math"
)

// LPOrder is the LPC order
const LPOrder = 16

// LPCAnalysis performs LPC analysis
type LPCAnalysis struct {
	Order    int
	ACoeff   []float32
	RCoeff   []float32
	Error    float32
}

// NewLPCAnalysis creates LPC analysis context
func NewLPCAnalysis(order int) *LPCAnalysis {
	if order > LPOrder {
		order = LPOrder
	}
	return &LPCAnalysis{
		Order:  order,
		ACoeff: make([]float32, order+1), // +1 for a[0] = 1
		RCoeff: make([]float32, order),
	}
}

// Autocorrelation computes autocorrelation of signal
func Autocorrelation(signal []float32, maxLag int) []float32 {
	if maxLag <= 0 || len(signal) == 0 {
		return nil
	}

	ac := make([]float32, maxLag+1)
	// Use SIMD-accelerated autocorrelation
	simdAutocorrelation(signal, ac, maxLag, len(signal))

	return ac
}

// LevinsonDurbin computes LPC coefficients using Levinson-Durbin algorithm
func (lpc *LPCAnalysis) LevinsonDurbin(ac []float32) error {
	if len(ac) < lpc.Order+1 {
		return nil
	}

	// Initialize
	lpc.Error = ac[0]
	if lpc.Error <= 0 {
		lpc.Error = 1e-10
	}

	lpc.ACoeff[0] = 1.0

	for i := 1; i < lpc.Order; i++ {
		// Compute reflection coefficient
		sum := float32(0.0)
		for j := 1; j < i; j++ {
			sum += lpc.ACoeff[j] * ac[i-j]
		}

		k := -(ac[i] + sum) / lpc.Error
		if k > 1.0 {
			k = 1.0
		}
		if k < -1.0 {
			k = -1.0
		}

		lpc.RCoeff[i-1] = k

		// Update LPC coefficients
		if i > 1 {
			for j := 1; j <= i/2; j++ {
				tmp1 := lpc.ACoeff[j] + k*lpc.ACoeff[i-j]
				tmp2 := lpc.ACoeff[i-j] + k*lpc.ACoeff[j]
				lpc.ACoeff[j] = tmp1
				lpc.ACoeff[i-j] = tmp2
			}
		}
		lpc.ACoeff[i] = k

		// Update error
		lpc.Error *= (1 - k*k)
		if lpc.Error < 1e-10 {
			lpc.Error = 1e-10
		}
	}

	return nil
}

// Analyze analyzes a signal and computes LPC coefficients
func (lpc *LPCAnalysis) Analyze(signal []float32) error {
	// Compute autocorrelation
	ac := Autocorrelation(signal, lpc.Order)
	if ac == nil {
		return nil
	}

	// Apply window to autocorrelation (optional)
	// This reduces spectral leakage

	// Compute LPC coefficients
	return lpc.LevinsonDurbin(ac)
}

// LPCToLSF converts LPC coefficients to LSF (Line Spectral Frequencies)
func LPCToLSF(lpcCoeff []float32, lsf []float32, order int) {
	if order > LPOrder {
		order = LPOrder
	}

	// Compute LSF from LPC using Chebyshev polynomial method
	// This is a simplified implementation

	// For stability, LPC coefficients must be within unit circle
	// LSF are roots of two polynomials:
	// P(z) = A(z) + z^(-(order+1)) * A(z^(-1))
	// Q(z) = A(z) - z^(-(order+1)) * A(z^(-1))

	// Simplified: convert to frequencies directly
	for i := 0; i < order; i++ {
		// Approximate LSF from LPC
		lsf[i] = float32(math.Pi * float64(i+1) / float64(order+1))

		// Adjust based on LPC coefficient
		if i < len(lpcCoeff) {
			lsf[i] += lpcCoeff[i] * 0.1
			if lsf[i] < 0 {
				lsf[i] = 0
			}
			if lsf[i] > math.Pi {
				lsf[i] = float32(math.Pi)
			}
		}
	}

	// Ensure ordering
	for i := 1; i < order; i++ {
		if lsf[i] <= lsf[i-1] {
			lsf[i] = lsf[i-1] + 0.01
		}
	}
}

// LSFToLPC converts LSF to LPC coefficients
func LSFToLPC(lsf []float32, lpcCoeff []float32, order int) {
	if order > LPOrder {
		order = LPOrder
	}

	// Simplified conversion
	// Real implementation would use product of cosines

	for i := 0; i < order; i++ {
		lpcCoeff[i] = float32(-2.0 * math.Cos(float64(lsf[i])))
	}
}

// NLSFQuantizer quantizes LSF coefficients using codebooks
type NLSFQuantizer struct {
	Order       int
	StepSize    float32
	MinVal      float32
	MaxVal      float32
	Codebook    *NLSFCodebook
	PrevLSF     []float32
	UsePred     bool
	PredFactor  float32
}

// NewNLSFQuantizer creates NLSF quantizer with codebook
func NewNLSFQuantizer(order int) *NLSFQuantizer {
	return &NLSFQuantizer{
		Order:      order,
		StepSize:   0.01,
		MinVal:     0.0,
		MaxVal:     float32(math.Pi),
		Codebook:   nil, // Start with nil, set via SetCodebook if needed
		PrevLSF:    make([]float32, order),
		UsePred:    false,
		PredFactor: 0.5,
	}
}

// Quantize quantizes LSF coefficients with inter-frame prediction
func (q *NLSFQuantizer) Quantize(lsfIn []float32, lsfOut []int32) {
	// Check if we should use scalar quantization (when codebook is nil or incompatible)
	if q.Codebook == nil || q.Codebook.Order != q.Order {
		// Simple scalar quantization fallback
		for i := 0; i < q.Order && i < len(lsfIn) && i < len(lsfOut); i++ {
			val := lsfIn[i]
			if val < q.MinVal {
				val = q.MinVal
			}
			if val > q.MaxVal {
				val = q.MaxVal
			}
			lsfOut[i] = int32((val - q.MinVal) / q.StepSize)
		}
		return
	}

	// Compute weighted LSF for quantization
	weights := make([]float32, q.Order)
	LSFWeight(lsfIn, weights, q.Order)

	// Apply prediction if enabled
	target := make([]float32, q.Order)

	if q.UsePred {
		// Predict from previous frame
		for i := 0; i < q.Order && i < len(q.PrevLSF); i++ {
			target[i] = lsfIn[i] - q.PredFactor*q.PrevLSF[i]
		}
	} else {
		copy(target, lsfIn)
	}

	// Quantize with codebook
	bestIdx := QuantizeNLSFWithCodebook(target, q.Order, q.Codebook, weights)

	// Get quantized values
	quantized := make([]float32, q.Order)
	DequantizeNLSFWithCodebook(quantized, q.Order, q.Codebook, bestIdx)

	// Add back prediction and compute residual
	for i := 0; i < q.Order && i < len(lsfIn) && i < len(lsfOut); i++ {
		if q.UsePred {
			quantized[i] += q.PredFactor * q.PrevLSF[i]
		}

		// Clamp
		if quantized[i] < q.MinVal {
			quantized[i] = q.MinVal
		}
		if quantized[i] > q.MaxVal {
			quantized[i] = q.MaxVal
		}

		// Compute quantized index
		lsfOut[i] = int32((quantized[i] - q.MinVal) / q.StepSize)

		// Update previous LSF
		if i < len(q.PrevLSF) {
			q.PrevLSF[i] = quantized[i]
		}
	}
}

// Dequantize dequantizes LSF coefficients
func (q *NLSFQuantizer) Dequantize(lsfIn []int32, lsfOut []float32) {
	// Check if we should use scalar dequantization
	if q.Codebook == nil || q.Codebook.Order != q.Order {
		// Simple scalar dequantization fallback
		for i := 0; i < q.Order && i < len(lsfIn) && i < len(lsfOut); i++ {
			lsfOut[i] = float32(lsfIn[i])*q.StepSize + q.MinVal
		}
		return
	}

	// Base dequantization
	for i := 0; i < q.Order && i < len(lsfIn) && i < len(lsfOut); i++ {
		lsfOut[i] = float32(lsfIn[i])*q.StepSize + q.MinVal
	}

	// Apply prediction if enabled
	if q.UsePred {
		predicted := make([]float32, q.Order)
		for i := 0; i < q.Order && i < len(q.PrevLSF); i++ {
			predicted[i] = q.PredFactor * q.PrevLSF[i]
		}

		// Add prediction
		for i := 0; i < q.Order && i < len(lsfOut); i++ {
			lsfOut[i] += predicted[i]
			if lsfOut[i] < q.MinVal {
				lsfOut[i] = q.MinVal
			}
			if lsfOut[i] > q.MaxVal {
				lsfOut[i] = q.MaxVal
			}
		}

		// Update previous
		copy(q.PrevLSF, lsfOut)
	}
}

// SetCodebook sets a specific codebook for quantization
func (q *NLSFQuantizer) SetCodebook(codebook *NLSFCodebook) {
	if codebook != nil && codebook.Order == q.Order {
		q.Codebook = codebook
	}
}

// Reset resets the predictor state
func (q *NLSFQuantizer) Reset() {
	for i := range q.PrevLSF {
		q.PrevLSF[i] = 0
	}
}

// NLSFStabilize stabilizes LSF coefficients
func NLSFStabilize(lsf []float32, order int) {
	if order > LPOrder {
		order = LPOrder
	}

	const minSpacing = 0.01 // Minimum spacing between LSF

	// Ensure ordering and minimum spacing
	for i := 1; i < order; i++ {
		if lsf[i] < lsf[i-1]+minSpacing {
			lsf[i] = lsf[i-1] + minSpacing
		}
	}

	// Ensure within valid range
	for i := 0; i < order; i++ {
		if lsf[i] < 0 {
			lsf[i] = 0
		}
		if lsf[i] > math.Pi {
			lsf[i] = float32(math.Pi)
		}
	}
}

// LPCSynthesisFilter applies LPC synthesis filter
func LPCSynthesisFilter(input []float32, lpc []float32, state []float32, order int) {
	if order > LPOrder {
		order = LPOrder
	}

	for i := 0; i < len(input); i++ {
		// Apply filter: y[n] = x[n] - sum(a[k] * y[n-k])
		for j := 1; j <= order && j <= i; j++ {
			if j-1 < len(lpc) {
				input[i] -= lpc[j-1] * input[i-j]
			}
		}
	}
}

// LPCAnalysisFilter applies LPC analysis filter
func LPCAnalysisFilter(input []float32, lpc []float32, order int) {
	if order > LPOrder {
		order = LPOrder
	}

	// Create a copy for input
	inputCopy := make([]float32, len(input))
	copy(inputCopy, input)

	for i := 0; i < len(input); i++ {
		// Apply filter: e[n] = x[n] + sum(a[k] * x[n-k])
		input[i] = inputCopy[i]
		for j := 1; j <= order && j <= i; j++ {
			if j-1 < len(lpc) {
				input[i] += lpc[j-1] * inputCopy[i-j]
			}
		}
	}
}

// ResidualEnergy computes the residual energy after LPC analysis
func ResidualEnergy(signal []float32, lpc []float32, order int) float32 {
	if order > LPOrder {
		order = LPOrder
	}

	// Apply LPC analysis filter
	filtered := make([]float32, len(signal))
	copy(filtered, signal)
	LPCAnalysisFilter(filtered, lpc, order)

	// Compute residual energy
	energy := float32(0.0)
	for _, v := range filtered {
		energy += v * v
	}

	return energy
}

// WarpedLPC computes warped LPC coefficients
func WarpedLPC(signal []float32, order int, lambda float32) *LPCAnalysis {
	// Apply warping to signal
	warped := make([]float32, len(signal))
	copy(warped, signal)

	// Simple first-order all-pass warping
	prev := float32(0.0)
	for i := 0; i < len(warped); i++ {
		curr := warped[i]
		warped[i] = curr - lambda*prev
		prev = curr + lambda*warped[i]
	}

	// Compute LPC on warped signal
	lpc := NewLPCAnalysis(order)
	lpc.Analyze(warped)

	return lpc
}

// LSFWeight computes LSF weights for quantization
func LSFWeight(lsf []float32, weights []float32, order int) {
	if order > LPOrder {
		order = LPOrder
	}

	for i := 0; i < order; i++ {
		if i < len(weights) {
			// Weight is inverse of distance to neighbors
			minDist := float32(math.Pi)
			if i > 0 && i-1 < len(lsf) {
				dist := lsf[i] - lsf[i-1]
				if dist < minDist {
					minDist = dist
				}
			}
			if i < order-1 && i+1 < len(lsf) {
				dist := lsf[i+1] - lsf[i]
				if dist < minDist {
					minDist = dist
				}
			}
			if minDist > 0 {
				weights[i] = 1.0 / minDist
			} else {
				weights[i] = 100.0
			}
		}
	}
}
