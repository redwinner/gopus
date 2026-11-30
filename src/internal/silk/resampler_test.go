package silk

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestResamplerMatchesC compares resampler against output of the C
// silk_resampler (tools/silkgen/resamp_ref.c, stored in testdata) for every
// decoder rate pair, over three consecutive calls so state carry-over is covered.
func TestResamplerMatchesC(t *testing.T) {
	f, err := os.Open("testdata/resampler_golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	fins := []int{8, 12, 16}
	fouts := []int{8, 12, 16, 24, 48}
	var S resamplerState
	var x uint32
	lastA, lastB := -1, -1
	lines := 0

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		fin, _ := strconv.Atoi(fields[0])
		fout, _ := strconv.Atoi(fields[1])
		call, _ := strconv.Atoi(fields[2])
		outLen, _ := strconv.Atoi(fields[3])
		if len(fields) != 4+outLen {
			t.Fatalf("bad golden line for %d->%d call %d", fin, fout, call)
		}
		a, b := -1, -1
		for i, v := range fins {
			if v == fin {
				a = i
			}
		}
		for i, v := range fouts {
			if v == fout {
				b = i
			}
		}
		if a != lastA || b != lastB {
			if r := resamplerInit(&S, int32(fin*1000), int32(fout*1000), 0); r != 0 {
				t.Fatalf("init %d->%d failed", fin, fout)
			}
			x = uint32(12345 + 7*a + 13*b)
			lastA, lastB = a, b
		}
		inLen := fin * 20
		in := make([]int16, inLen)
		for i := range in {
			x = x*196314165 + 907633515
			in[i] = int16(x >> 16)
			if call == 2 {
				if (x>>16)&1 != 0 {
					in[i] = 32767
				} else {
					in[i] = -32768
				}
			}
		}
		out := make([]int16, outLen)
		resampler(&S, out, in, int32(inLen))
		for i := 0; i < outLen; i++ {
			want, _ := strconv.Atoi(fields[4+i])
			if int(out[i]) != want {
				t.Fatalf("%dk->%dk call %d: sample %d = %d, want %d", fin, fout, call, i, out[i], want)
			}
		}
		lines++
	}
	if lines != 45 {
		t.Fatalf("expected 45 golden lines, got %d", lines)
	}
}
