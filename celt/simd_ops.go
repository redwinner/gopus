// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT SIMD operations interface (fallback for generic architectures)
//go:build !arm64 && !amd64 && !arm && !xtensa && !mips && !mipsle && !mips64 && !mips64le

package celt

// MDCTForward performs forward MDCT (architecture-specific if available)
func MDCTForward(in, out []float32, window []float32, n int) {
	mdctForwardGeneric(in, out, window, n)
}

// MDCTInverse performs inverse MDCT (architecture-specific if available)
func MDCTInverse(in, out []float32, window []float32, n int) {
	mdctInverseGeneric(in, out, window, n)
}

// ComputeBandEnergy computes energy for multiple bands (SIMD accelerated)
func ComputeBandEnergy(freq []float32, bands []BandInfo, energies []float32, numBands, channels int) {
	computeBandEnergyGeneric(freq, bands, energies, numBands, channels)
}

// ApplyWindow applies a window function to a signal (SIMD accelerated)
func ApplyWindow(out, in, window []float32, n int) {
	applyWindowGeneric(out, in, window, n)
}

// VectorMultiply multiplies two vectors element-wise: out = a * b
func VectorMultiply(out, a, b []float32, n int) {
	vectorMultiplyGeneric(out, a, b, n)
}

// VectorMultiplyAdd multiplies and accumulates: out += a * b
func VectorMultiplyAdd(out, a, b []float32, n int) {
	vectorMultiplyAddGeneric(out, a, b, n)
}
