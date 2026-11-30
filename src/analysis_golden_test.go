package opus

// Bit-exact verification of the tonality analysis against the C reference
// (tools/silkgen/analysis_harness.c, which includes analysis.c directly and
// drives run_analysis / tonality_get_info the way opus_encode_native does).
// Every AnalysisInfo field is compared as a float bit pattern, plus the state
// that feeds the next frame (counts, ring buffer positions, energy trackers)
// and the MLP input vector, so that a drift is caught at the frame and the
// feature where it appears.
//
// The PCM generator mirrors next_sample() in the harness exactly: integer LCG
// noise, a square tone and a quiet segment, with the float-path input pushed
// past +-1 to reach the downmix_float clamp.

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func f32bits(x float32) uint32 { return math.Float32bits(x) }

type analysisSiggen struct {
	u     uint32
	phase uint32
}

// nextSample mirrors next_sample() in analysis_harness.c.
func (g *analysisSiggen) nextSample(fs, frameIndex int) int16 {
	var typ int
	switch {
	case frameIndex < 4:
		typ = 0 // digital silence
	case frameIndex < 20:
		typ = 1 // loud noise
	case frameIndex < 30:
		typ = 2 // 1.2 kHz square tone plus a little noise
	default:
		typ = 3 // quiet noise
	}
	g.u = g.u*1664525 + 1013904223
	r := g.u >> 16
	noise := int(r) - 32768
	var v int
	switch typ {
	case 0:
		v = 0
	case 1:
		v = noise
	case 2:
		period := fs / 1200
		half := period / 2
		if period < 2 {
			period = 2
			half = 1
		}
		ph := g.phase % uint32(period)
		g.phase = (g.phase + 1) % uint32(period)
		if ph < uint32(half) {
			v = 12000
		} else {
			v = -12000
		}
		v += noise / 16
	default:
		v = noise / 512
		if g.phase&256 != 0 {
			v += 3
		} else {
			v -= 3
		}
		g.phase++
	}
	return int16(v)
}

type analysisConfig struct {
	cfg                                       int
	fs, ch, dur, useFloat, lsb, nframes, seed int
}

func analyzeConfigFrames(t *testing.T, c analysisConfig) ([]string, [][]uint32) {
	t.Helper()
	frameSize := c.fs / c.dur
	var st tonalityAnalysisState
	tonalityAnalysisInit(&st, int32(c.fs))
	gen := analysisSiggen{u: uint32(c.seed)}
	downmix := downmixRes(c.useFloat != 0)

	var aLines []string
	var fLines [][]uint32
	for frame := 0; frame < c.nframes; frame++ {
		pcm := make([]float32, frameSize*c.ch)
		for k := range pcm {
			pcm[k] = float32(gen.nextSample(c.fs, frame)) * (1.0 / 32768.0)
			if c.useFloat != 0 && frame >= 4 && frame < 20 {
				pcm[k] *= 2
			}
		}
		var features []float32
		analysisFeatureDebug = func(f []float32) { features = append([]float32(nil), f...) }
		var info analysisInfo
		runAnalysis(&st, pcm, frameSize, frameSize, 0, -2, c.ch, int32(c.fs), c.lsb, downmix, &info)
		analysisFeatureDebug = nil

		var fields []string
		addInt := func(v int) { fields = append(fields, strconv.Itoa(v)) }
		addBits := func(v float32) { fields = append(fields, fmt.Sprintf("%08x", f32bits(v))) }

		addInt(info.valid)
		addBits(info.tonality)
		addBits(info.tonalitySlope)
		addBits(info.noisiness)
		addBits(info.activity)
		addBits(info.musicProb)
		addBits(info.musicProbMin)
		addBits(info.musicProbMax)
		addInt(info.bandwidth)
		addBits(info.activityProbability)
		addBits(info.maxPitchRatio)
		for _, v := range info.leakBoost {
			addInt(int(v))
		}
		addInt(st.count)
		addInt(st.eCount)
		addInt(st.writePos)
		addInt(st.readPos)
		addInt(st.readSubframe)
		addInt(st.analysisOffset)
		addInt(st.memFill)
		addInt(st.prevBandwidth)
		addBits(st.Etracker)
		addBits(st.lowECount)
		addBits(st.prevTonality)
		addBits(st.hpEnerAccum)
		aLines = append(aLines, fmt.Sprintf("A %d %d %s", c.cfg, frame, strings.Join(fields, " ")))

		if features == nil {
			fLines = append(fLines, nil)
			continue
		}
		bits := make([]uint32, len(features))
		for i, v := range features {
			bits[i] = f32bits(v)
		}
		fLines = append(fLines, bits)
	}
	return aLines, fLines
}

func TestAnalysisGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/analysis_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")

	type want struct {
		a []string
		f [][]uint32
	}
	wants := map[int]*want{}
	var order []int
	var cur *want
	for li, l := range lines {
		f := strings.Fields(l)
		switch f[0] {
		case "C":
			if len(f) != 9 {
				t.Fatalf("line %d: bad config line", li+1)
			}
			c := analysisConfig{}
			vals := []*int{&c.cfg, &c.fs, &c.ch, &c.dur, &c.useFloat, &c.lsb, &c.nframes, &c.seed}
			for i, dst := range vals {
				n, err := strconv.Atoi(f[i+1])
				if err != nil {
					t.Fatalf("line %d: %v", li+1, err)
				}
				*dst = n
			}
			cur = &want{}
			wants[c.cfg] = cur
			order = append(order, c.cfg)
			configs[c.cfg] = c
		case "A":
			if cur == nil {
				t.Fatalf("line %d: frame before config", li+1)
			}
			cur.a = append(cur.a, l)
			cur.f = append(cur.f, nil)
		case "F":
			if cur == nil || len(cur.a) == 0 {
				t.Fatalf("line %d: features before frame", li+1)
			}
			bits := make([]uint32, 0, 25)
			for _, s := range f[3:] {
				n, err := strconv.ParseUint(s, 16, 32)
				if err != nil {
					t.Fatalf("line %d: %v", li+1, err)
				}
				bits = append(bits, uint32(n))
			}
			cur.f[len(cur.f)-1] = bits
		default:
			t.Fatalf("line %d: unknown record %q", li+1, f[0])
		}
	}
	if len(order) == 0 {
		t.Fatal("golden file has no configs")
	}

	for _, cfg := range order {
		c := configs[cfg]
		w := wants[cfg]
		aLines, fLines := analyzeConfigFrames(t, c)
		if len(aLines) != len(w.a) {
			t.Fatalf("cfg %d: got %d frames, want %d", cfg, len(aLines), len(w.a))
		}
		for k := range w.a {
			if fLines[k] != nil {
				wf := w.f[k]
				if len(wf) != len(fLines[k]) {
					t.Fatalf("cfg %d frame %d: %d features, want %d", cfg, k, len(fLines[k]), len(wf))
				}
				for i := range wf {
					if fLines[k][i] != wf[i] {
						t.Errorf("cfg %d frame %d: feature %d is %08x, want %08x",
							cfg, k, i, fLines[k][i], wf[i])
					}
				}
			}
			if aLines[k] == w.a[k] {
				continue
			}
			gf := strings.Fields(aLines[k])
			wfl := strings.Fields(w.a[k])
			bad := -1
			for j := range wfl {
				if j >= len(gf) || gf[j] != wfl[j] {
					bad = j
					break
				}
			}
			t.Fatalf("cfg %d frame %d differs at field %d: got %q want %q\n got: %s\nwant: %s",
				cfg, k, bad, fieldAt(gf, bad), fieldAt(wfl, bad), aLines[k], w.a[k])
		}
	}
}

// configs is filled from the golden file's C records.
var configs = map[int]analysisConfig{}

func fieldAt(f []string, i int) string {
	if i < 0 || i >= len(f) {
		return "<missing>"
	}
	return f[i]
}
