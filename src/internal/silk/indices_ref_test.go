package silk

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Compares gainsDequant, decodePitch and stereoMSToLR against output of a C
// harness linked against libopus (see /tmp/silkh/ref.c). Skipped when the
// reference file is absent.
func TestAgainstCReference(t *testing.T) {
	data, err := os.ReadFile("/tmp/silkh/ref.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string
	u := uint32(12345)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u >> 8 }

	prev := int8(10)
	for it := 0; it < 500; it++ {
		var ind [4]int8
		nb := 4
		if it&2 != 0 {
			nb = 2
		}
		cond := it & 1
		ind[0] = int8(rnd() % 64)
		for k := 1; k < 4; k++ {
			ind[k] = int8(rnd() % 41)
		}
		var g [4]int32
		gainsDequant(g[:], ind[:], &prev, cond, nb)
		s := fmt.Sprintf("G %d", prev)
		for k := 0; k < nb; k++ {
			s += fmt.Sprintf(" %d", g[k])
		}
		got = append(got, s)
	}
	for _, fs := range []int{8, 12, 16} {
		for nbi := 0; nbi < 2; nbi++ {
			nb := 4
			if nbi == 1 {
				nb = 2
			}
			var cs uint32
			switch {
			case fs == 8 && nb == 4:
				cs = 11
			case fs == 8:
				cs = 3
			case nb == 4:
				cs = 34
			default:
				cs = 12
			}
			for it := 0; it < 100; it++ {
				li := rnd() % uint32(16*fs+1)
				ci := rnd() % cs
				var lags [4]int
				decodePitch(int16(li), int8(ci), lags[:], fs, nb)
				s := fmt.Sprintf("P %d %d %d %d", fs, nb, li, ci)
				for k := 0; k < nb; k++ {
					s += fmt.Sprintf(" %d", lags[k])
				}
				got = append(got, s)
			}
		}
	}
	for _, fs := range []int{8, 12, 16} {
		for it := 0; it < 20; it++ {
			fl := fs * 20
			x1 := make([]int16, 322)
			x2 := make([]int16, 322)
			var st stereoDecState
			var p [2]int32
			for i := 0; i < fl+2; i++ {
				x1[i] = int16(rnd()%65536 - 32768)
				x2[i] = int16(rnd()%65536 - 32768)
				if it&1 != 0 {
					x1[i] /= 8
					x2[i] /= 8
				}
			}
			for i := 0; i < 2; i++ {
				st.predPrevQ13[i] = int16(int32(rnd()%16384) - 8192)
				st.sMid[i] = int16(rnd()%65536 - 32768)
				st.sSide[i] = int16(rnd()%65536 - 32768)
				p[i] = int32(rnd()%16384) - 8192
			}
			stereoMSToLR(&st, x1, x2, p[:], fs, fl)
			var s1, s2 int64
			for i := 0; i < fl+2; i++ {
				s1 = (s1*31 + int64(x1[i])) % 1000000007
				s2 = (s2*31 + int64(x2[i])) % 1000000007
			}
			got = append(got, fmt.Sprintf("S %d %d %d %d %d %d %d %d %d", fs, s1, s2,
				st.predPrevQ13[0], st.predPrevQ13[1], st.sMid[0], st.sMid[1], st.sSide[0], st.sSide[1]))
		}
	}
	if len(got) != len(want) {
		t.Fatalf("line count %d != %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("line %d:\n got  %s\n want %s", i, got[i], want[i])
		}
	}
}
