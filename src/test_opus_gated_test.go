package opus

// Gated test inventory.
//
// The C reference tree ships a set of test programs (thirdparty/opus/tests,
// thirdparty/opus/celt/tests). Only the parts that the current Go port
// implements can run; the rest are registered here by their C name so that the
// gap is explicit instead of silently missing. Each entry names the C source
// and the milestone that would unlock it.
//
// Milestones:
//   M2 - SILK decoder / hybrid decode
//   M3 - encoder (CELT + SILK)
//   M4 - custom modes (CUSTOM_MODES / OpusCustom API)
//   M5 - extensions / projection / DRED / deep PLC
//
// Already ported (see the referenced Go test):
//   test_unit_cwrs32.c  -> TestCwrsRoundTrip        (internal/celt)
//   test_unit_entropy.c -> TestEntropy*             (internal/celt)
//   test_unit_mdct.c    -> TestMDCT* / TestFFT*     (internal/celt)
//   test_unit_laplace.c -> TestUnitLaplaceRoundTrip (internal/celt)
//   test_unit_rotation.c -> TestUnitRotation        (internal/celt)
//   test_unit_mathops.c -> TestUnitBitexactCos / TestUnitBitexactLog2Tan /
//                          TestUnitFloat2Int16 / TestUnitLimit2Checkwithin1 /
//                          TestUnitDiv / TestUnitSqrt / TestUnitLog2 /
//                          TestUnitExp2 / TestUnitExp2Log2 / TestUnitCosNorm2 /
//                          TestUnitAtan2pNorm               (internal/celt)
//   test_opus_padding.c -> TestPaddingOverflow      (packet_test.go)
//   test_unit_types.c   -> not applicable: Go has fixed-width integer types, so
//                          the C sizeof/typedef assertions have no analogue.

import "testing"

// gate marks a test as blocked on a milestone that is not implemented yet.
func gate(t *testing.T, cFile, milestone, reason string) {
	t.Helper()
	t.Skipf("%s requires %s: %s", cFile, milestone, reason)
}

// ---- celt unit tests -------------------------------------------------------

// TestUnitDFTGated mirrors celt/tests/test_unit_dft.c. The Go port has no
// standalone DFT (the MDCT uses kiss_fft directly), so there is nothing to
// assert until a DFT helper is added.
func TestUnitDFTGated(t *testing.T) {
	gate(t, "celt/tests/test_unit_dft.c", "M6 (standalone DFT helper)", "no ported DFT front-end")
}

// TestUnitMiniKFFTGated mirrors celt/tests/test_unit_mini_kfft.c. The port uses
// the static (precomputed) FFT states only, so the dynamic FFT-state builder
// that this C test covers does not exist yet.
func TestUnitMiniKFFTGated(t *testing.T) {
	gate(t, "celt/tests/test_unit_mini_kfft.c", "M4", "dynamic kiss_fft state builder not ported")
}

// ---- top-level libopus tests -----------------------------------------------

// TestOpusEncodeGated mirrors tests/test_opus_encode.c plus
// tests/opus_encode_regressions.c.
func TestOpusEncodeGated(t *testing.T) {
	gate(t, "tests/test_opus_encode.c + opus_encode_regressions.c", "M3", "encoder not implemented")
}

// TestOpusDecodeGated mirrors tests/test_opus_decode.c, which is ported in
// test_opus_decode_test.go (TestDecoderCode0 + TestSoftClipAPI). The
// remaining pieces are covered by TestCeltDecodeVectors, TestCeltPlcVectors
// and TestSilkVectors. The fuzz-critical paths no longer need gating.
func TestOpusDecodeGated(t *testing.T) {
	t.Skip("ported as TestDecoderCode0 / TestSoftClipAPI (see test_opus_decode_test.go)")
}

// TestOpusCustomGated mirrors tests/test_opus_custom.c.
func TestOpusCustomGated(t *testing.T) {
	gate(t, "tests/test_opus_custom.c", "M4", "OpusCustom API (CUSTOM_MODES) not enabled")
}

// TestOpusExtensionsGated mirrors tests/test_opus_extensions.c.
func TestOpusExtensionsGated(t *testing.T) {
	gate(t, "tests/test_opus_extensions.c", "M5", "extensions (QEXT) not enabled")
}

// TestOpusProjectionGated mirrors tests/test_opus_projection.c.
func TestOpusProjectionGated(t *testing.T) {
	gate(t, "tests/test_opus_projection.c", "M5", "ambisonics projection not implemented")
}

// TestOpusDREDGated mirrors tests/test_opus_dred.c.
func TestOpusDREDGated(t *testing.T) {
	gate(t, "tests/test_opus_dred.c", "M5", "DRED / deep PLC not enabled")
}

// TestOpusDecodeFuzzerGated mirrors tests/opus_decode_fuzzer.c.
func TestOpusDecodeFuzzerGated(t *testing.T) {
	gate(t, "tests/opus_decode_fuzzer.c", "M2", "fuzzer needs full (SILK + CELT) decode coverage to be meaningful")
}

// TestOpusAPIGated mirrors the parts of tests/test_opus_api.c that are not yet
// ported (the runnable subsets live in test_decoder_api_test.go,
// test_encoder_api_test.go, test_msdecoder_api_test.go,
// test_repacketizer_api_test.go and test_packet_parse_test.go).
func TestOpusAPIGated(t *testing.T) {
	gate(t, "tests/test_opus_api.c (remaining cases)", "M2/M3", "get_size/init allocator semantics and encoder round-trips not ported")
}
