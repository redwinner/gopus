// Copyright (c) 2026
// Pure Go Opus Implementation
// FEC (Forward Error Correction) and DTX (Discontinuous Transmission)

package gopus

import (
	"math"
)

// FECState holds FEC encoder/decoder state
type FECState struct {
	// Redundancy buffer
	RedundancyBuf   []byte
	PrevFrame       []byte
	PrevFrameValid  bool
	
	// FEC parameters
	FECPercent      int  // Percentage of packets with FEC
	TargetFECBytes  int  // Target size of FEC data
}

// NewFECState creates a new FEC state
func NewFECState(fecPercent int) *FECState {
	if fecPercent < 0 {
		fecPercent = 0
	}
	if fecPercent > 100 {
		fecPercent = 100
	}
	
	return &FECState{
		FECPercent:     fecPercent,
		RedundancyBuf:  make([]byte, 0, 1275),
		PrevFrameValid: false,
	}
}

// AddFEC adds FEC redundancy to packet
// Returns: (packet with FEC, FEC data separately, error)
func (fec *FECState) AddFEC(primary []byte, redundancy []byte) ([]byte, []byte) {
	if fec.FECPercent == 0 {
		return primary, nil
	}
	
	// Store current frame for next packet's FEC
	fec.PrevFrame = make([]byte, len(primary))
	copy(fec.PrevFrame, primary)
	fec.PrevFrameValid = true
	
	// Create packet with embedded FEC
	if len(redundancy) > 0 {
		// Combine primary and redundancy
		combined := make([]byte, len(primary)+len(redundancy)+2)
		copy(combined, primary)
		// Add separator
		combined[len(primary)] = 0x00
		combined[len(primary)+1] = 0x00
		copy(combined[len(primary)+2:], redundancy)
		return combined, redundancy
	}
	
	return primary, nil
}

// ExtractFEC extracts FEC data from received packet
func (fec *FECState) ExtractFEC(packet []byte) (primary []byte, fecData []byte) {
	if len(packet) < 2 {
		return packet, nil
	}
	
	// Look for FEC separator
	for i := 0; i < len(packet)-1; i++ {
		if packet[i] == 0x00 && packet[i+1] == 0x00 {
			// Found separator
			primary = packet[:i]
			if i+2 < len(packet) {
				fecData = packet[i+2:]
			}
			return primary, fecData
		}
	}
	
	return packet, nil
}

// ShouldSendFEC returns true if FEC should be sent for this packet
func (fec *FECState) ShouldSendFEC(packetNum int) bool {
	if fec.FECPercent == 0 {
		return false
	}
	
	// Distribute FEC evenly
	interval := 100 / fec.FECPercent
	return (packetNum % interval) == 0
}

// DTXState holds DTX state
type DTXState struct {
	Enabled         bool
	HangoverCount   int
	HangoverMax     int
	ConsecSilent    int
	ConsecActive    int
	DTXCount        int
	
	// Comfort noise parameters
	CNGParams       CNGParams
	LastActiveFrame []byte
	
	// Statistics
	FramesTransmitted int
	FramesDropped     int
}

// CNGParams holds comfort noise generation parameters
type CNGParams struct {
	Energy          float32
	LPCCoeffs       []float32
	LastSpectrum    []float32
}

// NewDTXState creates a new DTX state
func NewDTXState(enabled bool) *DTXState {
	return &DTXState{
		Enabled:       enabled,
		HangoverCount: 0,
		HangoverMax:   5,  // 5 frames hangover
		ConsecSilent:  0,
		ConsecActive:  0,
		CNGParams: CNGParams{
			Energy:       0.001,
			LPCCoeffs:    make([]float32, 10),
			LastSpectrum: make([]float32, 64),
		},
	}
}

// AnalyzeVAD analyzes VAD decision for DTX
// Returns: (shouldTransmit, isDTX)
func (dtx *DTXState) AnalyzeVAD(vad bool, frameEnergy float32) (bool, bool) {
	if !dtx.Enabled {
		return true, false
	}
	
	if vad {
		// Active speech
		dtx.ConsecActive++
		dtx.ConsecSilent = 0
		dtx.HangoverCount = dtx.HangoverMax
		
		// Update CNG parameters from active frame
		dtx.CNGParams.Energy = frameEnergy * 0.9 + dtx.CNGParams.Energy * 0.1
		
		dtx.FramesTransmitted++
		return true, false
	}
	
	// Inactive/silence
	dtx.ConsecSilent++
	dtx.ConsecActive = 0
	
	if dtx.HangoverCount > 0 {
		// Still in hangover period
		dtx.HangoverCount--
		dtx.FramesTransmitted++
		return true, false
	}
	
	// In DTX mode - don't transmit
	dtx.FramesDropped++
	return false, true
}

// GenerateCNG generates comfort noise during DTX
func (dtx *DTXState) GenerateCNG(frameSize int) []float32 {
	output := make([]float32, frameSize)
	
	// Generate white noise
	for i := range output {
		// Simple pseudo-random noise
		noise := float32(math.Sin(float64(i*12345))) * 0.5
		output[i] = noise * float32(math.Sqrt(float64(dtx.CNGParams.Energy)))
	}
	
	// Apply simple LPC filter to shape the noise
	if len(dtx.CNGParams.LPCCoeffs) > 0 {
		filter := make([]float32, len(dtx.CNGParams.LPCCoeffs))
		copy(filter, dtx.CNGParams.LPCCoeffs)
		
		// Simple LPC synthesis
		for i := len(filter); i < len(output); i++ {
			pred := float32(0.0)
			for j := 0; j < len(filter); j++ {
				pred -= filter[j] * output[i-j-1]
			}
			output[i] += pred
		}
	}
	
	return output
}

// GetDTXActivity returns DTX activity statistics
func (dtx *DTXState) GetDTXActivity() (transmitted, dropped int) {
	return dtx.FramesTransmitted, dtx.FramesDropped
}

// ResetDTX resets DTX state
func (dtx *DTXState) ResetDTX() {
	dtx.HangoverCount = 0
	dtx.ConsecSilent = 0
	dtx.ConsecActive = 0
	dtx.FramesTransmitted = 0
	dtx.FramesDropped = 0
}

// InbandFEC implements inband FEC for SILK
type InbandFEC struct {
	// Redundancy buffer (stores copies of previous frames)
	RedundancyFrames [][]byte
	MaxRedundancy    int
	CurrentIndex     int
}

// NewInbandFEC creates inband FEC handler
func NewInbandFEC(maxRedundancy int) *InbandFEC {
	if maxRedundancy < 1 {
		maxRedundancy = 1
	}
	if maxRedundancy > 10 {
		maxRedundancy = 10
	}
	
	return &InbandFEC{
		RedundancyFrames: make([][]byte, maxRedundancy),
		MaxRedundancy:    maxRedundancy,
		CurrentIndex:     0,
	}
}

// StoreFrame stores a frame for redundancy
func (fec *InbandFEC) StoreFrame(frame []byte) {
	// Copy frame
	stored := make([]byte, len(frame))
	copy(stored, frame)
	
	fec.RedundancyFrames[fec.CurrentIndex] = stored
	fec.CurrentIndex = (fec.CurrentIndex + 1) % fec.MaxRedundancy
}

// GetRedundancyFrame retrieves a redundancy frame
func (fec *InbandFEC) GetRedundancyFrame(offset int) []byte {
	if offset < 0 || offset >= fec.MaxRedundancy {
		return nil
	}
	
	idx := (fec.CurrentIndex - offset - 1 + fec.MaxRedundancy) % fec.MaxRedundancy
	return fec.RedundancyFrames[idx]
}

// DecodeWithFEC decodes with FEC protection
func (fec *InbandFEC) DecodeWithFEC(primary []byte, redundancy []byte, decodeFunc func([]byte) ([]float32, error)) ([]float32, error) {
	// Try to decode primary first
	output, err := decodeFunc(primary)
	if err == nil {
		return output, nil
	}
	
	// Primary decode failed, try redundancy
	if redundancy != nil && len(redundancy) > 0 {
		output, err = decodeFunc(redundancy)
		if err == nil {
			return output, nil
		}
	}
	
	return nil, err
}

// PLCWithFEC performs packet loss concealment with FEC assistance
type PLCWithFEC struct {
	// Previous good frames
	PrevFrames      [][]float32
	MaxPrevFrames   int
	CurrentIdx      int
	
	// FEC data
	FECBuffer       []byte
	HasFECData      bool
}

// NewPLCWithFEC creates PLC with FEC support
func NewPLCWithFEC(maxPrevFrames int) *PLCWithFEC {
	if maxPrevFrames < 1 {
		maxPrevFrames = 3
	}
	
	return &PLCWithFEC{
		PrevFrames:    make([][]float32, maxPrevFrames),
		MaxPrevFrames: maxPrevFrames,
		CurrentIdx:    0,
	}
}

// StoreGoodFrame stores a successfully decoded frame
func (plc *PLCWithFEC) StoreGoodFrame(frame []float32) {
	stored := make([]float32, len(frame))
	copy(stored, frame)
	
	plc.PrevFrames[plc.CurrentIdx] = stored
	plc.CurrentIdx = (plc.CurrentIdx + 1) % plc.MaxPrevFrames
}

// Conceal performs packet loss concealment
func (plc *PLCWithFEC) Conceal(frameSize int, fecData []byte) []float32 {
	output := make([]float32, frameSize)
	
	// Try to use FEC data first
	if len(fecData) > 0 {
		// Decode FEC data (simplified)
		// In real implementation, this would properly decode the FEC packet
		if len(plc.PrevFrames[plc.CurrentIdx]) == frameSize {
			copy(output, plc.PrevFrames[plc.CurrentIdx])
			return output
		}
	}
	
	// Use previous frame with attenuation
	prevIdx := (plc.CurrentIdx - 1 + plc.MaxPrevFrames) % plc.MaxPrevFrames
	prevFrame := plc.PrevFrames[prevIdx]
	
	if len(prevFrame) == frameSize {
		// Apply fade-out
		attenuation := float32(0.9)
		for i := 0; i < frameSize; i++ {
			output[i] = prevFrame[i] * attenuation
		}
	} else {
		// Generate comfort noise
		for i := 0; i < frameSize; i++ {
			output[i] = float32(math.Sin(float64(i*12345))) * 0.01
		}
	}
	
	return output
}

// HybridFEC combines multiple FEC techniques
type HybridFEC struct {
	InbandFEC   *InbandFEC
	RedundancyFEC *FECState
}

// NewHybridFEC creates hybrid FEC handler
func NewHybridFEC(fecPercent int, maxRedundancy int) *HybridFEC {
	return &HybridFEC{
		InbandFEC:     NewInbandFEC(maxRedundancy),
		RedundancyFEC: NewFECState(fecPercent),
	}
}

// Encode encodes with hybrid FEC
func (h *HybridFEC) Encode(primary []byte, packetNum int) []byte {
	// Store for inband FEC
	h.InbandFEC.StoreFrame(primary)
	
	// Get redundancy (previous frame)
	redundancy := h.InbandFEC.GetRedundancyFrame(0)
	
	// Add redundancy FEC if needed
	if h.RedundancyFEC.ShouldSendFEC(packetNum) && redundancy != nil {
		combined, _ := h.RedundancyFEC.AddFEC(primary, redundancy)
		return combined
	}
	
	return primary
}

// Decode decodes with hybrid FEC
func (h *HybridFEC) Decode(packet []byte, decodeFunc func([]byte) ([]float32, error)) ([]float32, error) {
	// Extract FEC data
	primary, fecData := h.RedundancyFEC.ExtractFEC(packet)
	
	// Try to decode
	output, err := decodeFunc(primary)
	if err == nil {
		return output, nil
	}
	
	// Try FEC data
	if fecData != nil {
		output, err = decodeFunc(fecData)
		if err == nil {
			return output, nil
		}
	}
	
	return nil, err
}

// DTXControl manages DTX control signaling
type DTXControl struct {
	DTXEnabled      bool
	LastDTXState    bool
	DTXTransition   int
	
	// CNG update interval
	CNGUpdateInterval int
	CNGUpdateCounter  int
}

// NewDTXControl creates DTX control
func NewDTXControl(enabled bool) *DTXControl {
	return &DTXControl{
		DTXEnabled:        enabled,
		DTXTransition:     0,
		CNGUpdateInterval: 10, // Update CNG every 10 frames
		CNGUpdateCounter:  0,
	}
}

// ShouldUpdateCNG returns true if CNG parameters should be updated
func (dtx *DTXControl) ShouldUpdateCNG() bool {
	if !dtx.DTXEnabled {
		return false
	}
	
	dtx.CNGUpdateCounter++
	if dtx.CNGUpdateCounter >= dtx.CNGUpdateInterval {
		dtx.CNGUpdateCounter = 0
		return true
	}
	return false
}

// SignalDTXTransition signals DTX state transition
func (dtx *DTXControl) SignalDTXTransition(enteringDTX bool) {
	if enteringDTX != dtx.LastDTXState {
		dtx.DTXTransition++
		dtx.LastDTXState = enteringDTX
	}
}

// GetDTXOverhead returns signaling overhead for DTX
func (dtx *DTXControl) GetDTXOverhead() int {
	if dtx.DTXEnabled {
		return 1 // 1 byte for DTX signaling
	}
	return 0
}

// ComputeFECOverhead computes overhead for FEC at given percentage
func ComputeFECOverhead(fecPercent int, avgFrameSize int) int {
	if fecPercent == 0 {
		return 0
	}
	
	// Rough estimation: FEC adds redundancy on some percentage of packets
	return avgFrameSize * fecPercent / 100
}

// OptimizeFECDTX optimizes FEC and DTX parameters for given conditions
func OptimizeFECDTX(packetLossRate float32, bitrate int, complexity int) (fecPercent int, dtxEnabled bool) {
	// Higher packet loss -> more FEC
	if packetLossRate <= 0.01 {
		fecPercent = 0
	} else if packetLossRate < 0.05 {
		fecPercent = 10
	} else if packetLossRate < 0.10 {
		fecPercent = 25
	} else {
		fecPercent = 50
	}
	
	// Lower bitrate -> enable DTX
	dtxEnabled = bitrate < 30000
	
	// High complexity -> can afford better FEC
	if complexity > 7 {
		fecPercent = min(fecPercent+10, 100)
	}
	
	return fecPercent, dtxEnabled
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
