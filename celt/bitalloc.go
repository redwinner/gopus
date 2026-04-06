// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT Bit Allocation
// Based on the Opus reference implementation

package celt

import (
	"math"
)

// BitAllocConfig holds bit allocation configuration
type BitAllocConfig struct {
	AvailableBits int     // Total available bits
	Channels      int     // Number of channels
	Transients    []bool  // Transient flags per band
	IntensityStart int    // First band for intensity stereo
	DualStereo     bool   // Dual stereo mode
}

// BitAllocator implements proper CELT bit allocation
type BitAllocator struct {
	Mode           *CELTMode
	Config         *BitAllocConfig
	
	// Allocation results
	EBits          []int   // Coarse energy bits per band
	FineBits       []int   // Fine energy bits per band
	Pulses         []int   // PVQ pulses per band
	TotalAllocated int     // Total bits allocated
	
	// Trim and boost
	Trim           int     // Bit allocation trim (-2 to +2)
	TransientBoost []int   // Extra bits for transient bands
}

// NewBitAllocator creates a new bit allocator
func NewBitAllocator(mode *CELTMode, config *BitAllocConfig) *BitAllocator {
	nbBands := mode.NBands
	channels := config.Channels
	
	return &BitAllocator{
		Mode:           mode,
		Config:         config,
		EBits:          make([]int, nbBands*channels),
		FineBits:       make([]int, nbBands*channels),
		Pulses:         make([]int, nbBands*channels),
		Trim:           0,
		TransientBoost: make([]int, nbBands),
	}
}

// SetTrim sets the allocation trim (-2 to +2)
// Positive trim gives more bits to low frequencies
// Negative trim gives more bits to high frequencies
func (ba *BitAllocator) SetTrim(trim int) {
	if trim < -2 {
		trim = -2
	}
	if trim > 2 {
		trim = 2
	}
	ba.Trim = trim
}

// Compute computes bit allocation
func (ba *BitAllocator) Compute(bandLogE []float32) {
	mode := ba.Mode
	config := ba.Config
	channels := config.Channels
	availableBits := config.AvailableBits
	
	// Reserve bits for coarse energy (6 bits per band per channel)
	coarseEnergyBits := mode.NBands * channels * 6
	
	// Reserve bits for fine energy (2 bits per band per channel)
	fineEnergyBits := mode.NBands * channels * 2
	
	// Remaining bits for PVQ
	remainingBits := availableBits - coarseEnergyBits - fineEnergyBits
	if remainingBits < 0 {
		remainingBits = 0
	}
	
	// Set energy bits
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			ba.EBits[idx] = 6
			ba.FineBits[idx] = 2
		}
	}
	
	// Compute band priorities based on log energy and trim
	priorities := ba.computePriorities(bandLogE)
	
	// Allocate pulses based on priorities
	ba.allocatePulses(priorities, remainingBits)
	
	// Apply transient boost
	ba.applyTransientBoost()
	
	// Calculate total allocated
	ba.TotalAllocated = coarseEnergyBits + fineEnergyBits
	for _, p := range ba.Pulses {
		ba.TotalAllocated += p
	}
}

// computePriorities computes allocation priorities for each band
func (ba *BitAllocator) computePriorities(bandLogE []float32) []float32 {
	mode := ba.Mode
	channels := ba.Config.Channels
	
	priorities := make([]float32, mode.NBands*channels)
	
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			
			// Base priority from log energy
			priority := float32(0)
			if idx < len(bandLogE) {
				priority = bandLogE[idx]
			}
			
			// Apply trim
			// Trim affects how bits are distributed between low/high frequencies
			bandCenter := float32(b) / float32(mode.NBands)
			trimFactor := float32(ba.Trim) * (bandCenter - 0.5) * 2.0
			priority += trimFactor
			
			// Band width normalization
			bandWidth := float32(mode.Bands[b].EndBin - mode.Bands[b].StartBin)
			if bandWidth > 0 {
				priority -= float32(math.Log2(float64(bandWidth))) * 0.5
			}
			
			priorities[idx] = priority
		}
	}
	
	return priorities
}

// allocatePulses allocates pulses based on priorities
func (ba *BitAllocator) allocatePulses(priorities []float32, availableBits int) {
	mode := ba.Mode
	channels := ba.Config.Channels
	
	// Normalize priorities
	maxPriority := float32(-1e10)
	minPriority := float32(1e10)
	
	for _, p := range priorities {
		if p > maxPriority {
			maxPriority = p
		}
		if p < minPriority {
			minPriority = p
		}
	}
	
	priorityRange := maxPriority - minPriority
	if priorityRange < 1 {
		priorityRange = 1
	}
	
	// Compute raw allocation
	rawAlloc := make([]float32, len(priorities))
	totalRaw := float32(0)
	
	for i, p := range priorities {
		normalized := (p - minPriority) / priorityRange
		// Exponential allocation - higher priority bands get proportionally more
		rawAlloc[i] = float32(math.Pow(float64(normalized+0.1), 1.5))
		totalRaw += rawAlloc[i]
	}
	
	if totalRaw <= 0 {
		totalRaw = 1
	}
	
	// Convert to pulse counts
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			
			// Proportional allocation
			ratio := rawAlloc[idx] / totalRaw
			bits := int(float32(availableBits) * ratio)
			
			// Convert bits to pulses (approximate: 1 pulse ~ 6 bits for small dimensions)
			bandWidth := mode.Bands[b].NLines
			bitsPerPulse := 6
			if bandWidth > 8 {
				bitsPerPulse = 8
			}
			if bandWidth > 16 {
				bitsPerPulse = 10
			}
			
			pulses := bits / bitsPerPulse
			
			// Minimum pulses for audible bands
			if pulses < 2 && bits > 0 {
				pulses = 2
			}
			
			// Maximum pulses per band
			maxPulses := bandWidth * 4
			if pulses > maxPulses {
				pulses = maxPulses
			}
			
			ba.Pulses[idx] = pulses
		}
	}
}

// applyTransientBoost adds extra pulses to transient bands
func (ba *BitAllocator) applyTransientBoost() {
	mode := ba.Mode
	channels := ba.Config.Channels
	
	if ba.Config.Transients == nil {
		return
	}
	
	for b, isTransient := range ba.Config.Transients {
		if b >= mode.NBands {
			break
		}
		
		if isTransient {
			// Boost transient bands by 50%
			for c := 0; c < channels; c++ {
				idx := b*channels + c
				boost := ba.Pulses[idx] / 2
				if boost < 4 {
					boost = 4
				}
				ba.Pulses[idx] += boost
				ba.TransientBoost[b] = boost
			}
		}
	}
}

// GetPulses returns pulse count for a band
func (ba *BitAllocator) GetPulses(band, channel int) int {
	idx := band*ba.Config.Channels + channel
	if idx < len(ba.Pulses) {
		return ba.Pulses[idx]
	}
	return 0
}

// GetEBits returns energy bits for a band
func (ba *BitAllocator) GetEBits(band, channel int) int {
	idx := band*ba.Config.Channels + channel
	if idx < len(ba.EBits) {
		return ba.EBits[idx]
	}
	return 0
}

// GetFineBits returns fine energy bits for a band
func (ba *BitAllocator) GetFineBits(band, channel int) int {
	idx := band*ba.Config.Channels + channel
	if idx < len(ba.FineBits) {
		return ba.FineBits[idx]
	}
	return 0
}

// GetTotalBits returns total bits allocated
func (ba *BitAllocator) GetTotalBits() int {
	return ba.TotalAllocated
}

// GetRemainingBits returns bits not yet allocated
func (ba *BitAllocator) GetRemainingBits() int {
	return ba.Config.AvailableBits - ba.TotalAllocated
}

// Reallocate adjusts allocation based on actual encoding results
func (ba *BitAllocator) Reallocate(actualBits []int) {
	// Adjust future allocations based on actual encoding
	// This helps maintain accurate rate control
	
	mode := ba.Mode
	channels := ba.Config.Channels
	
	for c := 0; c < channels; c++ {
		for b := 0; b < mode.NBands; b++ {
			idx := b*channels + c
			if idx < len(ba.Pulses) && idx < len(actualBits) {
				diff := actualBits[idx] - ba.Pulses[idx]
				
				// Adjust next frame's allocation
				if diff > 10 {
					// Used more bits than expected, reduce slightly
					ba.Pulses[idx] = ba.Pulses[idx] * 9 / 10
				} else if diff < -10 {
					// Used fewer bits, can increase
					ba.Pulses[idx] = ba.Pulses[idx] * 11 / 10
				}
			}
		}
	}
}

// GetTrim returns current trim value
func (ba *BitAllocator) GetTrim() int {
	return ba.Trim
}

// EstimateBitrate returns estimated bitrate for this allocation
func (ba *BitAllocator) EstimateBitrate(frameSize, sampleRate int) int {
	bitsPerFrame := ba.TotalAllocated
	framesPerSecond := sampleRate / frameSize
	return bitsPerFrame * framesPerSecond
}

// ForceBandBits forces a specific bit allocation for a band
func (ba *BitAllocator) ForceBandBits(band, channel, bits int) {
	mode := ba.Mode
	channels := ba.Config.Channels
	
	idx := band*channels + channel
	if idx >= len(ba.Pulses) {
		return
	}
	
	// Adjust pulse count to match requested bits
	bandWidth := mode.Bands[band].NLines
	bitsPerPulse := 6
	if bandWidth > 8 {
		bitsPerPulse = 8
	}
	if bandWidth > 16 {
		bitsPerPulse = 10
	}
	
	ba.Pulses[idx] = bits / bitsPerPulse
	
	// Update total
	ba.TotalAllocated = 0
	for _, p := range ba.Pulses {
		ba.TotalAllocated += p
	}
	ba.TotalAllocated += mode.NBands * channels * 8 // Energy bits
}

// Clear resets allocation state
func (ba *BitAllocator) Clear() {
	for i := range ba.EBits {
		ba.EBits[i] = 0
	}
	for i := range ba.FineBits {
		ba.FineBits[i] = 0
	}
	for i := range ba.Pulses {
		ba.Pulses[i] = 0
	}
	ba.TotalAllocated = 0
	for i := range ba.TransientBoost {
		ba.TransientBoost[i] = 0
	}
}
