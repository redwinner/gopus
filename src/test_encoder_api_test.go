package opus

// Port of test_enc_api() from tests/test_opus_api.c of the reference
// implementation: the encoder-interface tests that do not require the
// codec cores. The C int-range checks that our bool-based API cannot express
// (e.g. SET_DTX(-1)) are omitted; the encode() cases are gated in
// test_opus_gated_test.go.

import (
	"errors"
	"testing"
)

// TestEncoderCreateValidation mirrors the encoder invalid-configuration
// sweep: all sample rates from -7..96000 with channels 0..3 must fail, and
// OPUS_AUTO as application must fail.
func TestEncoderCreateValidation(t *testing.T) {
	validRates := map[int]bool{8000: true, 12000: true, 16000: true, 24000: true, 48000: true}
	for c := 0; c < 4; c++ {
		for i := -7; i <= 96000; i++ {
			fs := i
			switch i {
			case -5:
				fs = -8000
			case -6:
				fs = int(^uint32(0) >> 1)
			case -7:
				fs = -int(^uint32(0)>>1) - 1
			}
			if validRates[fs] && (c == 1 || c == 2) {
				continue
			}
			if _, err := NewEncoder(fs, c, VoIP); !errors.Is(err, ErrBadArg) {
				t.Fatalf("NewEncoder(%d, %d) = %v, want ErrBadArg", fs, c, err)
			}
		}
	}
	// OPUS_AUTO is not a valid application.
	if _, err := NewEncoder(48000, 2, Application(Auto)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("NewEncoder(app=AUTO) = %v, want ErrBadArg", err)
	}
}

// TestEncoderCtlValidation mirrors the encoder CTL validation checks.
func TestEncoderCtlValidation(t *testing.T) {
	enc, err := NewEncoder(48000, 2, VoIP)
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	defer enc.Close()

	// GET_LOOKAHEAD / GET_SAMPLE_RATE.
	if l := enc.Lookahead(); l < 0 || l > 32766 {
		t.Fatalf("Lookahead() = %d", l)
	}
	if enc.SampleRate() != 48000 {
		t.Fatalf("SampleRate = %d", enc.SampleRate())
	}

	// SET/GET_APPLICATION: -1 and AUTO must fail.
	if err := enc.SetApplication(Application(-1)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetApplication(-1) = %v, want ErrBadArg", err)
	}
	if err := enc.SetApplication(Application(Auto)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetApplication(AUTO) = %v, want ErrBadArg", err)
	}
	if err := enc.SetApplication(Audio); err != nil {
		t.Fatalf("SetApplication(Audio) = %v", err)
	}
	if app, _ := enc.Application(); app != Audio {
		t.Fatalf("Application = %v, want audio", app)
	}
	if err := enc.SetApplication(RestrictedLowDelay); err != nil {
		t.Fatalf("SetApplication(RestrictedLowDelay) = %v", err)
	}

	// SET_BITRATE(1073741832) clamps to 750000*channels.
	if err := enc.SetBitrate(1073741832); err != nil {
		t.Fatalf("SetBitrate(1073741832) = %v", err)
	}
	if b, _ := enc.Bitrate(); b > 1700000 || b < 256000 {
		t.Fatalf("Bitrate = %d, out of [256000,1700000]", b)
	}
	// Negative and zero bitrates must fail.
	if err := enc.SetBitrate(-12345); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetBitrate(-12345) = %v, want ErrBadArg", err)
	}
	if err := enc.SetBitrate(0); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetBitrate(0) = %v, want ErrBadArg", err)
	}
	// Explicit rates round-trip.
	if err := enc.SetBitrate(500); err != nil {
		t.Fatalf("SetBitrate(500) = %v", err)
	}
	if b, _ := enc.Bitrate(); b != 500 {
		t.Fatalf("Bitrate = %d, want 500", b)
	}
	if err := enc.SetBitrate(256000); err != nil {
		t.Fatalf("SetBitrate(256000) = %v", err)
	}
	if b, _ := enc.Bitrate(); b != 256000 {
		t.Fatalf("Bitrate = %d, want 256000", b)
	}

	// SET/GET_FORCE_CHANNELS: out-of-range values must fail.
	if err := enc.SetForceChannels(-1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetForceChannels(-1) = %v, want ErrBadArg", err)
	}
	if err := enc.SetForceChannels(3); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetForceChannels(3) = %v, want ErrBadArg", err)
	}
	if err := enc.SetForceChannels(1); err != nil {
		t.Fatalf("SetForceChannels(1) = %v", err)
	}
	if f, _ := enc.ForceChannels(); f != 1 {
		t.Fatalf("ForceChannels = %d, want 1", f)
	}
	if err := enc.SetForceChannels(Auto); err != nil {
		t.Fatalf("SetForceChannels(AUTO) = %v", err)
	}

	// SET_BANDWIDTH: out-of-range values must fail.
	if err := enc.SetBandwidth(Bandwidth(-2)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetBandwidth(-2) = %v, want ErrBadArg", err)
	}
	if err := enc.SetBandwidth(BandwidthFullband + 1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetBandwidth(FB+1) = %v, want ErrBadArg", err)
	}
	for _, bw := range []Bandwidth{BandwidthNarrowband, BandwidthFullband, BandwidthWideband, BandwidthMediumband} {
		if err := enc.SetBandwidth(bw); err != nil {
			t.Fatalf("SetBandwidth(%v) = %v", bw, err)
		}
	}
	if err := enc.SetBandwidth(Bandwidth(Auto)); err != nil {
		t.Fatalf("SetBandwidth(AUTO) = %v", err)
	}

	// SET/GET_MAX_BANDWIDTH.
	if err := enc.SetMaxBandwidth(Bandwidth(-2)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetMaxBandwidth(-2) = %v, want ErrBadArg", err)
	}
	if err := enc.SetMaxBandwidth(BandwidthFullband + 1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetMaxBandwidth(FB+1) = %v, want ErrBadArg", err)
	}
	for _, bw := range []Bandwidth{BandwidthNarrowband, BandwidthFullband, BandwidthWideband, BandwidthMediumband} {
		if err := enc.SetMaxBandwidth(bw); err != nil {
			t.Fatalf("SetMaxBandwidth(%v) = %v", bw, err)
		}
	}
	if mb, _ := enc.MaxBandwidth(); mb < BandwidthNarrowband || mb > BandwidthFullband {
		t.Fatalf("MaxBandwidth = %v", mb)
	}

	// SET/GET_DTX, VBR, VBR_CONSTRAINT, INBAND_FEC, PACKET_LOSS_PERC,
	// PREDICTION_DISABLED: boolean round-trips.
	for _, v := range []bool{true, false} {
		if err := enc.SetDTX(v); err != nil {
			t.Fatalf("SetDTX(%v) = %v", v, err)
		}
		if got, _ := enc.DTX(); got != v {
			t.Fatalf("DTX = %v, want %v", got, v)
		}
		if err := enc.SetVBR(v); err != nil {
			t.Fatalf("SetVBR(%v) = %v", v, err)
		}
		if got, _ := enc.VBR(); got != v {
			t.Fatalf("VBR = %v, want %v", got, v)
		}
		if err := enc.SetVBRConstraint(v); err != nil {
			t.Fatalf("SetVBRConstraint(%v) = %v", v, err)
		}
		if got, _ := enc.VBRConstraint(); got != v {
			t.Fatalf("VBRConstraint = %v, want %v", got, v)
		}
		if err := enc.SetInbandFEC(v); err != nil {
			t.Fatalf("SetInbandFEC(%v) = %v", v, err)
		}
		if got, _ := enc.InbandFEC(); got != v {
			t.Fatalf("InbandFEC = %v, want %v", got, v)
		}
		if err := enc.SetPredictionDisabled(v); err != nil {
			t.Fatalf("SetPredictionDisabled(%v) = %v", v, err)
		}
		if got, _ := enc.PredictionDisabled(); got != v {
			t.Fatalf("PredictionDisabled = %v, want %v", got, v)
		}
	}
	// PACKET_LOSS_PERC range.
	if err := enc.SetPacketLossPerc(-1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetPacketLossPerc(-1) = %v, want ErrBadArg", err)
	}
	if err := enc.SetPacketLossPerc(101); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetPacketLossPerc(101) = %v, want ErrBadArg", err)
	}
	for _, p := range []int{100, 0} {
		if err := enc.SetPacketLossPerc(p); err != nil {
			t.Fatalf("SetPacketLossPerc(%d) = %v", p, err)
		}
		if got, _ := enc.PacketLossPerc(); got != p {
			t.Fatalf("PacketLossPerc = %d, want %d", got, p)
		}
	}

	// SET/GET_COMPLEXITY.
	if err := enc.SetComplexity(-1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetComplexity(-1) = %v, want ErrBadArg", err)
	}
	if err := enc.SetComplexity(11); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetComplexity(11) = %v, want ErrBadArg", err)
	}
	for _, c := range []int{0, 10} {
		if err := enc.SetComplexity(c); err != nil {
			t.Fatalf("SetComplexity(%d) = %v", c, err)
		}
		if got, _ := enc.Complexity(); got != c {
			t.Fatalf("Complexity = %d, want %d", got, c)
		}
	}

	// SET/GET_SIGNAL.
	if err := enc.SetSignal(Signal(-12345)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetSignal(-12345) = %v, want ErrBadArg", err)
	}
	if err := enc.SetSignal(SignalMusic); err != nil {
		t.Fatalf("SetSignal(MUSIC) = %v", err)
	}
	if s, _ := enc.Signal(); s != SignalMusic {
		t.Fatalf("Signal = %v, want music", s)
	}
	if err := enc.SetSignal(AutoSignal); err != nil {
		t.Fatalf("SetSignal(AUTO) = %v", err)
	}
	if s, _ := enc.Signal(); s != AutoSignal {
		t.Fatalf("Signal = %v, want auto", s)
	}

	// SET/GET_LSB_DEPTH.
	if err := enc.SetLSBDepth(7); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetLSBDepth(7) = %v, want ErrBadArg", err)
	}
	if err := enc.SetLSBDepth(25); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetLSBDepth(25) = %v, want ErrBadArg", err)
	}
	for _, d := range []int{16, 24} {
		if err := enc.SetLSBDepth(d); err != nil {
			t.Fatalf("SetLSBDepth(%d) = %v", d, err)
		}
		if got, _ := enc.LSBDepth(); got != d {
			t.Fatalf("LSBDepth = %d, want %d", got, d)
		}
	}

	// SET_EXPERT_FRAME_DURATION: every valid value.
	validDurs := []FrameDuration{FrameSize2_5ms, FrameSize5ms, FrameSize10ms,
		FrameSize20ms, FrameSize40ms, FrameSize60ms, FrameSize80ms,
		FrameSize100ms, FrameSize120ms}
	for _, d := range validDurs {
		if err := enc.SetExpertFrameDuration(d); err != nil {
			t.Fatalf("SetExpertFrameDuration(%v) = %v", d, err)
		}
	}
	if err := enc.SetExpertFrameDuration(FrameDuration(0)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetExpertFrameDuration(0) = %v, want ErrBadArg", err)
	}
	if err := enc.SetExpertFrameDuration(FrameDuration(-1)); !errors.Is(err, ErrBadArg) {
		t.Fatalf("SetExpertFrameDuration(-1) = %v, want ErrBadArg", err)
	}
	if err := enc.SetExpertFrameDuration(FrameSize60ms); err != nil {
		t.Fatalf("SetExpertFrameDuration(60ms) = %v", err)
	}
	if err := enc.SetExpertFrameDuration(FrameSizeArg); err != nil {
		t.Fatalf("SetExpertFrameDuration(ARG) = %v", err)
	}

	// RESET_STATE must succeed.
	if err := enc.Reset(); err != nil {
		t.Fatalf("Reset = %v", err)
	}
}
