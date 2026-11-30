// Golden bit-exact test for silkEncode (silk/enc_API.c), compared against a C
// harness linked against a non-FMA libopus build (see
// tools/silkgen/silk_encode_harness.c). Skipped when the reference is absent.
package silk

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/redwinner/gopus/internal/celt"
)

type encAPIConfig struct {
	fs, channels, payloadMs, bitrate, cbr, complexity, fec, dtx, loss int
	// Hybrid-style extras: SILK's share of a hybrid packet.
	maxBits, canSwitch, minInt, desInt int
	// Rate change from packet 5 on (0 = none).
	bitrateB int
}

var encAPIConfigs = []encAPIConfig{
	{8000, 1, 20, 10000, 1, 10, 0, 0, 0, 0, 0, 0, 0, 0},
	{16000, 1, 20, 24000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0},
	{16000, 1, 10, 20000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0},
	{16000, 2, 20, 32000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0},
	{16000, 1, 60, 20000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0},
	{48000, 1, 20, 48000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0},
	{16000, 1, 20, 24000, 0, 10, 1, 0, 10, 0, 0, 0, 0, 0},
	{16000, 1, 20, 24000, 0, 10, 0, 1, 0, 0, 0, 0, 0, 0},
	// SILK's share of a 48 kHz hybrid frame (see opus_encode_frame_native).
	{48000, 1, 20, 31300, 0, 9, 0, 0, 0, 5220, 0, 16000, 16000, 0},
	// Mid-stream rate change (as in a SILK/CELT mode transition).
	{48000, 1, 20, 12000, 0, 9, 0, 0, 0, 0, 0, 0, 0, 63600},
}

// setupEncAPIControl mirrors setup_control() in the C harness.
func setupEncAPIControl(c *encAPIConfig) *EncControl {
	desired := int32(16000)
	if c.fs == 8000 {
		desired = 8000
	}
	if c.desInt != 0 {
		desired = int32(c.desInt)
	}
	minimum := int32(8000)
	if c.minInt != 0 {
		minimum = int32(c.minInt)
	}
	maxBits := 100000
	if c.maxBits != 0 {
		maxBits = c.maxBits
	}
	return &EncControl{
		NChannelsAPI:              int32(c.channels),
		NChannelsInternal:         int32(c.channels),
		APISampleRate:             int32(c.fs),
		MaxInternalSampleRate:     16000,
		MinInternalSampleRate:     minimum,
		DesiredInternalSampleRate: desired,
		PayloadSizeMs:             c.payloadMs,
		BitRate:                   int32(c.bitrate),
		PacketLossPercentage:      c.loss,
		Complexity:                c.complexity,
		UseInBandFEC:              c.fec,
		UseDTX:                    c.dtx,
		UseCBR:                    c.cbr,
		MaxBits:                   maxBits,
		OpusCanSwitch:             c.canSwitch,
	}
}

// encodePacket runs one silkEncode call and returns the printed line suffix.
func encodePacket(t *testing.T, psEnc *Encoder, ctrl *EncControl, samples []float32,
	nSamples, prefillFlag int) (ret int, nBytesOut int32, tell int, buf []byte) {
	t.Helper()
	buf = make([]byte, 1500)
	rc := celt.NewRangeEncoder(buf)
	nBytesOut = 1500
	ret = silkEncode(psEnc, ctrl, samples, nSamples, rc, &nBytesOut, prefillFlag, 1)
	rc.EncDone()
	return ret, nBytesOut, rc.Tell(), buf[:rc.RangeBytes()]
}

func TestSilkEncodeGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/enc_api_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string
	e := &encGoldenEnv{u: 0xDEADBEEF}

	for ci := range encAPIConfigs {
		c := &encAPIConfigs[ci]
		var psEnc Encoder
		ctrl := setupEncAPIControl(c)
		InitEncoder(&psEnc, c.channels, 0, ctrl)
		ctrl = setupEncAPIControl(c)

		var sb strings.Builder
		fmt.Fprintf(&sb, "C %d %d %d %d %d %d %d %d %d %d %d %d %d %d", c.fs, c.channels, c.payloadMs,
			c.bitrate, c.cbr, c.complexity, c.fec, c.dtx, c.loss, c.maxBits, c.canSwitch,
			c.minInt, c.desInt, c.bitrateB)
		got = append(got, sb.String())

		nSamples := c.fs / 1000 * c.payloadMs
		samples := make([]float32, nSamples*c.channels)
		v := float32(0)
		for pkt := 0; pkt < 10; pkt++ {
			for i := 0; i < nSamples*c.channels; i++ {
				if c.dtx != 0 && pkt >= 5 {
					v = 0
					samples[i] = 0
				} else {
					v = mulF32(0.9, v) + mulF32(0.4, encFrand(e))
					samples[i] = 0.2 * v
				}
			}
			if c.bitrateB != 0 && pkt >= 5 {
				ctrl.BitRate = int32(c.bitrateB)
			}
			ret, nBytesOut, tell, buf := encodePacket(t, &psEnc, ctrl, samples, nSamples, 0)
			sb.Reset()
			fmt.Fprintf(&sb, "E %d %d %d %d %d %d %d %d %d", ci, pkt, ret, nBytesOut, tell,
				ctrl.InternalSampleRate, ctrl.SignalType, ctrl.Offset, ctrl.StereoWidthQ14)
			for _, b := range buf {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
		}
	}

	// Prefill: two 10 ms prefill calls followed by two regular packets.
	for pf := 1; pf <= 2; pf++ {
		c := &encAPIConfigs[1]
		var psEnc Encoder
		ctrl := setupEncAPIControl(c)
		InitEncoder(&psEnc, c.channels, 0, ctrl)
		ctrl = setupEncAPIControl(c)

		var sb strings.Builder
		fmt.Fprintf(&sb, "P %d %d %d %d", pf, c.fs, c.channels, c.payloadMs)
		got = append(got, sb.String())

		nPrefill := c.fs / 100
		samples := make([]float32, c.fs/1000*c.payloadMs*c.channels)
		v := float32(0)
		for pkt := 0; pkt < 4; pkt++ {
			isPrefill := pkt < 2
			n := nPrefill
			if !isPrefill {
				n = c.fs / 1000 * c.payloadMs
			}
			for i := 0; i < n*c.channels; i++ {
				v = mulF32(0.9, v) + mulF32(0.4, encFrand(e))
				samples[i] = 0.2 * v
			}
			prefillFlag := 0
			if isPrefill {
				prefillFlag = pf
			}
			ret, nBytesOut, tell, buf := encodePacket(t, &psEnc, ctrl, samples, n, prefillFlag)
			sb.Reset()
			fmt.Fprintf(&sb, "F %d %d %d %d %d %d %d %d", pf, pkt, ret, nBytesOut, tell,
				ctrl.InternalSampleRate, ctrl.SignalType, ctrl.Offset)
			for _, b := range buf {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
		}
	}

	if len(got) != len(want) {
		t.Fatalf("line count %d != %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("line %d:\n got  %s\n want %s", i, clip(got[i]), clip(want[i]))
		}
	}
}

// clip shortens a golden line for readable failure output.
func clip(s string) string {
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}
