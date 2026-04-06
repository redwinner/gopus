// Copyright (c) 2026
// Pure Go Opus Implementation
// FEC and DTX tests

package gopus

import (
	"testing"
)

func TestNewFECState(t *testing.T) {
	fec := NewFECState(25)
	if fec == nil {
		t.Fatal("Failed to create FEC state")
	}
	if fec.FECPercent != 25 {
		t.Errorf("FECPercent = %d, expected 25", fec.FECPercent)
	}
}

func TestAddExtractFEC(t *testing.T) {
	fec := NewFECState(25)
	
	primary := []byte{0x01, 0x02, 0x03, 0x04}
	redundancy := []byte{0x11, 0x12, 0x13, 0x14}
	
	// Add FEC
	combined, fecData := fec.AddFEC(primary, redundancy)
	
	if len(combined) == 0 {
		t.Error("Combined packet is empty")
	}
	
	// Extract FEC
	extractedPrimary, extractedFEC := fec.ExtractFEC(combined)
	
	if len(extractedPrimary) != len(primary) {
		t.Errorf("Extracted primary length %d, expected %d", len(extractedPrimary), len(primary))
	}
	
	if extractedFEC == nil {
		t.Error("Failed to extract FEC data")
	}
	
	if fecData != nil && extractedFEC != nil {
		if len(extractedFEC) != len(fecData) {
			t.Errorf("Extracted FEC length %d, expected %d", len(extractedFEC), len(fecData))
		}
	}
}

func TestShouldSendFEC(t *testing.T) {
	fec := NewFECState(25)
	
	// With 25% FEC, every 4th packet should have FEC
	sendCount := 0
	for i := 0; i < 100; i++ {
		if fec.ShouldSendFEC(i) {
			sendCount++
		}
	}
	
	// Should be approximately 25
	if sendCount < 20 || sendCount > 30 {
		t.Errorf("FEC sent %d times, expected ~25", sendCount)
	}
	
	// 0% FEC should never send
	fec0 := NewFECState(0)
	for i := 0; i < 100; i++ {
		if fec0.ShouldSendFEC(i) {
			t.Error("Should not send FEC when FECPercent is 0")
		}
	}
}

func TestNewDTXState(t *testing.T) {
	dtx := NewDTXState(true)
	if dtx == nil {
		t.Fatal("Failed to create DTX state")
	}
	if !dtx.Enabled {
		t.Error("DTX should be enabled")
	}
}

func TestAnalyzeVAD(t *testing.T) {
	dtx := NewDTXState(true)
	
	// Active speech
	shouldTransmit, isDTX := dtx.AnalyzeVAD(true, 0.5)
	if !shouldTransmit {
		t.Error("Should transmit active speech")
	}
	if isDTX {
		t.Error("Should not be DTX for active speech")
	}
	
	// Silence with hangover
	for i := 0; i < 3; i++ {
		shouldTransmit, isDTX = dtx.AnalyzeVAD(false, 0.001)
		if !shouldTransmit {
			t.Errorf("Should transmit during hangover (frame %d)", i)
		}
	}
	
	// After hangover, should enter DTX
	for i := 0; i < 10; i++ {
		shouldTransmit, isDTX = dtx.AnalyzeVAD(false, 0.001)
	}
	
	if shouldTransmit {
		t.Error("Should not transmit in DTX mode")
	}
	if !isDTX {
		t.Error("Should be in DTX mode")
	}
}

func TestGenerateCNG(t *testing.T) {
	dtx := NewDTXState(true)
	
	frameSize := 160
	cng := dtx.GenerateCNG(frameSize)
	
	if len(cng) != frameSize {
		t.Errorf("CNG length %d, expected %d", len(cng), frameSize)
	}
	
	// Should have some variation (not all zeros)
	hasVariation := false
	for i := 1; i < len(cng); i++ {
		if cng[i] != cng[0] {
			hasVariation = true
			break
		}
	}
	if !hasVariation {
		t.Error("CNG should have variation")
	}
}

func TestNewInbandFEC(t *testing.T) {
	fec := NewInbandFEC(3)
	if fec == nil {
		t.Fatal("Failed to create inband FEC")
	}
	if fec.MaxRedundancy != 3 {
		t.Errorf("MaxRedundancy = %d, expected 3", fec.MaxRedundancy)
	}
}

func TestInbandFECStoreAndGet(t *testing.T) {
	fec := NewInbandFEC(3)
	
	frames := [][]byte{
		{0x01, 0x02},
		{0x03, 0x04},
		{0x05, 0x06},
	}
	
	// Store frames
	for _, frame := range frames {
		fec.StoreFrame(frame)
	}
	
	// Retrieve frames
	for i := 0; i < len(frames); i++ {
		retrieved := fec.GetRedundancyFrame(i)
		if retrieved == nil {
			t.Errorf("Failed to get redundancy frame %d", i)
			continue
		}
	}
}

func TestNewPLCWithFEC(t *testing.T) {
	plc := NewPLCWithFEC(3)
	if plc == nil {
		t.Fatal("Failed to create PLC with FEC")
	}
}

func TestPLCConceal(t *testing.T) {
	plc := NewPLCWithFEC(3)
	
	// Store a good frame
	goodFrame := make([]float32, 160)
	for i := range goodFrame {
		goodFrame[i] = float32(i) * 0.01
	}
	plc.StoreGoodFrame(goodFrame)
	
	// Conceal without FEC
	concealed := plc.Conceal(160, nil)
	
	if len(concealed) != 160 {
		t.Errorf("Concealed length %d, expected 160", len(concealed))
	}
	
	// Should not be all zeros
	hasNonZero := false
	for _, v := range concealed {
		if v != 0 {
			hasNonZero = true
			break
		}
	}
	if !hasNonZero {
		t.Error("Concealed frame should not be all zeros")
	}
}

func TestNewHybridFEC(t *testing.T) {
	h := NewHybridFEC(25, 3)
	if h == nil {
		t.Fatal("Failed to create hybrid FEC")
	}
	if h.InbandFEC == nil {
		t.Error("InbandFEC not initialized")
	}
	if h.RedundancyFEC == nil {
		t.Error("RedundancyFEC not initialized")
	}
}

func TestNewDTXControl(t *testing.T) {
	dtx := NewDTXControl(true)
	if dtx == nil {
		t.Fatal("Failed to create DTX control")
	}
	if !dtx.DTXEnabled {
		t.Error("DTX should be enabled")
	}
}

func TestShouldUpdateCNG(t *testing.T) {
	dtx := NewDTXControl(true)
	
	// Should not update initially
	for i := 0; i < dtx.CNGUpdateInterval-1; i++ {
		if dtx.ShouldUpdateCNG() {
			t.Errorf("Should not update CNG at counter %d", i)
		}
	}
	
	// Should update at interval
	if !dtx.ShouldUpdateCNG() {
		t.Error("Should update CNG at interval")
	}
}

func TestComputeFECOverhead(t *testing.T) {
	tests := []struct {
		fecPercent   int
		avgFrameSize int
		expectedMin  int
	}{
		{0, 100, 0},
		{10, 100, 10},
		{25, 100, 25},
		{50, 100, 50},
	}
	
	for _, tt := range tests {
		overhead := ComputeFECOverhead(tt.fecPercent, tt.avgFrameSize)
		if overhead < tt.expectedMin {
			t.Errorf("FEC overhead %d for %d%% FEC, expected >= %d", overhead, tt.fecPercent, tt.expectedMin)
		}
	}
}

func TestOptimizeFECDTX(t *testing.T) {
	// Low packet loss, high bitrate
	fec, dtx := OptimizeFECDTX(0.01, 64000, 5)
	if fec != 0 {
		t.Errorf("Expected 0%% FEC for 1%% loss, got %d%%", fec)
	}
	if dtx {
		t.Error("Should not enable DTX for high bitrate")
	}
	
	// High packet loss, low bitrate
	fec, dtx = OptimizeFECDTX(0.15, 16000, 5)
	if fec < 40 {
		t.Errorf("Expected high FEC for 15%% loss, got %d%%", fec)
	}
	if !dtx {
		t.Error("Should enable DTX for low bitrate")
	}
}

func TestGetDTXActivity(t *testing.T) {
	dtx := NewDTXState(true)
	
	// Some active frames
	for i := 0; i < 5; i++ {
		dtx.AnalyzeVAD(true, 0.5)
	}
	
	// Some silent frames (enter DTX)
	for i := 0; i < 20; i++ {
		dtx.AnalyzeVAD(false, 0.001)
	}
	
	transmitted, dropped := dtx.GetDTXActivity()
	
	if transmitted == 0 {
		t.Error("Should have transmitted frames")
	}
	if dropped == 0 {
		t.Error("Should have dropped frames in DTX")
	}
}
