// Mirrors silk/enc_API.c (silk_Encode), the top level SILK encoder.
package silk

import "github.com/redwinner/gopus/internal/celt"

// maxBandwidthSwitchDelayMs mirrors MAX_BANDWIDTH_SWITCH_DELAY_MS
// (silk/tuning_parameters.h).
const maxBandwidthSwitchDelayMs = 5000

// res2int16 mirrors RES2INT16 of the float build, i.e. celt's FLOAT2INT16: the
// input is a normalised sample, scaled by CELT_SIG_SCALE (32768), saturated to
// the int16 range and rounded to nearest.
func res2int16(x float32) int16 {
	v := x * 32768.0
	if v > 32767.0 {
		v = 32767.0
	} else if v < -32768.0 {
		v = -32768.0
	}
	return int16(silkFloat2Int(v))
}

// silkEncode mirrors silk_Encode: encodes a packet of silk samples. samplesIn
// holds nSamplesIn interleaved normalised floats (the float build's opus_res,
// in [-1, 1]). nBytesOut is the payload size in bytes (input: max bytes).
func silkEncode(encState *Encoder, encControl *EncControl, samplesIn []float32, nSamplesIn int,
	psRangeEnc *celt.RangeEncoder, nBytesOut *int32, prefillFlag, activity int) int {
	psEnc := encState

	var ret int
	var n, i int
	var tmpPayloadSizeMs, tmpComplexity int
	var nSamplesToBuffer, nSamplesToBufferMax, nBlocksOf10ms int
	var nSamplesFromInput, nSamplesFromInputMax int
	var transition, currBlock, totBlocks int
	var inIx int

	if encControl.NChannelsAPI < encControl.NChannelsInternal || encControl.NChannelsAPI < int32(psEnc.nChannelsInternal) {
		panic("silk: silkEncode: channel configuration mismatch")
	}
	if encControl.ReducedDependency != 0 {
		for n = 0; n < int(encControl.NChannelsAPI); n++ {
			psEnc.stateFxx[n].sCmn.firstFrameAfterReset = 1
		}
	}
	for n = 0; n < int(encControl.NChannelsAPI); n++ {
		psEnc.stateFxx[n].sCmn.nFramesEncoded = 0
	}

	// Check values in encoder control structure.
	if ret = checkControlInput(encControl); ret != 0 {
		return ret
	}

	encControl.SwitchReady = 0

	if int(encControl.NChannelsInternal) > psEnc.nChannelsInternal {
		// Mono -> Stereo transition: init state of second channel and stereo state.
		ret += initEncoderFLP(&psEnc.stateFxx[1], psEnc.stateFxx[0].sCmn.arch)
		psEnc.sStereo.predPrevQ13 = [2]int16{}
		psEnc.sStereo.sSide = [2]int16{}
		psEnc.sStereo.midSideAmpQ0[0] = 0
		psEnc.sStereo.midSideAmpQ0[1] = 1
		psEnc.sStereo.midSideAmpQ0[2] = 0
		psEnc.sStereo.midSideAmpQ0[3] = 1
		psEnc.sStereo.widthPrevQ14 = 0
		psEnc.sStereo.smthWidthQ14 = int16(silkFixConst(1, 14))
		if psEnc.nChannelsAPI == 2 {
			psEnc.stateFxx[1].sCmn.resampler = psEnc.stateFxx[0].sCmn.resampler
			psEnc.stateFxx[1].sCmn.inHPState = psEnc.stateFxx[0].sCmn.inHPState
		}
	}

	transition = 0
	if encControl.PayloadSizeMs != psEnc.stateFxx[0].sCmn.packetSizeMs ||
		psEnc.nChannelsInternal != int(encControl.NChannelsInternal) {
		transition = 1
	}

	psEnc.nChannelsAPI = int(encControl.NChannelsAPI)
	psEnc.nChannelsInternal = int(encControl.NChannelsInternal)

	nBlocksOf10ms = int(div32(int32(100*nSamplesIn), encControl.APISampleRate))
	totBlocks = 1
	if nBlocksOf10ms > 1 {
		totBlocks = nBlocksOf10ms >> 1
	}
	currBlock = 0
	if prefillFlag != 0 {
		var saveLP lpState
		// Only accept input length of 10 ms.
		if nBlocksOf10ms != 1 {
			return ErrEncInputInvalidNoOfSamples
		}
		if prefillFlag == 2 {
			saveLP = psEnc.stateFxx[0].sCmn.sLP
			// Save the sampling rate so the bandwidth switching code can keep
			// handling transitions.
			saveLP.savedFsKHz = int32(psEnc.stateFxx[0].sCmn.fsKHz)
		}
		// Reset encoder.
		for n = 0; n < int(encControl.NChannelsInternal); n++ {
			ret = initEncoderFLP(&psEnc.stateFxx[n], psEnc.stateFxx[n].sCmn.arch)
			// Restore the variable LP state.
			if prefillFlag == 2 {
				psEnc.stateFxx[n].sCmn.sLP = saveLP
			}
		}
		tmpPayloadSizeMs = encControl.PayloadSizeMs
		encControl.PayloadSizeMs = 10
		tmpComplexity = encControl.Complexity
		encControl.Complexity = 0
		for n = 0; n < int(encControl.NChannelsInternal); n++ {
			psEnc.stateFxx[n].sCmn.controlledSinceLastPayload = 0
			psEnc.stateFxx[n].sCmn.prefillFlag = 1
		}
	} else {
		// Only accept input lengths that are a multiple of 10 ms.
		if nBlocksOf10ms*int(encControl.APISampleRate) != 100*nSamplesIn || nSamplesIn < 0 {
			return ErrEncInputInvalidNoOfSamples
		}
		// Make sure no more than one packet can be produced.
		if int32(1000*nSamplesIn) > int32(encControl.PayloadSizeMs)*encControl.APISampleRate {
			return ErrEncInputInvalidNoOfSamples
		}
	}

	for n = 0; n < int(encControl.NChannelsInternal); n++ {
		// Force the side channel to the same rate as the mid.
		forceFsKHz := 0
		if n == 1 {
			forceFsKHz = psEnc.stateFxx[0].sCmn.fsKHz
		}
		if ret = controlEncoder(&psEnc.stateFxx[n], encControl, psEnc.allowBandwidthSwitch, n, forceFsKHz); ret != 0 {
			return ret
		}
		if psEnc.stateFxx[n].sCmn.firstFrameAfterReset != 0 || transition != 0 {
			for i = 0; i < psEnc.stateFxx[0].sCmn.nFramesPerPacket; i++ {
				psEnc.stateFxx[n].sCmn.lbrrFlags[i] = 0
			}
		}
		psEnc.stateFxx[n].sCmn.inDTX = psEnc.stateFxx[n].sCmn.useDTX
	}
	if encControl.NChannelsInternal != 1 &&
		psEnc.stateFxx[0].sCmn.fsKHz != psEnc.stateFxx[1].sCmn.fsKHz {
		panic("silk: silkEncode: side channel rate mismatch")
	}

	// Input buffering/resampling and encoding.
	nSamplesToBufferMax = 10 * nBlocksOf10ms * psEnc.stateFxx[0].sCmn.fsKHz
	nSamplesFromInputMax = int(div32_16(int32(nSamplesToBufferMax)*psEnc.stateFxx[0].sCmn.apiFsHz,
		int32(psEnc.stateFxx[0].sCmn.fsKHz*1000)))
	buf := make([]int16, nSamplesFromInputMax)

	var msTargetRatesBps [2]int32
	for {
		currNBitsUsedLBRR := 0
		nSamplesToBuffer = psEnc.stateFxx[0].sCmn.frameLength - psEnc.stateFxx[0].sCmn.inputBufIx
		nSamplesToBuffer = minInt(nSamplesToBuffer, nSamplesToBufferMax)
		nSamplesFromInput = int(div32_16(int32(nSamplesToBuffer)*psEnc.stateFxx[0].sCmn.apiFsHz,
			int32(psEnc.stateFxx[0].sCmn.fsKHz*1000)))

		// Resample and write to buffer.
		switch {
		case encControl.NChannelsAPI == 2 && encControl.NChannelsInternal == 2:
			id := psEnc.stateFxx[0].sCmn.nFramesEncoded
			for n = 0; n < nSamplesFromInput; n++ {
				buf[n] = res2int16(samplesIn[inIx+2*n])
			}
			// Making sure to start both resamplers from the same state when
			// switching from mono to stereo.
			if psEnc.nPrevChannelsInternal == 1 && id == 0 {
				psEnc.stateFxx[1].sCmn.resampler = psEnc.stateFxx[0].sCmn.resampler
			}

			ret += resampler(&psEnc.stateFxx[0].sCmn.resampler,
				psEnc.stateFxx[0].sCmn.inputBuf[psEnc.stateFxx[0].sCmn.inputBufIx+2:], buf, int32(nSamplesFromInput))
			psEnc.stateFxx[0].sCmn.inputBufIx += nSamplesToBuffer

			nSamplesToBuffer = psEnc.stateFxx[1].sCmn.frameLength - psEnc.stateFxx[1].sCmn.inputBufIx
			nSamplesToBuffer = minInt(nSamplesToBuffer, 10*nBlocksOf10ms*psEnc.stateFxx[1].sCmn.fsKHz)
			for n = 0; n < nSamplesFromInput; n++ {
				buf[n] = res2int16(samplesIn[inIx+2*n+1])
			}
			ret += resampler(&psEnc.stateFxx[1].sCmn.resampler,
				psEnc.stateFxx[1].sCmn.inputBuf[psEnc.stateFxx[1].sCmn.inputBufIx+2:], buf, int32(nSamplesFromInput))

			psEnc.stateFxx[1].sCmn.inputBufIx += nSamplesToBuffer
		case encControl.NChannelsAPI == 2 && encControl.NChannelsInternal == 1:
			// Combine left and right channels before resampling.
			for n = 0; n < nSamplesFromInput; n++ {
				sum := int32(res2int16(samplesIn[inIx+2*n])) + int32(res2int16(samplesIn[inIx+2*n+1]))
				buf[n] = int16(rshiftRound(sum, 1))
			}
			ret += resampler(&psEnc.stateFxx[0].sCmn.resampler,
				psEnc.stateFxx[0].sCmn.inputBuf[psEnc.stateFxx[0].sCmn.inputBufIx+2:], buf, int32(nSamplesFromInput))
			// On the first mono frame, average the results for the two resampler
			// states, unless the internal rate just changed and the second
			// resampler still runs at the old one.
			if psEnc.nPrevChannelsInternal == 2 && psEnc.stateFxx[0].sCmn.nFramesEncoded == 0 &&
				psEnc.stateFxx[1].sCmn.fsKHz == psEnc.stateFxx[0].sCmn.fsKHz {
				ret += resampler(&psEnc.stateFxx[1].sCmn.resampler,
					psEnc.stateFxx[1].sCmn.inputBuf[psEnc.stateFxx[1].sCmn.inputBufIx+2:], buf, int32(nSamplesFromInput))
				ib0 := psEnc.stateFxx[0].sCmn.inputBuf[:]
				ib1 := psEnc.stateFxx[1].sCmn.inputBuf[:]
				ix := psEnc.stateFxx[0].sCmn.inputBufIx
				for n = 0; n < psEnc.stateFxx[0].sCmn.frameLength; n++ {
					ib0[ix+n+2] = int16((int32(ib0[ix+n+2]) + int32(ib1[ix+n+2])) >> 1)
				}
			}
			psEnc.stateFxx[0].sCmn.inputBufIx += nSamplesToBuffer
		default:
			if encControl.NChannelsAPI != 1 || encControl.NChannelsInternal != 1 {
				panic("silk: silkEncode: unsupported channel combination")
			}
			for n = 0; n < nSamplesFromInput; n++ {
				buf[n] = res2int16(samplesIn[inIx+n])
			}
			ret += resampler(&psEnc.stateFxx[0].sCmn.resampler,
				psEnc.stateFxx[0].sCmn.inputBuf[psEnc.stateFxx[0].sCmn.inputBufIx+2:], buf, int32(nSamplesFromInput))
			psEnc.stateFxx[0].sCmn.inputBufIx += nSamplesToBuffer
		}

		inIx += nSamplesFromInput * int(encControl.NChannelsAPI)
		nSamplesIn -= nSamplesFromInput

		// Default.
		psEnc.allowBandwidthSwitch = 0

		// Silk encoder.
		if psEnc.stateFxx[0].sCmn.inputBufIx < psEnc.stateFxx[0].sCmn.frameLength {
			break
		}

		// Enough data in input buffer, so encode.
		if psEnc.stateFxx[0].sCmn.inputBufIx != psEnc.stateFxx[0].sCmn.frameLength ||
			(encControl.NChannelsInternal != 1 &&
				psEnc.stateFxx[1].sCmn.inputBufIx != psEnc.stateFxx[1].sCmn.frameLength) {
			panic("silk: silkEncode: input buffer overrun")
		}
		sCmn0 := &psEnc.stateFxx[0].sCmn

		// Deal with LBRR data.
		if sCmn0.nFramesEncoded == 0 && prefillFlag == 0 {
			// Create space at start of payload for VAD and FEC flags.
			var iCDF [2]uint8
			shift := uint((sCmn0.nFramesPerPacket + 1) * int(encControl.NChannelsInternal))
			iCDF[0] = uint8(uint(256) - (uint(256) >> shift))
			psRangeEnc.EncIcdf(0, iCDF[:], 8)
			currNBitsUsedLBRR = psRangeEnc.Tell()

			// Encode any LBRR data from previous packet.
			// Encode LBRR flags.
			for n = 0; n < int(encControl.NChannelsInternal); n++ {
				lbrrSymbol := 0
				for i = 0; i < psEnc.stateFxx[n].sCmn.nFramesPerPacket; i++ {
					lbrrSymbol |= int(lshift32(int32(psEnc.stateFxx[n].sCmn.lbrrFlags[i]), uint(i)))
				}
				psEnc.stateFxx[n].sCmn.lbrrFlag = 0
				if lbrrSymbol > 0 {
					psEnc.stateFxx[n].sCmn.lbrrFlag = 1
					if psEnc.stateFxx[n].sCmn.nFramesPerPacket > 1 {
						psRangeEnc.EncIcdf(int(lbrrSymbol)-1,
							lbrrFlagsICDFPtr[psEnc.stateFxx[n].sCmn.nFramesPerPacket-2], 8)
					}
				}
			}

			// Code LBRR indices and excitation signals.
			for i = 0; i < sCmn0.nFramesPerPacket; i++ {
				for n = 0; n < int(encControl.NChannelsInternal); n++ {
					sCmnN := &psEnc.stateFxx[n].sCmn
					if sCmnN.lbrrFlags[i] == 0 {
						continue
					}
					if encControl.NChannelsInternal == 2 && n == 0 {
						stereoEncodePred(psRangeEnc, &psEnc.sStereo.predIx[i])
						// For LBRR data there's no need to code the mid-only flag
						// if the side-channel LBRR flag is set.
						if psEnc.stateFxx[1].sCmn.lbrrFlags[i] == 0 {
							stereoEncodeMidOnly(psRangeEnc, psEnc.sStereo.midOnlyFlags[i])
						}
					}
					// Use conditional coding if previous frame available.
					condCoding := codeIndependently
					if i > 0 && sCmnN.lbrrFlags[i-1] != 0 {
						condCoding = codeConditionally
					}
					encodeIndices(sCmnN, psRangeEnc, i, 1, condCoding)
					encodePulses(psRangeEnc, int(sCmnN.indicesLBRR[i].SignalType),
						int(sCmnN.indicesLBRR[i].QuantOffsetType), sCmnN.pulsesLBRR[i][:], sCmnN.frameLength)
				}
			}

			// Reset LBRR flags.
			for n = 0; n < int(encControl.NChannelsInternal); n++ {
				psEnc.stateFxx[n].sCmn.lbrrFlags = [maxFramesPerPacket]int{}
			}
			currNBitsUsedLBRR = psRangeEnc.Tell() - currNBitsUsedLBRR
		}

		hpVariableCutoff(psEnc.stateFxx[:])

		// Total target bits for packet.
		nBits := div32_16(encControl.BitRate*int32(encControl.PayloadSizeMs), 1000)
		// Subtract bits used for LBRR.
		if prefillFlag == 0 {
			// nBitsUsedLBRR is an exponential moving average of the LBRR usage,
			// except that for the first LBRR frame it does no averaging and for
			// the first frame after LBRR, it goes back to zero immediately.
			if currNBitsUsedLBRR < 10 {
				psEnc.nBitsUsedLBRR = 0
			} else if psEnc.nBitsUsedLBRR < 10 {
				psEnc.nBitsUsedLBRR = int32(currNBitsUsedLBRR)
			} else {
				psEnc.nBitsUsedLBRR = (psEnc.nBitsUsedLBRR + int32(currNBitsUsedLBRR)) / 2
			}
			nBits -= psEnc.nBitsUsedLBRR
		}
		// Divide by number of uncoded frames left in packet.
		nBits = div32_16(nBits, int32(sCmn0.nFramesPerPacket))
		// Convert to bits/second.
		var targetRateBps int32
		if encControl.PayloadSizeMs == 10 {
			targetRateBps = smulbb(nBits, 100)
		} else {
			targetRateBps = smulbb(nBits, 50)
		}
		// Subtract fraction of bits in excess of target in previous frames and
		// packets.
		targetRateBps -= div32_16(psEnc.nBitsExceeded*1000, bitreservoirDecayTimeMs)
		if prefillFlag == 0 && sCmn0.nFramesEncoded > 0 {
			// Compare actual vs target bits so far in this packet.
			bitsBalance := int32(psRangeEnc.Tell()) - psEnc.nBitsUsedLBRR - nBits*int32(sCmn0.nFramesEncoded)
			targetRateBps -= div32_16(bitsBalance*1000, bitreservoirDecayTimeMs)
		}
		// Never exceed input bitrate.
		targetRateBps = limit32(targetRateBps, encControl.BitRate, 5000)

		// Convert Left/Right to Mid/Side.
		if encControl.NChannelsInternal == 2 {
			id := sCmn0.nFramesEncoded
			stereoLRToMS(&psEnc.sStereo, psEnc.stateFxx[0].sCmn.inputBuf[:], psEnc.stateFxx[1].sCmn.inputBuf[:],
				&psEnc.sStereo.predIx[id], &psEnc.sStereo.midOnlyFlags[id], msTargetRatesBps[:], targetRateBps,
				sCmn0.speechActivityQ8, int(encControl.ToMono), sCmn0.fsKHz, sCmn0.frameLength)
			if psEnc.sStereo.midOnlyFlags[id] == 0 {
				// Reset side channel encoder memory for first frame with side
				// coding.
				if psEnc.prevDecodeOnlyMiddle == 1 {
					st1 := &psEnc.stateFxx[1]
					st1.sShape = shapeStateFLP{}
					st1.sCmn.sNSQ = nsqState{}
					st1.sCmn.prevNLSFqQ15 = [maxLPCOrder]int16{}
					st1.sCmn.sLP.inLPState = [2]int32{}
					st1.sCmn.prevLag = 100
					st1.sCmn.sNSQ.lagPrev = 100
					st1.sShape.lastGainIndex = 10
					st1.sCmn.prevSignalType = typeNoVoiceActivity
					st1.sCmn.sNSQ.prevGainQ16 = 65536
					st1.sCmn.firstFrameAfterReset = 1
				}
				encodeDoVADFLP(&psEnc.stateFxx[1], activity)
			} else {
				psEnc.stateFxx[1].sCmn.vadFlags[id] = 0
			}
			if prefillFlag == 0 {
				stereoEncodePred(psRangeEnc, &psEnc.sStereo.predIx[id])
				if psEnc.stateFxx[1].sCmn.vadFlags[id] == 0 {
					stereoEncodeMidOnly(psRangeEnc, psEnc.sStereo.midOnlyFlags[id])
				}
			}
		} else {
			// Buffering.
			copy(psEnc.stateFxx[0].sCmn.inputBuf[0:2], psEnc.sStereo.sMid[:])
			copy(psEnc.sStereo.sMid[:], psEnc.stateFxx[0].sCmn.inputBuf[sCmn0.frameLength:sCmn0.frameLength+2])
		}
		encodeDoVADFLP(&psEnc.stateFxx[0], activity)

		// Encode.
		for n = 0; n < int(encControl.NChannelsInternal); n++ {
			// Handling rate constraints.
			maxBits := encControl.MaxBits
			if totBlocks == 2 && currBlock == 0 {
				maxBits = maxBits * 3 / 5
			} else if totBlocks == 3 {
				if currBlock == 0 {
					maxBits = maxBits * 2 / 5
				} else if currBlock == 1 {
					maxBits = maxBits * 3 / 4
				}
			}
			useCBR := 0
			if encControl.UseCBR != 0 && currBlock == totBlocks-1 {
				useCBR = 1
			}

			var channelRateBps int32
			if encControl.NChannelsInternal == 1 {
				channelRateBps = targetRateBps
			} else {
				channelRateBps = msTargetRatesBps[n]
				if n == 0 && msTargetRatesBps[1] > 0 {
					useCBR = 0
					// Give mid up to 1/2 of the max bits for that frame.
					maxBits -= encControl.MaxBits / (totBlocks * 2)
				}
			}

			if channelRateBps > 0 {
				// Use independent coding if no previous frame available.
				condCoding := codeConditionally
				if sCmn0.nFramesEncoded-n <= 0 {
					condCoding = codeIndependently
				} else if n > 0 && psEnc.prevDecodeOnlyMiddle == 1 {
					// If we skipped a side frame in this packet, we don't need
					// LTP scaling; the LTP state is well-defined.
					condCoding = codeIndependentlyNoLTPScl
				}
				controlSNR(&psEnc.stateFxx[n].sCmn, channelRateBps)
				if ret = encodeFrameFLP(&psEnc.stateFxx[n], nBytesOut, psRangeEnc, condCoding, maxBits, useCBR); ret != 0 {
					panic("silk: silkEncode: encodeFrameFLP failed")
				}
			}
			psEnc.stateFxx[n].sCmn.controlledSinceLastPayload = 0
			psEnc.stateFxx[n].sCmn.inputBufIx = 0
			psEnc.stateFxx[n].sCmn.nFramesEncoded++
		}
		psEnc.prevDecodeOnlyMiddle = int(psEnc.sStereo.midOnlyFlags[sCmn0.nFramesEncoded-1])

		// Insert VAD and FEC flags at beginning of bitstream.
		if *nBytesOut > 0 && sCmn0.nFramesEncoded == sCmn0.nFramesPerPacket {
			var flags int32
			for n = 0; n < int(encControl.NChannelsInternal); n++ {
				for i = 0; i < psEnc.stateFxx[n].sCmn.nFramesPerPacket; i++ {
					flags = lshift32(flags, 1)
					flags |= int32(psEnc.stateFxx[n].sCmn.vadFlags[i])
				}
				flags = lshift32(flags, 1)
				flags |= int32(psEnc.stateFxx[n].sCmn.lbrrFlag)
			}
			if prefillFlag == 0 {
				psRangeEnc.EncPatchInitialBits(uint32(flags),
					uint((sCmn0.nFramesPerPacket+1)*int(encControl.NChannelsInternal)))
			}

			// Return zero bytes if all channels DTXed.
			if sCmn0.inDTX != 0 && (encControl.NChannelsInternal == 1 || psEnc.stateFxx[1].sCmn.inDTX != 0) {
				*nBytesOut = 0
			}

			psEnc.nBitsExceeded += *nBytesOut * 8
			psEnc.nBitsExceeded -= div32_16(encControl.BitRate*int32(encControl.PayloadSizeMs), 1000)
			psEnc.nBitsExceeded = limit32(psEnc.nBitsExceeded, 0, 10000)

			// Update flag indicating if bandwidth switching is allowed.
			speechActThrForSwitchQ8 := smlawb(silkFixConst(float64(speechActivityDTXThres), 8),
				silkFixConst(float64(1-speechActivityDTXThres)/maxBandwidthSwitchDelayMs, 24),
				int32(psEnc.timeSinceSwitchAllowedMs))
			if int32(sCmn0.speechActivityQ8) < speechActThrForSwitchQ8 {
				psEnc.allowBandwidthSwitch = 1
				psEnc.timeSinceSwitchAllowedMs = 0
			} else {
				psEnc.allowBandwidthSwitch = 0
				psEnc.timeSinceSwitchAllowedMs += encControl.PayloadSizeMs
			}
		}

		if nSamplesIn == 0 {
			break
		}
		currBlock++
	}

	psEnc.nPrevChannelsInternal = int(encControl.NChannelsInternal)

	encControl.AllowBandwidthSwitch = psEnc.allowBandwidthSwitch
	if psEnc.stateFxx[0].sCmn.fsKHz == 16 && psEnc.stateFxx[0].sCmn.sLP.mode == 0 {
		encControl.InWBmodeWithoutVariableLP = 1
	} else {
		encControl.InWBmodeWithoutVariableLP = 0
	}
	encControl.InternalSampleRate = smulbb(int32(psEnc.stateFxx[0].sCmn.fsKHz), 1000)
	if encControl.ToMono != 0 {
		encControl.StereoWidthQ14 = 0
	} else {
		encControl.StereoWidthQ14 = int(psEnc.sStereo.smthWidthQ14)
	}
	if prefillFlag != 0 {
		encControl.PayloadSizeMs = tmpPayloadSizeMs
		encControl.Complexity = tmpComplexity
		for n = 0; n < int(encControl.NChannelsInternal); n++ {
			psEnc.stateFxx[n].sCmn.controlledSinceLastPayload = 0
			psEnc.stateFxx[n].sCmn.prefillFlag = 0
		}
	}

	encControl.SignalType = int(psEnc.stateFxx[0].sCmn.indices.SignalType)
	encControl.Offset = int(quantizationOffsetsQ10[psEnc.stateFxx[0].sCmn.indices.SignalType>>1][psEnc.stateFxx[0].sCmn.indices.QuantOffsetType])

	return ret
}

// Encode mirrors silk_Encode for callers outside this package (the top-level
// Opus encoder). samplesIn holds nSamplesIn normalised interleaved samples,
// psRangeEnc is the packet's range encoder and nBytesOut receives the payload
// size in bytes.
func (encState *Encoder) Encode(encControl *EncControl, samplesIn []float32, nSamplesIn int,
	psRangeEnc *celt.RangeEncoder, nBytesOut *int32, prefillFlag, activity int) int {
	return silkEncode(encState, encControl, samplesIn, nSamplesIn, psRangeEnc, nBytesOut, prefillFlag, activity)
}
