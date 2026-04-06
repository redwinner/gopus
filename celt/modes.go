// Copyright (c) 2026
// Pure Go Opus Implementation
// CELT mode definitions and tables

package celt

import (
	"math"
)

// ModeID represents a CELT mode identifier
type ModeID int

const (
	Mode48000_960   ModeID = 0  // 48kHz, 960 samples (20ms)
	Mode48000_480   ModeID = 1  // 48kHz, 480 samples (10ms)
	Mode48000_240   ModeID = 2  // 48kHz, 240 samples (5ms)
	Mode48000_120   ModeID = 3  // 48kHz, 120 samples (2.5ms)
	Mode24000_960   ModeID = 4  // 24kHz, 960 samples (40ms)
	Mode24000_480   ModeID = 5  // 24kHz, 480 samples (20ms)
	Mode24000_240   ModeID = 6  // 24kHz, 240 samples (10ms)
	Mode16000_960   ModeID = 7  // 16kHz, 960 samples (60ms)
	Mode16000_480   ModeID = 8  // 16kHz, 480 samples (30ms)
	Mode16000_320   ModeID = 9  // 16kHz, 320 samples (20ms)
	Mode8000_480    ModeID = 10 // 8kHz, 480 samples (60ms)
	Mode8000_400    ModeID = 11 // 8kHz, 400 samples (50ms)
	Mode8000_320    ModeID = 12 // 8kHz, 320 samples (40ms)
)

// BandInfo contains information about a frequency band
type BandInfo struct {
	Index     int
	StartBin  int
	EndBin    int
	StartLine int
	EndLine   int
	NLines    int
}

// CELTMode defines the parameters for a CELT mode
type CELTMode struct {
	ID          ModeID
	SampleRate  int
	FrameSize   int
	NBSamples   int // Short block size
	Overlap     int
	MDCTSize    int
	NBands      int
	MaxBand     int // Maximum band allowed
	NChannels   int // 1 or 2

	// MDCT
	MDCT *MDCTContext

	// Band information
	Bands       []BandInfo
	BandEnergies []float32 // Energy floor per band
	BandLogEnergies []float32 // Log energy per band

	// Pre/post emphasis
	Preemphasis float32

	// Window function
	Window []float32
}

// MDCTContext holds MDCT-related data
type MDCTContext struct {
	N         int // Transform size
	N2        int // N/2
	N4        int // N/4
	Shift     int // Shift for short blocks
	Trig      []float32
	BitRev    []int
}

// Default bands for CELT (based on Bark scale)
// These are the critical bands for audio perception
var DefaultBands = []struct {
	Start int
	End   int
}{
	{0, 2},     // Band 0: 0-300 Hz
	{2, 4},     // Band 1: 300-600 Hz
	{4, 6},     // Band 2: 600-900 Hz
	{6, 8},     // Band 3: 900-1200 Hz
	{8, 10},    // Band 4: 1200-1500 Hz
	{10, 12},   // Band 5: 1500-1800 Hz
	{12, 14},   // Band 6: 1800-2100 Hz
	{14, 17},   // Band 7: 2100-2700 Hz
	{17, 20},   // Band 8: 2700-3300 Hz
	{20, 24},   // Band 9: 3300-4200 Hz
	{24, 28},   // Band 10: 4200-5100 Hz
	{28, 33},   // Band 11: 5100-6450 Hz
	{33, 38},   // Band 12: 6450-7800 Hz
	{38, 44},   // Band 13: 7800-9600 Hz
	{44, 50},   // Band 14: 9600-11400 Hz
	{50, 58},   // Band 15: 11400-13800 Hz
	{58, 68},   // Band 16: 13800-16800 Hz
	{68, 80},   // Band 17: 16800-20400 Hz
	{80, 96},   // Band 18: 20400-24000 Hz
}

// ModeAllocCache stores allocation cache entries
type ModeAllocCache struct {
	Cache []int
	Size  int
}

// Global mode registry
var (
	registeredModes = make(map[ModeID]*CELTMode)
	defaultMode     *CELTMode
)

// init registers default modes
func init() {
	// Register common modes
	RegisterMode(48000, 960, 1)
	RegisterMode(48000, 480, 1)
	RegisterMode(48000, 960, 2)
	RegisterMode(48000, 480, 2)
	RegisterMode(24000, 480, 1)
	RegisterMode(24000, 480, 2)
	RegisterMode(16000, 320, 1)
	RegisterMode(16000, 320, 2)
	RegisterMode(8000, 320, 1)
	RegisterMode(8000, 320, 2)
}

// RegisterMode creates and registers a CELT mode
func RegisterMode(sampleRate, frameSize, channels int) *CELTMode {
	// MDCT size should be a power of 2 for efficient FFT
	// Use next power of 2 >= frameSize, or standard CELT sizes
	mdctSize := frameSize * 2
	if mdctSize < 256 {
		mdctSize = 256
	}
	// Ensure it's a power of 2
	if !IsPowerOf2(mdctSize) {
		mdctSize = NextPowerOf2(mdctSize)
	}

	mode := &CELTMode{
		ID:         GenerateModeID(sampleRate, frameSize),
		SampleRate: sampleRate,
		FrameSize:  frameSize,
		NChannels:  channels,
		Overlap:    frameSize / 2,
		MDCTSize:   mdctSize,
	}

	// Compute derived parameters
	mode.NBSamples = frameSize / 2 // Short block size
	if mode.NBSamples < 120 {
		mode.NBSamples = 120
	}

	// Initialize MDCT
	mode.MDCT = CreateMDCTContext(frameSize)

	// Initialize bands
	mode.InitBands()

	// Create window
	mode.Window = CreateSineWindow(frameSize)

	// Register mode
	id := GenerateModeID(sampleRate, frameSize)
	mode.ID = id
	registeredModes[id] = mode

	if defaultMode == nil {
		defaultMode = mode
	}

	return mode
}

// GenerateModeID generates a unique mode ID from parameters
func GenerateModeID(sampleRate, frameSize int) ModeID {
	return ModeID((sampleRate << 16) | frameSize)
}

// FindMode finds a registered mode by parameters
// Returns nil if sample rate is not supported
func FindMode(sampleRate, frameSize int) *CELTMode {
	// Check if sample rate is supported
	switch sampleRate {
	case 8000, 12000, 16000, 24000, 48000:
		// Supported sample rates
	default:
		return nil // Unsupported sample rate
	}

	id := GenerateModeID(sampleRate, frameSize)
	if mode, ok := registeredModes[id]; ok {
		return mode
	}
	// Return default if not found
	return defaultMode
}

// GetMode gets a mode by its ID
func GetMode(id ModeID) *CELTMode {
	if mode, ok := registeredModes[id]; ok {
		return mode
	}
	return defaultMode
}

// InitBands initializes the band structure
func (m *CELTMode) InitBands() {
	// Scale bands based on sample rate and frame size
	scale := float64(m.MDCTSize) / 480.0 // Reference is 48kHz @ 10ms

	m.Bands = make([]BandInfo, 0, len(DefaultBands))

	for i, b := range DefaultBands {
		start := int(float64(b.Start) * scale)
		end := int(float64(b.End) * scale)

		if start >= m.MDCTSize/2 {
			break
		}
		if end > m.MDCTSize/2 {
			end = m.MDCTSize / 2
		}

		band := BandInfo{
			Index:     i,
			StartBin:  start,
			EndBin:    end,
			StartLine: start,
			EndLine:   end,
			NLines:    end - start,
		}
		m.Bands = append(m.Bands, band)
	}

	m.NBands = len(m.Bands)
	m.MaxBand = m.NBands

	// Initialize energy arrays
	m.BandEnergies = make([]float32, m.NBands)
	m.BandLogEnergies = make([]float32, m.NBands)

	// Compute energy floors
	for i := range m.Bands {
		// Energy floor to avoid division by zero
		m.BandEnergies[i] = 1e-10
		m.BandLogEnergies[i] = -23.0 // log(1e-10)
	}
}

// CreateMDCTContext creates an MDCT context
func CreateMDCTContext(n int) *MDCTContext {
	ctx := &MDCTContext{
		N:      n,
		N2:     n / 2,
		N4:     n / 4,
		Shift:  0,
		Trig:   make([]float32, n),
		BitRev: make([]int, n),
	}

	// Initialize trigonometric tables
	for i := 0; i < n; i++ {
		ctx.Trig[i] = float32(math.Sin(float64(i) * math.Pi / float64(n)))
	}

	// Initialize bit reversal table
	bits := 0
	temp := n
	for temp > 1 {
		temp >>= 1
		bits++
	}

	for i := 0; i < n; i++ {
		j := 0
		for k := 0; k < bits; k++ {
			j = (j << 1) | ((i >> k) & 1)
		}
		ctx.BitRev[i] = j
	}

	return ctx
}

// CreateSineWindow creates a sine window for MDCT
func CreateSineWindow(n int) []float32 {
	window := make([]float32, n)
	for i := 0; i < n; i++ {
		window[i] = float32(math.Sin(math.Pi * (float64(i) + 0.5) / float64(n)))
	}
	return window
}

// GetAllocFromCache gets bit allocation from cache
func (m *CELTMode) GetAllocFromCache(cached *ModeAllocCache, band, numBands int) int {
	if cached == nil || cached.Cache == nil {
		return 0
	}
	if band < cached.Size {
		return cached.Cache[band]
	}
	return 0
}

// BandFrequency returns the center frequency of a band in Hz
func (m *CELTMode) BandFrequency(band int) float32 {
	if band < 0 || band >= m.NBands {
		return 0
	}
	b := m.Bands[band]
	center := (b.StartBin + b.EndBin) / 2
	return float32(center) * float32(m.SampleRate) / float32(m.MDCTSize)
}

// BandWidthHz returns the bandwidth of a band in Hz
func (m *CELTMode) BandWidthHz(band int) float32 {
	if band < 0 || band >= m.NBands {
		return 0
	}
	b := m.Bands[band]
	return float32(b.NLines) * float32(m.SampleRate) / float32(m.MDCTSize)
}

// GetNyquist returns the Nyquist frequency for this mode
func (m *CELTMode) GetNyquist() float32 {
	return float32(m.SampleRate) / 2.0
}

// GetShortBlockSize returns the short block size
func (m *CELTMode) GetShortBlockSize() int {
	return m.NBSamples
}

// GetOverlap returns the overlap size
func (m *CELTMode) GetOverlap() int {
	return m.Overlap
}

// IsPowerOf2 checks if n is a power of 2
func IsPowerOf2(n int) bool {
	return n > 0 && (n&(n-1)) == 0
}

// NextPowerOf2 returns the next power of 2 >= n
func NextPowerOf2(n int) int {
	if n <= 1 {
		return 1
	}
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

// IsTransientMode checks if mode supports transient detection
func (m *CELTMode) IsTransientMode() bool {
	// Frames >= 10ms support transient detection
	return m.FrameSize >= m.SampleRate/100
}
