// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT encoder main flow

package celt

import (
	"errors"

	"github.com/redwinner/gopus/dsp"
)

// EncodeWithEC encodes a frame with the range encoder
func (st *EncoderState) EncodeWithEC(pcm []float32, outData []byte) (int, error) {
	if st == nil || st.Mode == nil {
		return 0, errors.New("encoder not initialized")
	}

	mode := st.Mode
	frameSize := mode.FrameSize
	channels := st.Channels

	if len(pcm) < frameSize*channels {
		return 0, errors.New("insufficient input samples")
	}

	if len(outData) < 10 {
		return 0, errors.New("output buffer too small")
	}

	// Initialize range encoder
	enc := st.Enc
	enc.Reset()
	// Reserve 2 bytes for header
	enc.Buf = outData[2:]
	enc.Storage = len(outData) - 2

	// Step 1: Pre-emphasis
	preemphBuf := make([]float32, frameSize*channels)
	st.Preemphasis(pcm, preemphBuf, 0.85)

	// Step 2: Window and MDCT
	freqBuf := make([]float32, mode.MDCTSize)
	for c := 0; c < channels; c++ {
		// Extract channel data
		channelData := make([]float32, frameSize)
		for i := 0; i < frameSize; i++ {
			channelData[i] = preemphBuf[i*channels+c]
		}

		// Apply window using SIMD optimization
		windowed := make([]float32, mode.MDCTSize)
		ApplyWindow(windowed, channelData, mode.Window, frameSize)

		// Apply overlap from previous frame
		for i := 0; i < mode.Overlap && i < len(st.MDCTOverlap); i++ {
			if c == 0 {
				windowed[i] += st.MDCTOverlap[i]
			} else if i*2+1 < len(st.MDCTOverlap) {
				windowed[i] += st.MDCTOverlap[i*2+1]
			}
		}

		// MDCT
		mdctOut := make([]float32, mode.MDCTSize/2)
		if err := st.applyMDCT(windowed, mdctOut); err != nil {
			return 0, err
		}

		// Store frequency data
		for i := 0; i < mode.MDCTSize/2; i++ {
			freqBuf[i*2+c] = mdctOut[i]
		}

		// Save overlap for next frame
		for i := 0; i < mode.Overlap; i++ {
			idx := i + frameSize - mode.Overlap
			if idx < len(channelData) && i < len(mode.Window) {
				val := channelData[idx] * mode.Window[i]
				if c == 0 {
					if i < len(st.MDCTOverlap) {
						st.MDCTOverlap[i] = val
					}
				} else {
					if i*2+1 < len(st.MDCTOverlap) {
						st.MDCTOverlap[i*2+1] = val
					}
				}
			}
		}
	}

	// Step 3: Band analysis
	analysis := NewBandAnalysis(mode, channels)
	analysis.AnalyzeBands(freqBuf, channels)
	st.BandE = analysis.BandE
	st.BandLogE = analysis.BandLogE

	// Step 4: Energy quantization
	eq := NewEnergyQuantization(mode, channels)
	eq.Quantize(st.BandLogE)

	// Encode coarse energy
	st.encodeCoarseEnergy(enc, eq.CoarseLogE, channels)

	// Step 5: Bit allocation with new allocator
	availableBits := st.BitRate * frameSize / st.SampleRate
	if availableBits < 100 {
		availableBits = 100
	}
	availableBits -= 20 // Overhead for energy coding

	// Detect transients for boost
	transients := make([]bool, mode.NBands)
	if st.Transient {
		// Mark bands around transient position
		transientBand := st.TransientPos * mode.NBands / frameSize
		for b := transientBand - 2; b <= transientBand+2; b++ {
			if b >= 0 && b < mode.NBands {
				transients[b] = true
			}
		}
	}

	allocConfig := &BitAllocConfig{
		AvailableBits:  availableBits,
		Channels:       channels,
		Transients:     transients,
		IntensityStart: -1,
		DualStereo:     false,
	}

	allocator := NewBitAllocator(mode, allocConfig)
	// Set trim based on bitrate (higher bitrate = more trim to lows)
	trim := (st.BitRate/20000 - 2)
	if trim < -2 {
		trim = -2
	}
	if trim > 2 {
		trim = 2
	}
	allocator.SetTrim(trim)
	allocator.Compute(st.BandLogE)

	// Copy to state
	st.Pulses = allocator.Pulses
	st.EBits = allocator.EBits
	st.FineBits = allocator.FineBits

	// Step 6: Normalize bands
	analysis.NormalizeBands(freqBuf, channels)
	copy(st.NormFreq, analysis.NormFreq)

	// Step 7: Fine energy quantization
	st.encodeFineEnergy(enc, eq.FineLogE, allocator.FineBits, channels)

	// Step 8: PVQ quantization
	bq := NewBandQuantizer(mode, channels)
	bq.QuantizeAll(st.NormFreq, st.Pulses, st.BandLogE, channels)

	// Step 9: Encode pulses (simplified)
	st.encodePulses(enc, bq, channels)

	// Step 10: Spectral folding
	sf := NewSpectralFolding(mode)
	sf.Apply(st.NormFreq, st.BandE, mode, channels)

	// Finalize encoding
	_, outLen := enc.Done()
	
	// Debug output
	// fmt.Printf("DEBUG: outLen=%d, BufPtr=%d\n", outLen, enc.BufPtr)
	
	// Write header (2 bytes)
	// Byte 0: flags (transient, stereo, etc.)
	flags := byte(0)
	if st.Transient {
		flags |= 0x01
	}
	outData[0] = flags
	outData[1] = byte(outLen) // Length of encoded data
	
	totalLen := outLen + 2
	if totalLen > 1275 {
		totalLen = 1275
	}
	st.TotalBytes += totalLen
	st.FrameCount++

	return totalLen, nil
}

// applyMDCT applies MDCT to input data using FFT-based implementation
func (st *EncoderState) applyMDCT(input, output []float32) error {
	n := len(output) * 2 // MDCT size
	if n == 0 {
		return errors.New("invalid MDCT size")
	}

	// Use optimized FFT-based MDCT from dsp package
	mdct := dsp.NewMDCT(n)
	if mdct == nil {
		return errors.New("failed to create MDCT context")
	}

	// Apply MDCT
	mdct.Forward(input, output)

	return nil
}

// encodeCoarseEnergy encodes coarse band energies
func (st *EncoderState) encodeCoarseEnergy(enc *RangeEncoder, coarseLogE []int32, channels int) {
	mode := st.Mode
	startPtr := enc.BufPtr

	// Delta coding for coarse energy
	prevVal := int32(0)
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			if idx < len(coarseLogE) {
				// Encode delta from previous
				delta := coarseLogE[idx] - prevVal
				prevVal = coarseLogE[idx]

				// Simple encoding: encode sign and magnitude
				sign := 0
				if delta < 0 {
					sign = 1
					delta = -delta
				}
				enc.EncodeBin(sign, 128)

				// Encode magnitude in 4-bit chunks
				for delta > 0 {
					chunk := delta & 0xF
					enc.EncodeBits(uint32(chunk), 4)
					delta >>= 4
					if delta > 0 {
						enc.EncodeBin(1, 128) // More bits follow
					} else {
						enc.EncodeBin(0, 128) // Done
						break
					}
				}
				if delta == 0 {
					enc.EncodeBin(0, 128) // Zero magnitude
				}
			}
		}
	}
	// Debug
	_ = startPtr
	// fmt.Printf("DEBUG encodeCoarseEnergy: wrote %d bytes, BufPtr=%d\n", enc.BufPtr-startPtr, enc.BufPtr)
}

// encodeFineEnergy encodes fine energy residuals
func (st *EncoderState) encodeFineEnergy(enc *RangeEncoder, fineLogE []float32, fineBits []int, channels int) {
	mode := st.Mode

	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			if idx < len(fineLogE) && idx < len(fineBits) {
				bits := fineBits[idx]
				if bits > 0 {
					// Quantize fine energy
					maxVal := float32(1.0)
					levels := 1 << uint(bits)
					quantStep := maxVal / float32(levels)
					quantized := int((fineLogE[idx] + maxVal) / quantStep)
					if quantized < 0 {
						quantized = 0
					}
					if quantized >= levels {
						quantized = levels - 1
					}

					enc.EncodeBits(uint32(quantized), bits)
				}
			}
		}
	}
}

// encodePulses encodes PVQ pulse positions using the new PVQ codec
func (st *EncoderState) encodePulses(enc *RangeEncoder, bq *BandQuantizer, channels int) {
	// Use the BandQuantizer's EncodeBands method which uses the new PVQ codec
	bq.EncodeBands(enc, channels)
}

// Encode is the main encode function
func (st *EncoderState) Encode(pcm []float32, outData []byte) (int, error) {
	return st.EncodeWithEC(pcm, outData)
}

// Preprocess applies preprocessing to input audio
func (st *EncoderState) Preprocess(pcm []float32) error {
	// DC offset removal
	for c := 0; c < st.Channels; c++ {
		mean := float32(0.0)
		for i := c; i < len(pcm); i += st.Channels {
			mean += pcm[i]
		}
		mean /= float32(len(pcm) / st.Channels)

		for i := c; i < len(pcm); i += st.Channels {
			pcm[i] -= mean
		}
	}

	return nil
}

// TransientAnalysis detects transients in the signal
func (st *EncoderState) TransientAnalysis(pcm []float32) (bool, int) {
	mode := st.Mode
	frameSize := mode.FrameSize
	channels := st.Channels

	// Compute energy in small blocks
	blockSize := frameSize / 16
	if blockSize < 16 {
		blockSize = 16
	}

	numBlocks := frameSize / blockSize
	blockEnergies := make([]float32, numBlocks)

	for c := 0; c < channels; c++ {
		for b := 0; b < numBlocks; b++ {
			energy := float32(0.0)
			for i := 0; i < blockSize; i++ {
				idx := (b*blockSize+i)*channels + c
				if idx < len(pcm) {
					energy += pcm[idx] * pcm[idx]
				}
			}
			blockEnergies[b] += energy
		}
	}

	// Detect sudden energy increases
	threshold := float32(10.0) // 10x energy increase
	for i := 1; i < numBlocks; i++ {
		if blockEnergies[i] > blockEnergies[i-1]*threshold &&
		   blockEnergies[i] > 0.001 {
			return true, i * blockSize
		}
	}

	return false, 0
}

// RunLengthEncode performs run-length encoding (simplified)
func RunLengthEncode(data []int) ([]int, []int) {
	if len(data) == 0 {
		return nil, nil
	}

	values := make([]int, 0)
	counts := make([]int, 0)

	currentVal := data[0]
	count := 1

	for i := 1; i < len(data); i++ {
		if data[i] == currentVal {
			count++
		} else {
			values = append(values, currentVal)
			counts = append(counts, count)
			currentVal = data[i]
			count = 1
		}
	}

	values = append(values, currentVal)
	counts = append(counts, count)

	return values, counts
}

// RunLengthDecode decodes run-length encoded data
func RunLengthDecode(values, counts []int) []int {
	if len(values) != len(counts) {
		return nil
	}

	totalLen := 0
	for _, c := range counts {
		totalLen += c
	}

	result := make([]int, 0, totalLen)
	for i := 0; i < len(values); i++ {
		for j := 0; j < counts[i]; j++ {
			result = append(result, values[i])
		}
	}

	return result
}
