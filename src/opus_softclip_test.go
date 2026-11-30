package opus

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"
)

// Golden files in testdata/ are produced by testdata/softclip_gen.c, which
// calls the real opus_pcm_soft_clip_impl from the scalar float libopus build
// and carries verbatim copies of smooth_fade and the decode_gain loop.

type goldenReader struct {
	t *testing.T
	r *bytes.Reader
}

func newGoldenReader(t *testing.T, name string) *goldenReader {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return &goldenReader{t: t, r: bytes.NewReader(b)}
}

func (g *goldenReader) more() bool { return g.r.Len() > 0 }

func (g *goldenReader) i32() int {
	var v int32
	if err := binary.Read(g.r, binary.LittleEndian, &v); err != nil {
		g.t.Fatalf("golden i32: %v", err)
	}
	return int(v)
}

func (g *goldenReader) f32s(n int) []float32 {
	v := make([]float32, n)
	if err := binary.Read(g.r, binary.LittleEndian, v); err != nil {
		g.t.Fatalf("golden f32s: %v", err)
	}
	return v
}

func cmpBits(t *testing.T, what string, got, want []float32) bool {
	t.Helper()
	for i := range want {
		if math.Float32bits(got[i]) != math.Float32bits(want[i]) {
			t.Errorf("%s[%d]: got %08x (%g) want %08x (%g)", what, i,
				math.Float32bits(got[i]), got[i], math.Float32bits(want[i]), want[i])
			return false
		}
	}
	return true
}

func TestSoftClipGolden(t *testing.T) {
	g := newGoldenReader(t, "softclip_golden.bin")
	cases, clipped := 0, 0
	for g.more() {
		N, C := g.i32(), g.i32()
		memIn := g.f32s(C)
		in := g.f32s(N * C)
		memWant := g.f32s(C)
		want := g.f32s(N * C)

		pcm := append([]float32(nil), in...)
		mem := append([]float32(nil), memIn...)
		softClip(pcm, N, C, mem)
		ok := cmpBits(t, "pcm", pcm, want) && cmpBits(t, "declip_mem", mem, memWant)
		if !ok {
			t.Fatalf("case %d (N=%d C=%d) mismatch", cases, N, C)
		}
		for i := range in {
			if in[i] != want[i] {
				clipped++
				break
			}
		}
		cases++
	}
	if cases == 0 || clipped < cases/4 {
		t.Fatalf("golden coverage too weak: cases=%d modified=%d", cases, clipped)
	}
	t.Logf("%d softclip cases, %d modified the signal", cases, clipped)
}

func TestSoftClipInvalidArgs(t *testing.T) {
	x := []float32{3, -3}
	mem := []float32{0}
	softClip(x, 0, 1, mem)
	softClip(x, 2, 0, mem)
	softClip(x, 2, 1, nil)
	softClip(nil, 2, 1, mem)
	if x[0] != 3 || x[1] != -3 {
		t.Fatalf("invalid-argument calls must not touch pcm: %v", x)
	}
}

func TestSmoothFadeGolden(t *testing.T) {
	g := newGoldenReader(t, "smoothfade_golden.bin")
	cases := 0
	for g.more() {
		Fs, ov, C := g.i32(), g.i32(), g.i32()
		win := g.f32s(120)
		in1 := g.f32s(ov * C)
		in2 := g.f32s(ov * C)
		want := g.f32s(ov * C)
		out := make([]float32, ov*C)
		smoothFade(in1, in2, out, ov, C, win, Fs)
		if !cmpBits(t, "out", out, want) {
			t.Fatalf("case %d (Fs=%d overlap=%d C=%d) mismatch", cases, Fs, ov, C)
		}
		cases++
	}
	if cases == 0 {
		t.Fatal("no golden cases")
	}
}

func TestApplyDecodeGainGolden(t *testing.T) {
	g := newGoldenReader(t, "decodegain_golden.bin")
	cases := 0
	for g.more() {
		gain := g.i32()
		in := g.f32s(64)
		want := g.f32s(64)
		pcm := append([]float32(nil), in...)
		applyDecodeGain(pcm, 64, gain)
		if !cmpBits(t, "pcm", pcm, want) {
			t.Fatalf("gain %d mismatch", gain)
		}
		cases++
	}
	if cases == 0 {
		t.Fatal("no golden cases")
	}
	// Zero gain leaves the signal untouched.
	x := []float32{0.5, -0.25}
	applyDecodeGain(x, 2, 0)
	if x[0] != 0.5 || x[1] != -0.25 {
		t.Fatalf("zero gain modified pcm: %v", x)
	}
}
