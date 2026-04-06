// Copyright (c) 2026
// Pure Go Opus Implementation
// Resampler for sample rate conversion

package dsp

import (
	"math"
)

// Resampler performs sample rate conversion
type Resampler struct {
	FromRate    int
	ToRate      int
	Quality     int
	
	// FIR filter coefficients
	Coeff       []float32
	FilterLen   int
	
	// State
	State       []float32
	StateIdx    int
	
	// Fractional resampling
	FracStep    float64
	FracPos     float64
}

// NewResampler creates a new resampler
func NewResampler(fromRate, toRate int, quality int) *Resampler {
	if quality < 0 {
		quality = 0
	}
	if quality > 10 {
		quality = 10
	}
	
	r := &Resampler{
		FromRate: fromRate,
		ToRate:   toRate,
		Quality:  quality,
	}
	
	// Calculate filter length based on quality
	r.FilterLen = 4 + quality*4
	if r.FilterLen < 8 {
		r.FilterLen = 8
	}
	if r.FilterLen > 64 {
		r.FilterLen = 64
	}
	
	// Design low-pass filter
	r.designFilter()
	
	// Initialize state
	r.State = make([]float32, r.FilterLen)
	r.StateIdx = 0
	
	// Calculate fractional step
	r.FracStep = float64(fromRate) / float64(toRate)
	r.FracPos = 0
	
	return r
}

// designFilter designs a sinc-based low-pass filter
func (r *Resampler) designFilter() {
	// Cutoff frequency is the minimum of the two rates
	minRate := r.FromRate
	if r.ToRate < minRate {
		minRate = r.ToRate
	}
	cutoff := float64(minRate) / 2.0
	if r.FromRate > r.ToRate {
		// Downsampling - need anti-aliasing
		cutoff = float64(r.ToRate) / 2.0
	}
	
	// Normalize cutoff
	maxRate := r.FromRate
	if r.ToRate > maxRate {
		maxRate = r.ToRate
	}
	normCutoff := cutoff / float64(maxRate)
	
	r.Coeff = make([]float32, r.FilterLen)
	
	// Generate windowed sinc filter
	center := float64(r.FilterLen - 1) / 2.0
	
	for i := 0; i < r.FilterLen; i++ {
		n := float64(i) - center
		
		// Sinc function
		var sinc float64
		if n == 0 {
			sinc = 1.0
		} else {
			sinc = math.Sin(2*math.Pi*normCutoff*n) / (2 * math.Pi * normCutoff * n)
		}
		
		// Kaiser window
		window := r.kaiserWindow(i, r.FilterLen)
		
		r.Coeff[i] = float32(sinc * window)
	}
	
	// Normalize filter gain
	sum := float32(0.0)
	for _, c := range r.Coeff {
		sum += c
	}
	if sum > 0 {
		for i := range r.Coeff {
			r.Coeff[i] /= sum
		}
	}
}

// kaiserWindow computes Kaiser window
func (r *Resampler) kaiserWindow(n, length int) float64 {
	alpha := 6.0 // Beta parameter for Kaiser window
	
	m := float64(n)
	nf := float64(length - 1)
	x := 2.0*m/nf - 1.0
	
	// Modified Bessel function of first kind
	return r.besselI0(alpha*math.Sqrt(1-x*x)) / r.besselI0(alpha)
}

// besselI0 computes modified Bessel function of first kind
func (r *Resampler) besselI0(x float64) float64 {
	// Series expansion
	sum := 1.0
	x2 := x * x / 4.0
	term := 1.0
	
	for i := 1; i < 20; i++ {
		term *= x2 / float64(i*i)
		sum += term
		if term < 1e-15 {
			break
		}
	}
	
	return sum
}

// Resample resamples input signal
func (r *Resampler) Resample(input []float32) []float32 {
	if r.FromRate == r.ToRate {
		// No conversion needed
		output := make([]float32, len(input))
		copy(output, input)
		return output
	}
	
	// Calculate output length
	outputLen := int(float64(len(input)) * float64(r.ToRate) / float64(r.FromRate))
	output := make([]float32, outputLen)
	
	if r.FromRate < r.ToRate {
		// Upsampling
		r.upsample(input, output)
	} else {
		// Downsampling
		r.downsample(input, output)
	}
	
	return output
}

// upsample performs upsampling
func (r *Resampler) upsample(input, output []float32) {
	// Zero-insertion and filtering
	upsampleFactor := float64(r.ToRate) / float64(r.FromRate)
	
	for i := 0; i < len(output); i++ {
		// Calculate input position
		inputPos := float64(i) / upsampleFactor
		inputIdx := int(inputPos)
		frac := inputPos - float64(inputIdx)
		
		// Interpolate using polyphase filter
		if inputIdx >= len(input) {
			inputIdx = len(input) - 1
		}
		
		// Apply FIR filter
		sum := float32(0.0)
		for j := 0; j < r.FilterLen; j++ {
			tapIdx := inputIdx - r.FilterLen/2 + j
			if tapIdx >= 0 && tapIdx < len(input) {
				// Get coefficient for this phase
				phaseIdx := int(frac * float64(r.FilterLen))
				if phaseIdx >= r.FilterLen {
					phaseIdx = r.FilterLen - 1
				}
				coeffIdx := (j + phaseIdx) % r.FilterLen
				sum += input[tapIdx] * r.Coeff[coeffIdx]
			}
		}
		output[i] = sum
	}
}

// downsample performs downsampling
func (r *Resampler) downsample(input, output []float32) {
	downsampleFactor := float64(r.FromRate) / float64(r.ToRate)
	
	for i := 0; i < len(output); i++ {
		// Calculate input position
		inputPos := float64(i) * downsampleFactor
		inputIdx := int(inputPos)
		
		// Apply FIR filter
		sum := float32(0.0)
		for j := 0; j < r.FilterLen; j++ {
			tapIdx := inputIdx - r.FilterLen/2 + j
			if tapIdx >= 0 && tapIdx < len(input) {
				sum += input[tapIdx] * r.Coeff[j]
			}
		}
		output[i] = sum
	}
}

// Reset resets resampler state
func (r *Resampler) Reset() {
	for i := range r.State {
		r.State[i] = 0
	}
	r.StateIdx = 0
	r.FracPos = 0
}

// ResampleInt16 resamples int16 samples
func (r *Resampler) ResampleInt16(input []int16) []int16 {
	// Convert to float
	inputFloat := make([]float32, len(input))
	for i, v := range input {
		inputFloat[i] = float32(v) / 32768.0
	}
	
	// Resample
	outputFloat := r.Resample(inputFloat)
	
	// Convert back to int16
	output := make([]int16, len(outputFloat))
	for i, v := range outputFloat {
		s := v * 32768.0
		if s > 32767 {
			s = 32767
		}
		if s < -32768 {
			s = -32768
		}
		output[i] = int16(s)
	}
	
	return output
}

// CreateResamplerForRates creates a resampler for specific sample rate conversion
func CreateResamplerForRates(fromRate, toRate int) *Resampler {
	quality := 5 // Default quality
	return NewResampler(fromRate, toRate, quality)
}

// Resample8to48 converts 8 kHz to 48 kHz
func Resample8to48(input []float32) []float32 {
	r := CreateResamplerForRates(8000, 48000)
	return r.Resample(input)
}

// Resample48to8 converts 48 kHz to 8 kHz
func Resample48to8(input []float32) []float32 {
	r := CreateResamplerForRates(48000, 8000)
	return r.Resample(input)
}

// Resample16to48 converts 16 kHz to 48 kHz
func Resample16to48(input []float32) []float32 {
	r := CreateResamplerForRates(16000, 48000)
	return r.Resample(input)
}

// Resample48to16 converts 48 kHz to 16 kHz
func Resample48to16(input []float32) []float32 {
	r := CreateResamplerForRates(48000, 16000)
	return r.Resample(input)
}

// Resample24to48 converts 24 kHz to 48 kHz
func Resample24to48(input []float32) []float32 {
	r := CreateResamplerForRates(24000, 48000)
	return r.Resample(input)
}

// Resample48to24 converts 48 kHz to 24 kHz
func Resample48to24(input []float32) []float32 {
	r := CreateResamplerForRates(48000, 24000)
	return r.Resample(input)
}

// Resample12to48 converts 12 kHz to 48 kHz
func Resample12to48(input []float32) []float32 {
	r := CreateResamplerForRates(12000, 48000)
	return r.Resample(input)
}

// Resample48to12 converts 48 kHz to 12 kHz
func Resample48to12(input []float32) []float32 {
	r := CreateResamplerForRates(48000, 12000)
	return r.Resample(input)
}

// PCMSoftClip applies soft clipping to PCM samples
func PCMSoftClip(input []float32, channels int, memory []float32) {
	if channels < 1 || len(input) == 0 {
		return
	}
	
	if len(memory) < channels {
		return
	}
	
	// Check if all samples are within [-1, 1]
	allWithinRange := true
	for _, v := range input {
		if v > 1.0 || v < -1.0 {
			allWithinRange = false
			break
		}
	}
	
	if allWithinRange {
		// No clipping needed
		for c := 0; c < channels; c++ {
			memory[c] = 0
		}
		return
	}
	
	// Apply soft clipping per channel
	for c := 0; c < channels; c++ {
		mem := memory[c]
		
		for i := c; i < len(input); i += channels {
			x := input[i]
			
			// Soft clipping function
			// y = x - (x^3)/3 for |x| < 1, saturates to +/- 1
			if x > 1.0 {
				x = 1.0
			} else if x < -1.0 {
				x = -1.0
			} else {
				// Soft clip: tanh-like curve
				x = x * (3.0 - x*x) / 3.0
			}
			
			// Apply memory for continuity
			if x*mem >= 0 {
				// Same sign, break
			}
			
			input[i] = x
			mem = x
		}
		
		memory[c] = mem
	}
}

// PCMSoftClipInt16 applies soft clipping to int16 samples
func PCMSoftClipInt16(input []int16, channels int, memory []float32) {
	// Convert to float
	inputFloat := make([]float32, len(input))
	for i, v := range input {
		inputFloat[i] = float32(v) / 32768.0
	}
	
	// Apply soft clip
	PCMSoftClip(inputFloat, channels, memory)
	
	// Convert back to int16
	for i, v := range inputFloat {
		s := v * 32768.0
		if s > 32767 {
			s = 32767
		}
		if s < -32768 {
			s = -32768
		}
		input[i] = int16(s)
	}
}

// DelayEstimator estimates delay between two signals
type DelayEstimator struct {
	MaxDelay    int
	SampleRate  int
}

// NewDelayEstimator creates delay estimator
func NewDelayEstimator(sampleRate int, maxDelayMs int) *DelayEstimator {
	maxDelay := sampleRate * maxDelayMs / 1000
	return &DelayEstimator{
		MaxDelay:   maxDelay,
		SampleRate: sampleRate,
	}
}

// EstimateDelay estimates delay between reference and signal
func (de *DelayEstimator) EstimateDelay(reference, signal []float32) int {
	if len(reference) == 0 || len(signal) == 0 {
		return 0
	}
	
	bestDelay := 0
	bestCorr := float32(-1e30)
	
	for delay := -de.MaxDelay; delay <= de.MaxDelay; delay++ {
		corr := float32(0.0)
		count := 0
		
		for i := 0; i < len(reference); i++ {
			j := i + delay
			if j >= 0 && j < len(signal) {
				corr += reference[i] * signal[j]
				count++
			}
		}
		
		if count > 0 {
			corr /= float32(count)
		}
		
		if corr > bestCorr {
			bestCorr = corr
			bestDelay = delay
		}
	}
	
	return bestDelay
}

// SignalBuffer provides a circular buffer for signal processing
type SignalBuffer struct {
	Buffer      []float32
	Size        int
	WriteIdx    int
}

// NewSignalBuffer creates signal buffer
func NewSignalBuffer(size int) *SignalBuffer {
	return &SignalBuffer{
		Buffer: make([]float32, size),
		Size:   size,
	}
}

// Write writes samples to buffer
func (sb *SignalBuffer) Write(samples []float32) {
	for _, s := range samples {
		sb.Buffer[sb.WriteIdx] = s
		sb.WriteIdx++
		if sb.WriteIdx >= sb.Size {
			sb.WriteIdx = 0
		}
	}
}

// Read reads samples from buffer
func (sb *SignalBuffer) Read(count int) []float32 {
	result := make([]float32, count)
	readIdx := sb.WriteIdx - count
	if readIdx < 0 {
		readIdx += sb.Size
	}
	
	for i := 0; i < count; i++ {
		result[i] = sb.Buffer[readIdx]
		readIdx++
		if readIdx >= sb.Size {
			readIdx = 0
		}
	}
	
	return result
}

// Clear clears the buffer
func (sb *SignalBuffer) Clear() {
	for i := range sb.Buffer {
		sb.Buffer[i] = 0
	}
	sb.WriteIdx = 0
}
