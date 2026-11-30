package celt

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// TestCeltFFTGolden compares the forward complex FFT stage by stage against
// the C reference (`celt_enc_harness fft`): the input after bit-reversal and
// scaling, then the output of each butterfly for all four transforms used by
// the MDCT. This is the test that keeps the forward MDCT bit-exact, which the
// whole encoder relies on for bit-exact payloads.
func TestCeltFFTGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/celt_fft_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string

	m := staticMode48000_960_120
	u := uint32(0xC0FFEE01)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }
	frand := func() float32 { return float32(int(rnd()%2001)-1000) / 1000.0 }
	fhash := func(v []kissFftCpx) uint32 {
		h := uint32(2166136261)
		for _, x := range v {
			h = (h ^ math.Float32bits(x.r)) * 16777619
			h = (h ^ math.Float32bits(x.i)) * 16777619
		}
		return h
	}

	for sh := 0; sh < 4; sh++ {
		st := m.mdct.kfft[sh]
		nfft := st.nfft
		fin := make([]kissFftCpx, nfft)
		for i := range fin {
			fin[i].r = frand()
			fin[i].i = frand()
		}
		fout := make([]kissFftCpx, nfft)
		for i := 0; i < nfft; i++ {
			fout[int(st.bitrev[i])] = kissFftCpx{r: fin[i].r * st.scale, i: fin[i].i * st.scale}
		}
		emit := func(stage int) {
			var sb strings.Builder
			fmt.Fprintf(&sb, "G %d %d %08x", sh, stage, fhash(fout))
			if nfft <= 120 {
				for j := 0; j < nfft; j++ {
					fmt.Fprintf(&sb, " %08x %08x", math.Float32bits(fout[j].r), math.Float32bits(fout[j].i))
				}
			}
			got = append(got, sb.String())
		}
		emit(0)

		var fstride [maxFFTFactors + 1]int
		shift := st.shift
		if shift < 0 {
			shift = 0
		}
		fstride[0] = 1
		L := 0
		mm := 0
		for {
			p := int(st.factors[2*L])
			mm = int(st.factors[2*L+1])
			fstride[L+1] = fstride[L] * p
			L++
			if mm == 1 {
				break
			}
		}
		mm = int(st.factors[2*L-1])
		for i := L - 1; i >= 0; i-- {
			var m2 int
			if i != 0 {
				m2 = int(st.factors[2*i-1])
			} else {
				m2 = 1
			}
			switch int(st.factors[2*i]) {
			case 2:
				kfBfly2(fout, mm, fstride[i])
			case 4:
				kfBfly4(fout, fstride[i]<<uint(shift), st, mm, fstride[i], m2)
			case 3:
				kfBfly3(fout, fstride[i]<<uint(shift), st, mm, fstride[i], m2)
			case 5:
				kfBfly5(fout, fstride[i]<<uint(shift), st, mm, fstride[i], m2)
			}
			emit(L - i)
			mm = m2
		}
	}
	if len(got) != len(want) {
		t.Fatalf("line count %d != %d", len(got), len(want))
	}
	for i := range got {
		if got[i] == want[i] {
			continue
		}
		gt, wt := strings.Fields(got[i]), strings.Fields(want[i])
		tokDiff := 0
		first := -1
		for j := 0; j < len(gt) && j < len(wt); j++ {
			if gt[j] != wt[j] {
				if first < 0 {
					first = j
				}
				tokDiff++
			}
		}
		t.Fatalf("line %d (%s %s %s): %d token diffs, first at %d", i, gt[0], gt[1], gt[2], tokDiff, first)
	}
}
