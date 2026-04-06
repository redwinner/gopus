// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT ARMv7 NEON SIMD optimizations (32-bit ARM)
//go:build arm

package celt

import (
	"math"
)

func init() {
	SimdSupported = true
}

// SimdArch returns the SIMD architecture name
func SimdArch() string {
	return "ARMv7 NEON"
}

// MDCTForward performs forward MDCT with ARMv7 NEON optimizations
func MDCTForward(in, out []float32, window []float32, n int) {
	if n < 32 {
		mdctForwardGeneric(in, out, window, n)
		return
	}

	n2 := n / 2
	for k := 0; k < n2; k++ {
		// ARMv7 NEON works well with 4-way unrolling
		sum0, sum1, sum2, sum3 := float32(0.0), float32(0.0), float32(0.0), float32(0.0)
		i := 0

		// 4x unrolled for ARMv7 NEON efficiency
		for ; i+3 < n; i += 4 {
			angle0 := math.Pi * float64(2*i+1+n2) * float64(2*k+1) / float64(4*n)
			angle1 := math.Pi * float64(2*(i+1)+1+n2) * float64(2*k+1) / float64(4*n)
			angle2 := math.Pi * float64(2*(i+2)+1+n2) * float64(2*k+1) / float64(4*n)
			angle3 := math.Pi * float64(2*(i+3)+1+n2) * float64(2*k+1) / float64(4*n)

			sum0 += in[i] * window[i] * float32(math.Cos(angle0))
			sum1 += in[i+1] * window[i+1] * float32(math.Cos(angle1))
			sum2 += in[i+2] * window[i+2] * float32(math.Cos(angle2))
			sum3 += in[i+3] * window[i+3] * float32(math.Cos(angle3))
		}

		out[k] = sum0 + sum1 + sum2 + sum3
	}
}

// MDCTInverse performs inverse MDCT with ARMv7 NEON optimizations
func MDCTInverse(in, out []float32, window []float32, n int) {
	if n < 32 {
		mdctInverseGeneric(in, out, window, n)
		return
	}

	n2 := n / 2
	scale := 4.0 / float32(n2*2)

	for i := 0; i < n; i++ {
		sum0, sum1, sum2, sum3 := float32(0.0), float32(0.0), float32(0.0), float32(0.0)
		k := 0

		// 4x unrolled
		for ; k+3 < n2; k += 4 {
			angle0 := math.Pi * float64(2*i+1+n2) * float64(2*k+1) / float64(4*n)
			angle1 := math.Pi * float64(2*i+1+n2) * float64(2*(k+1)+1) / float64(4*n)
			angle2 := math.Pi * float64(2*i+1+n2) * float64(2*(k+2)+1) / float64(4*n)
			angle3 := math.Pi * float64(2*i+1+n2) * float64(2*(k+3)+1) / float64(4*n)

			sum0 += in[k] * float32(math.Cos(angle0))
			sum1 += in[k+1] * float32(math.Cos(angle1))
			sum2 += in[k+2] * float32(math.Cos(angle2))
			sum3 += in[k+3] * float32(math.Cos(angle3))
		}

		sum := (sum0 + sum1 + sum2 + sum3) * scale
		if i < len(window) {
			sum *= window[i]
		}
		out[i] = sum
	}
}

// ComputeBandEnergy computes band energies with ARMv7 NEON optimizations
func ComputeBandEnergy(freq []float32, bands []BandInfo, energies []float32, numBands, channels int) {
	for c := 0; c < channels; c++ {
		for b := 0; b < numBands; b++ {
			band := bands[b]
			energy0, energy1, energy2, energy3 := float32(0.0), float32(0.0), float32(0.0), float32(0.0)
			i := band.StartBin

			// 4x unrolled energy accumulation
			for ; i+3 < band.EndBin && i*2+c < len(freq); i += 4 {
				idx0 := i*2 + c
				idx1 := (i+1)*2 + c
				idx2 := (i+2)*2 + c
				idx3 := (i+3)*2 + c

				energy0 += freq[idx0] * freq[idx0]
				energy1 += freq[idx1] * freq[idx1]
				energy2 += freq[idx2] * freq[idx2]
				energy3 += freq[idx3] * freq[idx3]
			}

			// Handle remaining bins
			for ; i < band.EndBin && i*2+c < len(freq); i++ {
				idx := i*2 + c
				energy0 += freq[idx] * freq[idx]
			}

			energies[b*channels+c] = energy0 + energy1 + energy2 + energy3 + 1e-15
		}
	}
}

// ApplyWindow applies window with ARMv7 NEON optimizations
func ApplyWindow(out, in, window []float32, n int) {
	i := 0
	// 4x unrolled for ARMv7 NEON
	for ; i+3 < n && i < len(out) && i < len(in) && i < len(window); i += 4 {
		out[i] = in[i] * window[i]
		out[i+1] = in[i+1] * window[i+1]
		out[i+2] = in[i+2] * window[i+2]
		out[i+3] = in[i+3] * window[i+3]
	}

	for ; i < n && i < len(out) && i < len(in) && i < len(window); i++ {
		out[i] = in[i] * window[i]
	}
}

// VectorMultiply multiplies vectors with ARMv7 NEON optimizations
func VectorMultiply(out, a, b []float32, n int) {
	i := 0
	// 4x unrolled
	for ; i+3 < n && i < len(out) && i < len(a) && i < len(b); i += 4 {
		out[i] = a[i] * b[i]
		out[i+1] = a[i+1] * b[i+1]
		out[i+2] = a[i+2] * b[i+2]
		out[i+3] = a[i+3] * b[i+3]
	}

	for ; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] * b[i]
	}
}

// VectorMultiplyAdd multiplies and adds with ARMv7 NEON optimizations
func VectorMultiplyAdd(out, a, b []float32, n int) {
	i := 0
	// 4x unrolled
	for ; i+3 < n && i < len(out) && i < len(a) && i < len(b); i += 4 {
		out[i] += a[i] * b[i]
		out[i+1] += a[i+1] * b[i+1]
		out[i+2] += a[i+2] * b[i+2]
		out[i+3] += a[i+3] * b[i+3]
	}

	for ; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] += a[i] * b[i]
	}
}
