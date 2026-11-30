package silk

// Constants from silk/define.h (decoder-relevant subset).
const (
	decoderNumChannels = 2
	maxFramesPerPacket = 3
	maxFsKHz           = 16
	maxAPIFsKHz        = 48
	maxNbSubfr         = 4
	ltpMemLengthMs     = 20
	subFrameLengthMs   = 5
	maxSubFrameLength  = subFrameLengthMs * maxFsKHz
	maxFrameLengthMs   = subFrameLengthMs * maxNbSubfr
	maxFrameLength     = maxFrameLengthMs * maxFsKHz
	maxLPCOrder        = 16
	minLPCOrder        = 10
	ltpOrder           = 5
	nbLTPCbks          = 3
	shellCodecFrameLen = 16
	log2ShellCodecLen  = 4
	maxNbShellBlocks   = maxFrameLength / shellCodecFrameLen
	silkMaxPulses      = 16
	nRateLevels        = 10
	nLevelsQGain       = 64
	maxDeltaGainQuant  = 36
	minDeltaGainQuant  = -4
	nlsfQuantMaxAmpl   = 4
	nlsfQuantMaxAmplEx = 10
	bweAfterLossQ16    = 63570
	maxLPCStabilizeIt  = 16
	lsfCosTabSzFix     = 128

	typeNoVoiceActivity = 0
	typeUnvoiced        = 1
	typeVoiced          = 2

	codeIndependently         = 0
	codeIndependentlyNoLTPScl = 1
	codeConditionally         = 2

	offsetVLQ10         = 32
	offsetVHQ10         = 100
	offsetUVLQ10        = 100
	offsetUVHQ10        = 240
	quantLevelAdjustQ10 = 80

	cngBufMaskMax           = 255
	cngGainSmthQ16          = 4634
	cngGainSmthThresholdQ16 = 46396
	cngNLSFSmthQ16          = 16348

	stereoQuantTabSize  = 16
	stereoQuantSubSteps = 5
	stereoInterpLenMs   = 8
)

// SideInfoIndices mirrors SideInfoIndices.
type SideInfoIndices struct {
	GainsIndices     [maxNbSubfr]int8
	LTPIndex         [maxNbSubfr]int8
	NLSFIndices      [maxLPCOrder + 1]int8
	LagIndex         int16
	ContourIndex     int8
	SignalType       int8
	QuantOffsetType  int8
	NLSFInterpCoefQ2 int8
	PERIndex         int8
	LTPScaleIndex    int8
	Seed             int8
}

// NLSFCB mirrors silk_NLSF_CB_struct.
type NLSFCB struct {
	NVectors           int16
	Order              int16
	QuantStepSizeQ16   int16
	InvQuantStepSizeQ6 int16
	CB1NLSFQ8          []uint8
	CB1WghtQ9          []int16
	CB1ICDF            []uint8
	PredQ8             []uint8
	ECSel              []uint8
	ECICDF             []uint8
	ECRatesQ5          []uint8
	DeltaMinQ15        []int16
}

// plcState mirrors silk_PLC_struct.
type plcState struct {
	pitchLQ8        int32
	ltpCoefQ14      [ltpOrder]int16
	prevLPCQ12      [maxLPCOrder]int16
	lastFrameLost   int
	randSeed        int32
	randScaleQ14    int16
	concEnergy      int32
	concEnergyShift int
	prevLTPScaleQ14 int16
	prevGainQ16     [2]int32
	fsKHz           int
	nbSubfr         int
	subfrLength     int
}

// cngState mirrors silk_CNG_struct.
type cngState struct {
	cngExcBufQ14   [maxFrameLength]int32
	cngSmthNLSFQ15 [maxLPCOrder]int16
	cngSynthState  [maxLPCOrder]int32
	cngSmthGainQ16 int32
	randSeed       int32
	fsKHz          int
}

// resamplerState mirrors silk_resampler_state_struct. The C union sFIR is
// split into two arrays; each resampler mode only touches one of them.
type resamplerState struct {
	sIIR              [6]int32
	sFIR32            [36]int32
	sFIR16            [36]int16
	delayBuf          [96]int16
	resamplerFunction int
	batchSize         int
	invRatioQ16       int32
	firOrder          int
	firFracs          int
	fsInKHz           int
	fsOutKHz          int
	inputDelay        int
	coefs             []int16
}

// decoderState mirrors silk_decoder_state (one per internal channel).
type decoderState struct {
	prevGainQ16          int32
	excQ14               [maxFrameLength]int32
	sLPCQ14Buf           [maxLPCOrder]int32
	outBuf               [maxFrameLength + 2*maxSubFrameLength]int16
	lagPrev              int
	lastGainIndex        int8
	fsKHz                int
	fsAPIHz              int32
	nbSubfr              int
	frameLength          int
	subfrLength          int
	ltpMemLength         int
	lpcOrder             int
	prevNLSFQ15          [maxLPCOrder]int16
	firstFrameAfterReset int
	pitchLagLowBitsICDF  []uint8
	pitchContourICDF     []uint8

	nFramesDecoded   int
	nFramesPerPacket int

	ecPrevSignalType int
	ecPrevLagIndex   int16

	vadFlags  [maxFramesPerPacket]int
	lbrrFlag  int
	lbrrFlags [maxFramesPerPacket]int

	resampler resamplerState

	psNLSFCB *NLSFCB

	indices SideInfoIndices

	sCNG cngState

	lossCnt        int
	prevSignalType int

	sPLC plcState
}

// decoderControl mirrors silk_decoder_control.
type decoderControl struct {
	pitchL      [maxNbSubfr]int
	gainsQ16    [maxNbSubfr]int32
	predCoefQ12 [2][maxLPCOrder]int16
	ltpCoefQ14  [ltpOrder * maxNbSubfr]int16
	ltpScaleQ14 int
}

// stereoDecState mirrors stereo_dec_state.
type stereoDecState struct {
	predPrevQ13 [2]int16
	sMid        [2]int16
	sSide       [2]int16
}
