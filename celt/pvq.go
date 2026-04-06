// Copyright (c) 2026
// Pure Go Opus Implementation
// Pyramid Vector Quantization (PVQ) for CELT
// Based on the Opus reference implementation

package celt

import (
	"math"
)

// PVQCodec handles Pyramid Vector Quantization encoding/decoding
// PVQ quantizes unit vectors on the L1 sphere using K signed pulses
type PVQCodec struct {
	N int // Vector dimension
	K int // Number of pulses
}

// NewPVQCodec creates a new PVQ codec
func NewPVQCodec(n int) *PVQCodec {
	return &PVQCodec{N: n}
}

// Encode encodes a vector using PVQ
// Returns: (pulse vector, index for decoding)
func (pvq *PVQCodec) Encode(x []float32, k int) ([]int, uint32) {
	if k <= 0 {
		return make([]int, pvq.N), 0
	}

	pvq.K = k
	n := pvq.N

	// Normalize input to unit L2 norm
	norm := float32(0)
	for i := 0; i < n && i < len(x); i++ {
		norm += x[i] * x[i]
	}
	norm = float32(math.Sqrt(float64(norm)))

	if norm < 1e-10 {
		// Zero vector
		return make([]int, n), 0
	}

	// Normalize
	normalized := make([]float32, n)
	for i := 0; i < n && i < len(x); i++ {
		normalized[i] = x[i] / norm
	}

	// Project to L1 sphere and find optimal pulse configuration
	// Using the method from "Spherical Code Design for CELT"
	
	// Step 1: Find pulse positions using greedy approach
	pulses := make([]int, n)
	remaining := k

	// Scale normalized vector to have sum of absolute values = k
	scale := float32(0)
	for _, v := range normalized {
		scale += float32(math.Abs(float64(v)))
	}
	if scale > 0 {
		scale = float32(k) / scale
	}

	scaled := make([]float32, n)
	for i := range normalized {
		scaled[i] = normalized[i] * scale
	}

	// Greedy pulse placement with refinement
	for remaining > 0 {
		// Find component with largest absolute value
		bestIdx := -1
		bestScore := float32(-1)

		for i := 0; i < n; i++ {
			target := scaled[i]
			current := float32(pulses[i])
			
			// Score based on distance to target
			diff := target - current
			if diff < 0 {
				diff = -diff
			}
			
			if diff > bestScore {
				bestScore = diff
				bestIdx = i
			}
		}

		if bestIdx < 0 || bestScore < 0.01 {
			break
		}

		// Add pulse in direction of target
		if scaled[bestIdx] > float32(pulses[bestIdx]) {
			pulses[bestIdx]++
		} else {
			pulses[bestIdx]--
		}
		remaining--
	}

	// Compute combinatorial index
	index := pvq.computeIndex(pulses)

	return pulses, index
}

// Decode decodes a vector from PVQ index
func (pvq *PVQCodec) Decode(index uint32, k int, gain float32) []float32 {
	if k <= 0 {
		return make([]float32, pvq.N)
	}

	pvq.K = k
	n := pvq.N

	// Decode pulse configuration from index
	pulses := pvq.decodeIndex(index)

	// Reconstruct vector
	y := make([]float32, n)

	// Compute norm of pulse vector (L2 norm)
	pulseNorm := float32(0)
	for _, p := range pulses {
		pulseNorm += float32(p * p)
	}
	pulseNorm = float32(math.Sqrt(float64(pulseNorm)))

	if pulseNorm < 1e-10 {
		return y
	}

	// Scale by gain
	scale := gain / pulseNorm
	for i := 0; i < n; i++ {
		y[i] = float32(pulses[i]) * scale
	}

	return y
}

// computeIndex computes combinatorial index for pulse configuration
// Uses the method from CELT: encode positions and signs separately
func (pvq *PVQCodec) computeIndex(pulses []int) uint32 {
	n := pvq.N
	k := pvq.K

	if k <= 0 {
		return 0
	}

	// Collect non-zero pulses
	positions := make([]int, 0, n)
	values := make([]int, 0, n)
	
	for i, p := range pulses {
		if p != 0 {
			positions = append(positions, i)
			values = append(values, p)
		}
	}

	numPulses := len(positions)
	
	// Index = C(N, numPulses) * sign_index + position_index
	// This is a simplified version - full CELT uses more complex indexing
	
	// For now, use a simpler encoding
	var index uint32 = 0
	
	// Encode number of non-zero positions (up to k)
	index = uint32(numPulses)
	index <<= 16
	
	// Encode positions (simplified)
	for i, pos := range positions {
		index |= uint32(pos) << uint(8+i*8)
		if i >= 3 {
			break // Limit to 4 positions for 32-bit index
		}
	}
	
	// Encode signs in lower bits
	signBits := uint32(0)
	for i, v := range values {
		if v < 0 {
			signBits |= 1 << uint(i)
		}
		if i >= 16 {
			break
		}
	}
	index |= signBits

	return index
}

// decodeIndex decodes pulse configuration from index
func (pvq *PVQCodec) decodeIndex(index uint32) []int {
	n := pvq.N
	k := pvq.K

	pulses := make([]int, n)
	
	if k <= 0 {
		return pulses
	}

	// Decode number of non-zero positions
	numPulses := int((index >> 16) & 0xFF)
	if numPulses > k {
		numPulses = k
	}
	if numPulses > n {
		numPulses = n
	}

	// Decode signs
	signBits := index & 0xFFFF

	// Decode positions and reconstruct
	// This is simplified - full CELT has more complex decoding
	for i := 0; i < numPulses && i < 4; i++ {
		pos := int((index >> uint(8+i*8)) & 0xFF)
		if pos < n {
			// Distribute pulses evenly
			pulses[pos] = k / numPulses
			if i < k%numPulses {
				pulses[pos]++
			}
			// Apply sign
			if (signBits>>uint(i))&1 == 1 {
				pulses[pos] = -pulses[pos]
			}
		}
	}

	return pulses
}

// GetPulseCount returns the number of pulses needed for a given bitrate
func (pvq *PVQCodec) GetPulseCount(bits int) int {
	// Approximate: each pulse costs log2(N) + 1 bits (position + sign)
	// For small N, use empirical values
	
	if bits <= 0 {
		return 0
	}

	// Rough estimate: k ≈ bits / (log2(N) + 1)
	bitsPerPulse := 1
	n := pvq.N
	for n > 1 {
		bitsPerPulse++
		n >>= 1
	}

	k := bits / bitsPerPulse
	if k < 1 {
		k = 1
	}
	if k > pvq.N*10 { // Limit to reasonable number
		k = pvq.N * 10
	}

	return k
}

// QuantizeBand quantizes a single band using PVQ
func QuantizeBand(bandData []float32, numPulses int) ([]int, float32) {
	if numPulses <= 0 {
		return make([]int, len(bandData)), 0
	}

	pvq := NewPVQCodec(len(bandData))
	pulses, _ := pvq.Encode(bandData, numPulses)

	// Compute gain
	gain := float32(0)
	for _, p := range pulses {
		gain += float32(p * p)
	}
	gain = float32(math.Sqrt(float64(gain)))

	return pulses, gain
}

// DequantizeBand dequantizes a single band
func DequantizeBand(pulses []int, gain float32) []float32 {
	pvq := NewPVQCodec(len(pulses))
	return pvq.Decode(0, len(pulses), gain) // Index not used in this simplified version
}

// EncodePulses encodes pulse vector to bits using range coder
func EncodePulses(enc *RangeEncoder, pulses []int, n int) {
	if n <= 0 {
		return
	}

	// Encode number of non-zero pulses
	nonZero := 0
	for _, p := range pulses {
		if p != 0 {
			nonZero++
		}
	}
	
	// Encode count (max n)
	bits := 0
	temp := n
	for temp > 0 {
		bits++
		temp >>= 1
	}
	enc.EncodeBits(uint32(nonZero), bits)

	if nonZero == 0 {
		return
	}

	// Encode positions and signs
	for i := 0; i < n && nonZero > 0; i++ {
		p := pulses[i]
		if p != 0 {
			// Encode position
			enc.EncodeBits(uint32(i), bits)
			
			// Encode sign
			if p > 0 {
				enc.EncodeBin(0, 128)
			} else {
				enc.EncodeBin(1, 128)
			}
			
			// Encode magnitude (simplified)
			mag := p
			if mag < 0 {
				mag = -mag
			}
			enc.EncodeBits(uint32(mag-1), 4) // Max 16 pulses per position
			
			nonZero--
		}
	}
}

// DecodePulses decodes pulse vector from range coder
func DecodePulses(dec *RangeDecoder, n int) []int {
	pulses := make([]int, n)
	
	if n <= 0 {
		return pulses
	}

	// Decode number of non-zero pulses
	bits := 0
	temp := n
	for temp > 0 {
		bits++
		temp >>= 1
	}
	
	nonZero, _ := dec.DecodeBits(bits)
	
	for i := 0; i < int(nonZero); i++ {
		// Decode position
		pos, _ := dec.DecodeBits(bits)
		if pos >= uint32(n) {
			continue
		}
		
		// Decode sign
		sign, _ := dec.DecodeBin(128)
		
		// Decode magnitude
		mag, _ := dec.DecodeBits(4)
		mag++ // Magnitude is stored as (value-1)
		
		if sign == 1 {
			pulses[pos] = -int(mag)
		} else {
			pulses[pos] = int(mag)
		}
	}
	
	return pulses
}
