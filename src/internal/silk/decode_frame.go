// Mirrors silk/decode_frame.c (ENABLE_OSCE / ENABLE_DEEP_PLC branches omitted).
package silk

import "github.com/redwinner/gopus/internal/celt"

// Loss flags mirrored from silk/define.h (FLAG_DECODE_*).
const (
	flagDecodeNormal = 0
	flagPacketLoss   = 1
	flagDecodeLBRR   = 2
)

// decodeFrame decodes one SILK frame (or conceals a lost one) into pOut.
// It returns 0, like the C version.
func decodeFrame(s *decoderState, rc *celt.RangeDecoder, pOut []int16, pN *int, lostFlag int, condCoding int) int {
	var ctrl decoderControl
	L := s.frameLength
	ctrl.ltpScaleQ14 = 0

	if L <= 0 || L > maxFrameLength {
		panic("silk: decodeFrame: invalid frame length")
	}

	if lostFlag == flagDecodeNormal ||
		(lostFlag == flagDecodeLBRR && s.lbrrFlags[s.nFramesDecoded] == 1) {
		var pulses [maxFrameLength + shellCodecFrameLen]int16

		// Decode quantization indices of side info
		decodeIndices(s, rc, s.nFramesDecoded, lostFlag, condCoding)

		// Decode quantization indices of excitation
		decodePulses(rc, pulses[:], int(s.indices.SignalType), int(s.indices.QuantOffsetType), s.frameLength)

		// Decode parameters and pulse signal
		decodeParameters(s, &ctrl, condCoding)

		// Run inverse NSQ
		decodeCore(s, &ctrl, pOut, pulses[:])

		// Update output buffer
		mvLen := s.ltpMemLength - s.frameLength
		copy(s.outBuf[:mvLen], s.outBuf[s.frameLength:s.frameLength+mvLen])
		copy(s.outBuf[mvLen:mvLen+s.frameLength], pOut[:s.frameLength])

		// Update PLC state
		plc(s, &ctrl, pOut, 0)

		s.lossCnt = 0
		s.prevSignalType = int(s.indices.SignalType)

		// A frame has been decoded without errors
		s.firstFrameAfterReset = 0
	} else {
		// Handle packet loss by extrapolation
		plc(s, &ctrl, pOut, flagPacketLoss)

		// Update output buffer
		mvLen := s.ltpMemLength - s.frameLength
		copy(s.outBuf[:mvLen], s.outBuf[s.frameLength:s.frameLength+mvLen])
		copy(s.outBuf[mvLen:mvLen+s.frameLength], pOut[:s.frameLength])
	}

	// Comfort noise generation / estimation
	cng(s, &ctrl, pOut, L)

	// Ensure smooth connection of extrapolated and good frames
	plcGlueFrames(s, pOut, L)

	// Update some decoder state variables
	s.lagPrev = ctrl.pitchL[s.nbSubfr-1]

	// Set output frame length
	*pN = L

	return 0
}
