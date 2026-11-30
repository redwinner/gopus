// Encoder-side structures and constants, ported from silk/structs.h,
// silk/float/structs_FLP.h (silk_encoder_state_FLP) and silk/control.h
// (silk_EncControlStruct). Only the encoder part of structs.h is mirrored
// here; DRED, OSCE and LPCNet/Deep-PLC members are not compiled in this build
// and are therefore omitted.
//
// Every encoder struct mirrors the C field order so that the "clear the whole
// struct" idioms of the C code (silk_memset) map to Go zero values.

package silk

// Encoder-side constants from silk/define.h.
const (
	encoderNumChannels   = 2
	maxShapeLPCOrder     = 24
	maxFindPitchLPCOrder = 16
	silkMaxOrderLPC      = 24

	laPitchMs            = 2
	laPitchMax           = laPitchMs * maxFsKHz
	laShapeMs            = 5
	laShapeMax           = laShapeMs * maxFsKHz
	findPitchLPCWinMs    = 20 + (laPitchMs << 1)
	findPitchLPCWinMs2SF = 10 + (laPitchMs << 1)
	findPitchLPCWinMax   = findPitchLPCWinMs * maxFsKHz
	shapeLPCWinMax       = 15 * maxFsKHz
	maxDelDecStates      = 4

	minQGainDB = 2
	maxQGainDB = 88

	useHarmShaping = 1

	nbSpeechFramesBeforeDTX = 10
	maxConsecutiveDTX       = 20
	vadNoActivity           = 0

	// Voice activity detector (silk/define.h).
	vadNBands                  = 4
	vadInternalSubframesLog2   = 2
	vadInternalSubframes       = 1 << vadInternalSubframesLog2
	vadNoiseLevelSmoothCoefQ16 = 1024
	vadNoiseLevelsBias         = 50
	vadNegativeOffsetQ5        = 128
	vadSNRFactorQ16            = 45000
	vadSNRSmoothCoefQ18        = 4096

	// Transition filtering for mode switching (silk/define.h).
	transitionTimeMs   = 5120
	transitionNB       = 3
	transitionNA       = 2
	transitionIntNum   = 5
	transitionFrames   = transitionTimeMs / maxFrameLengthMs
	transitionIntSteps = transitionFrames / (transitionIntNum - 1)

	// Variable HP/LP filter tuning (silk/tuning_parameters.h).
	bitreservoirDecayTimeMs = 500
	variableHPMinCutoffHz   = 60
	variableHPMaxCutoffHz   = 100
	// SILK_FIX_CONST( VARIABLE_HP_MAX_DELTA_FREQ, 7 ), VARIABLE_HP_MAX_DELTA_FREQ = 0.4f.
	variableHPMaxDeltaFreqQ7 = 51
	// SILK_FIX_CONST( VARIABLE_HP_SMTH_COEF1, 16 ), VARIABLE_HP_SMTH_COEF1 = 0.1f.
	variableHPSmthCoef1Q16 = 6554

	// Pitch estimator (silk/pitch_est_defines.h). peMaxNbSubfr, peMinLagMs and
	// peMaxLagMs already exist in decode_pitch.go and are reused here.
	peMaxFsKHz         = 16
	peSubfrLengthMs    = 5
	peLtpMemLengthMs   = 4 * peSubfrLengthMs
	peMaxFrameLengthMs = peLtpMemLengthMs + peMaxNbSubfr*peSubfrLengthMs
	peMaxFrameLength   = peMaxFrameLengthMs * peMaxFsKHz
	peMaxLag           = peMaxLagMs * peMaxFsKHz
	peMinLag            = peMinLagMs * peMaxFsKHz
	peDSrchLength       = 24
	peNbStage3Lags      = 5
	peNbCbksStage2      = 3
	peNbCbksStage2Ext   = 11
	peNbCbksStage3Max   = 34
	peNbCbksStage3Mid   = 24
	peNbCbksStage3Min   = 16
	peNbCbksStage3_10Ms = 12
	peNbCbksStage2_10Ms = 3
	peScratchSize       = 22

	silkPEMinComplex = 0
	silkPEMidComplex = 1
	silkPEMaxComplex = 2
)

// Float tuning constants from silk/tuning_parameters.h and
// silk/pitch_est_defines.h. They are typed float32 to reproduce the C float
// literals exactly (no float64 rounding in constant expressions).
const (
	peShortlagBias              float32 = 0.2
	pePrevlagBias               float32 = 0.2
	peFlatcontourBias           float32 = 0.05
	findPitchWhiteNoiseFraction float32 = 1e-3
	findPitchBandwidthExpansion float32 = 0.99
	findLpcCondFac              float32 = 1e-5
	ltpCorrInvMax               float32 = 0.03
	maxSumLogGainDB             float32 = 250.0
	shapeWhiteNoiseFraction     float32 = 3e-5
	bandwidthExpansion          float32 = 0.94
	bgSNRDecrdB                 float32 = 2.0
	harmSNRIncrdB               float32 = 2.0
	energyVariationThreshQntOff float32 = 0.6
	hpNoiseCoef                 float32 = 0.25
	harmHPNoiseCoef             float32 = 0.35
	harmonicShaping             float32 = 0.3
	highRateOrLowQualityHarm    float32 = 0.2
	lowFreqShaping              float32 = 4.0
	lowQualityLowFreqShapingDecr float32 = 0.5
	subfrSmthCoef               float32 = 0.4
	lambdaOffset                float32 = 1.2
	lambdaSpeechAct             float32 = -0.2
	lambdaDelayedDecisions      float32 = -0.05
	lambdaInputQuality          float32 = -0.1
	lambdaCodingQuality         float32 = -0.2
	lambdaQuantOffset           float32 = 0.8
	speechActivityDTXThres      float32 = 0.05
	lbrrSpeechActivityThres     float32 = 0.3
	stereoRatioSmoothCoef       float32 = 0.01
	maxPredictionPowerGain      float32 = 1e4
	maxPredictionPowerGainAfterReset float32 = 1e2
	piFLP                       float32 = 3.1415926536
)

// nsqState mirrors silk_nsq_state (noise shaping quantization state).
type nsqState struct {
	xq            [2 * maxFrameLength]int16
	sLTPShpQ14    [2 * maxFrameLength]int32
	sLPCQ14       [maxSubFrameLength + maxLPCOrder]int32
	sAR2Q14       [maxShapeLPCOrder]int32
	sLFARShpQ14   int32
	sDiffShpQ14   int32
	lagPrev        int
	sLTPBufIdx     int
	sLTPShpBufIdx  int
	randSeed       int32
	prevGainQ16    int32
	rewhiteFlag    int
}

// vadState mirrors silk_VAD_state.
type vadState struct {
	anaState        [2]int32
	anaState1       [2]int32
	anaState2       [2]int32
	xnrgSubfr       [vadNBands]int32
	nrgRatioSmthQ8  [vadNBands]int32
	hpState         int16
	nl              [vadNBands]int32
	invNL           [vadNBands]int32
	noiseLevelBias  [vadNBands]int32
	counter         int32
}

// lpState mirrors silk_LP_state (variable cut-off low-pass filter state).
type lpState struct {
	inLPState          [2]int32
	transitionFrameNo  int32
	mode               int
	savedFsKHz         int32
}

// stereoEncState mirrors stereo_enc_state.
type stereoEncState struct {
	predPrevQ13   [2]int16
	sMid          [2]int16
	sSide         [2]int16
	midSideAmpQ0  [4]int32
	smthWidthQ14  int16
	widthPrevQ14  int16
	silentSideLen int16
	predIx        [maxFramesPerPacket][2][3]int8
	midOnlyFlags  [maxFramesPerPacket]int8
}

// encoderState mirrors silk_encoder_state (the "sCmn" part of the FLP state).
type encoderState struct {
	inHPState        [2]int32
	variableHPSmth1Q15 int32
	variableHPSmth2Q15 int32
	sLP              lpState
	sVAD             vadState
	sNSQ             nsqState
	prevNLSFqQ15     [maxLPCOrder]int16
	speechActivityQ8 int
	allowBandwidthSwitch int
	lbrrPrevLastGainIndex int8
	prevSignalType   int8
	prevLag          int
	pitchLPCWinLength int
	maxPitchLag      int
	apiFsHz          int32
	prevAPIFsHz      int32
	maxInternalFsHz  int
	minInternalFsHz  int
	desiredInternalFsHz int
	fsKHz            int
	nbSubfr          int
	frameLength      int
	subfrLength      int
	ltpMemLength     int
	laPitch          int
	laShape          int
	shapeWinLength   int
	targetRateBps    int32
	packetSizeMs     int
	packetLossPerc   int
	frameCounter     int32
	complexity       int
	nStatesDelayedDecision int
	useInterpolatedNLSFs   int
	shapingLPCOrder        int
	predictLPCOrder        int
	pitchEstimationComplexity int
	pitchEstimationLPCOrder   int
	pitchEstimationThresholdQ16 int32
	sumLogGainQ7      int32
	nlsfMSVQSurvivors int
	firstFrameAfterReset int
	controlledSinceLastPayload int
	warpingQ16       int
	useCBR           int
	prefillFlag      int
	pitchLagLowBitsICDF []uint8
	pitchContourICDF    []uint8
	psNLSFCB            *NLSFCB
	inputQualityBandsQ15 [vadNBands]int
	inputTiltQ15     int
	snrDBQ7          int
	vadFlags         [maxFramesPerPacket]int8
	lbrrFlag         int8
	lbrrFlags        [maxFramesPerPacket]int
	indices          SideInfoIndices
	pulses           [maxFrameLength]int8
	arch             int
	inputBuf         [maxFrameLength + 2]int16
	inputBufIx       int
	nFramesPerPacket int
	nFramesEncoded   int
	nChannelsAPI     int
	nChannelsInternal int
	channelNb        int
	framesSinceOnset int
	ecPrevSignalType int
	ecPrevLagIndex   int16
	resampler        resamplerState
	useDTX           int
	inDTX            int
	noSpeechCounter  int
	useInBandFEC     int
	lbrrEnabled      int
	lbrrGainIncreases int
	indicesLBRR      [maxFramesPerPacket]SideInfoIndices
	pulsesLBRR       [maxFramesPerPacket][maxFrameLength]int8
}

// shapeStateFLP mirrors silk_shape_state_FLP.
type shapeStateFLP struct {
	lastGainIndex    int8
	harmShapeGainSmth float32
	tiltSmth         float32
}

// encoderStateFLP mirrors silk_encoder_state_FLP (silk_encoder_state_Fxx in the
// float build).
type encoderStateFLP struct {
	sCmn   encoderState
	sShape shapeStateFLP
	// Buffer for find pitch and noise shape analysis.
	xBuf    [2*maxFrameLength + laShapeMax]float32
	ltpCorr float32
}

// encoderControlFLP mirrors silk_encoder_control_FLP.
type encoderControlFLP struct {
	gains  [maxNbSubfr]float32
	predCoef [2][maxLPCOrder]float32
	ltpCoef [ltpOrder * maxNbSubfr]float32
	ltpScale float32
	pitchL  [maxNbSubfr]int

	ar            [maxNbSubfr * maxShapeLPCOrder]float32
	lfMAShp       [maxNbSubfr]float32
	lfARShp       [maxNbSubfr]float32
	tilt          [maxNbSubfr]float32
	harmShapeGain [maxNbSubfr]float32
	lambda        float32
	inputQuality  float32
	codingQuality float32

	predGain     float32
	ltpRedCodGain float32
	resNrg       [maxNbSubfr]float32

	gainsUnqQ16      [maxNbSubfr]int32
	lastGainIndexPrev int8
}

// Encoder mirrors silk_encoder (the encoder super struct).
//
// This needs to be last in the C struct so that the second channel state can be
// skipped for mono; in Go the array is simply always present.
type Encoder struct {
	sStereo          stereoEncState
	nBitsUsedLBRR    int32
	nBitsExceeded    int32
	nChannelsAPI     int
	nChannelsInternal int
	nPrevChannelsInternal int
	timeSinceSwitchAllowedMs int
	allowBandwidthSwitch     int
	prevDecodeOnlyMiddle     int
	stateFxx         [encoderNumChannels]encoderStateFLP
}

// EncControl mirrors silk_EncControlStruct (silk/control.h). opus_int32 fields
// stay int32, opus_int fields stay int.
type EncControl struct {
	NChannelsAPI     int32
	NChannelsInternal int32
	APISampleRate    int32
	MaxInternalSampleRate int32
	MinInternalSampleRate int32
	DesiredInternalSampleRate int32
	PayloadSizeMs    int
	BitRate          int32
	PacketLossPercentage int
	Complexity       int
	UseInBandFEC     int
	UseDRED          int
	LBRRCoded        int
	UseDTX           int
	UseCBR           int
	MaxBits          int
	ToMono           int
	OpusCanSwitch    int
	ReducedDependency int
	InternalSampleRate int32
	AllowBandwidthSwitch int
	InWBmodeWithoutVariableLP int
	StereoWidthQ14   int
	SwitchReady      int
	SignalType       int
	Offset           int
}
