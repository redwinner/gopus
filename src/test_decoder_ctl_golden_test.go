package opus

// Golden test for the decoder read-back ctls (OPUS_GET_*), compared against
// the C reference produced by tools/silkgen/ctl_dec_harness.c. Regenerate with:
//
//   /tmp/ctl_dec_harness > src/testdata/dec_ctl_golden.txt

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestDecoderCtlGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/dec_ctl_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")

	u := uint32(0x9e3779b9)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }

	var got []string
	line := 0
	run := func(Fs, ch, dur10, bitrate int) {
		t.Helper()
		frameSize := Fs * dur10 / 10000
		enc, err := NewEncoder(Fs, ch, Audio,
			WithBitrate(bitrate), WithVBR(true), WithVBRConstraint(true),
			WithComplexity(7), WithMaxPacketBytes(4000))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d): %v", Fs, ch, err)
		}
		defer enc.Close()
		dec, err := NewDecoder(Fs, ch)
		if err != nil {
			t.Fatalf("NewDecoder(%d, %d): %v", Fs, ch, err)
		}
		defer dec.Close()
		if err := dec.SetComplexity(3); err != nil {
			t.Fatalf("SetComplexity: %v", err)
		}
		for f := 0; f < 6; f++ {
			pcm := make([]int16, ch*frameSize)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			out, samples, err := dec.decodeNative(pkt, frameSize, false, false)
			if err != nil {
				t.Fatalf("line %d: Decode: %v", line, err)
			}
			_ = out
			bw, err := dec.Bandwidth()
			if err != nil {
				t.Fatalf("line %d: GET_BANDWIDTH: %v", line, err)
			}
			dur, err := dec.LastPacketDuration()
			if err != nil {
				t.Fatalf("line %d: GET_LAST_PACKET_DURATION: %v", line, err)
			}
			rng, err := dec.FinalRange()
			if err != nil {
				t.Fatalf("line %d: GET_FINAL_RANGE: %v", line, err)
			}
			pitch, err := dec.Pitch()
			if err != nil {
				t.Fatalf("line %d: GET_PITCH: %v", line, err)
			}
			gain, err := dec.Gain()
			if err != nil {
				t.Fatalf("line %d: GET_GAIN: %v", line, err)
			}
			cplx, err := dec.Complexity()
			if err != nil {
				t.Fatalf("line %d: GET_COMPLEXITY: %v", line, err)
			}
			inv, err := dec.PhaseInversionDisabled()
			if err != nil {
				t.Fatalf("line %d: GET_PHASE_INVERSION_DISABLED: %v", line, err)
			}
			got = append(got, fmt.Sprintf("D %d %d %d %d %d %d %d %d %d %d %d",
				Fs, ch, frameSize, samples, bw, dur, rng, pitch, gain, cplx, b2i(inv)))
			line++
		}
	}

	// CELT-only, SILK-only and hybrid packets, mono and stereo.
	run(48000, 2, 200, 64000)
	run(48000, 1, 200, 64000)
	run(48000, 1, 200, 12000)
	run(16000, 2, 200, 16000)
	run(48000, 2, 600, 96000)
	run(24000, 1, 100, 32000)

	// Multistream: an 8 kHz dual-mono encoder decoded at 48 kHz with three
	// output channels (the third one is muted by the mapping).
	for rcIdx := 0; rcIdx < 3; rcIdx++ {
		frameSize := 160
		menenc, err := NewMultiStreamEncoder(8000, 2, 2, 0, []byte{0, 1}, Audio,
			WithBitrate(32000+rcIdx*16000), WithVBR(rcIdx != 0),
			WithVBRConstraint(true), WithComplexity(7), WithMaxPacketBytes(4000))
		if err != nil {
			t.Fatalf("MS encoder: %v", err)
		}
		mendec, err := NewMultiStreamDecoder(48000, 3, 2, 0, []byte{0, 1, 255})
		if err != nil {
			t.Fatalf("MS decoder: %v", err)
		}
		if err := mendec.SetComplexity(4); err != nil {
			t.Fatalf("MS SetComplexity: %v", err)
		}
		if err := mendec.SetGain(-7); err != nil {
			t.Fatalf("MS SetGain: %v", err)
		}
		for f := 0; f < 4; f++ {
			pcm := make([]int16, 2*frameSize)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := menenc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: MS Encode: %v", line, err)
			}
			out, err := mendec.Decode(pkt, false)
			if err != nil {
				t.Fatalf("line %d: MS Decode: %v", line, err)
			}
			ebw, _ := menenc.Bandwidth()
			ebitrate, _ := menenc.Bitrate()
			erng, _ := menenc.FinalRange()
			bwd, _ := mendec.Bandwidth()
			cplx, _ := mendec.Complexity()
			gain, _ := mendec.Gain()
			dur, _ := mendec.LastPacketDuration()
			drng, _ := mendec.FinalRange()
			got = append(got, fmt.Sprintf("M %d %d %d %d %d %d %d %d %d %d %d %d",
				rcIdx, frameSize, len(out)/3, len(pkt), ebitrate, ebw, bwd,
				erng, drng, cplx, gain, dur))
			line++
		}
		menenc.Close()
		mendec.Close()
	}

	if line != len(want) {
		t.Fatalf("line count %d != %d", line, len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("line %d:\n got  %s\n want %s", i, got[i], want[i])
		}
	}
}
