// Mirrors silk/resampler.c, resampler_down2.c, resampler_down2_3.c,
// resampler_private_up2_HQ.c, resampler_private_IIR_FIR.c,
// resampler_private_down_FIR.c and resampler_private_AR2.c.
package silk

const (
	resamplerMaxBatchSizeMs = 10
	resamplerMaxFsKHz       = 48
	resamplerMaxBatchSizeIn = resamplerMaxBatchSizeMs * resamplerMaxFsKHz

	resamplerDownOrderFIR0 = 18
	resamplerDownOrderFIR1 = 24
	resamplerDownOrderFIR2 = 36
	resamplerOrderFIR12    = 8

	useResamplerCopy    = 0
	useResamplerUp2HQ   = 1
	useResamplerIIRFIR  = 2
	useResamplerDownFIR = 3
)

// Delay compensation tables (decoder side only; the encoder table is unused).
var resamplerDelayMatrixDec = [3][6]int8{
	/* in \ out  8  12  16  24  48  96 */
	/*  8 */ {4, 0, 2, 0, 0, 0},
	/* 12 */ {0, 9, 4, 7, 4, 4},
	/* 16 */ {0, 3, 12, 7, 7, 7},
}

var resamplerDelayMatrixEnc = [6][3]int8{
	/* in \ out  8  12  16 */
	/*  8 */ {6, 0, 3},
	/* 12 */ {0, 7, 3},
	/* 16 */ {0, 1, 10},
	/* 24 */ {0, 2, 6},
	/* 48 */ {18, 10, 12},
	/* 96 */ {0, 0, 44},
}

func b2i(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// resamplerRateID mirrors the rateID macro.
func resamplerRateID(r int32) int {
	id := (((r >> 12) - b2i(r > 16000)) >> uint(b2i(r > 24000))) - 1
	if id > 5 {
		id = 5
	}
	return int(id)
}

// resamplerInit mirrors silk_resampler_init. Returns 0 on success, -1 on an
// unsupported rate pair.
func resamplerInit(S *resamplerState, fsHzIn, fsHzOut int32, forEnc int) int {
	*S = resamplerState{}

	if forEnc != 0 {
		if (fsHzIn != 8000 && fsHzIn != 12000 && fsHzIn != 16000 && fsHzIn != 24000 && fsHzIn != 48000) ||
			(fsHzOut != 8000 && fsHzOut != 12000 && fsHzOut != 16000) {
			return -1
		}
		S.inputDelay = int(resamplerDelayMatrixEnc[resamplerRateID(fsHzIn)][resamplerRateID(fsHzOut)])
	} else {
		if (fsHzIn != 8000 && fsHzIn != 12000 && fsHzIn != 16000) ||
			(fsHzOut != 8000 && fsHzOut != 12000 && fsHzOut != 16000 && fsHzOut != 24000 && fsHzOut != 48000) {
			return -1
		}
		S.inputDelay = int(resamplerDelayMatrixDec[resamplerRateID(fsHzIn)][resamplerRateID(fsHzOut)])
	}

	S.fsInKHz = int(fsHzIn / 1000)
	S.fsOutKHz = int(fsHzOut / 1000)
	S.batchSize = S.fsInKHz * resamplerMaxBatchSizeMs

	up2x := int32(0)
	if fsHzOut > fsHzIn {
		if fsHzOut == fsHzIn*2 {
			S.resamplerFunction = useResamplerUp2HQ
		} else {
			S.resamplerFunction = useResamplerIIRFIR
			up2x = 1
		}
	} else if fsHzOut < fsHzIn {
		S.resamplerFunction = useResamplerDownFIR
		switch {
		case fsHzOut*4 == fsHzIn*3:
			S.firFracs = 3
			S.firOrder = resamplerDownOrderFIR0
			S.coefs = resampler34COEFS[:]
		case fsHzOut*3 == fsHzIn*2:
			S.firFracs = 2
			S.firOrder = resamplerDownOrderFIR0
			S.coefs = resampler23COEFS[:]
		case fsHzOut*2 == fsHzIn:
			S.firFracs = 1
			S.firOrder = resamplerDownOrderFIR1
			S.coefs = resampler12COEFS[:]
		case fsHzOut*3 == fsHzIn:
			S.firFracs = 1
			S.firOrder = resamplerDownOrderFIR2
			S.coefs = resampler13COEFS[:]
		case fsHzOut*4 == fsHzIn:
			S.firFracs = 1
			S.firOrder = resamplerDownOrderFIR2
			S.coefs = resampler14COEFS[:]
		case fsHzOut*6 == fsHzIn:
			S.firFracs = 1
			S.firOrder = resamplerDownOrderFIR2
			S.coefs = resampler16COEFS[:]
		default:
			return -1
		}
	} else {
		S.resamplerFunction = useResamplerCopy
	}

	// Ratio of input/output samples
	S.invRatioQ16 = lshift32((lshift32(fsHzIn, uint(14+up2x)) / fsHzOut), 2)
	// Make sure the ratio is rounded up
	for smulww(S.invRatioQ16, fsHzOut) < lshift32(fsHzIn, uint(up2x)) {
		S.invRatioQ16++
	}
	return 0
}

// resampler mirrors silk_resampler: convert from one sampling rate to
// another. inLen must be at least 1 ms of input.
func resampler(S *resamplerState, out []int16, in []int16, inLen int32) int {
	nSamples := S.fsInKHz - S.inputDelay

	// Copy to delay buffer
	copy(S.delayBuf[S.inputDelay:], in[:nSamples])

	fsIn := int32(S.fsInKHz)
	switch S.resamplerFunction {
	case useResamplerUp2HQ:
		resamplerPrivateUp2HQ(S.sIIR[:], out, S.delayBuf[:], fsIn)
		resamplerPrivateUp2HQ(S.sIIR[:], out[S.fsOutKHz:], in[nSamples:], inLen-fsIn)
	case useResamplerIIRFIR:
		resamplerPrivateIIRFIR(S, out, S.delayBuf[:], fsIn)
		resamplerPrivateIIRFIR(S, out[S.fsOutKHz:], in[nSamples:], inLen-fsIn)
	case useResamplerDownFIR:
		resamplerPrivateDownFIR(S, out, S.delayBuf[:], fsIn)
		resamplerPrivateDownFIR(S, out[S.fsOutKHz:], in[nSamples:], inLen-fsIn)
	default:
		copy(out[:S.fsInKHz], S.delayBuf[:S.fsInKHz])
		copy(out[S.fsOutKHz:], in[nSamples:inLen])
	}

	// Copy to delay buffer
	copy(S.delayBuf[:S.inputDelay], in[int(inLen)-S.inputDelay:inLen])
	return 0
}

// resamplerPrivateUp2HQ mirrors silk_resampler_private_up2_HQ: upsample by 2,
// high quality. S has 6 state elements.
func resamplerPrivateUp2HQ(S []int32, out []int16, in []int16, length int32) {
	for k := int32(0); k < length; k++ {
		// Convert to Q10
		in32 := lshift32(int32(in[k]), 10)

		// First all-pass section for even output sample
		Y := in32 - S[0]
		X := smulwb(Y, int32(resamplerUp2Hq0[0]))
		out1 := S[0] + X
		S[0] = in32 + X

		// Second all-pass section for even output sample
		Y = out1 - S[1]
		X = smulwb(Y, int32(resamplerUp2Hq0[1]))
		out2 := S[1] + X
		S[1] = out1 + X

		// Third all-pass section for even output sample
		Y = out2 - S[2]
		X = smlawb(Y, Y, int32(resamplerUp2Hq0[2]))
		out1 = S[2] + X
		S[2] = out2 + X

		out[2*k] = int16(sat16(rshiftRound(out1, 10)))

		// First all-pass section for odd output sample
		Y = in32 - S[3]
		X = smulwb(Y, int32(resamplerUp2Hq1[0]))
		out1 = S[3] + X
		S[3] = in32 + X

		// Second all-pass section for odd output sample
		Y = out1 - S[4]
		X = smulwb(Y, int32(resamplerUp2Hq1[1]))
		out2 = S[4] + X
		S[4] = out1 + X

		// Third all-pass section for odd output sample
		Y = out2 - S[5]
		X = smlawb(Y, Y, int32(resamplerUp2Hq1[2]))
		out1 = S[5] + X
		S[5] = out2 + X

		out[2*k+1] = int16(sat16(rshiftRound(out1, 10)))
	}
}

// resamplerPrivateIIRFIRInterpol mirrors silk_resampler_private_IIR_FIR_INTERPOL.
// It returns the number of output samples written.
func resamplerPrivateIIRFIRInterpol(out []int16, buf []int16, maxIndexQ16, indexIncrementQ16 int32) int {
	n := 0
	for indexQ16 := int32(0); indexQ16 < maxIndexQ16; indexQ16 += indexIncrementQ16 {
		tableIndex := smulwb(indexQ16&0xFFFF, 12)
		p := buf[indexQ16>>16:]
		f0 := &resamplerFracFIR12[tableIndex]
		f1 := &resamplerFracFIR12[11-tableIndex]
		res := smulbb(int32(p[0]), int32(f0[0]))
		res = smlabb(res, int32(p[1]), int32(f0[1]))
		res = smlabb(res, int32(p[2]), int32(f0[2]))
		res = smlabb(res, int32(p[3]), int32(f0[3]))
		res = smlabb(res, int32(p[4]), int32(f1[3]))
		res = smlabb(res, int32(p[5]), int32(f1[2]))
		res = smlabb(res, int32(p[6]), int32(f1[1]))
		res = smlabb(res, int32(p[7]), int32(f1[0]))
		out[n] = int16(sat16(rshiftRound(res, 15)))
		n++
	}
	return n
}

// resamplerPrivateIIRFIR mirrors silk_resampler_private_IIR_FIR: upsample
// using allpass-based 2x upsampling followed by FIR interpolation.
func resamplerPrivateIIRFIR(S *resamplerState, out []int16, in []int16, inLen int32) {
	buf := make([]int16, 2*S.batchSize+resamplerOrderFIR12)

	// Copy buffered samples to start of buffer
	copy(buf[:resamplerOrderFIR12], S.sFIR16[:resamplerOrderFIR12])

	indexIncrementQ16 := S.invRatioQ16
	var nSamplesIn int32
	for {
		nSamplesIn = min32(inLen, int32(S.batchSize))

		// Upsample 2x
		resamplerPrivateUp2HQ(S.sIIR[:], buf[resamplerOrderFIR12:], in, nSamplesIn)

		maxIndexQ16 := lshift32(nSamplesIn, 16+1)
		n := resamplerPrivateIIRFIRInterpol(out, buf, maxIndexQ16, indexIncrementQ16)
		out = out[n:]

		in = in[nSamplesIn:]
		inLen -= nSamplesIn

		if inLen > 0 {
			copy(buf[:resamplerOrderFIR12], buf[nSamplesIn<<1:])
		} else {
			break
		}
	}

	// Copy last part of filtered signal to the state for the next call
	copy(S.sFIR16[:resamplerOrderFIR12], buf[nSamplesIn<<1:])
}

// resamplerPrivateAR2 mirrors silk_resampler_private_AR2: second order AR
// filter with single delay elements (output in Q8).
func resamplerPrivateAR2(S []int32, outQ8 []int32, in []int16, aQ14 []int16, length int32) {
	for k := int32(0); k < length; k++ {
		out32 := S[0] + lshift32(int32(in[k]), 8)
		outQ8[k] = out32
		out32 = lshift32(out32, 2)
		S[0] = smlawb(S[1], out32, int32(aQ14[0]))
		S[1] = smulwb(out32, int32(aQ14[1]))
	}
}

// resamplerPrivateDownFIRInterpol mirrors silk_resampler_private_down_FIR_INTERPOL.
// It returns the number of output samples written.
func resamplerPrivateDownFIRInterpol(out []int16, buf []int32, firCoefs []int16, firOrder, firFracs int,
	maxIndexQ16, indexIncrementQ16 int32) int {
	n := 0
	switch firOrder {
	case resamplerDownOrderFIR0:
		for indexQ16 := int32(0); indexQ16 < maxIndexQ16; indexQ16 += indexIncrementQ16 {
			p := buf[indexQ16>>16:]
			interpolInd := int(smulwb(indexQ16&0xFFFF, int32(firFracs)))

			c := firCoefs[resamplerDownOrderFIR0/2*interpolInd:]
			res := smulwb(p[0], int32(c[0]))
			for i := 1; i < 9; i++ {
				res = smlawb(res, p[i], int32(c[i]))
			}
			c = firCoefs[resamplerDownOrderFIR0/2*(firFracs-1-interpolInd):]
			for i := 0; i < 9; i++ {
				res = smlawb(res, p[17-i], int32(c[i]))
			}
			out[n] = int16(sat16(rshiftRound(res, 6)))
			n++
		}
	case resamplerDownOrderFIR1:
		for indexQ16 := int32(0); indexQ16 < maxIndexQ16; indexQ16 += indexIncrementQ16 {
			p := buf[indexQ16>>16:]
			res := smulwb(p[0]+p[23], int32(firCoefs[0]))
			for i := 1; i < 12; i++ {
				res = smlawb(res, p[i]+p[23-i], int32(firCoefs[i]))
			}
			out[n] = int16(sat16(rshiftRound(res, 6)))
			n++
		}
	case resamplerDownOrderFIR2:
		for indexQ16 := int32(0); indexQ16 < maxIndexQ16; indexQ16 += indexIncrementQ16 {
			p := buf[indexQ16>>16:]
			res := smulwb(p[0]+p[35], int32(firCoefs[0]))
			for i := 1; i < 18; i++ {
				res = smlawb(res, p[i]+p[35-i], int32(firCoefs[i]))
			}
			out[n] = int16(sat16(rshiftRound(res, 6)))
			n++
		}
	}
	return n
}

// resamplerPrivateDownFIR mirrors silk_resampler_private_down_FIR: resample
// with a 2nd order AR filter followed by FIR interpolation.
func resamplerPrivateDownFIR(S *resamplerState, out []int16, in []int16, inLen int32) {
	buf := make([]int32, S.batchSize+S.firOrder)

	// Copy buffered samples to start of buffer
	copy(buf[:S.firOrder], S.sFIR32[:S.firOrder])

	firCoefs := S.coefs[2:]
	indexIncrementQ16 := S.invRatioQ16
	var nSamplesIn int32
	for {
		nSamplesIn = min32(inLen, int32(S.batchSize))

		// Second-order AR filter (output in Q8)
		resamplerPrivateAR2(S.sIIR[:2], buf[S.firOrder:], in, S.coefs, nSamplesIn)

		maxIndexQ16 := lshift32(nSamplesIn, 16)
		n := resamplerPrivateDownFIRInterpol(out, buf, firCoefs, S.firOrder, S.firFracs, maxIndexQ16, indexIncrementQ16)
		out = out[n:]

		in = in[nSamplesIn:]
		inLen -= nSamplesIn

		if inLen > 1 {
			copy(buf[:S.firOrder], buf[nSamplesIn:])
		} else {
			break
		}
	}

	// Copy last part of filtered signal to the state for the next call
	copy(S.sFIR32[:S.firOrder], buf[nSamplesIn:])
}

// resamplerDown2 mirrors silk_resampler_down2: downsample by a factor 2.
// S has 2 state elements.
func resamplerDown2(S []int32, out []int16, in []int16, inLen int32) {
	len2 := inLen >> 1
	for k := int32(0); k < len2; k++ {
		// Convert to Q10
		in32 := lshift32(int32(in[2*k]), 10)

		// All-pass section for even input sample
		Y := in32 - S[0]
		X := smlawb(Y, Y, int32(resamplerDown2_1))
		out32 := S[0] + X
		S[0] = in32 + X

		// Convert to Q10
		in32 = lshift32(int32(in[2*k+1]), 10)

		// All-pass section for odd input sample, and add to output of previous section
		Y = in32 - S[1]
		X = smulwb(Y, int32(resamplerDown2_0))
		out32 += S[1]
		out32 += X
		S[1] = in32 + X

		out[k] = int16(sat16(rshiftRound(out32, 11)))
	}
}

// resamplerDown23 mirrors silk_resampler_down2_3: downsample by a factor
// 2/3, low quality. S has 6 state elements.
func resamplerDown23(S []int32, out []int16, in []int16, inLen int32) {
	const orderFIR = 4
	var buf [resamplerMaxBatchSizeIn + orderFIR]int32

	// Copy buffered samples to start of buffer
	copy(buf[:orderFIR], S[:orderFIR])

	var nSamplesIn int32
	for {
		nSamplesIn = min32(inLen, resamplerMaxBatchSizeIn)

		// Second-order AR filter (output in Q8)
		resamplerPrivateAR2(S[orderFIR:], buf[orderFIR:], in, resampler23COEFSLQ[:], nSamplesIn)

		// Interpolate filtered signal
		bp := 0
		counter := nSamplesIn
		for counter > 2 {
			p := buf[bp:]
			res := smulwb(p[0], int32(resampler23COEFSLQ[2]))
			res = smlawb(res, p[1], int32(resampler23COEFSLQ[3]))
			res = smlawb(res, p[2], int32(resampler23COEFSLQ[5]))
			res = smlawb(res, p[3], int32(resampler23COEFSLQ[4]))
			out[0] = int16(sat16(rshiftRound(res, 6)))

			res = smulwb(p[1], int32(resampler23COEFSLQ[4]))
			res = smlawb(res, p[2], int32(resampler23COEFSLQ[5]))
			res = smlawb(res, p[3], int32(resampler23COEFSLQ[3]))
			res = smlawb(res, p[4], int32(resampler23COEFSLQ[2]))
			out[1] = int16(sat16(rshiftRound(res, 6)))
			out = out[2:]

			bp += 3
			counter -= 3
		}

		in = in[nSamplesIn:]
		inLen -= nSamplesIn

		if inLen > 0 {
			copy(buf[:orderFIR], buf[nSamplesIn:nSamplesIn+orderFIR])
		} else {
			break
		}
	}

	// Copy last part of filtered signal to the state for the next call
	copy(S[:orderFIR], buf[nSamplesIn:nSamplesIn+orderFIR])
}
