// Copyright (c) 2026
// Pure Go Opus Implementation
// SILK common definitions and structures

package silk

import (
	"math"
)

// SILK constants
const (
	MaxFrameLengthMs     = 60
	MinFrameLengthMs     = 10
	MaxSubFrameLengthMs  = 5
	MaxNBSubframes       = MaxFrameLengthMs / MaxSubFrameLengthMs
	MaxLpcOrder          = 16
	MinLpcOrder          = 10
	MaxNbLtpCcfs         = 5
	SubFrameLengthMs     = 5

	// Sampling rates
	FsKHz8  = 8
	FsKHz12 = 12
	FsKHz16 = 16

	// Pitch estimation
	PitchEstMinLag8KHz   = 32  // 4 ms at 8 kHz
	PitchEstMaxLag8KHz   = 288 // 36 ms at 8 kHz
	PitchEstMinLag12KHz  = 48
	PitchEstMaxLag12KHz  = 432
	PitchEstMinLag16KHz  = 64
	PitchEstMaxLag16KHz  = 576

	// DTX
	DtxMsec = 20

	// Fixed-point Q constants
	Q15 = 15 // Q15 fixed-point format
	Q16 = 16 // Q16 fixed-point format
	Q30 = 30 // Q30 fixed-point format
	Q31 = 31 // Q31 fixed-point format
)

// ProcessingMode specifies the processing mode for SILK encoder
type ProcessingMode int

const (
	ModeFloat ProcessingMode = iota // Floating-point mode (default)
	ModeFixed                       // Fixed-point mode
)

// Fixed-point type aliases
type (
	// Int16 is used for audio samples in Q15 format
	Int16 = int16
	// Int32 is used for intermediate results in Q31 format
	Int32 = int32
)

// EncoderControlFIX contains fixed-point encoder control parameters
type EncoderControlFIX struct {
	APISampleRate            int
	MaxInternalSampleRate    int
	MinInternalSampleRate    int
	DesiredInternalSampleRate int
	PayloadSizeMs            int
	BitRate                  int
	PacketLossPercentage     int
	Complexity               int
	UseInbandFEC             int
	UseDTX                   int
	NChannelsInternal        int
	NChannelsAPI             int

	// Fixed-point specific
	InvGain_Q16              [MaxNBSubframes]int32
	PitchL                   [MaxNBSubframes]int
}

// EncoderStateFIX contains fixed-point encoder state
type EncoderStateFIX struct {
	Control                  EncoderControlFIX
	InBandFECEnabled         bool
	FrameCount               int
	PrevNLSF                 [MaxLpcOrder]int16 // Q15
	PrevGain                 int32              // Q16

	InputBuf                 []int16             // Q15
	InputBufIx               int
	InputBufOffset           int

	LPCCoff                  [MaxLpcOrder]int16 // Q12
	LPCCoffPrev              [MaxLpcOrder]int16 // Q12

	LTPBuf                   []int16             // Q0
	LTPBufIdx                int
	PitchL                   [MaxNBSubframes]int
	PitchG                   [MaxNBSubframes][MaxNbLtpCcfs]int16 // Q14

	NSQ                      NSQStateFIX
	VAD                      VADState

	TargetBits               int
	MaxBits                  int
	ResidualBits             int

	MaxInternalFsKHz         int
	FsKHz                    int
	NBSubframes              int
	SubFrameLength           int
	FrameLength              int
	LTPLag                   int
}

// EncoderControlFLP contains floating-point encoder control parameters
type EncoderControlFLP struct {
	APISampleRate            int
	MaxInternalSampleRate    int
	MinInternalSampleRate    int
	DesiredInternalSampleRate int
	PayloadSizeMs            int
	BitRate                  int
	PacketLossPercentage     int
	Complexity               int
	UseInbandFEC             int
	UseDTX                   int
	NChannelsInternal        int
	NChannelsAPI             int

	// Float specific
	InvGain                  [MaxNBSubframes]float32
	PitchL                   [MaxNBSubframes]int
}

// EncoderStateFLP contains floating-point encoder state
type EncoderStateFLP struct {
	Control                  EncoderControlFLP
	InBandFECEnabled         bool
	FrameCount               int
	PrevNLSF                 [MaxLpcOrder]float32
	PrevGain                 float32

	InputBuf                 []float32
	InputBufIx               int
	InputBufOffset           int

	LPCCoff                  [MaxLpcOrder]float32
	LPCCoffPrev              [MaxLpcOrder]float32

	LTPBuf                   []float32
	LTPBufIdx                int
	PitchL                   [MaxNBSubframes]int
	PitchG                   [MaxNBSubframes][MaxNbLtpCcfs]float32

	NSQ                      NSQStateFLP
	VAD                      VADState

	TargetBits               int
	MaxBits                  int
	ResidualBits             int

	MaxInternalFsKHz         int
	FsKHz                    int
	NBSubframes              int
	SubFrameLength           int
	FrameLength              int
	LTPLag                   int
}

// NSQStateFIX contains fixed-point noise shaping quantizer state
type NSQStateFIX struct {
	Xq                       []int16
	SAR                      [MaxLpcOrder]int16 // Q15
	SAR2                     [MaxLpcOrder]int16 // Q15
	LTPState                 [PitchEstMaxLag8KHz + MaxLpcOrder]int16
	LTPStateIdx              int
}

// NSQStateFLP contains floating-point noise shaping quantizer state
type NSQStateFLP struct {
	Xq                       []float32
	SAR                      [MaxLpcOrder]float32
	SAR2                     [MaxLpcOrder]float32
	LTPState                 [PitchEstMaxLag8KHz + MaxLpcOrder]float32
	LTPStateIdx              int
}

// EncoderControlStruct contains SILK encoder control parameters
type EncoderControlStruct struct {
	APISampleRate        int
	MaxInternalSampleRate int
	MinInternalSampleRate int
	DesiredInternalSampleRate int
	PayloadSizeMs        int
	BitRate              int
	PacketLossPercentage int
	Complexity           int
	UseInbandFEC         int
	UseDTX               int
	NChannelsInternal    int
	NChannelsAPI         int
}

// DecoderControlStruct contains SILK decoder control parameters
type DecoderControlStruct struct {
	APISampleRate        int
	InternalSampleRate   int
	NChannelsAPI         int
	NChannelsInternal    int
	PayloadSizeMs        int
}

// EncoderState contains SILK encoder state
type EncoderState struct {
	// Control
	Control              EncoderControlStruct
	InBandFECEnabled     bool

	// Processing mode
	ProcessingMode       ProcessingMode

	// State
	FrameCount           int
	PrevNLSF             [MaxLpcOrder]float32
	PrevGain             float32

	// Input buffer
	InputBuf             []float32
	InputBufIx           int

	// Sub-frames
	SubFrame             []float32

	// LPC
	LPCCoff              [MaxLpcOrder]float32
	LPCCoffPrev          [MaxLpcOrder]float32

	// LTP
	LTPBuf               []float32
	LTPBufIdx            int
	PitchL               [MaxNBSubframes]int
	PitchG               [MaxNBSubframes][MaxNbLtpCcfs]float32

	// NSQ
	NSQ                  NSQState

	// VAD
	VAD                  VADState

	// Rate control
	TargetBits           int
	MaxBits              int
	ResidualBits         int

	// Statistics
	MaxInternalFsKHz     int
	FsKHz                int
	NBSubframes          int
	SubFrameLength       int
	FrameLength          int
	LTPLag               int
}

// DecoderState contains SILK decoder state
type DecoderState struct {
	// Control
	Control              DecoderControlStruct

	// State
	FrameCount           int
	PrevNLSF             [MaxLpcOrder]float32
	PrevGain             float32

	// Output buffer
	OutputBuf            []float32

	// LPC
	LPCCoff              [MaxLpcOrder]float32
	LPCCoffPrev          [MaxLpcOrder]float32

	// LTP
	LTPBuf               []float32
	LTPBufIdx            int
	PitchL               [MaxNBSubframes]int
	PitchG               [MaxNBSubframes][MaxNbLtpCcfs]float32

	// NSQ
	NSQ                  NSQState

	// PLC
	PLC                  PLCState

	// Statistics
	FsKHz                int
	NBSubframes          int
	SubFrameLength       int
	FrameLength          int
}

// NSQState contains noise shaping quantizer state
type NSQState struct {
	Xq                   []float32
	SAR                  [MaxLpcOrder]float32
	SAR2                 [MaxLpcOrder]float32
	LTPState             [PitchEstMaxLag8KHz + MaxLpcOrder]float32
	LTPStateIdx          int
}

// VADState contains voice activity detector state
type VADState struct {
	HPState              [2]float32
	NL                   [4]float32
	Counter              int
}

// PLCState contains packet loss concealment state
type PLCState struct {
	PitchL               int
	PitchG               float32
	PrevLPC              [MaxLpcOrder]float32
	PrevGain             float32
	SubFrameloss         int
	LastPitchL           int
}

// GetEncoderSize returns the size needed for SILK encoder
func GetEncoderSize() int {
	size := 0
	size += 4096                                    // Base structure
	size += (PitchEstMaxLag16KHz + 16) * 4          // Input buffer
	size += 480 * 4                                 // Sub-frame buffer
	size += (PitchEstMaxLag16KHz + MaxLpcOrder) * 4 // LTP buffer
	size += 480 * 4                                 // NSQ state
	return size
}

// GetDecoderSize returns the size needed for SILK decoder
func GetDecoderSize() int {
	size := 0
	size += 4096                                    // Base structure
	size += (PitchEstMaxLag16KHz + 16) * 4          // Output buffer
	size += (PitchEstMaxLag16KHz + MaxLpcOrder) * 4 // LTP buffer
	size += 480 * 4                                 // NSQ state
	return size
}

// InitEncoder initializes SILK encoder
func InitEncoder(st *EncoderState, sampleRate int) error {
	if st == nil {
		return nil
	}

	// Set default control parameters
	st.Control.APISampleRate = sampleRate
	st.Control.MaxInternalSampleRate = FsKHz16 * 1000
	st.Control.MinInternalSampleRate = FsKHz8 * 1000
	st.Control.DesiredInternalSampleRate = FsKHz16 * 1000
	st.Control.PayloadSizeMs = 20
	st.Control.BitRate = 25000
	st.Control.PacketLossPercentage = 0
	st.Control.Complexity = 2
	st.Control.UseInbandFEC = 0
	st.Control.UseDTX = 0
	st.Control.NChannelsAPI = 1
	st.Control.NChannelsInternal = 1

	// Initialize state
	st.FrameCount = 0
	st.PrevGain = 0
	for i := range st.PrevNLSF {
		st.PrevNLSF[i] = 0
	}

	// Initialize buffers
	st.InputBuf = make([]float32, PitchEstMaxLag16KHz+16)
	st.SubFrame = make([]float32, 480)
	st.LTPBuf = make([]float32, PitchEstMaxLag16KHz+MaxLpcOrder)

	// Initialize sampling rate
	if sampleRate >= FsKHz16*1000 {
		st.FsKHz = FsKHz16
	} else if sampleRate >= FsKHz12*1000 {
		st.FsKHz = FsKHz12
	} else {
		st.FsKHz = FsKHz8
	}
	st.MaxInternalFsKHz = st.FsKHz

	// Initialize frame parameters
	st.UpdateFrameParameters()

	return nil
}

// InitDecoder initializes SILK decoder
func InitDecoder(st *DecoderState, sampleRate int) error {
	if st == nil {
		return nil
	}

	// Set default control parameters
	st.Control.APISampleRate = sampleRate
	st.Control.InternalSampleRate = FsKHz16 * 1000
	st.Control.NChannelsAPI = 1
	st.Control.NChannelsInternal = 1
	st.Control.PayloadSizeMs = 20

	// Initialize state
	st.FrameCount = 0
	st.PrevGain = 0
	for i := range st.PrevNLSF {
		st.PrevNLSF[i] = 0
	}

	// Initialize buffers
	st.OutputBuf = make([]float32, PitchEstMaxLag16KHz+16)
	st.LTPBuf = make([]float32, PitchEstMaxLag16KHz+MaxLpcOrder)

	// Initialize sampling rate
	if sampleRate >= FsKHz16*1000 {
		st.FsKHz = FsKHz16
	} else if sampleRate >= FsKHz12*1000 {
		st.FsKHz = FsKHz12
	} else {
		st.FsKHz = FsKHz8
	}

	// Initialize frame parameters
	st.UpdateFrameParameters()

	return nil
}

// UpdateFrameParameters updates frame-dependent parameters
func (st *EncoderState) UpdateFrameParameters() {
	// Calculate frame length
	st.FrameLength = st.Control.PayloadSizeMs * st.FsKHz
	st.SubFrameLength = SubFrameLengthMs * st.FsKHz
	st.NBSubframes = st.FrameLength / st.SubFrameLength
}

// UpdateFrameParameters updates frame-dependent parameters
func (st *DecoderState) UpdateFrameParameters() {
	// Calculate frame length
	st.FrameLength = st.Control.PayloadSizeMs * st.FsKHz
	st.SubFrameLength = SubFrameLengthMs * st.FsKHz
	st.NBSubframes = st.FrameLength / st.SubFrameLength
}

// ResetEncoder resets SILK encoder
func ResetEncoder(st *EncoderState) error {
	if st == nil {
		return nil
	}

	// Clear buffers
	for i := range st.InputBuf {
		st.InputBuf[i] = 0
	}
	for i := range st.SubFrame {
		st.SubFrame[i] = 0
	}
	for i := range st.LTPBuf {
		st.LTPBuf[i] = 0
	}

	// Reset state
	st.InputBufIx = 0
	st.LTPBufIdx = 0
	st.FrameCount = 0
	st.PrevGain = 0
	for i := range st.PrevNLSF {
		st.PrevNLSF[i] = 0
	}

	// Reset NSQ
	st.NSQ = NSQState{}

	return nil
}

// ResetDecoder resets SILK decoder
func ResetDecoder(st *DecoderState) error {
	if st == nil {
		return nil
	}

	// Clear buffers
	for i := range st.OutputBuf {
		st.OutputBuf[i] = 0
	}
	for i := range st.LTPBuf {
		st.LTPBuf[i] = 0
	}

	// Reset state
	st.LTPBufIdx = 0
	st.FrameCount = 0
	st.PrevGain = 0
	for i := range st.PrevNLSF {
		st.PrevNLSF[i] = 0
	}

	// Reset NSQ
	st.NSQ = NSQState{}

	// Reset PLC
	st.PLC = PLCState{}

	return nil
}

// SetEncoderControl sets encoder control parameters
func SetEncoderControl(st *EncoderState, control *EncoderControlStruct) error {
	if st == nil || control == nil {
		return nil
	}

	st.Control = *control

	// Update frame parameters
	st.UpdateFrameParameters()

	return nil
}

// SetDecoderControl sets decoder control parameters
func SetDecoderControl(st *DecoderState, control *DecoderControlStruct) error {
	if st == nil || control == nil {
		return nil
	}

	st.Control = *control

	// Update frame parameters
	st.UpdateFrameParameters()

	return nil
}

// Sat16 saturates a value to int16 range
func Sat16(val float32) int16 {
	if val > 32767 {
		return 32767
	}
	if val < -32768 {
		return -32768
	}
	return int16(val)
}

// Sat32 saturates a value to int32 range
func Sat32(val float64) int32 {
	if val > math.MaxInt32 {
		return math.MaxInt32
	}
	if val < math.MinInt32 {
		return math.MinInt32
	}
	return int32(val)
}

// Abs returns absolute value
func Abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Max returns maximum of two values
func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Min returns minimum of two values
func Min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Log2 approximates log2
func Log2(x float32) float32 {
	return float32(math.Log2(float64(x)))
}

// Pow2 approximates 2^x
func Pow2(x float32) float32 {
	return float32(math.Pow(2, float64(x)))
}

// Sqrt approximates square root
func Sqrt(x float32) float32 {
	return float32(math.Sqrt(float64(x)))
}
