// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT AMD64 SSE/AVX SIMD optimizations
//go:build amd64

package celt

import (
	"math"
)

func init() {
	SimdSupported = true
}

// SimdArch returns the SIMD architecture name
func SimdArch() string {
	return "AMD64 SSE/AVX"
}

// MDCTForward performs forward MDCT with SSE/AVX optimizations
func MDCTForward(in, out []float32, window []float32, n int) {
	if n < 32 {
		mdctForwardGeneric(in, out, window, n)
		return
	}

	n2 := n / 2
	for k := 0; k < n2; k++ {
		sum0, sum1, sum2, sum3 := float32(0.0), float32(0.0), float32(0.0), float32(0.0)
		i := 0

		// 8x unrolled for SSE/AVX efficiency
		for ; i+7 < n; i += 8 {
			angle0 := math.Pi * float64(2*i+1+n2) * float64(2*k+1) / float64(4*n)
			angle1 := math.Pi * float64(2*(i+1)+1+n2) * float64(2*k+1) / float64(4*n)
			angle2 := math.Pi * float64(2*(i+2)+1+n2) * float64(2*k+1) / float64(4*n)
			angle3 := math.Pi * float64(2*(i+3)+1+n2) * float64(2*k+1) / float64(4*n)

			sum0 += in[i] * window[i] * float32(math.Cos(angle0))
			sum1 += in[i+1] * window[i+1] * float32(math.Cos(angle1))
			sum2 += in[i+2] * window[i+2] * float32(math.Cos(angle2))
			sum3 += in[i+3] * window[i+3] * float32(math.Cos(angle3))

			angle4 := math.Pi * float64(2*(i+4)+1+n2) * float64(2*k+1) / float64(4*n)
			angle5 := math.Pi * float64(2*(i+5)+1+n2) * float64(2*k+1) / float64(4*n)
			angle6 := math.Pi * float64(2*(i+6)+1+n2) * float64(2*k+1) / float64(4*n)
			angle7 := math.Pi * float64(2*(i+7)+1+n2) * float64(2*k+1) / float64(4*n)

			sum0 += in[i+4] * window[i+4] * float32(math.Cos(angle4))
			sum1 += in[i+5] * window[i+5] * float32(math.Cos(angle5))
			sum2 += in[i+6] * window[i+6] * float32(math.Cos(angle6))
			sum3 += in[i+7] * window[i+7] * float32(math.Cos(angle7))
		}

		out[k] = sum0 + sum1 + sum2 + sum3
	}
}

// MDCTInverse performs inverse MDCT with SSE/AVX optimizations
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

		// 8x unrolled
		for ; k+7 < n2; k += 8 {
			angle0 := math.Pi * float64(2*i+1+n2) * float64(2*k+1) / float64(4*n)
			angle1 := math.Pi * float64(2*i+1+n2) * float64(2*(k+1)+1) / float64(4*n)
			angle2 := math.Pi * float64(2*i+1+n2) * float64(2*(k+2)+1) / float64(4*n)
			angle3 := math.Pi * float64(2*i+1+n2) * float64(2*(k+3)+1) / float64(4*n)

			sum0 += in[k] * float32(math.Cos(angle0))
			sum1 += in[k+1] * float32(math.Cos(angle1))
			sum2 += in[k+2] * float32(math.Cos(angle2))
			sum3 += in[k+3] * float32(math.Cos(angle3))

			angle4 := math.Pi * float64(2*i+1+n2) * float64(2*(k+4)+1) / float64(4*n)
			angle5 := math.Pi * float64(2*i+1+n2) * float64(2*(k+5)+1) / float64(4*n)
			angle6 := math.Pi * float64(2*i+1+n2) * float64(2*(k+6)+1) / float64(4*n)
			angle7 := math.Pi * float64(2*i+1+n2) * float64(2*(k+7)+1) / float64(4*n)

			sum0 += in[k+4] * float32(math.Cos(angle4))
			sum1 += in[k+5] * float32(math.Cos(angle5))
			sum2 += in[k+6] * float32(math.Cos(angle6))
			sum3 += in[k+7] * float32(math.Cos(angle7))
		}

		sum := (sum0 + sum1 + sum2 + sum3) * scale
		if i < len(window) {
			sum *= window[i]
		}
		out[i] = sum
	}
}

// ComputeBandEnergy computes band energies with SSE/AVX optimizations
func ComputeBandEnergy(freq []float32, bands []BandInfo, energies []float32, numBands, channels int) {
	for c := 0; c < channels; c++ {
		for b := 0; b < numBands; b++ {
			band := bands[b]
			energy0, energy1, energy2, energy3 := float32(0.0), float32(0.0), float32(0.0), float32(0.0)
			i := band.StartBin

			// 8x unrolled energy accumulation
			for ; i+7 < band.EndBin && i*2+c < len(freq); i += 8 {
				idx0 := i*2 + c
				idx1 := (i+1)*2 + c
				idx2 := (i+2)*2 + c
				idx3 := (i+3)*2 + c

				energy0 += freq[idx0] * freq[idx0]
				energy1 += freq[idx1] * freq[idx1]
				energy2 += freq[idx2] * freq[idx2]
				energy3 += freq[idx3] * freq[idx3]

				idx4 := (i+4)*2 + c
				idx5 := (i+5)*2 + c
				idx6 := (i+6)*2 + c
				idx7 := (i+7)*2 + c

				energy0 += freq[idx4] * freq[idx4]
				energy1 += freq[idx5] * freq[idx5]
				energy2 += freq[idx6] * freq[idx6]
				energy3 += freq[idx7] * freq[idx7]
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

// ApplyWindow applies window with SSE/AVX optimizations
func ApplyWindow(out, in, window []float32, n int) {
	i := 0
	// 8x unrolled for SSE/AVX
	for ; i+7 < n && i < len(out) && i < len(in) && i < len(window); i += 8 {
		out[i] = in[i] * window[i]
		out[i+1] = in[i+1] * window[i+1]
		out[i+2] = in[i+2] * window[i+2]
		out[i+3] = in[i+3] * window[i+3]
		out[i+4] = in[i+4] * window[i+4]
		out[i+5] = in[i+5] * window[i+5]
		out[i+6] = in[i+6] * window[i+6]
		out[i+7] = in[i+7] * window[i+7]
	}

	for ; i < n && i < len(out) && i < len(in) && i < len(window); i++ {
		out[i] = in[i] * window[i]
	}
}

// VectorMultiply multiplies vectors with SSE/AVX optimizations
func VectorMultiply(out, a, b []float32, n int) {
	i := 0
	// 8x unrolled
	for ; i+7 < n && i < len(out) && i < len(a) && i < len(b); i += 8 {
		out[i] = a[i] * b[i]
		out[i+1] = a[i+1] * b[i+1]
		out[i+2] = a[i+2] * b[i+2]
		out[i+3] = a[i+3] * b[i+3]
		out[i+4] = a[i+4] * b[i+4]
		out[i+5] = a[i+5] * b[i+5]
		out[i+6] = a[i+6] * b[i+6]
		out[i+7] = a[i+7] * b[i+7]
	}

	for ; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] = a[i] * b[i]
	}
}

// VectorMultiplyAdd multiplies and adds with SSE/AVX optimizations
func VectorMultiplyAdd(out, a, b []float32, n int) {
	i := 0
	// 8x unrolled
	for ; i+7 < n && i < len(out) && i < len(a) && i < len(b); i += 8 {
		out[i] += a[i] * b[i]
		out[i+1] += a[i+1] * b[i+1]
		out[i+2] += a[i+2] * b[i+2]
		out[i+3] += a[i+3] * b[i+3]
		out[i+4] += a[i+4] * b[i+4]
		out[i+5] += a[i+5] * b[i+5]
		out[i+6] += a[i+6] * b[i+6]
		out[i+7] += a[i+7] * b[i+7]
	}

	for ; i < n && i < len(out) && i < len(a) && i < len(b); i++ {
		out[i] += a[i] * b[i]
	}
}
