// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT SIMD generic implementations (shared across all architectures)

package celt

import (
	"math"
)

// SimdSupported indicates if SIMD is available for this architecture
// This is set to true by architecture-specific files
var SimdSupported = false

// mdctForwardGeneric is the generic MDCT forward implementation
func mdctForwardGeneric(in, out, window []float32, n int) {
	n2 := n / 2
	for k := 0; k < n2; k++ {
		sum := float32(0.0)
		for i := 0; i < n; i++ {
			angle := math.Pi * float64(2*i+1+n2) * float64(2*k+1) / float64(4*n)
			sum += in[i] * window[i] * float32(math.Cos(angle))
		}
		out[k] = sum
	}
}

// mdctInverseGeneric is the generic MDCT inverse implementation
func mdctInverseGeneric(in, out, window []float32, n int) {
	n2 := n / 2
	for i := 0; i < n; i++ {
		sum := float32(0.0)
		for k := 0; k < n2; k++ {
			angle := math.Pi * float64(2*i+1+n2) * float64(2*k+1) / float64(4*n)
			sum += in[k] * float32(math.Cos(angle))
		}
		out[i] = sum * window[i] * (4.0 / float32(n2*2))
	}
}

// computeBandEnergyGeneric is the generic band energy computation
func computeBandEnergyGeneric(freq []float32, bands []BandInfo, energies []float32, numBands, channels int) {
	for c := 0; c < channels; c++ {
		for b := 0; b < numBands; b++ {
			band := bands[b]
			energy := float32(0.0)
			for i := band.StartBin; i < band.EndBin && i*2+c < len(freq); i++ {
				idx := i*2 + c
				energy += freq[idx] * freq[idx]
			}
			energies[b*channels+c] = energy + 1e-15
		}
	}
}

// applyWindowGeneric is the generic window application
func applyWindowGeneric(out, in, window []float32, n int) {
	for i := 0; i < n && i < len(out) && i < len(in) && i < len(window); i++ {
		out[i] = in[i] * window[i]
	}
}

// vectorMultiplyGeneric is the generic vector multiplication
func vectorMultiplyGeneric(out, a, b []float32, n int) {
	for i := 0; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] * b[i]
	}
}

// vectorMultiplyAddGeneric is the generic vector multiply-add
func vectorMultiplyAddGeneric(out, a, b []float32, n int) {
	for i := 0; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] += a[i] * b[i]
	}
}
