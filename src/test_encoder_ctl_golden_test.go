package opus

// Golden test for the encoder read-back ctls (OPUS_GET_*), compared against
// the C reference produced by tools/silkgen/ctl_harness.c. Regenerate with:
//
//   /tmp/ctl_harness > src/testdata/enc_ctl_golden.txt

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestEncoderCtlGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/enc_ctl_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")

	u := uint32(0x12345678)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }
	apps := []Application{Audio, VoIP, RestrictedLowDelay, RestrictedCelt}
	bitrates := []int{Auto, BitrateMax, 64000}
	dur10List := []int{25, 100, 200, 600, 1200}

	var got []string
	line := 0
	for ai, app := range apps {
		for _, bitrate := range bitrates {
			for _, dur10 := range dur10List {
				for ch := 1; ch <= 2; ch++ {
					frameSize := 48000 * dur10 / 10000
					enc, err := NewEncoder(48000, ch, app, WithMaxPacketBytes(4000))
					if err != nil {
						t.Fatalf("NewEncoder(%v): %v", app, err)
					}
					for _, set := range []error{
						enc.SetBitrate(bitrate),
						enc.SetVBR(false),
						enc.SetVBRConstraint(true),
						enc.SetComplexity(7),
					} {
						if set != nil {
							t.Fatalf("line %d: ctl: %v", line, set)
						}
					}
					for f := 0; f < 3; f++ {
						pcm := make([]int16, ch*frameSize)
						for i := range pcm {
							pcm[i] = int16(int(rnd()%65536) - 32768)
						}
						pkt, err := enc.Encode(pcm)
						if err != nil {
							t.Fatalf("line %d: Encode: %v", line, err)
						}
						rate, err := enc.Bitrate()
						if err != nil {
							t.Fatalf("line %d: GET_BITRATE: %v", line, err)
						}
						bw, err := enc.Bandwidth()
						if err != nil {
							t.Fatalf("line %d: GET_BANDWIDTH: %v", line, err)
						}
						got = append(got, fmt.Sprintf("G %d %d %d %d %d %d %d %d %d %d %d",
							ai, 48000, ch, bitrate, dur10, f, len(pkt), rate, bw,
							enc.Lookahead(), enc.rangeFinal))
						line++
					}
					enc.Close()
				}
			}
		}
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
