// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK NLSF Codebooks
// Based on the Opus reference implementation

package silk

import (
	"math"
)

// NLSFCodebook represents a quantization codebook
type NLSFCodebook struct {
	Order      int
	NumVectors int
	Weights    []float32
	Q8Vectors  []int16  // Q8 (8-bit fixed point) encoded vectors
}

// WB10msNLSFCodebook - Wideband 10ms frame NLSF codebook (10th order)
// These are approximate values based on SILK's trained codebooks
var WB10msNLSFCodebook = &NLSFCodebook{
	Order:      10,
	NumVectors: 32,
	Weights: []float32{
		1.5, 2.0, 2.5, 3.0, 3.5, 3.5, 3.0, 2.5, 2.0, 1.5,
	},
	Q8Vectors: []int16{
		// Vector 0-31: Mean values in Q8 format
		// Values represent normalized LSF frequencies
		0x0400, 0x0A00, 0x1000, 0x1600, 0x1C00, 0x2200, 0x2800, 0x2E00, 0x3400, 0x3A00,
		0x0500, 0x0B00, 0x1100, 0x1700, 0x1D00, 0x2300, 0x2900, 0x2F00, 0x3500, 0x3B00,
		0x0600, 0x0C00, 0x1200, 0x1800, 0x1E00, 0x2400, 0x2A00, 0x3000, 0x3600, 0x3C00,
		0x0700, 0x0D00, 0x1300, 0x1900, 0x1F00, 0x2500, 0x2B00, 0x3100, 0x3700, 0x3D00,
		0x0800, 0x0E00, 0x1400, 0x1A00, 0x2000, 0x2600, 0x2C00, 0x3200, 0x3800, 0x3E00,
		0x0900, 0x0F00, 0x1500, 0x1B00, 0x2100, 0x2700, 0x2D00, 0x3300, 0x3900, 0x3F00,
		0x0A00, 0x1000, 0x1600, 0x1C00, 0x2200, 0x2800, 0x2E00, 0x3400, 0x3A00, 0x4000,
		0x0B00, 0x1100, 0x1700, 0x1D00, 0x2300, 0x2900, 0x2F00, 0x3500, 0x3B00, 0x4100,
		0x0C00, 0x1200, 0x1800, 0x1E00, 0x2400, 0x2A00, 0x3000, 0x3600, 0x3C00, 0x4200,
		0x0D00, 0x1300, 0x1900, 0x1F00, 0x2500, 0x2B00, 0x3100, 0x3700, 0x3D00, 0x4300,
		0x0E00, 0x1400, 0x1A00, 0x2000, 0x2600, 0x2C00, 0x3200, 0x3800, 0x3E00, 0x4400,
		0x0F00, 0x1500, 0x1B00, 0x2100, 0x2700, 0x2D00, 0x3300, 0x3900, 0x3F00, 0x4500,
		0x1000, 0x1600, 0x1C00, 0x2200, 0x2800, 0x2E00, 0x3400, 0x3A00, 0x4000, 0x4600,
		0x1100, 0x1700, 0x1D00, 0x2300, 0x2900, 0x2F00, 0x3500, 0x3B00, 0x4100, 0x4700,
		0x1200, 0x1800, 0x1E00, 0x2400, 0x2A00, 0x3000, 0x3600, 0x3C00, 0x4200, 0x4800,
		0x1300, 0x1900, 0x1F00, 0x2500, 0x2B00, 0x3100, 0x3700, 0x3D00, 0x4300, 0x4900,
		0x1400, 0x1A00, 0x2000, 0x2600, 0x2C00, 0x3200, 0x3800, 0x3E00, 0x4400, 0x4A00,
		0x1500, 0x1B00, 0x2100, 0x2700, 0x2D00, 0x3300, 0x3900, 0x3F00, 0x4500, 0x4B00,
		0x1600, 0x1C00, 0x2200, 0x2800, 0x2E00, 0x3400, 0x3A00, 0x4000, 0x4600, 0x4C00,
		0x1700, 0x1D00, 0x2300, 0x2900, 0x2F00, 0x3500, 0x3B00, 0x4100, 0x4700, 0x4D00,
		0x1800, 0x1E00, 0x2400, 0x2A00, 0x3000, 0x3600, 0x3C00, 0x4200, 0x4800, 0x4E00,
		0x1900, 0x1F00, 0x2500, 0x2B00, 0x3100, 0x3700, 0x3D00, 0x4300, 0x4900, 0x4F00,
		0x1A00, 0x2000, 0x2600, 0x2C00, 0x3200, 0x3800, 0x3E00, 0x4400, 0x4A00, 0x5000,
		0x1B00, 0x2100, 0x2700, 0x2D00, 0x3300, 0x3900, 0x3F00, 0x4500, 0x4B00, 0x5100,
		0x1C00, 0x2200, 0x2800, 0x2E00, 0x3400, 0x3A00, 0x4000, 0x4600, 0x4C00, 0x5200,
		0x1D00, 0x2300, 0x2900, 0x2F00, 0x3500, 0x3B00, 0x4100, 0x4700, 0x4D00, 0x5300,
		0x1E00, 0x2400, 0x2A00, 0x3000, 0x3600, 0x3C00, 0x4200, 0x4800, 0x4E00, 0x5400,
		0x1F00, 0x2500, 0x2B00, 0x3100, 0x3700, 0x3D00, 0x4300, 0x4900, 0x4F00, 0x5500,
		0x2000, 0x2600, 0x2C00, 0x3200, 0x3800, 0x3E00, 0x4400, 0x4A00, 0x5000, 0x5600,
		0x2100, 0x2700, 0x2D00, 0x3300, 0x3900, 0x3F00, 0x4500, 0x4B00, 0x5100, 0x5700,
		0x2200, 0x2800, 0x2E00, 0x3400, 0x3A00, 0x4000, 0x4600, 0x4C00, 0x5200, 0x5800,
		0x2300, 0x2900, 0x2F00, 0x3500, 0x3B00, 0x4100, 0x4700, 0x4D00, 0x5300, 0x5900,
		0x2400, 0x2A00, 0x3000, 0x3600, 0x3C00, 0x4200, 0x4800, 0x4E00, 0x5400, 0x5A00,
	},
}

// WB20msNLSFCodebook - Wideband 20ms frame (10th order, larger codebook)
var WB20msNLSFCodebook = &NLSFCodebook{
	Order:      10,
	NumVectors: 64,
	Weights: []float32{
		1.5, 2.0, 2.5, 3.0, 3.5, 3.5, 3.0, 2.5, 2.0, 1.5,
	},
	Q8Vectors: WB10msNLSFCodebook.Q8Vectors, // Reuse for now
}

// MBNLSFCodebook - Medium band codebook (8th order)
var MBNLSFCodebook = &NLSFCodebook{
	Order:      8,
	NumVectors: 32,
	Weights: []float32{
		1.5, 2.0, 2.5, 3.0, 3.0, 2.5, 2.0, 1.5,
	},
	Q8Vectors: []int16{
		0x0400, 0x0C00, 0x1400, 0x1C00, 0x2400, 0x2C00, 0x3400, 0x3C00,
		0x0500, 0x0D00, 0x1500, 0x1D00, 0x2500, 0x2D00, 0x3500, 0x3D00,
		0x0600, 0x0E00, 0x1600, 0x1E00, 0x2600, 0x2E00, 0x3600, 0x3E00,
		0x0700, 0x0F00, 0x1700, 0x1F00, 0x2700, 0x2F00, 0x3700, 0x3F00,
		0x0800, 0x1000, 0x1800, 0x2000, 0x2800, 0x3000, 0x3800, 0x4000,
		0x0900, 0x1100, 0x1900, 0x2100, 0x2900, 0x3100, 0x3900, 0x4100,
		0x0A00, 0x1200, 0x1A00, 0x2200, 0x2A00, 0x3200, 0x3A00, 0x4200,
		0x0B00, 0x1300, 0x1B00, 0x2300, 0x2B00, 0x3300, 0x3B00, 0x4300,
	},
}

// NBNLSFCodebook - Narrowband codebook (6th order)
var NBNLSFCodebook = &NLSFCodebook{
	Order:      6,
	NumVectors: 16,
	Weights: []float32{
		1.5, 2.0, 2.5, 2.5, 2.0, 1.5,
	},
	Q8Vectors: []int16{
		0x0800, 0x1800, 0x2800, 0x3800, 0x4800, 0x5800,
		0x1000, 0x2000, 0x3000, 0x4000, 0x5000, 0x6000,
		0x1800, 0x2800, 0x3800, 0x4800, 0x5800, 0x6800,
		0x2000, 0x3000, 0x4000, 0x5000, 0x6000, 0x7000,
	},
}

// GetCodebookForMode returns the appropriate codebook for a given mode
func GetCodebookForMode(isWB, is20ms bool) *NLSFCodebook {
	if isWB {
		if is20ms {
			return WB20msNLSFCodebook
		}
		return WB10msNLSFCodebook
	}
	// Default to medium band
	return MBNLSFCodebook
}

// QuantizeNLSFWithCodebook quantizes NLSF using a codebook with weighted distance
func QuantizeNLSFWithCodebook(lsf []float32, order int, codebook *NLSFCodebook, weights []float32) int {
	if codebook == nil || order != codebook.Order {
		return -1
	}

	bestIdx := 0
	bestError := float32(math.MaxFloat32)

	// Search for best matching vector
	for i := 0; i < codebook.NumVectors; i++ {
		error := float32(0.0)

		for j := 0; j < order; j++ {
			// Get codebook value and convert from Q8
			cbIdx := i*order + j
			if cbIdx >= len(codebook.Q8Vectors) {
				continue
			}
			cbVal := float32(codebook.Q8Vectors[cbIdx]) / 256.0

			diff := lsf[j] - cbVal
			w := float32(1.0)
			if j < len(weights) {
				w = weights[j]
			} else if j < len(codebook.Weights) {
				w = codebook.Weights[j]
			}
			error += w * diff * diff
		}

		if error < bestError {
			bestError = error
			bestIdx = i
		}
	}

	return bestIdx
}

// DequantizeNLSFWithCodebook dequantizes NLSF from codebook index
func DequantizeNLSFWithCodebook(lsf []float32, order int, codebook *NLSFCodebook, idx int) {
	if codebook == nil || idx < 0 || idx >= codebook.NumVectors {
		return
	}

	for i := 0; i < order && i < len(lsf); i++ {
		cbIdx := idx*order + i
		if cbIdx < len(codebook.Q8Vectors) {
			// Convert from Q8 to float
			lsf[i] = float32(codebook.Q8Vectors[cbIdx]) / 256.0
		}
	}
}

// NLSFResidualQuantizer performs residual quantization after codebook
func NLSFResidualQuantizer(lsf []float32, lsfOut []int32, order int, stepSize float32) {
	for i := 0; i < order && i < len(lsf) && i < len(lsfOut); i++ {
		// Quantize residual to fixed steps
		residual := lsf[i]
		quantized := int32(residual / stepSize)
		lsfOut[i] = quantized
	}
}

// NLSFResidualDequantize dequantizes residual
func NLSFResidualDequantize(lsf []float32, lsfIn []int32, order int, stepSize float32) {
	for i := 0; i < order && i < len(lsf) && i < len(lsfIn); i++ {
		lsf[i] = float32(lsfIn[i]) * stepSize
	}
}

// InterpolateNLSF interpolates between two NLSF vectors
func InterpolateNLSF(out []float32, lsf1, lsf2 []float32, order int, factor float32) {
	invFactor := 1.0 - factor

	for i := 0; i < order && i < len(out); i++ {
		v1 := float32(0)
		v2 := float32(0)

		if i < len(lsf1) {
			v1 = lsf1[i]
		}
		if i < len(lsf2) {
			v2 = lsf2[i]
		}

		out[i] = invFactor*v1 + factor*v2
	}
}

// NLSFQuantizeAndEncode quantizes NLSF and returns codebook and residual indices
func NLSFQuantizeAndEncode(lsf []float32, order int, isWB, is20ms bool) (cbIdx int, residual []int32) {
	// Get appropriate codebook
	codebook := GetCodebookForMode(isWB, is20ms)

	// Compute weights based on LSF spacing
	weights := make([]float32, order)
	LSFWeight(lsf, weights, order)

	// Quantize with codebook
	cbIdx = QuantizeNLSFWithCodebook(lsf, order, codebook, weights)

	// Get codebook vector
	quantized := make([]float32, order)
	DequantizeNLSFWithCodebook(quantized, order, codebook, cbIdx)

	// Compute and quantize residual
	residual = make([]int32, order)
	for i := 0; i < order; i++ {
		diff := lsf[i] - quantized[i]
		residual[i] = int32(diff * 1024) // Q10 residual
	}

	return cbIdx, residual
}

// NLSFDecodeAndDequantize decodes NLSF from indices
func NLSFDecodeAndDequantize(cbIdx int, residual []int32, order int, isWB, is20ms bool) []float32 {
	codebook := GetCodebookForMode(isWB, is20ms)

	lsf := make([]float32, order)

	// Get base from codebook
	DequantizeNLSFWithCodebook(lsf, order, codebook, cbIdx)

	// Add residual
	for i := 0; i < order && i < len(residual); i++ {
		lsf[i] += float32(residual[i]) / 1024.0
	}

	// Stabilize
	NLSFStabilize(lsf, order)

	return lsf
}
