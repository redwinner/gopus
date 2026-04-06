// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK Noise Shaping Quantizer (NSQ)

package silk

import (
	"math"
)

// NSQQuantizer performs noise shaping quantization
type NSQQuantizer struct {
	LPCOrder        int
	ShapeState      []float32
	SynthesisState  []float32
	Delta           float32
}

// NewNSQQuantizer creates NSQ quantizer
func NewNSQQuantizer(order int) *NSQQuantizer {
	return &NSQQuantizer{
		LPCOrder:       order,
		ShapeState:     make([]float32, order),
		SynthesisState: make([]float32, order),
		Delta:          0.1,
	}
}

// Quantize performs noise shaping quantization
func (nsq *NSQQuantizer) Quantize(input []float32, lpc []float32, ltp []float32, 
	pitchLag int, gain float32, output []int16) {
	
	if len(input) != len(output) {
		return
	}

	order := nsq.LPCOrder
	if order > len(lpc) {
		order = len(lpc)
	}

	for i := 0; i < len(input); i++ {
		// Compute target with noise feedback
		target := input[i]

		// Add LTP contribution
		if i >= pitchLag && pitchLag > 0 {
			target -= gain * ltp[i-pitchLag]
		}

		// Subtract LPC prediction
		pred := float32(0.0)
		for j := 1; j <= order && j <= i; j++ {
			pred += lpc[j-1] * nsq.SynthesisState[order-j]
		}
		target -= pred

		// Add noise shaping
		shaping := float32(0.0)
		for j := 1; j <= order && j <= i; j++ {
			shaping += lpc[j-1] * nsq.ShapeState[order-j] * nsq.Delta
		}
		target += shaping

		// Quantize
		quantized := int16(target + 0.5)
		if target < 0 {
			quantized = int16(target - 0.5)
		}

		// Clamp
		if quantized > 32767 {
			quantized = 32767
		}
		if quantized < -32768 {
			quantized = -32768
		}

		output[i] = quantized

		// Update states
		error := target - float32(quantized)

		// Shift synthesis state
		copy(nsq.SynthesisState[1:], nsq.SynthesisState[:order-1])
		nsq.SynthesisState[0] = float32(quantized) + pred

		// Shift shaping state
		copy(nsq.ShapeState[1:], nsq.ShapeState[:order-1])
		nsq.ShapeState[0] = error
	}
}

// DeltaModulation performs delta modulation
func DeltaModulation(input []float32, output []int16, delta float32) {
	if len(input) != len(output) {
		return
	}

	integrator := float32(0.0)

	for i := 0; i < len(input); i++ {
		// Compute difference
		diff := input[i] - integrator

		// Quantize
		var quantized int16
		if diff >= 0 {
			quantized = 1
		} else {
			quantized = -1
		}
		output[i] = quantized

		// Update integrator
		integrator += float32(quantized) * delta
	}
}

// AdaptiveDeltaModulation performs adaptive delta modulation
func AdaptiveDeltaModulation(input []float32, output []int16, initialDelta float32) {
	if len(input) != len(output) {
		return
	}

	delta := initialDelta
	integrator := float32(0.0)
	prevQuantized := int16(0)

	for i := 0; i < len(input); i++ {
		// Compute difference
		diff := input[i] - integrator

		// Quantize
		var quantized int16
		if diff >= 0 {
			quantized = 1
		} else {
			quantized = -1
		}
		output[i] = quantized

		// Adapt delta
		if quantized == prevQuantized {
			delta *= 1.5
		} else {
			delta *= 0.5
		}
		if delta > 1.0 {
			delta = 1.0
		}
		if delta < 0.01 {
			delta = 0.01
		}

		prevQuantized = quantized

		// Update integrator
		integrator += float32(quantized) * delta
	}
}

// DitheredQuantization performs dithered quantization
func DitheredQuantization(input []float32, output []int16, ditherAmplitude float32) {
	if len(input) != len(output) {
		return
	}

	for i := 0; i < len(input); i++ {
		// Add dither
		dither := (float32(i%1000)/500.0 - 1.0) * ditherAmplitude
		target := input[i] + dither

		// Quantize
		quantized := int16(target + 0.5)
		if target < 0 {
			quantized = int16(target - 0.5)
		}

		output[i] = quantized
	}
}

// NoiseShapingFilter applies noise shaping filter
func NoiseShapingFilter(input []float32, lpc []float32, order int, delta float32, output []float32) {
	if len(input) != len(output) {
		return
	}

	state := make([]float32, order)

	for i := 0; i < len(input); i++ {
		// Compute noise shaping
		shaping := float32(0.0)
		for j := 0; j < order && j < i; j++ {
			if j < len(lpc) {
				shaping += lpc[j] * state[j] * delta
			}
		}

		// Apply shaping
		output[i] = input[i] + shaping

		// Update state
		copy(state[1:], state[:order-1])
		state[0] = output[i]
	}
}

// QuantizeNoiseShaped performs quantization with noise shaping
func QuantizeNoiseShaped(input []float32, lpc []float32, order int, 
	noiseAmp float32, output []int16) {
	
	if len(input) != len(output) {
		return
	}

	state := make([]float32, order)

	for i := 0; i < len(input); i++ {
		// Add noise
		noise := (float32(i%1000)/500.0 - 1.0) * noiseAmp

		// Compute target with noise shaping
		target := input[i] + noise
		for j := 0; j < order && j < i; j++ {
			if j < len(lpc) {
				target += lpc[j] * state[j]
			}
		}

		// Quantize
		quantized := int16(target + 0.5)
		if target < 0 {
			quantized = int16(target - 0.5)
		}

		output[i] = quantized

		// Update state
		copy(state[1:], state[:order-1])
		state[0] = target - float32(quantized)
	}
}

// CNGQuantizer handles comfort noise generation quantization
type CNGQuantizer struct {
	TargetEnergy    float32
	Shape           []float32
}

// NewCNGQuantizer creates CNG quantizer
func NewCNGQuantizer() *CNGQuantizer {
	return &CNGQuantizer{
		Shape: make([]float32, 16),
	}
}

// Generate generates comfort noise
func (cng *CNGQuantizer) Generate(output []float32) {
	// Generate white noise
	for i := 0; i < len(output); i++ {
		// Simple pseudo-random noise
		noise := float32(math.Sin(float64(i*12345))) * 0.5
		output[i] = noise * Sqrt(cng.TargetEnergy)
	}
}

// QuantizeCNG quantizes CNG parameters
func (cng *CNGQuantizer) Quantize(energy float32, lpc []float32) {
	cng.TargetEnergy = energy
	copy(cng.Shape, lpc)
}

// DequantizeCNG dequantizes CNG parameters
func (cng *CNGQuantizer) Dequantize(energyQuant int, lpcQuant []int32) {
	cng.TargetEnergy = float32(energyQuant) * 0.1
	for i := range cng.Shape {
		if i < len(lpcQuant) {
			cng.Shape[i] = float32(lpcQuant[i]) * 0.01
		}
	}
}
