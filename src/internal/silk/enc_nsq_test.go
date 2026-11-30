// Bit-exactness test for the integer NSQ ports (silk/NSQ.c and
// silk/NSQ_del_dec.c) against golden data produced by the C library
// (/tmp/b_scalar/libopus.a, harness in /tmp/nsqharness/harness.c).
package silk

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The input generators below must match harness.c exactly.
func gHistXq(i, c int) int   { return ((i*37+c*11)%2001) - 1000 }
func gHistShp(i, c int) int  { return ((i*101+c*7)%200001) - 100000 }
func gInputPCM(f, i, c int) int {
	return ((i*53+f*17+c*29)%40001) - 20000
}
func gPred(i, c int) int  { return ((i*997 + c*13) % 6001) - 3000 }
func gLtp(i, c int) int   { return ((i*613 + c*17) % 4097) - 2048 }
func gAr(i, c int) int    { return ((i*419 + c*19) % 8193) - 4096 }
func gSlpc(i, c int) int  { return ((i*7331 + c*23) % 200001) - 100000 }
func gSar2(i, c int) int  { return ((i*173 + c*31) % 20001) - 10000 }
func gHarm(i, c int) int  { return (i*1499 + c*41) % 16385 }
func gTilt(i, c int) int  { return ((i*653 + c*43) % 6001) - 3000 }
func gLfMa(i, c int) int  { return ((i*211 + c*47) % 16385) - 8192 }
func gLfAr(i, c int) int  { return ((i*223 + c*53) % 16385) - 8192 }
func gLfArState(c int) int { return ((c * 3571) % 100001) - 50000 }
func gDiffState(c int) int { return ((c * 2791) % 100001) - 50000 }
func gSeed(c int) int      { return c & 3 }
func gGain0(c int) int     { return 65536 + ((c*271)%10001) - 5000 }
func gRandSeed(c int) int  { return ((c * 199) % 2001) - 1000 }
func gLagPrev(fs, c int) int { return 4*fs + ((c*61)%(10*fs)) }
func gPitch(i, fs, c int) int {
	base := 4*fs + ((c * 61) % (10 * fs))
	jitter := ((i*7 + c*3) % 7) - 3
	v := base + jitter
	if v < 4*fs {
		v = 4 * fs
	}
	if v > 16*fs {
		v = 16 * fs
	}
	return v
}
func gGain(i, c int) int {
	v := 65536 + (((i*1223 + c*37) % 20001) - 8000)
	if v < 4096 {
		v = 4096
	}
	return v
}

func intsMatch(t *testing.T, caseNo int, what string, got, want []int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("case %d: %s length %d != %d", caseNo, what, len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("case %d: %s[%d] = %d, want %d", caseNo, what, i, got[i], want[i])
		}
	}
}

func runNSQGoldenCase(t *testing.T, c map[string][]int) {
	get := func(k string) int { return c[k][0] }

	algo := get("algo")
	fs := get("fs_khz")
	nb := get("nb_subfr")
	sub := get("subfr_length")
	frameLength := get("frame_length")
	ltpMem := get("ltp_mem_length")
	shaping := get("shaping_lpc_order")
	predict := get("predict_lpc_order")
	nStates := get("n_states")
	warping := get("warping_q16")
	lambdaQ10 := get("lambda_q10")
	ltpScale := get("ltp_scale_q14")
	signalType := get("signal_type")
	offsetType := get("quant_offset_type")
	interp := get("nlsf_interp_coef_q2")
	seed := get("seed")
	caseNo := get("case")

	enc := encoderState{}
	enc.ltpMemLength = ltpMem
	enc.frameLength = frameLength
	enc.subfrLength = sub
	enc.nbSubfr = nb
	enc.shapingLPCOrder = shaping
	enc.predictLPCOrder = predict
	enc.nStatesDelayedDecision = nStates
	enc.warpingQ16 = warping

	var sq nsqState
	sq.lagPrev = get("init_lag_prev")
	sq.prevGainQ16 = int32(get("init_prev_gain_q16"))
	sq.randSeed = int32(get("init_rand_seed"))
	sq.sLFARShpQ14 = int32(get("init_lf_ar"))
	sq.sDiffShpQ14 = int32(get("init_diff"))
	for i := 0; i < nsqLPCBufLength; i++ {
		sq.sLPCQ14[i] = int32(gSlpc(i, caseNo))
	}
	for i := 0; i < maxShapeLPCOrder; i++ {
		sq.sAR2Q14[i] = int32(gSar2(i, caseNo))
	}
	for i := 0; i < ltpMem; i++ {
		sq.xq[i] = int16(gHistXq(i, caseNo))
		sq.sLTPShpQ14[i] = int32(gHistShp(i, caseNo))
	}

	indices := SideInfoIndices{}
	indices.Seed = int8(seed)
	indices.SignalType = int8(signalType)
	indices.QuantOffsetType = int8(offsetType)
	indices.NLSFInterpCoefQ2 = int8(interp)

	var predCoefQ12 [2 * maxLPCOrder]int16
	for i := range predCoefQ12 {
		predCoefQ12[i] = int16(gPred(i, caseNo))
	}
	var ltpCoefQ14 [ltpOrder * maxNbSubfr]int16
	for i := range ltpCoefQ14 {
		ltpCoefQ14[i] = int16(gLtp(i, caseNo))
	}
	var arQ13 [maxNbSubfr * maxShapeLPCOrder]int16
	for i := range arQ13 {
		arQ13[i] = int16(gAr(i, caseNo))
	}
	var gainsQ16 [maxNbSubfr]int32
	var harmQ14, tiltQ14 [maxNbSubfr]int
	var lfShpQ14 [maxNbSubfr]int32
	var pitchL [maxNbSubfr]int
	for i := 0; i < nb; i++ {
		gainsQ16[i] = int32(gGain(i, caseNo))
		harmQ14[i] = gHarm(i, caseNo)
		tiltQ14[i] = gTilt(i, caseNo)
		lfShpQ14[i] = int32(uint32(gLfAr(i, caseNo))<<16 | uint32(gLfMa(i, caseNo))&0xFFFF)
		if signalType == typeUnvoiced {
			pitchL[i] = 0
		} else {
			pitchL[i] = gPitch(i, fs, caseNo)
		}
	}

	pulses := make([]int8, frameLength)
	x16 := make([]int16, frameLength)
	outXq := make([][]int, 2)
	outPulses := make([][]int, 2)

	for frame := 0; frame < 2; frame++ {
		for i := 0; i < frameLength; i++ {
			x16[i] = int16(gInputPCM(frame, i, caseNo))
		}
		if algo == 0 {
			nsq(&enc, &sq, &indices, x16, pulses, predCoefQ12[:], ltpCoefQ14[:], arQ13[:],
				harmQ14[:], tiltQ14[:], lfShpQ14[:], gainsQ16[:], pitchL[:], lambdaQ10, ltpScale)
		} else {
			nsqDelDec(&enc, &sq, &indices, x16, pulses, predCoefQ12[:], ltpCoefQ14[:], arQ13[:],
				harmQ14[:], tiltQ14[:], lfShpQ14[:], gainsQ16[:], pitchL[:], lambdaQ10, ltpScale)
		}
		outPulses[frame] = make([]int, frameLength)
		outXq[frame] = make([]int, frameLength)
		for i := 0; i < frameLength; i++ {
			outPulses[frame][i] = int(pulses[i])
			outXq[frame][i] = int(sq.xq[ltpMem+i])
		}
	}

	intsMatch(t, caseNo, "out_pulses_0", outPulses[0], c["out_pulses_0"])
	intsMatch(t, caseNo, "out_xq_0", outXq[0], c["out_xq_0"])
	intsMatch(t, caseNo, "out_pulses_1", outPulses[1], c["out_pulses_1"])
	intsMatch(t, caseNo, "out_xq_1", outXq[1], c["out_xq_1"])

	if int(indices.Seed) != get("out_seed") {
		t.Fatalf("case %d: out_seed = %d, want %d", caseNo, indices.Seed, get("out_seed"))
	}
	if sq.lagPrev != get("out_lag_prev") {
		t.Fatalf("case %d: out_lag_prev = %d, want %d", caseNo, sq.lagPrev, get("out_lag_prev"))
	}
	if int(sq.prevGainQ16) != get("out_prev_gain_q16") {
		t.Fatalf("case %d: out_prev_gain_q16 = %d, want %d", caseNo, sq.prevGainQ16,
			get("out_prev_gain_q16"))
	}
	if int(sq.sLFARShpQ14) != get("out_lf_ar") {
		t.Fatalf("case %d: out_lf_ar = %d, want %d", caseNo, sq.sLFARShpQ14, get("out_lf_ar"))
	}
	if int(sq.sDiffShpQ14) != get("out_diff") {
		t.Fatalf("case %d: out_diff = %d, want %d", caseNo, sq.sDiffShpQ14, get("out_diff"))
	}
	got := make([]int, nsqLPCBufLength)
	for i := range got {
		got[i] = int(sq.sLPCQ14[i])
	}
	intsMatch(t, caseNo, "out_slpc", got, c["out_slpc"])
	got = make([]int, maxShapeLPCOrder)
	for i := range got {
		got[i] = int(sq.sAR2Q14[i])
	}
	intsMatch(t, caseNo, "out_sar2", got, c["out_sar2"])
	got = make([]int, 8)
	for i := range got {
		got[i] = int(sq.xq[i])
	}
	intsMatch(t, caseNo, "out_xq_hist8", got, c["out_xq_hist8"])
	for i := range got {
		got[i] = int(sq.sLTPShpQ14[i])
	}
	intsMatch(t, caseNo, "out_sltp_shp_hist8", got, c["out_sltp_shp_hist8"])
}

// TestNSQGolden compares nsq / nsqDelDec against the C reference for 96
// configurations (algorithms x sampling rates x signal types x NLSF
// interpolation x quantizer offset x lambda x warping), two frames each.
func TestNSQGolden(t *testing.T) {
	f, err := os.Open("testdata/nsq_golden.txt")
	if err != nil {
		t.Fatalf("open golden: %v", err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)

	var cur map[string][]int
	cases := 0
	for sc.Scan() {
		line := sc.Text()
		if line == "end" {
			if cur != nil {
				runNSQGoldenCase(t, cur)
				cases++
			}
			cur = nil
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if cur == nil {
			cur = make(map[string][]int)
		}
		vals := make([]int, 0, len(fields)-1)
		for _, fld := range fields[1:] {
			v, err := strconv.Atoi(fld)
			if err != nil {
				t.Fatalf("parse %q: %v", line, err)
			}
			vals = append(vals, v)
		}
		cur[fields[0]] = vals
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan golden: %v", err)
	}
	if cases != 96 {
		t.Fatalf("golden file contains %d cases, want 96", cases)
	}
}
