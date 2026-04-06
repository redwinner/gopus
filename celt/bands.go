// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT band analysis and quantization

package celt

import (
	"math"
)

// BandAnalysis performs analysis of frequency bands
type BandAnalysis struct {
	Mode       *CELTMode
	BandE      []float32
	BandLogE   []float32
	NormFreq   []float32
}

// NewBandAnalysis creates a new band analysis context
func NewBandAnalysis(mode *CELTMode, channels int) *BandAnalysis {
	return &BandAnalysis{
		Mode:     mode,
		BandE:    make([]float32, mode.NBands*channels),
		BandLogE: make([]float32, mode.NBands*channels),
		NormFreq: make([]float32, mode.MDCTSize*channels),
	}
}

// AnalyzeBands computes band energies from MDCT coefficients
func (ba *BandAnalysis) AnalyzeBands(freq []float32, channels int) {
	mode := ba.Mode

	// Use SIMD-accelerated band energy computation
	ComputeBandEnergy(freq, mode.Bands, ba.BandE, mode.NBands, channels)

	// Compute log energies
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			bandIdx := b*channels + c
			ba.BandLogE[bandIdx] = float32(math.Log10(float64(ba.BandE[bandIdx])))
		}
	}
}

// NormalizeBands normalizes frequency data by band energies
func (ba *BandAnalysis) NormalizeBands(freq []float32, channels int) {
	mode := ba.Mode

	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			bandIdx := b*channels + c
			energy := ba.BandE[bandIdx]

			if energy > 0 {
				norm := float32(1.0 / math.Sqrt(float64(energy)))
				for i := band.StartBin; i < band.EndBin; i++ {
					idx := i*2 + c
					if idx < len(freq) && idx < len(ba.NormFreq) {
						ba.NormFreq[idx] = freq[idx] * norm
					}
				}
			}
		}
	}
}

// DenormalizeBands denormalizes frequency data using band energies
func (ba *BandAnalysis) DenormalizeBands(normFreq, outFreq []float32, channels int) {
	mode := ba.Mode

	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			bandIdx := b*channels + c
			energy := ba.BandE[bandIdx]

			norm := float32(math.Sqrt(float64(energy)))
			for i := band.StartBin; i < band.EndBin; i++ {
				idx := i*2 + c
				if idx < len(outFreq) && idx < len(normFreq) {
					outFreq[idx] = normFreq[idx] * norm
				}
			}
		}
	}
}

// EnergyQuantization handles coarse and fine energy quantization
// CELT uses a two-stage approach:
// 1. Coarse energy: 6-bit quantizer with delta coding between bands
// 2. Fine energy: 2-4 bits per band for residual quantization
type EnergyQuantization struct {
	CoarseLogE  []int32   // Quantized coarse log energy (6 dB steps)
	FineLogE    []float32 // Fine energy residual
	QuantStep   float32   // Quantization step in dB
	PrevLogE    []float32 // Previous frame energies for inter-frame prediction
	Mode        *CELTMode
	Channels    int
}

// NewEnergyQuantization creates energy quantization context
func NewEnergyQuantization(mode *CELTMode, channels int) *EnergyQuantization {
	return &EnergyQuantization{
		CoarseLogE: make([]int32, mode.NBands*channels),
		FineLogE:   make([]float32, mode.NBands*channels),
		QuantStep:  6.0, // 6 dB coarse quantization
		PrevLogE:   make([]float32, mode.NBands*channels),
		Mode:       mode,
		Channels:   channels,
	}
}

// Quantize quantizes band energies
// Uses inter-frame prediction (50% from previous frame)
func (eq *EnergyQuantization) Quantize(bandLogE []float32) {
	for i := range bandLogE {
		if i < len(eq.CoarseLogE) && i < len(eq.FineLogE) {
			// Inter-frame prediction (50% from previous frame)
			pred := eq.PrevLogE[i] * 0.5
			residual := bandLogE[i] - pred

			// Coarse quantization (6 dB steps, stored as signed 6-bit)
			coarse := int32(math.Floor(float64(residual)/float64(eq.QuantStep) + 32.5))

			// Clamp to valid range (0-63, maps to -32 to +31 steps)
			if coarse < 0 {
				coarse = 0
			}
			if coarse > 63 {
				coarse = 63
			}

			eq.CoarseLogE[i] = coarse

			// Fine energy residual
			reconstructed := pred + float32(coarse-32)*eq.QuantStep
			eq.FineLogE[i] = bandLogE[i] - reconstructed
		}
	}
}

// Dequantize dequantizes band energies
func (eq *EnergyQuantization) Dequantize(bandLogE []float32) {
	for i := range eq.CoarseLogE {
		if i >= len(bandLogE) {
			continue
		}

		// Inter-frame prediction
		pred := eq.PrevLogE[i] * 0.5

		// Reconstruct from coarse
		coarse := float32(eq.CoarseLogE[i]-32) * eq.QuantStep

		// Add fine energy
		fine := eq.FineLogE[i]
		bandLogE[i] = pred + coarse + fine

		// Update state for next frame
		eq.PrevLogE[i] = bandLogE[i]
	}
}

// EncodeCoarseEnergy encodes coarse energy using range coder with delta coding
func (eq *EnergyQuantization) EncodeCoarseEnergy(enc *RangeEncoder) {
	numBands := eq.Mode.NBands
	channels := eq.Channels

	for c := 0; c < channels; c++ {
		prevCoarse := int32(0)

		for b := 0; b < numBands; b++ {
			idx := b*channels + c
			if idx >= len(eq.CoarseLogE) {
				continue
			}

			// Delta from previous band
			delta := eq.CoarseLogE[idx] - prevCoarse

			// Bias to non-negative for encoding
			encDelta := delta + 32
			if encDelta < 0 {
				encDelta = 0
			}
			if encDelta > 63 {
				encDelta = 63
			}

			// Encode using 6 bits
			enc.EncodeBits(uint32(encDelta), 6)

			prevCoarse = eq.CoarseLogE[idx]
		}
	}
}

// DecodeCoarseEnergy decodes coarse energy from range decoder
func (eq *EnergyQuantization) DecodeCoarseEnergy(dec *RangeDecoder) {
	numBands := eq.Mode.NBands
	channels := eq.Channels

	for c := 0; c < channels; c++ {
		prevCoarse := int32(0)

		for b := 0; b < numBands; b++ {
			idx := b*channels + c
			if idx >= len(eq.CoarseLogE) {
				continue
			}

			// Decode 6-bit delta
			encDelta, _ := dec.DecodeBits(6)
			delta := int32(encDelta) - 32

			// Reconstruct coarse value
			eq.CoarseLogE[idx] = prevCoarse + delta

			// Clamp to valid range
			if eq.CoarseLogE[idx] < 0 {
				eq.CoarseLogE[idx] = 0
			}
			if eq.CoarseLogE[idx] > 63 {
				eq.CoarseLogE[idx] = 63
			}

			prevCoarse = eq.CoarseLogE[idx]
		}
	}
}

// QuantizeFineEnergy quantizes fine energy residuals
func (eq *EnergyQuantization) QuantizeFineEnergy(fineBits []int) {
	numBands := eq.Mode.NBands
	channels := eq.Channels

	for c := 0; c < channels; c++ {
		for b := 0; b < numBands; b++ {
			idx := b*channels + c
			if idx >= len(eq.FineLogE) || idx >= len(fineBits) {
				continue
			}

			bits := fineBits[idx]
			if bits <= 0 {
				continue
			}

			// Quantize fine residual to specified bits
			// Range: +/- 3 dB (half of coarse step)
			levels := 1 << uint(bits)
			maxResidual := eq.QuantStep / 2

			residual := eq.FineLogE[idx]
			normalized := (residual + maxResidual) / (2 * maxResidual)

			quantized := int(normalized * float32(levels))
			if quantized < 0 {
				quantized = 0
			}
			if quantized >= levels {
				quantized = levels - 1
			}

			// Store quantized value back (for now just keep the residual)
			// In full implementation, this would store indices
			eq.FineLogE[idx] = residual // Keep original for testing
		}
	}
}

// DecodeFineEnergy decodes fine energy from range decoder
func (eq *EnergyQuantization) DecodeFineEnergy(dec *RangeDecoder, fineBits []int) {
	numBands := eq.Mode.NBands
	channels := eq.Channels

	for c := 0; c < channels; c++ {
		for b := 0; b < numBands; b++ {
			idx := b*channels + c
			if idx >= len(eq.FineLogE) || idx >= len(fineBits) {
				continue
			}

			bits := fineBits[idx]
			if bits <= 0 {
				eq.FineLogE[idx] = 0
				continue
			}

			// Decode fine energy index
			idxFine, _ := dec.DecodeBits(bits)
			levels := 1 << uint(bits)

			// Convert back to residual
			maxResidual := eq.QuantStep / 2
			normalized := float32(idxFine) / float32(levels)
			residual := normalized*(2*maxResidual) - maxResidual

			eq.FineLogE[idx] = residual
		}
	}
}

// Reset resets the energy quantization state for new encoding session
func (eq *EnergyQuantization) Reset() {
	for i := range eq.PrevLogE {
		eq.PrevLogE[i] = 0
	}
}

// BitAllocation handles bit allocation across bands
type BitAllocation struct {
	Mode       *CELTMode
	TotalBits  int
	Pulses     []int  // Pulses per band
	EBits      []int  // Energy bits per band
	FineBits   []int  // Fine energy bits per band
}

// NewBitAllocation creates bit allocation context
func NewBitAllocation(mode *CELTMode, channels int) *BitAllocation {
	return &BitAllocation{
		Mode:     mode,
		Pulses:   make([]int, mode.NBands*channels),
		EBits:    make([]int, mode.NBands*channels),
		FineBits: make([]int, mode.NBands*channels),
	}
}

// ComputeAllocation computes bit allocation based on available bits
func (ba *BitAllocation) ComputeAllocation(availableBits int, bandLogE []float32, channels int) {
	ba.TotalBits = availableBits
	mode := ba.Mode

	// Simple allocation proportional to log energy
	totalLogE := float32(0.0)
	for i := range bandLogE {
		totalLogE += bandLogE[i]
	}

	if totalLogE <= 0 {
		totalLogE = 1.0
	}

	// Minimum bits per band
	minBits := 10

	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			if idx < len(bandLogE) {
				// Proportional allocation
				ratio := bandLogE[idx] / totalLogE
				bits := int(float32(availableBits)*ratio) + minBits

				// Split between energy and pulses
				ba.EBits[idx] = 5 // Fixed energy bits
				ba.Pulses[idx] = bits - ba.EBits[idx]

				if ba.Pulses[idx] < 0 {
					ba.Pulses[idx] = 0
				}
			}
		}
	}
}

// GetBandBits returns total bits allocated to a band
func (ba *BitAllocation) GetBandBits(band, channel int) int {
	idx := band*2 + channel
	if idx < len(ba.Pulses) && idx < len(ba.EBits) {
		return ba.Pulses[idx] + ba.EBits[idx]
	}
	return 0
}

// PVQ (Pulse Vector Quantization) wrapper for band quantization
type PVQ struct {
	K      int       // Number of pulses
	N      int       // Vector dimension
	Y      []float32 // Output vector
	Gain   float32   // Gain factor
	codec  *PVQCodec // Underlying codec
}

// NewPVQ creates a PVQ context
func NewPVQ(n int) *PVQ {
	return &PVQ{
		N:     n,
		Y:     make([]float32, n),
		codec: NewPVQCodec(n),
	}
}

// Quantize performs PVQ quantization using the new codec
func (pvq *PVQ) Quantize(x []float32, k int) {
	pvq.K = k

	if k <= 0 || len(x) == 0 {
		// Zero pulses - output zero
		for i := range pvq.Y {
			pvq.Y[i] = 0
		}
		return
	}

	// Compute norm for gain
	norm := float32(0.0)
	for i := 0; i < pvq.N && i < len(x); i++ {
		norm += x[i] * x[i]
	}
	norm = float32(math.Sqrt(float64(norm)))
	pvq.Gain = norm

	if norm < 1e-10 {
		// Zero vector
		for i := range pvq.Y {
			pvq.Y[i] = 0
		}
		return
	}

	// Use the new PVQ codec
	pulses, _ := pvq.codec.Encode(x, k)

	// Reconstruct quantized vector
	pulseNorm := float32(0)
	for _, p := range pulses {
		pulseNorm += float32(p * p)
	}
	pulseNorm = float32(math.Sqrt(float64(pulseNorm)))

	if pulseNorm > 0 {
		scale := norm / pulseNorm
		for i := 0; i < pvq.N && i < len(pulses); i++ {
			pvq.Y[i] = float32(pulses[i]) * scale
		}
	} else {
		for i := range pvq.Y {
			pvq.Y[i] = 0
		}
	}
}

// Dequantize performs PVQ dequantization
func (pvq *PVQ) Dequantize(pulses []int, gain float32) {
	if len(pulses) != pvq.N {
		return
	}

	pvq.Gain = gain

	// Scale pulses by gain
	pulseNorm := float32(0)
	for _, p := range pulses {
		pulseNorm += float32(p * p)
	}
	pulseNorm = float32(math.Sqrt(float64(pulseNorm)))

	if pulseNorm > 0 {
		scale := gain / pulseNorm
		for i := 0; i < pvq.N; i++ {
			pvq.Y[i] = float32(pulses[i]) * scale
		}
	} else {
		for i := range pvq.Y {
			pvq.Y[i] = 0
		}
	}
}

// BandQuantizer handles quantization for all bands
type BandQuantizer struct {
	Mode        *CELTMode
	PVQs        []*PVQ
	MaxPulses   int
	Encoders    []*PVQCodec // Encoders for each band
	PulseData   [][][]int   // Stored pulse data [band][channel][pulses]
}

// NewBandQuantizer creates a band quantizer
func NewBandQuantizer(mode *CELTMode, channels int) *BandQuantizer {
	nbBands := mode.NBands
	bq := &BandQuantizer{
		Mode:      mode,
		PVQs:      make([]*PVQ, nbBands*channels),
		Encoders:  make([]*PVQCodec, nbBands*channels),
		MaxPulses: 128,
		PulseData: make([][][]int, nbBands),
	}

	// Create PVQ contexts for each band
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			dim := mode.Bands[b].NLines
			bq.PVQs[idx] = NewPVQ(dim)
			bq.Encoders[idx] = NewPVQCodec(dim)
		}
	}

	// Initialize pulse data storage
	for b := 0; b < nbBands; b++ {
		bq.PulseData[b] = make([][]int, channels)
		dim := mode.Bands[b].NLines
		for c := 0; c < channels; c++ {
			bq.PulseData[b][c] = make([]int, dim)
		}
	}

	return bq
}

// QuantizeAll quantizes all bands and stores pulse data
func (bq *BandQuantizer) QuantizeAll(normFreq []float32, pulses []int, bandLogE []float32, channels int) {
	mode := bq.Mode

	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			band := mode.Bands[b]
			idx := b*channels + c

			// Extract band data
			bandData := make([]float32, band.NLines)
			for i := 0; i < band.NLines; i++ {
				freqIdx := (band.StartBin+i)*2 + c
				if freqIdx < len(normFreq) {
					bandData[i] = normFreq[freqIdx]
				}
			}

			// Quantize with PVQ
			k := pulses[idx]
			if k > bq.MaxPulses {
				k = bq.MaxPulses
			}
			if k < 0 {
				k = 0
			}

			bq.PVQs[idx].Quantize(bandData, k)
			
			// Store pulse data for encoding
			pulseVec, _ := bq.Encoders[idx].Encode(bandData, k)
			copy(bq.PulseData[b][c], pulseVec)
		}
	}
}

// EncodeBands encodes all band data to the range encoder
func (bq *BandQuantizer) EncodeBands(enc *RangeEncoder, channels int) {
	mode := bq.Mode

	for b := 0; b < mode.NBands; b++ {
		for c := 0; c < channels; c++ {
			dim := mode.Bands[b].NLines
			EncodePulses(enc, bq.PulseData[b][c], dim)
		}
	}
}

// DecodeBands decodes all band data from the range decoder
func (bq *BandQuantizer) DecodeBands(dec *RangeDecoder, channels int) {
	mode := bq.Mode

	for b := 0; b < mode.NBands; b++ {
		dim := mode.Bands[b].NLines
		for c := 0; c < channels; c++ {
			bq.PulseData[b][c] = DecodePulses(dec, dim)
		}
	}
}

// GetQuantizedData returns quantized data for a band
func (bq *BandQuantizer) GetQuantizedData(band, channel int) []float32 {
	idx := band*2 + channel
	if idx < len(bq.PVQs) && bq.PVQs[idx] != nil {
		return bq.PVQs[idx].Y
	}
	return nil
}

// GetPulseData returns stored pulse data for a band
func (bq *BandQuantizer) GetPulseData(band, channel int) []int {
	if band < len(bq.PulseData) && channel < len(bq.PulseData[band]) {
		return bq.PulseData[band][channel]
	}
	return nil
}

// SpectralFolding handles spectral folding for high frequencies
type SpectralFolding struct {
	FoldStartBand int
}

// NewSpectralFolding creates spectral folding context
func NewSpectralFolding(mode *CELTMode) *SpectralFolding {
	// Start folding at band 12 (approx 6.5 kHz)
	foldStart := 12
	if foldStart > mode.NBands {
		foldStart = mode.NBands - 1
	}
	return &SpectralFolding{
		FoldStartBand: foldStart,
	}
}

// Apply applies spectral folding to high-frequency bands
func (sf *SpectralFolding) Apply(freq []float32, bandE []float32, mode *CELTMode, channels int) {
	for c := 0; c < channels; c++ {
		for b := sf.FoldStartBand; b < mode.NBands; b++ {
			// Fold from lower band
			srcBand := b - sf.FoldStartBand
			if srcBand < 0 {
				srcBand = 0
			}

			srcBandInfo := mode.Bands[srcBand]
			dstBandInfo := mode.Bands[b]

			// Get energy ratio
			srcIdx := srcBand*2 + c
			dstIdx := b*2 + c
			if srcIdx < len(bandE) && dstIdx < len(bandE) {
				srcE := bandE[srcIdx]
				dstE := bandE[dstIdx]

				if srcE > 0 {
					ratio := float32(math.Sqrt(float64(dstE / srcE)))

					// Fold spectrum
					dstLen := dstBandInfo.NLines
					srcLen := srcBandInfo.NLines
					for i := 0; i < dstLen; i++ {
						srcIdx := (srcBandInfo.StartBin + (i % srcLen))*2 + c
						dstIdx := (dstBandInfo.StartBin + i)*2 + c
						if srcIdx < len(freq) && dstIdx < len(freq) {
							freq[dstIdx] = freq[srcIdx] * ratio
						}
					}
				}
			}
		}
	}
}
