// Encoder initialisation and control, ported from silk/init_encoder.c,
// silk/control_codec.c (integer version - that is the file the float build
// compiles, there is no float/control_codec_FLP.c), silk/check_control_input.c,
// silk/control_SNR.c, silk/control_audio_bandwidth.c, silk/HP_variable_cutoff.c,
// silk/LP_variable_cutoff.c, silk/VAD.c, silk/ana_filt_bank_1.c,
// silk/sigm_Q15.c and silk/biquad_alt.c (stride1), plus silk_QueryEncoder from
// silk/enc_API.c.

package silk

// SILK encoder error codes (silk/errors.h).
const (
	ErrEncInputInvalidNoOfSamples        = -101
	ErrEncFsNotSupported                 = -102
	ErrEncPacketSizeNotSupported         = -103
	ErrEncPayloadBufTooShort             = -104
	ErrEncInvalidLossRate                = -105
	ErrEncInvalidComplexitySetting       = -106
	ErrEncInvalidInbandFECSetting        = -107
	ErrEncInvalidDTXSetting              = -108
	ErrEncInvalidCBRSetting              = -109
	ErrEncInternalError                  = -110
	ErrEncInvalidNumberOfChannelsError   = -111
)

// silkFixConst mirrors SILK_FIX_CONST:
// ((opus_int32)((C) * ((opus_int64)1 << (Q)) + 0.5)). All uses in the encoder
// pass positive constants, for which the Go int32 conversion truncates exactly
// like the C cast.
func silkFixConst(c float64, q uint) int32 {
	return int32(c*float64(int64(1)<<q) + 0.5)
}

// addPosSat32 mirrors silk_ADD_POS_SAT32.
func addPosSat32(a, b int32) int32 {
	if (uint32(a)+uint32(b))&0x80000000 != 0 {
		return int32Max
	}
	return a + b
}

// initEncoderFLP mirrors silk_init_encoder: clear the whole FLP encoder state
// and initialise the variable high-pass smoother and the VAD.
func initEncoderFLP(psEnc *encoderStateFLP, arch int) int {
	ret := 0

	// Clear the entire encoder state.
	*psEnc = encoderStateFLP{}

	psEnc.sCmn.arch = arch

	psEnc.sCmn.variableHPSmth1Q15 = lshift32(
		lin2log(silkFixConst(float64(variableHPMinCutoffHz), 16))-(16<<7), 8)
	psEnc.sCmn.variableHPSmth2Q15 = psEnc.sCmn.variableHPSmth1Q15

	// Used to deactivate LSF interpolation, pitch prediction.
	psEnc.sCmn.firstFrameAfterReset = 1

	// Initialize Silk VAD.
	ret += vadInit(&psEnc.sCmn.sVAD)

	return ret
}

// InitEncoder mirrors silk_InitEncoder: init or reset the whole encoder.
func InitEncoder(encState *Encoder, channels int, arch int, encStatus *EncControl) int {
	ret := NoError

	// Reset encoder. The C code skips the second encoder state for mono; in Go
	// the whole struct is cleared, which is equivalent because the second state
	// is never read while the encoder runs in mono.
	*encState = Encoder{}
	for n := 0; n < channels; n++ {
		if r := initEncoderFLP(&encState.stateFxx[n], arch); r != 0 {
			ret += r
		}
	}

	encState.nChannelsAPI = 1
	encState.nChannelsInternal = 1

	// Read control structure.
	ret += queryEncoder(encState, encStatus)

	return ret
}

// queryEncoder mirrors silk_QueryEncoder.
func queryEncoder(psEnc *Encoder, encStatus *EncControl) int {
	stateFxx := &psEnc.stateFxx

	encStatus.NChannelsAPI = int32(psEnc.nChannelsAPI)
	encStatus.NChannelsInternal = int32(psEnc.nChannelsInternal)
	encStatus.APISampleRate = stateFxx[0].sCmn.apiFsHz
	encStatus.MaxInternalSampleRate = int32(stateFxx[0].sCmn.maxInternalFsHz)
	encStatus.MinInternalSampleRate = int32(stateFxx[0].sCmn.minInternalFsHz)
	encStatus.DesiredInternalSampleRate = int32(stateFxx[0].sCmn.desiredInternalFsHz)
	encStatus.PayloadSizeMs = stateFxx[0].sCmn.packetSizeMs
	encStatus.BitRate = stateFxx[0].sCmn.targetRateBps
	encStatus.PacketLossPercentage = stateFxx[0].sCmn.packetLossPerc
	encStatus.Complexity = stateFxx[0].sCmn.complexity
	encStatus.UseInBandFEC = stateFxx[0].sCmn.useInBandFEC
	encStatus.UseDTX = stateFxx[0].sCmn.useDTX
	encStatus.UseCBR = stateFxx[0].sCmn.useCBR
	encStatus.InternalSampleRate = smulbb(int32(stateFxx[0].sCmn.fsKHz), 1000)
	encStatus.AllowBandwidthSwitch = stateFxx[0].sCmn.allowBandwidthSwitch
	if stateFxx[0].sCmn.fsKHz == 16 && stateFxx[0].sCmn.sLP.mode == 0 {
		encStatus.InWBmodeWithoutVariableLP = 1
	} else {
		encStatus.InWBmodeWithoutVariableLP = 0
	}

	return NoError
}

// controlEncoder mirrors silk_control_encoder (silk/control_codec.c).
func controlEncoder(psEnc *encoderStateFLP, encControl *EncControl, allowBwSwitch, channelNb, forceFsKHz int) int {
	var ret int

	psEnc.sCmn.useDTX = encControl.UseDTX
	psEnc.sCmn.useCBR = encControl.UseCBR
	psEnc.sCmn.apiFsHz = encControl.APISampleRate
	psEnc.sCmn.maxInternalFsHz = int(encControl.MaxInternalSampleRate)
	psEnc.sCmn.minInternalFsHz = int(encControl.MinInternalSampleRate)
	psEnc.sCmn.desiredInternalFsHz = int(encControl.DesiredInternalSampleRate)
	psEnc.sCmn.useInBandFEC = encControl.UseInBandFEC
	psEnc.sCmn.nChannelsAPI = int(encControl.NChannelsAPI)
	psEnc.sCmn.nChannelsInternal = int(encControl.NChannelsInternal)
	psEnc.sCmn.allowBandwidthSwitch = allowBwSwitch
	psEnc.sCmn.channelNb = channelNb

	if psEnc.sCmn.controlledSinceLastPayload != 0 && psEnc.sCmn.prefillFlag == 0 {
		if psEnc.sCmn.apiFsHz != psEnc.sCmn.prevAPIFsHz && psEnc.sCmn.fsKHz > 0 {
			// Change in API sampling rate in the middle of encoding a packet.
			ret += setupResamplers(psEnc, psEnc.sCmn.fsKHz)
		}
		return ret
	}

	// Beyond this point we know that there are no previously coded frames in the
	// payload buffer.

	// Determine internal sampling rate.
	fsKHz := controlAudioBandwidth(&psEnc.sCmn, encControl)
	if forceFsKHz != 0 {
		fsKHz = forceFsKHz
	}
	// Prepare resampler and buffered data.
	ret += setupResamplers(psEnc, fsKHz)

	// Set internal sampling frequency.
	ret += setupFs(psEnc, fsKHz, encControl.PayloadSizeMs)

	// Set encoding complexity.
	ret += setupComplexity(&psEnc.sCmn, encControl.Complexity)

	// Set packet loss rate measured by farend.
	psEnc.sCmn.packetLossPerc = encControl.PacketLossPercentage

	// Set LBRR usage.
	ret += setupLBRR(&psEnc.sCmn, encControl)

	psEnc.sCmn.controlledSinceLastPayload = 1

	return ret
}

// setupResamplers mirrors silk_setup_resamplers (float build: the buffered
// signal lives in psEnc.x_buf and is temporarily converted to int16).
func setupResamplers(psEnc *encoderStateFLP, fsKHz int) int {
	ret := NoError

	if psEnc.sCmn.fsKHz != fsKHz || psEnc.sCmn.prevAPIFsHz != psEnc.sCmn.apiFsHz {
		if psEnc.sCmn.fsKHz == 0 {
			// Initialize the resampler for enc_API.c preparing resampling from
			// API_fs_Hz to fs_kHz.
			ret += resamplerInit(&psEnc.sCmn.resampler, psEnc.sCmn.apiFsHz, int32(fsKHz)*1000, 1)
		} else {
			bufLengthMs := int(lshift32(int32(psEnc.sCmn.nbSubfr*5), 1)) + laShapeMs
			oldBufSamples := bufLengthMs * psEnc.sCmn.fsKHz
			newBufSamples := bufLengthMs * fsKHz

			xBufFIX := make([]int16, maxInt(oldBufSamples, newBufSamples))
			float2shortArray(xBufFIX, psEnc.xBuf[:], oldBufSamples)

			// Initialize resampler for temporary resampling of x_buf data to
			// API_fs_Hz.
			var tempResamplerState resamplerState
			ret += resamplerInit(&tempResamplerState, smulbb(int32(psEnc.sCmn.fsKHz), 1000), psEnc.sCmn.apiFsHz, 0)

			// Calculate number of samples to temporarily upsample.
			apiBufSamples := int32(bufLengthMs) * (psEnc.sCmn.apiFsHz / 1000)

			xBufAPIFsHz := make([]int16, apiBufSamples)
			ret += resampler(&tempResamplerState, xBufAPIFsHz, xBufFIX[:oldBufSamples], int32(oldBufSamples))

			// Initialize the resampler for enc_API.c preparing resampling from
			// API_fs_Hz to fs_kHz.
			ret += resamplerInit(&psEnc.sCmn.resampler, psEnc.sCmn.apiFsHz, smulbb(int32(fsKHz), 1000), 1)

			// Correct resampler state by resampling buffered data from API_fs_Hz
			// to fs_kHz.
			ret += resampler(&psEnc.sCmn.resampler, xBufFIX[:newBufSamples], xBufAPIFsHz, apiBufSamples)

			short2floatArray(psEnc.xBuf[:], xBufFIX, newBufSamples)
		}
	}

	psEnc.sCmn.prevAPIFsHz = psEnc.sCmn.apiFsHz

	return ret
}

// setupFs mirrors silk_setup_fs (the set_fs part of silk/control_codec.c).
func setupFs(psEnc *encoderStateFLP, fsKHz int, packetSizeMs int) int {
	ret := NoError

	// Set packet size.
	if packetSizeMs != psEnc.sCmn.packetSizeMs {
		if packetSizeMs != 10 && packetSizeMs != 20 && packetSizeMs != 40 && packetSizeMs != 60 {
			ret = ErrEncPacketSizeNotSupported
		}
		if packetSizeMs <= 10 {
			psEnc.sCmn.nFramesPerPacket = 1
			if packetSizeMs == 10 {
				psEnc.sCmn.nbSubfr = 2
			} else {
				psEnc.sCmn.nbSubfr = 1
			}
			psEnc.sCmn.frameLength = int(smulbb(int32(packetSizeMs), int32(fsKHz)))
			psEnc.sCmn.pitchLPCWinLength = int(smulbb(findPitchLPCWinMs2SF, int32(fsKHz)))
			if psEnc.sCmn.fsKHz == 8 {
				psEnc.sCmn.pitchContourICDF = pitchContour10MsNBICDF[:]
			} else {
				psEnc.sCmn.pitchContourICDF = pitchContour10MsICDF[:]
			}
		} else {
			psEnc.sCmn.nFramesPerPacket = packetSizeMs / maxFrameLengthMs
			psEnc.sCmn.nbSubfr = maxNbSubfr
			psEnc.sCmn.frameLength = int(smulbb(20, int32(fsKHz)))
			psEnc.sCmn.pitchLPCWinLength = int(smulbb(findPitchLPCWinMs, int32(fsKHz)))
			if psEnc.sCmn.fsKHz == 8 {
				psEnc.sCmn.pitchContourICDF = pitchContourNBICDF[:]
			} else {
				psEnc.sCmn.pitchContourICDF = pitchContourICDF[:]
			}
		}
		psEnc.sCmn.packetSizeMs = packetSizeMs
		// trigger new SNR computation
		psEnc.sCmn.targetRateBps = 0
	}

	// Set internal sampling frequency.
	if fsKHz != 8 && fsKHz != 12 && fsKHz != 16 {
		panic("silk: setupFs: unsupported internal sampling rate")
	}
	if fsKHz != psEnc.sCmn.fsKHz {
		// Reset part of the state.
		psEnc.sShape = shapeStateFLP{}
		psEnc.sCmn.sNSQ = nsqState{}
		psEnc.sCmn.prevNLSFqQ15 = [maxLPCOrder]int16{}
		psEnc.sCmn.sLP.inLPState = [2]int32{}
		psEnc.sCmn.inputBufIx = 0
		psEnc.sCmn.nFramesEncoded = 0
		// trigger new SNR computation
		psEnc.sCmn.targetRateBps = 0

		// Initialize non-zero parameters.
		psEnc.sCmn.prevLag = 100
		psEnc.sCmn.firstFrameAfterReset = 1
		psEnc.sShape.lastGainIndex = 10
		psEnc.sCmn.sNSQ.lagPrev = 100
		psEnc.sCmn.sNSQ.prevGainQ16 = 65536
		psEnc.sCmn.prevSignalType = typeNoVoiceActivity

		psEnc.sCmn.fsKHz = fsKHz
		if psEnc.sCmn.fsKHz == 8 {
			if psEnc.sCmn.nbSubfr == maxNbSubfr {
				psEnc.sCmn.pitchContourICDF = pitchContourNBICDF[:]
			} else {
				psEnc.sCmn.pitchContourICDF = pitchContour10MsNBICDF[:]
			}
		} else {
			if psEnc.sCmn.nbSubfr == maxNbSubfr {
				psEnc.sCmn.pitchContourICDF = pitchContourICDF[:]
			} else {
				psEnc.sCmn.pitchContourICDF = pitchContour10MsICDF[:]
			}
		}
		if psEnc.sCmn.fsKHz == 8 || psEnc.sCmn.fsKHz == 12 {
			psEnc.sCmn.predictLPCOrder = minLPCOrder
			psEnc.sCmn.psNLSFCB = &nlsfCBNBMB
		} else {
			psEnc.sCmn.predictLPCOrder = maxLPCOrder
			psEnc.sCmn.psNLSFCB = &nlsfCBWB
		}
		psEnc.sCmn.subfrLength = subFrameLengthMs * fsKHz
		psEnc.sCmn.frameLength = int(smulbb(int32(psEnc.sCmn.subfrLength), int32(psEnc.sCmn.nbSubfr)))
		psEnc.sCmn.ltpMemLength = int(smulbb(ltpMemLengthMs, int32(fsKHz)))
		psEnc.sCmn.laPitch = int(smulbb(laPitchMs, int32(fsKHz)))
		psEnc.sCmn.maxPitchLag = int(smulbb(18, int32(fsKHz)))
		if psEnc.sCmn.nbSubfr == maxNbSubfr {
			psEnc.sCmn.pitchLPCWinLength = int(smulbb(findPitchLPCWinMs, int32(fsKHz)))
		} else {
			psEnc.sCmn.pitchLPCWinLength = int(smulbb(findPitchLPCWinMs2SF, int32(fsKHz)))
		}
		switch {
		case psEnc.sCmn.fsKHz == 16:
			psEnc.sCmn.pitchLagLowBitsICDF = uniform8ICDF[:]
		case psEnc.sCmn.fsKHz == 12:
			psEnc.sCmn.pitchLagLowBitsICDF = uniform6ICDF[:]
		default:
			psEnc.sCmn.pitchLagLowBitsICDF = uniform4ICDF[:]
		}
	}

	// Check that settings are valid.
	if psEnc.sCmn.subfrLength*psEnc.sCmn.nbSubfr != psEnc.sCmn.frameLength {
		panic("silk: setupFs: inconsistent frame length")
	}

	return ret
}

// setupComplexity mirrors silk_setup_complexity.
func setupComplexity(psEncC *encoderState, complexity int) int {
	ret := 0

	if complexity < 0 || complexity > 10 {
		panic("silk: setupComplexity: invalid complexity")
	}
	switch {
	case complexity < 1:
		psEncC.pitchEstimationComplexity = silkPEMinComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.8, 16)
		psEncC.pitchEstimationLPCOrder = 6
		psEncC.shapingLPCOrder = 12
		psEncC.laShape = 3 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = 1
		psEncC.useInterpolatedNLSFs = 0
		psEncC.nlsfMSVQSurvivors = 2
		psEncC.warpingQ16 = 0
	case complexity < 2:
		psEncC.pitchEstimationComplexity = silkPEMidComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.76, 16)
		psEncC.pitchEstimationLPCOrder = 8
		psEncC.shapingLPCOrder = 14
		psEncC.laShape = 5 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = 1
		psEncC.useInterpolatedNLSFs = 0
		psEncC.nlsfMSVQSurvivors = 3
		psEncC.warpingQ16 = 0
	case complexity < 3:
		psEncC.pitchEstimationComplexity = silkPEMinComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.8, 16)
		psEncC.pitchEstimationLPCOrder = 6
		psEncC.shapingLPCOrder = 12
		psEncC.laShape = 3 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = 2
		psEncC.useInterpolatedNLSFs = 0
		psEncC.nlsfMSVQSurvivors = 2
		psEncC.warpingQ16 = 0
	case complexity < 4:
		psEncC.pitchEstimationComplexity = silkPEMidComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.76, 16)
		psEncC.pitchEstimationLPCOrder = 8
		psEncC.shapingLPCOrder = 14
		psEncC.laShape = 5 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = 2
		psEncC.useInterpolatedNLSFs = 0
		psEncC.nlsfMSVQSurvivors = 4
		psEncC.warpingQ16 = 0
	case complexity < 6:
		psEncC.pitchEstimationComplexity = silkPEMidComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.74, 16)
		psEncC.pitchEstimationLPCOrder = 10
		psEncC.shapingLPCOrder = 16
		psEncC.laShape = 5 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = 2
		psEncC.useInterpolatedNLSFs = 1
		psEncC.nlsfMSVQSurvivors = 6
		psEncC.warpingQ16 = psEncC.fsKHz * int(silkFixConst(0.015, 16))
	case complexity < 8:
		psEncC.pitchEstimationComplexity = silkPEMidComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.72, 16)
		psEncC.pitchEstimationLPCOrder = 12
		psEncC.shapingLPCOrder = 20
		psEncC.laShape = 5 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = 3
		psEncC.useInterpolatedNLSFs = 1
		psEncC.nlsfMSVQSurvivors = 8
		psEncC.warpingQ16 = psEncC.fsKHz * int(silkFixConst(0.015, 16))
	default:
		psEncC.pitchEstimationComplexity = silkPEMaxComplex
		psEncC.pitchEstimationThresholdQ16 = silkFixConst(0.7, 16)
		psEncC.pitchEstimationLPCOrder = 16
		psEncC.shapingLPCOrder = 24
		psEncC.laShape = 5 * psEncC.fsKHz
		psEncC.nStatesDelayedDecision = maxDelDecStates
		psEncC.useInterpolatedNLSFs = 1
		psEncC.nlsfMSVQSurvivors = 16
		psEncC.warpingQ16 = psEncC.fsKHz * int(silkFixConst(0.015, 16))
	}

	// Do not allow higher pitch estimation LPC order than predict LPC order.
	psEncC.pitchEstimationLPCOrder = minInt(psEncC.pitchEstimationLPCOrder, psEncC.predictLPCOrder)
	psEncC.shapeWinLength = subFrameLengthMs*psEncC.fsKHz + 2*psEncC.laShape
	psEncC.complexity = complexity

	if psEncC.pitchEstimationLPCOrder > maxFindPitchLPCOrder ||
		psEncC.shapingLPCOrder > maxShapeLPCOrder ||
		psEncC.nStatesDelayedDecision > maxDelDecStates ||
		psEncC.warpingQ16 > 32767 ||
		psEncC.laShape > laShapeMax ||
		psEncC.shapeWinLength > shapeLPCWinMax {
		panic("silk: setupComplexity: out-of-range parameters")
	}

	return ret
}

// setupLBRR mirrors silk_setup_LBRR.
func setupLBRR(psEncC *encoderState, encControl *EncControl) int {
	lbrrInPreviousPacket := psEncC.lbrrEnabled
	psEncC.lbrrEnabled = encControl.LBRRCoded
	if psEncC.lbrrEnabled != 0 {
		// Set gain increase for coding LBRR excitation.
		if lbrrInPreviousPacket == 0 {
			// Previous packet did not have LBRR, and was therefore coded at a
			// higher bitrate.
			psEncC.lbrrGainIncreases = 7
		} else {
			psEncC.lbrrGainIncreases = maxInt(
				7-int(smulwb(int32(psEncC.packetLossPerc), silkFixConst(0.2, 16))), 3)
		}
	}

	return NoError
}

// checkControlInput mirrors check_control_input (silk/check_control_input.c).
func checkControlInput(encControl *EncControl) int {
	sr := encControl.APISampleRate
	if (sr != 8000 && sr != 12000 && sr != 16000 && sr != 24000 &&
		sr != 32000 && sr != 44100 && sr != 48000) ||
		(encControl.DesiredInternalSampleRate != 8000 &&
			encControl.DesiredInternalSampleRate != 12000 &&
			encControl.DesiredInternalSampleRate != 16000) ||
		(encControl.MaxInternalSampleRate != 8000 &&
			encControl.MaxInternalSampleRate != 12000 &&
			encControl.MaxInternalSampleRate != 16000) ||
		(encControl.MinInternalSampleRate != 8000 &&
			encControl.MinInternalSampleRate != 12000 &&
			encControl.MinInternalSampleRate != 16000) ||
		encControl.MinInternalSampleRate > encControl.DesiredInternalSampleRate ||
		encControl.MaxInternalSampleRate < encControl.DesiredInternalSampleRate ||
		encControl.MinInternalSampleRate > encControl.MaxInternalSampleRate {
		return ErrEncFsNotSupported
	}
	if encControl.PayloadSizeMs != 10 &&
		encControl.PayloadSizeMs != 20 &&
		encControl.PayloadSizeMs != 40 &&
		encControl.PayloadSizeMs != 60 {
		return ErrEncPacketSizeNotSupported
	}
	if encControl.PacketLossPercentage < 0 || encControl.PacketLossPercentage > 100 {
		return ErrEncInvalidLossRate
	}
	if encControl.UseDTX < 0 || encControl.UseDTX > 1 {
		return ErrEncInvalidDTXSetting
	}
	if encControl.UseCBR < 0 || encControl.UseCBR > 1 {
		return ErrEncInvalidCBRSetting
	}
	if encControl.UseInBandFEC < 0 || encControl.UseInBandFEC > 1 {
		return ErrEncInvalidInbandFECSetting
	}
	if encControl.NChannelsAPI < 1 || encControl.NChannelsAPI > encoderNumChannels {
		return ErrEncInvalidNumberOfChannelsError
	}
	if encControl.NChannelsInternal < 1 || encControl.NChannelsInternal > encoderNumChannels {
		return ErrEncInvalidNumberOfChannelsError
	}
	if encControl.NChannelsInternal > encControl.NChannelsAPI {
		return ErrEncInvalidNumberOfChannelsError
	}
	if encControl.Complexity < 0 || encControl.Complexity > 10 {
		return ErrEncInvalidComplexitySetting
	}

	return NoError
}

// controlSNR mirrors silk_control_SNR (silk/control_SNR.c).
func controlSNR(psEncC *encoderState, targetRateBps int32) int {
	psEncC.targetRateBps = targetRateBps
	if psEncC.nbSubfr == 2 {
		targetRateBps -= int32(2000 + psEncC.fsKHz/16)
	}

	var snrTable []uint8
	var bound int
	if psEncC.fsKHz == 8 {
		snrTable = targetRateNB21[:]
	} else if psEncC.fsKHz == 12 {
		snrTable = targetRateMB21[:]
	} else {
		snrTable = targetRateWB21[:]
	}
	bound = len(snrTable)

	id := int(targetRateBps+200) / 400
	id = minInt(id-10, bound-1)
	if id <= 0 {
		psEncC.snrDBQ7 = 0
	} else {
		psEncC.snrDBQ7 = int(snrTable[id]) * 21
	}
	return NoError
}

// controlAudioBandwidth mirrors silk_control_audio_bandwidth.
func controlAudioBandwidth(psEncC *encoderState, encControl *EncControl) int {
	origKHz := psEncC.fsKHz
	// Handle a bandwidth-switching reset where we need to be aware what the last
	// sampling rate was.
	if origKHz == 0 {
		origKHz = int(psEncC.sLP.savedFsKHz)
	}
	fsKHz := origKHz
	fsHz := smulbb(int32(fsKHz), 1000)
	if fsHz == 0 {
		// Encoder has just been initialized.
		fsHz = min32(int32(psEncC.desiredInternalFsHz), psEncC.apiFsHz)
		fsKHz = int(fsHz / 1000)
	} else if fsHz > psEncC.apiFsHz || fsHz > int32(psEncC.maxInternalFsHz) || fsHz < int32(psEncC.minInternalFsHz) {
		// Make sure internal rate is not higher than external rate or maximum
		// allowed, or lower than minimum allowed.
		fsHz = psEncC.apiFsHz
		fsHz = min32(fsHz, int32(psEncC.maxInternalFsHz))
		fsHz = max32(fsHz, int32(psEncC.minInternalFsHz))
		fsKHz = int(fsHz / 1000)
	} else {
		// State machine for the internal sampling rate switching.
		if psEncC.sLP.transitionFrameNo >= transitionFrames {
			// Stop transition phase.
			psEncC.sLP.mode = 0
		}
		if psEncC.allowBandwidthSwitch != 0 || encControl.OpusCanSwitch != 0 {
			if smulbb(int32(origKHz), 1000) > int32(psEncC.desiredInternalFsHz) {
				// Check if we should switch down.
				if psEncC.sLP.mode == 0 {
					// New transition.
					psEncC.sLP.transitionFrameNo = transitionFrames
					// Reset transition filter state.
					psEncC.sLP.inLPState = [2]int32{}
				}
				if encControl.OpusCanSwitch != 0 {
					// Stop transition phase.
					psEncC.sLP.mode = 0
					// Switch to a lower sample frequency.
					if origKHz == 16 {
						fsKHz = 12
					} else {
						fsKHz = 8
					}
				} else {
					if psEncC.sLP.transitionFrameNo <= 0 {
						encControl.SwitchReady = 1
						// Make room for redundancy.
						encControl.MaxBits -= encControl.MaxBits * 5 / (encControl.PayloadSizeMs + 5)
					} else {
						// Direction: down (at double speed).
						psEncC.sLP.mode = -2
					}
				}
			} else if smulbb(int32(origKHz), 1000) < int32(psEncC.desiredInternalFsHz) {
				// Check if we should switch up.
				if encControl.OpusCanSwitch != 0 {
					// Switch to a higher sample frequency.
					if origKHz == 8 {
						fsKHz = 12
					} else {
						fsKHz = 16
					}
					// New transition.
					psEncC.sLP.transitionFrameNo = 0
					// Reset transition filter state.
					psEncC.sLP.inLPState = [2]int32{}
					// Direction: up.
					psEncC.sLP.mode = 1
				} else {
					if psEncC.sLP.mode == 0 {
						encControl.SwitchReady = 1
						// Make room for redundancy.
						encControl.MaxBits -= encControl.MaxBits * 5 / (encControl.PayloadSizeMs + 5)
					} else {
						// Direction: up.
						psEncC.sLP.mode = 1
					}
				}
			} else {
				if psEncC.sLP.mode < 0 {
					psEncC.sLP.mode = 1
				}
			}
		}
	}

	return fsKHz
}

// hpVariableCutoff mirrors silk_HP_variable_cutoff: high-pass filter with cutoff
// frequency adaptation based on pitch lag statistics. Only the first channel
// state is used, as in C.
func hpVariableCutoff(stateFxx []encoderStateFLP) {
	psEncC1 := &stateFxx[0].sCmn

	// Adaptive cutoff frequency: estimate low end of pitch frequency range.
	if psEncC1.prevSignalType == typeVoiced {
		// Difference, in log domain.
		pitchFreqHzQ16 := lshift32(smulbb(int32(psEncC1.fsKHz), 1000), 16) / int32(psEncC1.prevLag)
		pitchFreqLogQ7 := lin2log(pitchFreqHzQ16) - (16 << 7)

		// Adjustment based on quality.
		qualityQ15 := int32(psEncC1.inputQualityBandsQ15[0])
		pitchFreqLogQ7 = smlawb(pitchFreqLogQ7,
			smulwb(lshift32(-qualityQ15, 2), qualityQ15),
			pitchFreqLogQ7-(lin2log(silkFixConst(float64(variableHPMinCutoffHz), 16))-(16<<7)))

		// delta_freq = pitch_freq_log - psEnc->variable_HP_smth1
		deltaFreqQ7 := pitchFreqLogQ7 - (psEncC1.variableHPSmth1Q15 >> 8)
		if deltaFreqQ7 < 0 {
			// Less smoothing for decreasing pitch frequency, to track something
			// close to the minimum.
			deltaFreqQ7 = deltaFreqQ7 * 3
		}

		// Limit delta, to reduce impact of outliers in pitch estimation.
		deltaFreqQ7 = limit32(deltaFreqQ7, -variableHPMaxDeltaFreqQ7, variableHPMaxDeltaFreqQ7)

		// Update smoother.
		psEncC1.variableHPSmth1Q15 = smlawb(psEncC1.variableHPSmth1Q15,
			smulbb(int32(psEncC1.speechActivityQ8), deltaFreqQ7), variableHPSmthCoef1Q16)

		// Limit frequency range.
		psEncC1.variableHPSmth1Q15 = limit32(psEncC1.variableHPSmth1Q15,
			lshift32(lin2log(variableHPMinCutoffHz), 8),
			lshift32(lin2log(variableHPMaxCutoffHz), 8))
	}
}

// lpInterpolateFilterTaps mirrors silk_LP_interpolate_filter_taps.
func lpInterpolateFilterTaps(bQ28 []int32, aQ28 []int32, ind int, facQ16 int32) {
	if ind < transitionIntNum-1 {
		if facQ16 > 0 {
			if facQ16 < 32768 { // fac_Q16 is in range of a 16-bit int
				// Piece-wise linear interpolation of B and A.
				for nb := 0; nb < transitionNB; nb++ {
					bQ28[nb] = smlawb(transitionLPBQ28[ind][nb],
						transitionLPBQ28[ind+1][nb]-transitionLPBQ28[ind][nb], facQ16)
				}
				for na := 0; na < transitionNA; na++ {
					aQ28[na] = smlawb(transitionLPAQ28[ind][na],
						transitionLPAQ28[ind+1][na]-transitionLPAQ28[ind][na], facQ16)
				}
			} else { // ( fac_Q16 - ( 1 << 16 ) ) is in range of a 16-bit int
				for nb := 0; nb < transitionNB; nb++ {
					bQ28[nb] = smlawb(transitionLPBQ28[ind+1][nb],
						transitionLPBQ28[ind+1][nb]-transitionLPBQ28[ind][nb], facQ16-(1<<16))
				}
				for na := 0; na < transitionNA; na++ {
					aQ28[na] = smlawb(transitionLPAQ28[ind+1][na],
						transitionLPAQ28[ind+1][na]-transitionLPAQ28[ind][na], facQ16-(1<<16))
				}
			}
		} else {
			copy(bQ28[:transitionNB], transitionLPBQ28[ind][:])
			copy(aQ28[:transitionNA], transitionLPAQ28[ind][:])
		}
	} else {
		copy(bQ28[:transitionNB], transitionLPBQ28[transitionIntNum-1][:])
		copy(aQ28[:transitionNA], transitionLPAQ28[transitionIntNum-1][:])
	}
}

// lpVariableCutoff mirrors silk_LP_variable_cutoff: low-pass filter with
// variable cutoff frequency based on piece-wise linear interpolation between
// elliptic filters.
func lpVariableCutoff(psLP *lpState, frame []int16, frameLength int) {
	var bQ28 [transitionNB]int32
	var aQ28 [transitionNA]int32
	var facQ16 int32

	if psLP.transitionFrameNo < 0 || psLP.transitionFrameNo > transitionFrames {
		panic("silk: lpVariableCutoff: invalid transition frame number")
	}

	// Run filter if needed.
	if psLP.mode != 0 {
		// Calculate index and interpolation factor for interpolation.
		if transitionIntSteps == 64 {
			facQ16 = lshift32(transitionFrames-psLP.transitionFrameNo, 16-6)
		} else {
			facQ16 = lshift32(transitionFrames-psLP.transitionFrameNo, 16) / transitionFrames
		}
		ind := int(facQ16 >> 16)
		facQ16 -= lshift32(int32(ind), 16)

		if ind < 0 || ind >= transitionIntNum {
			panic("silk: lpVariableCutoff: filter index out of range")
		}

		// Interpolate filter coefficients.
		lpInterpolateFilterTaps(bQ28[:], aQ28[:], ind, facQ16)

		// Update transition frame number for next frame.
		psLP.transitionFrameNo = limit32(psLP.transitionFrameNo+int32(psLP.mode), 0, transitionFrames)

		// ARMA low-pass filtering.
		biquadAltStride1(frame[:frameLength], bQ28[:], aQ28[:], psLP.inLPState[:])
	}
}

// biquadAltStride1 mirrors silk_biquad_alt_stride1: second order ARMA filter,
// alternative implementation (DIRECT FORM II TRANSPOSED).
func biquadAltStride1(in []int16, bQ28 []int32, aQ28 []int32, s []int32) {
	// Negate A_Q28 values and split in two parts.
	a0LQ28 := (-aQ28[0]) & 0x00003FFF // lower part
	a0UQ28 := -aQ28[0] >> 14          // upper part
	a1LQ28 := (-aQ28[1]) & 0x00003FFF // lower part
	a1UQ28 := -aQ28[1] >> 14          // upper part

	for k := 0; k < len(in); k++ {
		// S[0], S[1]: Q12
		inval := int32(in[k])
		out32Q14 := lshift32(smlawb(s[0], bQ28[0], inval), 2)

		s[0] = s[1] + rshiftRound(smulwb(out32Q14, a0LQ28), 14)
		s[0] = smlawb(s[0], out32Q14, a0UQ28)
		s[0] = smlawb(s[0], bQ28[1], inval)

		s[1] = rshiftRound(smulwb(out32Q14, a1LQ28), 14)
		s[1] = smlawb(s[1], out32Q14, a1UQ28)
		s[1] = smlawb(s[1], bQ28[2], inval)

		// Scale back to Q0 and saturate.
		in[k] = int16(sat16((out32Q14 + (1 << 14) - 1) >> 14))
	}
}

// anaFiltBank1 mirrors silk_ana_filt_bank_1: split signal into two decimated
// bands using first-order allpass filters.
func anaFiltBank1(in []int16, s []int32, outL []int16, outH []int16, n int) {
	// Coefficients for 2-band filter bank based on first-order allpass filters.
	const (
		aFb1_20 = int32(5394 << 1)
		aFb1_21 = int32(-24290) // (opus_int16)(20623 << 1)
	)

	n2 := n >> 1
	// Internal variables and state are in Q10 format.
	for k := 0; k < n2; k++ {
		// Convert to Q10
		in32 := lshift32(int32(in[2*k]), 10)

		// All-pass section for even input sample
		y := in32 - s[0]
		x := smlawb(y, y, aFb1_21)
		out1 := s[0] + x
		s[0] = in32 + x

		// Convert to Q10
		in32 = lshift32(int32(in[2*k+1]), 10)

		// All-pass section for odd input sample, and add to output of previous
		// section.
		y = in32 - s[1]
		x = smulwb(y, aFb1_20)
		out2 := s[1] + x
		s[1] = in32 + x

		// Add/subtract, convert back to int16 and store to output.
		outL[k] = int16(sat16(rshiftRound(out2+out1, 11)))
		outH[k] = int16(sat16(rshiftRound(out2-out1, 11)))
	}
}

// sigmQ15 mirrors silk_sigm_Q15: approximate sigmoid function.
func sigmQ15(inQ5 int) int {
	if inQ5 < 0 {
		// Negative input
		inQ5 = -inQ5
		if inQ5 >= 6*32 {
			return 0 // Clip
		}
		// Linear interpolation of look up table
		ind := inQ5 >> 5
		return int(sigmLUTNegQ15[ind] - smulbb(sigmLUTSlopeQ10[ind], int32(inQ5&0x1F)))
	}
	// Positive input
	if inQ5 >= 6*32 {
		return 32767 // clip
	}
	// Linear interpolation of look up table
	ind := inQ5 >> 5
	return int(sigmLUTPosQ15[ind] + smulbb(sigmLUTSlopeQ10[ind], int32(inQ5&0x1F)))
}

// vadInit mirrors silk_VAD_Init.
func vadInit(psSilkVAD *vadState) int {
	// Reset state memory.
	*psSilkVAD = vadState{}

	// Init noise levels: initialize array with approx pink noise levels (psd
	// proportional to inverse of frequency).
	for b := 0; b < vadNBands; b++ {
		psSilkVAD.noiseLevelBias[b] = max32(int32(vadNoiseLevelsBias)/int32(b+1), 1)
	}

	// Initialize state.
	for b := 0; b < vadNBands; b++ {
		psSilkVAD.nl[b] = 100 * psSilkVAD.noiseLevelBias[b]
		psSilkVAD.invNL[b] = int32Max / psSilkVAD.nl[b]
	}
	psSilkVAD.counter = 15

	// Init smoothed energy-to-noise ratio.
	for b := 0; b < vadNBands; b++ {
		// 100 * 256 --> 20 dB SNR
		psSilkVAD.nrgRatioSmthQ8[b] = 100 * 256
	}

	return 0
}

// vadGetNoiseLevels mirrors silk_VAD_GetNoiseLevels.
func vadGetNoiseLevels(pX []int32, psSilkVAD *vadState) {
	var minCoef int32

	// Initially faster smoothing.
	if psSilkVAD.counter < 1000 { // 1000 = 20 sec
		minCoef = int16Max / ((psSilkVAD.counter >> 4) + 1)
		// Increment frame counter.
		psSilkVAD.counter++
	} else {
		minCoef = 0
	}

	for k := 0; k < vadNBands; k++ {
		// Get old noise level estimate for current band.
		nl := psSilkVAD.nl[k]

		// Add bias.
		nrg := addPosSat32(pX[k], psSilkVAD.noiseLevelBias[k])

		// Invert energies.
		invNrg := int32Max / nrg

		// Less update when subband energy is high.
		var coef int32
		if nrg > lshift32(nl, 3) {
			coef = vadNoiseLevelSmoothCoefQ16 >> 3
		} else if nrg < nl {
			coef = vadNoiseLevelSmoothCoefQ16
		} else {
			coef = smulwb(smulww(invNrg, nl), vadNoiseLevelSmoothCoefQ16<<1)
		}

		// Initially faster smoothing.
		coef = max32(coef, minCoef)

		// Smooth inverse energies.
		psSilkVAD.invNL[k] = smlawb(psSilkVAD.invNL[k], invNrg-psSilkVAD.invNL[k], coef)

		// Compute noise level by inverting again.
		nl = int32Max / psSilkVAD.invNL[k]

		// Limit noise levels (guarantee 7 bits of head room).
		nl = min32(nl, 0x00FFFFFF)

		// Store as part of state.
		psSilkVAD.nl[k] = nl
	}
}

// vadGetSAQ8 mirrors silk_VAD_GetSA_Q8_c: get the speech activity level in Q8.
func vadGetSAQ8(psEncC *encoderState, pIn []int16) int {
	psSilkVAD := &psEncC.sVAD
	var xnrg [vadNBands]int32
	var nrgToNoiseRatioQ8 [vadNBands]int32
	var xOffset [vadNBands]int

	if psEncC.frameLength > maxFrameLength || psEncC.frameLength != 8*(psEncC.frameLength>>3) {
		panic("silk: vadGetSAQ8: invalid frame length")
	}

	// Filter and Decimate
	decimatedFramelength1 := psEncC.frameLength >> 1
	decimatedFramelength2 := psEncC.frameLength >> 2
	decimatedFramelength := psEncC.frameLength >> 3
	// Decimate into 4 bands:
	//   0       L      3L       L              3L      5L
	//           -      --       -              --      --
	//           8       8       2               4       4
	//
	//   [0-1 kHz| temp. |1-2 kHz|    2-4 kHz    |            4-8 kHz           |
	//
	// They are arranged to allow the minimal (frame_length / 4) extra scratch
	// space during the downsampling process.
	xOffset[0] = 0
	xOffset[1] = decimatedFramelength + decimatedFramelength2
	xOffset[2] = xOffset[1] + decimatedFramelength
	xOffset[3] = xOffset[2] + decimatedFramelength2
	x := make([]int16, xOffset[3]+decimatedFramelength1)

	// 0-8 kHz to 0-4 kHz and 4-8 kHz
	anaFiltBank1(pIn, psSilkVAD.anaState[:], x, x[xOffset[3]:], psEncC.frameLength)

	// 0-4 kHz to 0-2 kHz and 2-4 kHz
	anaFiltBank1(x, psSilkVAD.anaState1[:], x, x[xOffset[2]:], decimatedFramelength1)

	// 0-2 kHz to 0-1 kHz and 1-2 kHz
	anaFiltBank1(x, psSilkVAD.anaState2[:], x, x[xOffset[1]:], decimatedFramelength2)

	// HP filter on lowest band (differentiator).
	x[decimatedFramelength-1] = x[decimatedFramelength-1] >> 1
	hpStateTmp := x[decimatedFramelength-1]
	for i := decimatedFramelength - 1; i > 0; i-- {
		x[i-1] = x[i-1] >> 1
		x[i] -= x[i-1]
	}
	x[0] -= psSilkVAD.hpState
	psSilkVAD.hpState = hpStateTmp

	// Calculate the energy in each band.
	for b := 0; b < vadNBands; b++ {
		// Find the decimated framelength in the non-uniformly divided bands.
		decimatedFramelength = psEncC.frameLength >> uint(minInt(vadNBands-b, vadNBands-1))

		// Split length into subframe lengths.
		decSubframeLength := decimatedFramelength >> vadInternalSubframesLog2
		decSubframeOffset := 0

		// Compute energy per sub-frame. Initialize with summed energy of last
		// subframe.
		var sumSquared int32
		xnrg[b] = psSilkVAD.xnrgSubfr[b]
		for s := 0; s < vadInternalSubframes; s++ {
			sumSquared = 0
			for i := 0; i < decSubframeLength; i++ {
				// The energy will be less than
				// dec_subframe_length * ( silk_int16_MIN / 8 ) ^ 2, therefore we
				// can accumulate with no risk of overflow (unless
				// dec_subframe_length > 128).
				xTmp := int32(x[xOffset[b]+i+decSubframeOffset]) >> 3
				sumSquared = smlabb(sumSquared, xTmp, xTmp)
			}

			// Add/saturate summed energy of current subframe.
			if s < vadInternalSubframes-1 {
				xnrg[b] = addPosSat32(xnrg[b], sumSquared)
			} else {
				// Look-ahead subframe.
				xnrg[b] = addPosSat32(xnrg[b], sumSquared>>1)
			}

			decSubframeOffset += decSubframeLength
		}
		psSilkVAD.xnrgSubfr[b] = sumSquared
	}

	// Noise estimation.
	vadGetNoiseLevels(xnrg[:], psSilkVAD)

	// Signal-plus-noise to noise ratio estimation.
	var sumSquared int32
	inputTilt := int32(0)
	for b := 0; b < vadNBands; b++ {
		speechNrg := xnrg[b] - psSilkVAD.nl[b]
		if speechNrg > 0 {
			// Divide, with sufficient resolution.
			if uint32(xnrg[b])&0xFF800000 == 0 {
				nrgToNoiseRatioQ8[b] = lshift32(xnrg[b], 8) / (psSilkVAD.nl[b] + 1)
			} else {
				nrgToNoiseRatioQ8[b] = xnrg[b] / ((psSilkVAD.nl[b] >> 8) + 1)
			}

			// Convert to log domain.
			snrQ7 := lin2log(nrgToNoiseRatioQ8[b]) - 8*128

			// Sum-of-squares (Q14).
			sumSquared = smlabb(sumSquared, snrQ7, snrQ7)

			// Tilt measure.
			if speechNrg < (1 << 20) {
				// Scale down SNR value for small subband speech energies.
				snrQ7 = smulwb(lshift32(sqrtApprox(speechNrg), 6), snrQ7)
			}
			inputTilt = smlawb(inputTilt, vadTiltWeights[b], snrQ7)
		} else {
			nrgToNoiseRatioQ8[b] = 256
		}
	}

	// Mean-of-squares (Q14).
	sumSquared = sumSquared / vadNBands

	// Root-mean-square approximation, scale to dBs, and write to output pointer.
	pSNRdBQ7 := int16(3 * sqrtApprox(sumSquared)) // Q7

	// Speech Probability Estimation
	saQ15 := int32(sigmQ15(int(smulwb(vadSNRFactorQ16, int32(pSNRdBQ7)) - vadNegativeOffsetQ5)))

	// Frequency Tilt Measure
	psEncC.inputTiltQ15 = int(lshift32(int32(sigmQ15(int(inputTilt)))-16384, 1))

	// Scale the sigmoid output based on power levels.
	var speechNrg int32
	for b := 0; b < vadNBands; b++ {
		// Accumulate signal-without-noise energies, higher frequency bands have
		// more weight.
		speechNrg += int32(b+1) * ((xnrg[b] - psSilkVAD.nl[b]) >> 4)
	}

	if psEncC.frameLength == 20*psEncC.fsKHz {
		speechNrg >>= 1
	}
	// Power scaling.
	if speechNrg <= 0 {
		saQ15 >>= 1
	} else if speechNrg < 16384 {
		speechNrg = lshift32(speechNrg, 16)
		// square-root
		speechNrg = sqrtApprox(speechNrg)
		saQ15 = smulwb(32768+speechNrg, saQ15)
	}

	// Copy the resulting speech activity in Q8.
	psEncC.speechActivityQ8 = minInt(int(saQ15>>7), 255)

	// Energy Level and SNR estimation.
	// Smoothing coefficient.
	smoothCoefQ16 := smulwb(vadSNRSmoothCoefQ18, smulwb(saQ15, saQ15))

	if psEncC.frameLength == 10*psEncC.fsKHz {
		smoothCoefQ16 >>= 1
	}

	for b := 0; b < vadNBands; b++ {
		// Compute smoothed energy-to-noise ratio per band.
		psSilkVAD.nrgRatioSmthQ8[b] = smlawb(psSilkVAD.nrgRatioSmthQ8[b],
			nrgToNoiseRatioQ8[b]-psSilkVAD.nrgRatioSmthQ8[b], smoothCoefQ16)

		// Signal to noise ratio in dB per band.
		snrQ7 := 3 * (lin2log(psSilkVAD.nrgRatioSmthQ8[b]) - 8*128)
		// quality = sigmoid( 0.25 * ( SNR_dB - 16 ) )
		psEncC.inputQualityBandsQ15[b] = sigmQ15(int((snrQ7 - 16*128) >> 4))
	}

	return 0
}
