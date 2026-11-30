// Mirrors silk/init_decoder.c.
package silk

// resetDecoder mirrors silk_reset_decoder. The C reset clears every field
// from prev_gain_Q16 on, which is the whole Go struct (no OSCE state, and
// arch has no Go counterpart), then re-initialises the first-frame, CNG and
// PLC state.
func resetDecoder(s *decoderState) int {
	*s = decoderState{}

	// Used to deactivate LSF interpolation
	s.firstFrameAfterReset = 1
	s.prevGainQ16 = 65536

	// Reset CNG state
	cngReset(s)

	// Reset PLC state
	plcReset(s)

	return 0
}

// initDecoder mirrors silk_init_decoder.
func initDecoder(s *decoderState) int {
	*s = decoderState{}
	return resetDecoder(s)
}
