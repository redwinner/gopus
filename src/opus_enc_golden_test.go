package opus

// Bit-exact verification of the top-level encoder in CELT-only mode against
// the C reference (tools/silkgen/opus_enc_harness.c, public API only): the
// packet bytes, the final range and the frame length must all match.
//
// The configuration matrix spans complexity 5 (tonality analysis off) and 7/9
// (analysis on), so both paths are compared.

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestOpusEncodeGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/opus_enc_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")

	u := uint32(0x12345678)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }

	fsList := []int{48000, 24000, 16000, 8000}
	dur10List := []int{25, 100, 200} // tenths of a millisecond: 2.5/10/20 ms
	bitrates := []int{32000, 64000, Auto, 12000}
	vbrs := []bool{true, false, true, true}
	cplxs := []int{5, 7, 9, 9}
	apps := []Application{RestrictedCelt, RestrictedLowDelay, RestrictedSilk, Audio, VoIP}

	type encCase struct{ app, Fs, ch, dur10, ci, resetAfter, brA, brB int }
	var cases []encCase
	for ai := 0; ai < 2; ai++ {
		for _, Fs := range fsList {
			for ch := 1; ch <= 2; ch++ {
				for _, dur10 := range dur10List {
					for ci := 0; ci < 3; ci++ {
						cases = append(cases, encCase{ai, Fs, ch, dur10, ci, 0, 0, 0})
					}
				}
			}
		}
	}
	// Long frames: 40 ms (2 sub-frames) and 120 ms (6 sub-frames).
	for ai := 0; ai < 2; ai++ {
		for _, Fs := range []int{48000, 16000} {
			for ch := 1; ch <= 2; ch++ {
				for _, dur10 := range []int{400, 1200} {
					for ci := 1; ci < 3; ci++ {
						cases = append(cases, encCase{ai, Fs, ch, dur10, ci, 0, 0, 0})
					}
				}
			}
		}
	}
	// Restricted SILK (SILK-only mode, 10/20/60 ms frames).
	for _, Fs := range []int{48000, 16000} {
		for ch := 1; ch <= 2; ch++ {
			for _, dur10 := range []int{100, 200, 600} {
				for ci := 0; ci < 3; ci++ {
					cases = append(cases, encCase{2, Fs, ch, dur10, ci, 0, 0, 0})
				}
			}
		}
	}
	// 120 ms SILK (2 x 60 ms sub-frames through the repacketizer, VBR only).
	for _, Fs := range []int{48000, 16000} {
		for ch := 1; ch <= 2; ch++ {
			cases = append(cases, encCase{2, Fs, ch, 1200, 2, 0, 0, 0})
		}
	}
	// Audio application: the mode comes from the automatic mode selection.
	for _, c := range []struct{ Fs, ch, dur10, ci int }{
		{48000, 1, 200, 0},
		{48000, 1, 200, 1},
		{48000, 1, 200, 2},
		{48000, 2, 200, 2},
		{16000, 1, 200, 2},
		{48000, 1, 600, 2},
		// Low rates make the Audio application choose SILK-only at 48 kHz.
		{48000, 1, 200, 3},
		{48000, 2, 200, 3},
		{16000, 1, 200, 3},
		{48000, 1, 600, 3},
		{48000, 1, 100, 3},
	} {
		cases = append(cases, encCase{3, c.Fs, c.ch, c.dur10, c.ci, 0, 0, 0})
	}
	// VoIP application (variable high-pass cutoff).
	for _, c := range []struct{ Fs, ch, dur10, ci int }{
		{48000, 1, 200, 3},
		{16000, 1, 200, 3},
		{48000, 1, 600, 3},
		{48000, 1, 100, 3},
		{48000, 2, 200, 3},
		{16000, 2, 200, 3},
		// Hybrid: SILK on the low band, CELT above WB.
		{48000, 1, 200, 2},
		{48000, 2, 200, 2},
		{48000, 1, 600, 2},
		{48000, 1, 100, 2},
		{24000, 1, 200, 2},
		{24000, 2, 200, 2},
	} {
		cases = append(cases, encCase{4, c.Fs, c.ch, c.dur10, c.ci, 0, 0, 0})
	}
	// Mode transitions (SILK<->CELT) with redundancy frames.
	cases = append(cases,
		encCase{3, 48000, 1, 200, 0, 0, 12000, 64000},
		encCase{3, 48000, 1, 200, 0, 0, 64000, 12000},
		encCase{3, 48000, 2, 200, 0, 0, 12000, 64000},
		encCase{3, 16000, 2, 200, 0, 0, 12000, 64000},
		encCase{3, 24000, 1, 200, 0, 0, 12000, 64000},
		encCase{3, 48000, 1, 100, 0, 0, 12000, 64000},
		encCase{4, 48000, 1, 200, 0, 0, 12000, 64000})
	// OPUS_RESET_STATE halfway through the run.
	cases = append(cases,
		encCase{0, 48000, 2, 200, 2, 3, 0, 0},
		encCase{2, 16000, 1, 200, 2, 3, 0, 0},
		encCase{2, 16000, 2, 600, 1, 3, 0, 0},
		encCase{2, 48000, 1, 200, 2, 3, 0, 0})
	// Combinations that used to drift: hybrid CBR, hybrid 40 ms and
	// restricted SILK 48 kHz CBR at 120 ms.
	cases = append(cases,
		encCase{4, 48000, 1, 200, 1, 0, 0, 0},
		encCase{4, 48000, 1, 400, 2, 0, 0, 0},
		encCase{2, 48000, 1, 1200, 1, 0, 0, 0})

	var got []string
	line := 0
	for _, c := range cases {
		app := apps[c.app]
		frameSize := c.Fs * c.dur10 / 10000
		switching := c.brA != 0
		bitrate := bitrates[c.ci]
		if switching {
			bitrate = c.brA
		}
		vbr := true
		if !switching {
			vbr = vbrs[c.ci]
		}
		enc, err := NewEncoder(c.Fs, c.ch, app,
			WithBitrate(bitrate), WithVBR(vbr),
			WithVBRConstraint(true), WithComplexity(cplxs[c.ci]))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d, %v): %v", c.Fs, c.ch, app, err)
		}
		maxDataBytes := enc.maxDataBytesFor(frameSize)
		if switching {
			maxDataBytes = 4000
		}
		if switching {
			if err := enc.SetVBR(true); err != nil {
				t.Fatalf("SetVBR: %v", err)
			}
			if err := enc.SetVBRConstraint(true); err != nil {
				t.Fatalf("SetVBRConstraint: %v", err)
			}
			if err := enc.SetComplexity(9); err != nil {
				t.Fatalf("SetComplexity: %v", err)
			}
		}
		for f := 0; f < 6; f++ {
			if switching {
				bps := c.brA
				if f >= 3 {
					bps = c.brB
				}
				if err := enc.SetBitrate(bps); err != nil {
					t.Fatalf("SetBitrate: %v", err)
				}
			}
			if c.resetAfter > 0 && f == c.resetAfter {
				if err := enc.Reset(); err != nil {
					t.Fatalf("line %d: Reset: %v", line, err)
				}
			}
			pcm := make([]int16, c.ch*frameSize)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			var sb strings.Builder
			if switching {
				fmt.Fprintf(&sb, "S %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10,
					c.brA, c.brB, f, len(pkt), enc.rangeFinal)
			} else {
				fmt.Fprintf(&sb, "O %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10, c.ci, f,
					len(pkt), maxDataBytes, enc.rangeFinal)
			}
			for _, b := range pkt {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
			line++
		}
		enc.Close()
	}

	// Forced modes (the C harness uses the internal OPUS_SET_FORCE_MODE ctl).
	// modeA applies to the first three frames, modeB to the last three.
	for _, c := range []struct{ app, Fs, ch, dur10, ci, modeA, modeB int }{
		{3, 48000, 1, 200, 2, 1000, 0},
		{3, 48000, 1, 200, 2, 1001, 0},
		{4, 48000, 1, 200, 2, 1002, 0},
		{3, 48000, 2, 200, 2, 1002, 0},
		{3, 16000, 1, 200, 2, 1002, 0},
		{3, 48000, 1, 200, 2, 1000, 1002},
	} {
		app := apps[c.app]
		frameSize := c.Fs * c.dur10 / 10000
		enc, err := NewEncoder(c.Fs, c.ch, app,
			WithBitrate(bitrates[c.ci]), WithVBR(vbrs[c.ci]),
			WithVBRConstraint(true), WithComplexity(cplxs[c.ci]))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d, %v): %v", c.Fs, c.ch, app, err)
		}
		maxDataBytes := enc.maxDataBytesFor(frameSize)
		for f := 0; f < 6; f++ {
			force := c.modeA
			if c.modeB != 0 && f >= 3 {
				force = c.modeB
			}
			if err := enc.SetForceMode(ForceMode(force)); err != nil {
				t.Fatalf("SetForceMode: %v", err)
			}
			pcm := make([]int16, frameSize*c.ch)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "M %d %d %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10,
				c.ci, c.modeA, c.modeB, f, len(pkt), maxDataBytes, enc.rangeFinal)
			for _, b := range pkt {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
			line++
		}
		enc.Close()
	}

	// DTX: active frames followed by digital silence; the generalized DTX
	// (and SILK's own DTX when the analysis is off) emit bare-TOC frames.
	for _, c := range []struct{ app, Fs, ch, dur10, ci, frames, silentFrom int }{
		{3, 48000, 1, 200, 2, 20, 5},
		{3, 48000, 1, 200, 1, 20, 5},
		{4, 16000, 1, 200, 0, 20, 5},
	} {
		app := apps[c.app]
		frameSize := c.Fs * c.dur10 / 10000
		enc, err := NewEncoder(c.Fs, c.ch, app,
			WithBitrate(bitrates[c.ci]), WithVBR(vbrs[c.ci]),
			WithVBRConstraint(true), WithComplexity(cplxs[c.ci]), WithDTX(true))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d, %v): %v", c.Fs, c.ch, app, err)
		}
		maxDataBytes := enc.maxDataBytesFor(frameSize)
		for f := 0; f < c.frames; f++ {
			pcm := make([]int16, frameSize*c.ch)
			if f < c.silentFrom {
				for i := range pcm {
					pcm[i] = int16(int(rnd()%65536) - 32768)
				}
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "D %d %d %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10,
				c.ci, c.frames, c.silentFrom, f, len(pkt), maxDataBytes, enc.rangeFinal)
			for _, b := range pkt {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
			line++
		}
		enc.Close()
	}

	// Extra ctl coverage: in-band FEC, signal hints and LSB depth.
	for _, c := range []struct{ app, Fs, ch, dur10, ci, fec, loss, signal, lsb int }{
		{3, 48000, 1, 200, 2, 1, 20, 0, 0},
		{4, 16000, 1, 200, 2, 1, 30, 0, 0},
		{3, 48000, 2, 200, 2, 1, 10, 0, 0},
		{3, 48000, 1, 200, 2, 0, 0, 3001, 0},
		{3, 48000, 1, 200, 2, 0, 0, 3002, 0},
		{4, 48000, 1, 200, 3, 0, 0, 3002, 0},
		{3, 48000, 1, 200, 2, 0, 0, 0, 8},
		{3, 48000, 1, 100, 2, 0, 0, 0, 8},
		{0, 48000, 1, 200, 2, 0, 0, 0, 8},
	} {
		app := apps[c.app]
		frameSize := c.Fs * c.dur10 / 10000
		enc, err := NewEncoder(c.Fs, c.ch, app,
			WithBitrate(bitrates[c.ci]), WithVBR(vbrs[c.ci]),
			WithVBRConstraint(true), WithComplexity(cplxs[c.ci]))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d, %v): %v", c.Fs, c.ch, app, err)
		}
		if c.fec != 0 {
			if err := enc.SetInbandFEC(true); err != nil {
				t.Fatalf("SetInbandFEC: %v", err)
			}
			if err := enc.SetPacketLossPerc(c.loss); err != nil {
				t.Fatalf("SetPacketLossPerc: %v", err)
			}
		}
		if c.signal != 0 {
			if err := enc.SetSignal(Signal(c.signal)); err != nil {
				t.Fatalf("SetSignal: %v", err)
			}
		}
		if c.lsb != 0 {
			if err := enc.SetLSBDepth(c.lsb); err != nil {
				t.Fatalf("SetLSBDepth: %v", err)
			}
		}
		maxDataBytes := enc.maxDataBytesFor(frameSize)
		for f := 0; f < 6; f++ {
			pcm := make([]int16, frameSize*c.ch)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "X %d %d %d %d %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch,
				c.dur10, c.ci, c.fec, c.loss, c.signal, c.lsb, f, len(pkt), maxDataBytes,
				enc.rangeFinal)
			for _, b := range pkt {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
			line++
		}
		enc.Close()
	}

	// Frame durations the main matrix does not cover (CELT-only only).
	for _, c := range []struct{ app, Fs, ch, dur10, ci int }{
		{0, 48000, 1, 50, 1},
		{0, 48000, 2, 50, 2},
		{0, 48000, 1, 800, 1},
		{0, 48000, 2, 800, 2},
		{0, 48000, 1, 1000, 1},
		{0, 48000, 2, 1000, 2},
		{1, 48000, 2, 800, 2},
		// 12 kHz API rate, which the main matrix skips.
		{0, 12000, 1, 200, 1},
		{0, 12000, 2, 200, 2},
		{2, 12000, 1, 200, 2},
		{3, 12000, 1, 200, 2},
		{4, 12000, 2, 100, 2},
	} {
		app := apps[c.app]
		frameSize := c.Fs * c.dur10 / 10000
		enc, err := NewEncoder(c.Fs, c.ch, app,
			WithBitrate(bitrates[c.ci]), WithVBR(vbrs[c.ci]),
			WithVBRConstraint(true), WithComplexity(cplxs[c.ci]))
		if err != nil {
			t.Fatalf("NewEncoder(%d, %d, %v): %v", c.Fs, c.ch, app, err)
		}
		maxDataBytes := enc.maxDataBytesFor(frameSize)
		for f := 0; f < 6; f++ {
			pcm := make([]int16, frameSize*c.ch)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "O %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10,
				c.ci, f, len(pkt), maxDataBytes, enc.rangeFinal)
			for _, b := range pkt {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got = append(got, sb.String())
			line++
		}
		enc.Close()
	}

	// Explicit packet budget (`max_data_bytes`): the cap binds for the given
	// bitrate and frame size, so maxDataBytesFor returns exactly the cap for
	// VBR and min(bitrate budget, cap) for CBR.
	for _, c := range []struct {
		app, Fs, ch, dur10, bitrate, vbr, cap int
	}{
		{0, 48000, 2, 600, 512000, 1, 1500},
		{0, 48000, 2, 600, 512000, 0, 1500},
		{0, 48000, 1, 200, 128000, 1, 500},
		{0, 48000, 2, 200, 256000, 0, 600},
		{0, 48000, 1, 200, 64000, 1, 40},
		{3, 48000, 2, 600, 256000, 1, 1500},
	} {
		app := apps[c.app]
		frameSize := c.Fs * c.dur10 / 10000
		enc, err := NewEncoder(c.Fs, c.ch, app,
			WithBitrate(c.bitrate), WithVBR(c.vbr == 1),
			WithVBRConstraint(true), WithComplexity(9),
			WithMaxPacketBytes(c.cap))
		if err != nil {
			t.Fatalf("NewEncoder(cap %d): %v", c.cap, err)
		}
		maxDataBytes := enc.maxDataBytesFor(frameSize)
		for f := 0; f < 6; f++ {
			pcm := make([]int16, frameSize*c.ch)
			for i := range pcm {
				pcm[i] = int16(int(rnd()%65536) - 32768)
			}
			pkt, err := enc.Encode(pcm)
			if err != nil {
				t.Fatalf("line %d: Encode: %v", line, err)
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "C %d %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10,
				c.bitrate, c.vbr, c.cap, f, len(pkt), maxDataBytes)
			got = append(got, sb.String())
			// The reference line carries the final range in place of the
			// token this port prints, so rebuild it below instead.
			sb.Reset()
			fmt.Fprintf(&sb, "C %d %d %d %d %d %d %d %d %d %d", c.app, c.Fs, c.ch, c.dur10,
				c.bitrate, c.vbr, c.cap, f, len(pkt), enc.rangeFinal)
			for _, b := range pkt {
				fmt.Fprintf(&sb, " %02x", b)
			}
			got[len(got)-1] = sb.String()
			line++
		}
		enc.Close()
	}

	if line != len(want) {
		t.Fatalf("line count %d != %d", line, len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			gt, wt := strings.Fields(got[i]), strings.Fields(want[i])
			var diffs []string
			for j := 0; j < len(gt) && j < len(wt); j++ {
				if gt[j] != wt[j] {
					diffs = append(diffs, fmt.Sprintf("%d:%s/%s", j, gt[j], wt[j]))
					if len(diffs) > 6 {
						break
					}
				}
			}
			t.Fatalf("line %d (%s): tokens differ: %s", i, strings.Join(wt[:9], " "), strings.Join(diffs, " "))
		}
	}
}
