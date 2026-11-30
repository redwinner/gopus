package opus

// Port of tests/test_opus_encode.c (run_test1) of the reference implementation:
// random encoder/decoder round-trip invariants across every mode, bitrate,
// frame size and VBR setting. The C test fuzzes until the end of a 30 s
// buffer; here each (mode, rate, frame-size, VBR-mode) combination runs a
// fixed, smaller number of frames so the test stays fast, and the
// multistream half runs with a 48 kHz decoder against an 8 kHz encoder, like
// the C test. Deviations from the C evaluation order are noted inline.
//
// The checks are the C ones: every packet must fit in the requested
// max_data_bytes, encode and decode final ranges must agree (also after
// padding), the packet must decode to the encoded duration, and the LBRR/
// PLC path must return at least one 2.5 ms frame.

import (
	"errors"
	"testing"
)

const (
	teMaxPacket    = 1500
	teSamples      = 48000 * 30
	teSSamples     = teSamples / 3
	teMaxFrameSamp = 5760
	// teFramesPerConfig replaces the C test's "encode until the end of the
	// buffer" loop.
	teFramesPerConfig = 20
)

// generateMusic mirrors generate_music: deterministic pseudo-music used by the
// C test.
func generateMusic(buf []int16, length int) {
	var a1, b1, a2, b2, c1, c2, d1, d2, j int32
	for i := 0; i < 2880; i++ {
		buf[i*2] = 0
		buf[i*2+1] = 0
	}
	for i := 2880; i < length; i++ {
		v1 := ((j * ((j >> 12) ^ ((j>>10 | j>>12) & 26 & j >> 7)) & 128) + 128) << 15
		v2 := v1
		r := testRng.next()
		v1 += int32(r & 65535)
		v1 -= int32(r >> 16)
		r = testRng.next()
		v2 += int32(r & 65535)
		v2 -= int32(r >> 16)
		b1 = v1 - a1 + ((b1*61 + 32) >> 6)
		a1 = v1
		b2 = v2 - a2 + ((b2*61 + 32) >> 6)
		a2 = v2
		c1 = (30*(c1+b1+d1) + 32) >> 6
		d1 = b1
		c2 = (30*(c2+b2+d2) + 32) >> 6
		d2 = b2
		v1 = (c1 + 128) >> 8
		v2 = (c2 + 128) >> 8
		if v1 > 32767 {
			v1 = 32767
		} else if v1 < -32768 {
			v1 = -32768
		}
		if v2 > 32767 {
			v2 = 32767
		} else if v2 < -32768 {
			v2 = -32768
		}
		buf[i*2] = int16(v1)
		buf[i*2+1] = int16(v2)
		if i%6 == 0 {
			j++
		}
	}
}

var testRng = &mwcRng{}

func teRand() uint32 { return testRng.next() }

// teConfig is one entry of the C test's modes/rates/frame arrays.
type teConfig struct {
	mode  ForceMode
	rate  int
	frame int
}

var teConfigs = []teConfig{
	{ForceModeSilk, 6000, 960 * 2},
	{ForceModeSilk, 12000, 960},
	{ForceModeSilk, 48000, 480},
	{ForceModeHybrid, 16000, 960},
	{ForceModeHybrid, 32000, 960},
	{ForceModeHybrid, 48000, 960},
	{ForceModeHybrid, 64000, 480},
	{ForceModeCelt, 512000, 960 * 3},
	{ForceModeCelt, 13000, 960 * 3},
	{ForceModeCelt, 24000, 960},
	{ForceModeCelt, 48000, 480},
	{ForceModeCelt, 64000, 240},
	{ForceModeCelt, 96000, 120},
}

func TestOpusEncodeRunTest1(t *testing.T) {
	testRng.rz = 123456789
	testRng.rw = 123456789

	// Invalid multistream encoder configurations must be rejected.
	for i := 0; i < 2; i++ {
		for _, c := range []struct {
			fs, ch, streams, coupled int
			app                      Application
			mapping                  []byte
		}{
			{8000, 2, 2, 0, Application(-5), []byte{0, 1}}, // unknown application
			{8000, 0, 1, 0, VoIP, []byte{0}},
			{44100, 2, 2, 0, VoIP, []byte{0, 1}},
			{8000, 2, 2, 3, VoIP, []byte{0, 1}},
			{8000, 2, -1, 0, VoIP, []byte{0, 1}},
			{8000, 256, 2, 0, VoIP, []byte{0, 1}},
		} {
			if _, err := NewMultiStreamEncoder(c.fs, c.ch, c.streams, c.coupled, c.mapping, c.app); err == nil {
				t.Fatalf("NewMultiStreamEncoder(%d,%d,%d,%d) accepted", c.fs, c.ch, c.streams, c.coupled)
			}
		}
	}

	msenc, err := NewMultiStreamEncoder(8000, 2, 2, 0, []byte{0, 1}, Audio, WithMaxPacketBytes(teMaxPacket))
	if err != nil {
		t.Fatalf("multistream encoder: %v", err)
	}
	defer msenc.Close()
	if _, err := msenc.Bitrate(); err != nil {
		t.Fatalf("multistream GET_BITRATE: %v", err)
	}
	if l, err := msenc.LSBDepth(); err != nil || l < 16 {
		t.Fatalf("multistream GET_LSB_DEPTH = %d, %v", l, err)
	}
	s1, err := msenc.EncoderState(1)
	if err != nil {
		t.Fatalf("GET_ENCODER_STATE(1): %v", err)
	}
	if l1, err := s1.LSBDepth(); err != nil || l1 < 16 {
		t.Fatalf("stream 1 LSB depth = %d, %v", l1, err)
	}
	if _, err := msenc.EncoderState(2); err == nil {
		t.Fatalf("GET_ENCODER_STATE(2) accepted")
	}

	enc, err := NewEncoder(48000, 2, VoIP, WithMaxPacketBytes(teMaxPacket))
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	defer enc.Close()
	dec, err := NewDecoder(48000, 2)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	defer dec.Close()
	msdec, err := NewMultiStreamDecoder(48000, 2, 2, 0, []byte{0, 1})
	if err != nil {
		t.Fatalf("NewMultiStreamDecoder: %v", err)
	}
	defer msdec.Close()
	msdecErr, err := NewMultiStreamDecoder(48000, 3, 2, 0, []byte{0, 1, 255})
	if err != nil {
		t.Fatalf("NewMultiStreamDecoder(err): %v", err)
	}
	defer msdecErr.Close()

	var decErr [10]*Decoder
	rates := []int{48000, 48000, 24000, 24000, 16000, 16000, 12000, 12000, 8000, 8000}
	chs := []int{2, 1, 2, 1, 2, 1, 2, 1, 2, 1}
	for i := range decErr {
		d, err := NewDecoder(rates[i], chs[i])
		if err != nil {
			t.Fatalf("decoder %d: %v", i, err)
		}
		defer d.Close()
		decErr[i] = d
	}

	in := make([]int16, teSamples*2)
	generateMusic(in, teSamples)

	if err := enc.SetBandwidth(Auto); err != nil {
		t.Fatalf("SET_BANDWIDTH(AUTO): %v", err)
	}
	if err := enc.SetForceMode(ForceMode(-2)); err != ErrBadArg {
		t.Fatalf("SET_FORCE_MODE(-2) = %v, want ErrBadArg", err)
	}
	if _, err := enc.Encode(in[:500*2]); !errors.Is(err, ErrBadArg) {
		t.Fatalf("Encode(500 samples) = %v, want ErrBadArg", err)
	}

	frames := 0
	msFrames := 0
	for rc := 0; rc < 3; rc++ {
		if err := enc.SetVBR(rc < 2); err != nil {
			t.Fatalf("SET_VBR: %v", err)
		}
		if err := enc.SetVBRConstraint(rc == 1); err != nil {
			t.Fatalf("SET_VBR_CONSTRAINT: %v", err)
		}
		if err := enc.SetInbandFEC(rc == 0); err != nil {
			t.Fatalf("SET_INBAND_FEC: %v", err)
		}
		for j, cfg := range teConfigs {
			rate := cfg.rate + int(teRand()%uint32(cfg.rate))
			i := 0
			count := 0
			for f := 0; f < teFramesPerConfig; f++ {
				frameSize := cfg.frame

				if teRand()&255 == 0 {
					if err := enc.Reset(); err != nil {
						t.Fatalf("encoder reset: %v", err)
					}
					if err := dec.Reset(); err != nil {
						t.Fatalf("decoder reset: %v", err)
					}
					if teRand()&1 != 0 {
						if err := decErr[teRand()&1].Reset(); err != nil {
							t.Fatalf("decErr reset: %v", err)
						}
					}
				}
				if teRand()&127 == 0 {
					if err := decErr[teRand()&1].Reset(); err != nil {
						t.Fatalf("decErr reset: %v", err)
					}
				}
				if teRand()%10 == 0 {
					if err := enc.SetComplexity(int(teRand() % 11)); err != nil {
						t.Fatalf("SET_COMPLEXITY: %v", err)
					}
				}
				if teRand()%50 == 0 {
					if err := dec.Reset(); err != nil {
						t.Fatalf("decoder reset: %v", err)
					}
				}
				if err := enc.SetInbandFEC(rc == 0); err != nil {
					t.Fatalf("SET_INBAND_FEC: %v", err)
				}
				if err := enc.SetForceMode(cfg.mode); err != nil {
					t.Fatalf("SET_FORCE_MODE: %v", err)
				}
				if err := enc.SetDTX(teRand()&1 != 0); err != nil {
					t.Fatalf("SET_DTX: %v", err)
				}
				if err := enc.SetBitrate(rate); err != nil {
					t.Fatalf("SET_BITRATE: %v", err)
				}
				fc := 1
				if cfg.rate >= 64000 {
					fc = 2
				}
				if err := enc.SetForceChannels(fc); err != nil {
					t.Fatalf("SET_FORCE_CHANNELS: %v", err)
				}
				if err := enc.SetComplexity((count >> 2) % 11); err != nil {
					t.Fatalf("SET_COMPLEXITY: %v", err)
				}
				lp := int(teRand()&15) & int(teRand()%15)
				if err := enc.SetPacketLossPerc(lp); err != nil {
					t.Fatalf("SET_PACKET_LOSS_PERC(%d): %v", lp, err)
				}
				var bw Bandwidth
				switch cfg.mode {
				case ForceModeSilk:
					bw = BandwidthNarrowband + Bandwidth(teRand()%3)
				case ForceModeHybrid:
					bw = BandwidthSuperWideband + Bandwidth(teRand()&1)
				default:
					bw = BandwidthNarrowband + Bandwidth(teRand()%5)
					if bw == BandwidthMediumband {
						bw += 3
					}
				}
				if err := enc.SetBandwidth(bw); err != nil {
					t.Fatalf("SET_BANDWIDTH(%d): %v", bw, err)
				}

				if i+frameSize > teSamples {
					break
				}
				pkt, err := enc.Encode(in[i*2 : (i+frameSize)*2])
				if err != nil {
					t.Fatalf("rc=%d j=%d f=%d: Encode(%d): %v", rc, j, f, frameSize, err)
				}
				if len(pkt) < 1 || len(pkt) > teMaxPacket {
					t.Fatalf("rc=%d j=%d: packet length %d, want 1..%d", rc, j, len(pkt), teMaxPacket)
				}
				encFR, err := enc.FinalRange()
				if err != nil {
					t.Fatalf("GET_FINAL_RANGE(enc): %v", err)
				}
				unpad := false
				if teRand()&3 == 0 {
					pkt, err = PacketPad(pkt, len(pkt)+1)
					if err != nil {
						t.Fatalf("PacketPad(+1): %v", err)
					}
				}
				if teRand()&7 == 0 {
					pkt, err = PacketPad(pkt, len(pkt)+256)
					if err != nil {
						t.Fatalf("PacketPad(+256): %v", err)
					}
				}
				if teRand()&3 == 0 {
					pkt, err = PacketUnpad(pkt)
					if err != nil {
						t.Fatalf("PacketUnpad: %v", err)
					}
					unpad = true
				}
				_, n, err := dec.decodeNative(pkt, teMaxFrameSamp, false, false)
				if err != nil {
					t.Fatalf("rc=%d j=%d: decode: %v", rc, j, err)
				}
				if n != frameSize {
					t.Fatalf("rc=%d j=%d: decoded %d samples, want %d", rc, j, n, frameSize)
				}
				decFR, err := dec.FinalRange()
				if err != nil {
					t.Fatalf("GET_FINAL_RANGE(dec): %v", err)
				}
				_ = unpad
				if encFR != decFR {
					t.Fatalf("rc=%d j=%d: final ranges differ: enc %08x dec %08x", rc, j, encFR, decFR)
				}

				// LBRR decode from a fresh-ish decoder and the PLC/FEC path.
				fec := teRand()&3 != 0
				if _, n, err := decErr[0].decodeNative(pkt, frameSize, fec, false); err != nil {
					t.Fatalf("rc=%d j=%d: LBRR decode: %v", rc, j, err)
				} else if n != frameSize {
					t.Fatalf("rc=%d j=%d: LBRR decode returned %d samples, want %d", rc, j, n, frameSize)
				}
				var lost []byte
				if teRand()&3 == 0 {
					lost = nil
				} else {
					lost = pkt
				}
				fec2 := teRand()&7 != 0
				if _, n, err := decErr[1].decodeNative(lost, teMaxFrameSamp, fec2, false); err != nil {
					t.Fatalf("rc=%d j=%d: PLC/FEC decode: %v", rc, j, err)
				} else if n < 120 {
					t.Fatalf("rc=%d j=%d: PLC/FEC decode returned %d samples, want >= 120", rc, j, n)
				}
				i += frameSize
				count++
				frames++
			}
		}
	}

	// Multistream half of run_test1: an 8 kHz 2-stream dual-mono encoder with a
	// 48 kHz decoder (so the decoded duration is 6x the frame size), which also
	// exercises the resampler on the decode side.
	for rc := 0; rc < 3; rc++ {
		if err := msenc.SetVBR(rc < 2); err != nil {
			t.Fatalf("MS SET_VBR: %v", err)
		}
		if err := msenc.SetVBRConstraint(rc == 1); err != nil {
			t.Fatalf("MS SET_VBR_CONSTRAINT: %v", err)
		}
		if err := msenc.SetInbandFEC(rc == 0); err != nil {
			t.Fatalf("MS SET_INBAND_FEC: %v", err)
		}
		for j, cfg := range teMSConfigs {
			if err := msenc.SetInbandFEC(rc == 0 && j == 1); err != nil {
				t.Fatalf("MS SET_INBAND_FEC: %v", err)
			}
			if err := msenc.SetForceMode(cfg.mode); err != nil {
				t.Fatalf("MS SET_FORCE_MODE: %v", err)
			}
			rate := cfg.rate + int(teRand()%uint32(cfg.rate))
			if err := msenc.SetDTX(teRand()&1 != 0); err != nil {
				t.Fatalf("MS SET_DTX: %v", err)
			}
			if err := msenc.SetBitrate(rate); err != nil {
				t.Fatalf("MS SET_BITRATE: %v", err)
			}
			i, count := 0, 0
			for f := 0; f < teFramesPerConfig; f++ {
				pred, err := msenc.PredictionDisabled()
				if err != nil {
					t.Fatalf("MS GET_PREDICTION_DISABLED: %v", err)
				}
				limit := 4
				if pred {
					limit = 11
				}
				r := int(teRand() & 15)
				if err := msenc.SetPredictionDisabled(r < limit); err != nil {
					t.Fatalf("MS SET_PREDICTION_DISABLED: %v", err)
				}
				frameSize := cfg.frame
				if err := msenc.SetComplexity((count >> 2) % 11); err != nil {
					t.Fatalf("MS SET_COMPLEXITY: %v", err)
				}
				lp := int(teRand()&15) & int(teRand()%15)
				if err := msenc.SetPacketLossPerc(lp); err != nil {
					t.Fatalf("MS SET_PACKET_LOSS_PERC: %v", err)
				}
				if teRand()&255 == 0 {
					if err := msenc.Reset(); err != nil {
						t.Fatalf("MS encoder reset: %v", err)
					}
					if err := msdec.Reset(); err != nil {
						t.Fatalf("MS decoder reset: %v", err)
					}
					if teRand()&3 != 0 {
						if err := msdecErr.Reset(); err != nil {
							t.Fatalf("MS err decoder reset: %v", err)
						}
					}
				}
				if teRand()&255 == 0 {
					if err := msdecErr.Reset(); err != nil {
						t.Fatalf("MS err decoder reset: %v", err)
					}
				}
				if i+frameSize > teSamples {
					break
				}
				pkt, err := msenc.Encode(in[i*2 : (i+frameSize)*2])
				if err != nil {
					t.Fatalf("MS rc=%d j=%d f=%d: Encode(%d): %v", rc, j, f, frameSize, err)
				}
				if len(pkt) < 1 || len(pkt) > teMaxPacket {
					t.Fatalf("MS rc=%d j=%d: packet length %d", rc, j, len(pkt))
				}
				encFR, err := msenc.FinalRange()
				if err != nil {
					t.Fatalf("MS GET_FINAL_RANGE(enc): %v", err)
				}
				if teRand()&3 == 0 {
					pkt, err = MultistreamPacketPad(pkt, len(pkt)+1, 2)
					if err != nil {
						t.Fatalf("MS MultistreamPacketPad(+1): %v", err)
					}
				}
				if teRand()&7 == 0 {
					pkt, err = MultistreamPacketPad(pkt, len(pkt)+256, 2)
					if err != nil {
						t.Fatalf("MS MultistreamPacketPad(+256): %v", err)
					}
				}
				if teRand()&3 == 0 {
					pkt, err = MultistreamPacketUnpad(pkt, 2)
					if err != nil {
						t.Fatalf("MS MultistreamPacketUnpad: %v", err)
					}
				}
				out, err := msdec.Decode(pkt, false)
				if err != nil {
					t.Fatalf("MS rc=%d j=%d: Decode: %v", rc, j, err)
				}
				if got := len(out) / 2; got != frameSize*6 {
					t.Fatalf("MS rc=%d j=%d: decoded %d samples, want %d", rc, j, got, frameSize*6)
				}
				decFR, err := msdec.FinalRange()
				if err != nil {
					t.Fatalf("MS GET_FINAL_RANGE(dec): %v", err)
				}
				if encFR != decFR {
					t.Fatalf("MS rc=%d j=%d: final ranges differ: enc %08x dec %08x", rc, j, encFR, decFR)
				}
				var lost []byte
				// A PLC call on a decoder that has not decoded anything yet
				// conceals its initial frame size (Fs/400), so keep the first
				// frame of every configuration a real packet.
				if teRand()&63 == 0 && f > 0 {
					lost = nil
				} else {
					lost = pkt
				}
				fec := teRand()&3 != 0
				out2, err := msdecErr.Decode(lost, fec)
				if err != nil {
					t.Fatalf("MS rc=%d j=%d: err Decode: %v", rc, j, err)
				}
				if got := len(out2) / 3; lost != nil && got != frameSize*6 {
					t.Fatalf("MS rc=%d j=%d f=%d: err decoded %d samples, want %d", rc, j, f, got, frameSize*6)
				} else if lost == nil && got < 120 {
					// A concealed multistream packet yields the decoder's
					// current frame size, which may still be the duration of
					// an earlier configuration.
					t.Fatalf("MS rc=%d j=%d f=%d: PLC returned %d samples, want >= 120", rc, j, f, got)
				}
				i += frameSize
				count++
				msFrames++
			}
		}
	}

	t.Logf("encoded and decoded %d single-stream and %d multistream frames", frames, msFrames)
}

// teMSConfigs is the multistream half of the C test's modes/rates/frame arrays.
var teMSConfigs = []teConfig{
	{ForceModeSilk, 4000, 160},
	{ForceModeSilk, 12000, 160},
	{ForceModeSilk, 32000, 80},
	{ForceModeSilk, 8000, 160},
	{ForceModeSilk, 16000, 160},
	{ForceModeSilk, 32000, 80},
	{ForceModeSilk, 48000, 40},
	{ForceModeSilk, 88000, 20},
	{ForceModeCelt, 4000, 160},
	{ForceModeCelt, 12000, 160},
	{ForceModeCelt, 32000, 80},
	{ForceModeCelt, 8000, 160},
	{ForceModeCelt, 16000, 160},
	{ForceModeCelt, 32000, 80},
	{ForceModeCelt, 48000, 40},
	{ForceModeCelt, 288000, 20},
}

// teFrameSizeEnum mirrors get_frame_size_enum.
func teFrameSizeEnum(frameSize, fs int) FrameDuration {
	switch frameSize {
	case fs / 400:
		return FrameSize2_5ms
	case fs / 200:
		return FrameSize5ms
	case fs / 100:
		return FrameSize10ms
	case fs / 50:
		return FrameSize20ms
	case fs / 25:
		return FrameSize40ms
	case 3 * fs / 50:
		return FrameSize60ms
	case 4 * fs / 50:
		return FrameSize80ms
	case 5 * fs / 50:
		return FrameSize100ms
	case 6 * fs / 50:
		return FrameSize120ms
	}
	panic("unreachable frame size")
}

// TestOpusEncodeFuzzSettings is a port of fuzz_encoder_settings: random
// encoder parameters, then a short encode/decode round trip. The C test
// re-encodes the whole 30 s buffer for every setting change; here every
// setting encodes 10 frames so the test stays fast.
func TestOpusEncodeFuzzSettings(t *testing.T) {
	testRng.rz = 987654321
	testRng.rw = 987654321
	pick := func(n int) int { return int(teRand() % uint32(n)) }

	samplingRates := []int{8000, 12000, 16000, 24000, 48000}
	channels := []int{1, 2}
	applications := []Application{Audio, VoIP, RestrictedLowDelay}
	bitrates := []int{6000, 12000, 16000, 24000, 32000, 48000, 64000, 96000, 510000, Auto, BitrateMax}
	forceChannels := []int{Auto, Auto, 1, 2}
	useVBR := []bool{false, true, true}
	vbrConstraints := []bool{false, true, true}
	complexities := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	maxBandwidths := []Bandwidth{BandwidthNarrowband, BandwidthMediumband, BandwidthWideband,
		BandwidthSuperWideband, BandwidthFullband, BandwidthFullband}
	signals := []Signal{Auto, Auto, SignalVoice, SignalMusic}
	inbandFECs := []bool{false, false, true}
	packetLoss := []int{0, 1, 2, 5}
	lsbDepths := []int{8, 24}
	predictionDisabled := []bool{false, false, true}
	useDTX := []bool{false, true}
	frameSizesMsX2 := []int{5, 10, 20, 40, 80, 120, 160, 200, 240}

	in := make([]int16, teSSamples)
	generateMusic(in, teSSamples/2)

	const numEncoders = 8
	const numSettingChanges = 20
	const framesPerSetting = 10
	rounds := 0
	for i := 0; i < numEncoders; i++ {
		fs := samplingRates[pick(len(samplingRates))]
		ch := channels[pick(len(channels))]
		app := applications[pick(len(applications))]
		dec, err := NewDecoder(fs, ch)
		if err != nil {
			t.Fatalf("NewDecoder(%d, %d): %v", fs, ch, err)
		}
		defer dec.Close()
		enc, err := NewEncoder(fs, ch, app, WithMaxPacketBytes(teMaxPacket))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d, %v): %v", fs, ch, app, err)
		}
		for j := 0; j < numSettingChanges; j++ {
			bitrate := bitrates[pick(len(bitrates))]
			forceChannel := forceChannels[pick(len(forceChannels))]
			vbr := useVBR[pick(len(useVBR))]
			vbrConstraint := vbrConstraints[pick(len(vbrConstraints))]
			complexity := complexities[pick(len(complexities))]
			maxBW := maxBandwidths[pick(len(maxBandwidths))]
			sig := signals[pick(len(signals))]
			fec := inbandFECs[pick(len(inbandFECs))]
			pktLoss := packetLoss[pick(len(packetLoss))]
			lsb := lsbDepths[pick(len(lsbDepths))]
			predDisabled := predictionDisabled[pick(len(predictionDisabled))]
			dtx := useDTX[pick(len(useDTX))]
			msX2 := frameSizesMsX2[pick(len(frameSizesMsX2))]
			frameSize := msX2 * fs / 2000
			frameEnum := teFrameSizeEnum(frameSize, fs)
			if forceChannel > ch {
				forceChannel = ch
			}
			for _, set := range []error{
				enc.SetBitrate(bitrate),
				enc.SetForceChannels(forceChannel),
				enc.SetVBR(vbr),
				enc.SetVBRConstraint(vbrConstraint),
				enc.SetComplexity(complexity),
				enc.SetMaxBandwidth(maxBW),
				enc.SetSignal(sig),
				enc.SetInbandFEC(fec),
				enc.SetPacketLossPerc(pktLoss),
				enc.SetLSBDepth(lsb),
				enc.SetPredictionDisabled(predDisabled),
				enc.SetDTX(dtx),
				enc.SetExpertFrameDuration(frameEnum),
			} {
				if set != nil {
					t.Fatalf("encoder %d setting %d (%d Hz, %d ch, %v, %d bps, frame %d/%d ms): %v",
						i, j, fs, ch, app, bitrate, msX2, 2, set)
				}
			}
			sampCount := 0
			for f := 0; f < framesPerSetting; f++ {
				if sampCount+frameSize > teSSamples/2 {
					break
				}
				pkt, err := enc.Encode(in[sampCount*ch : (sampCount+frameSize)*ch])
				if err != nil {
					t.Fatalf("fuzz %d/%d: Encode: %v", i, j, err)
				}
				if len(pkt) < 1 || len(pkt) > teMaxPacket {
					t.Fatalf("fuzz %d/%d: packet length %d", i, j, len(pkt))
				}
				out, err := dec.Decode(pkt, false)
				if err != nil {
					t.Fatalf("fuzz %d/%d: Decode: %v", i, j, err)
				}
				if got := len(out) / ch; got != frameSize {
					t.Fatalf("fuzz %d/%d: decoded %d samples, want %d", i, j, got, frameSize)
				}
				sampCount += frameSize
				rounds++
			}
		}
		enc.Close()
	}
	t.Logf("ran %d encode/decode rounds across %d encoders", rounds, numEncoders)
}
