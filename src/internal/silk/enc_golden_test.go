// Golden bit-exact test for the SILK encoder helpers, compared against a C
// harness linked against libopus (see /tmp/silke/harness.c). Skipped when the
// reference file is absent.
package silk

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/redwinner/gopus/internal/celt"
)

type encGoldenEnv struct {
	u uint32
}

func (e *encGoldenEnv) rnd() uint32 { e.u = e.u*1664525 + 1013904223; return e.u }

// encFrand mirrors frand() in the C harness.
func encFrand(e *encGoldenEnv) float32 {
	return float32(int(e.rnd()%2001)-1000) / 1000.0
}

// encAR1 mirrors ar1() in the C harness.
func encAR1(e *encGoldenEnv, out []float32, rho float32) {
	v := float32(0)
	for i := range out {
		v = rho*v + (1.0-rho)*encFrand(e)
		out[i] = v
	}
}

// encPulsesCtx is a minimal stand-in for the encoder-state fields used by
// encodeIndices. The real silk package uses encoderState from enc_structs.go;
// this test constructs one directly.
func TestEncGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/enc_golden.txt")
	if err != nil {
		data, err = os.ReadFile("/tmp/silke/ref.txt")
	}
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string
	e := &encGoldenEnv{u: 0x12345678}

	// --- P: encodePulses ---
	pCases := [][3]int{{0, 0, 80}, {0, 0, 160}, {1, 0, 160}, {2, 0, 160}, {2, 1, 160}, {2, 0, 240}, {2, 1, 320}, {1, 1, 320}, {0, 1, 120}, {2, 0, 120}}
	for _, c := range pCases {
		st, qo, fl := c[0], c[1], c[2]
		var pulses [352]int8
		for i := 0; i < fl; i++ {
			pulses[i] = int8(int(e.rnd())%17 - 8)
		}
		buf := make([]byte, 600)
		rc := celt.NewRangeEncoder(buf)
		encodePulses(rc, st, qo, pulses[:], fl)
		rc.EncDone()
		var sb strings.Builder
		fmt.Fprintf(&sb, "P %d %d %d %d", st, qo, fl, rc.RangeBytes())
		for i := 0; i < int(rc.RangeBytes()); i++ {
			fmt.Fprintf(&sb, " %02x", buf[i])
		}
		fmt.Fprintf(&sb, " %d", rc.Tell())
		got = append(got, sb.String())
	}

	// --- I/L: encodeIndices ---
	conds := []int{0, 2}
	for ci := 0; ci < 2; ci++ {
		cond := conds[ci]
		for it := 0; it < 12; it++ {
			ps := encoderState{}
			ps.nbSubfr = 4
			ps.fsKHz = 16
			ps.predictLPCOrder = 16
			ps.psNLSFCB = &nlsfCBWB
			ps.pitchLagLowBitsICDF = uniform8ICDF[:]
			ps.pitchContourICDF = pitchContourICDF[:]
			ps.ecPrevSignalType = int(e.rnd() % 3)
			ps.ecPrevLagIndex = int16(e.rnd() % 200)
			var ix SideInfoIndices
			ix.SignalType = int8(e.rnd() % 3)
			ix.QuantOffsetType = int8(e.rnd() % 2)
			for k := 0; k < 4; k++ {
				ix.GainsIndices[k] = int8(e.rnd() % 41)
			}
			ix.NLSFIndices[0] = int8(e.rnd() % 32)
			for k := 1; k <= 16; k++ {
				ix.NLSFIndices[k] = int8(int(e.rnd())%21 - 10)
			}
			ix.NLSFInterpCoefQ2 = int8(e.rnd() % 5)
			if ix.SignalType == typeVoiced {
				ix.LagIndex = int16(e.rnd() % 200)
				ix.ContourIndex = int8(e.rnd() % 34)
				ix.PERIndex = int8(e.rnd() % 3)
				for k := 0; k < 4; k++ {
					ix.LTPIndex[k] = int8(e.rnd() % uint32(8<<ix.PERIndex))
				}
				ix.LTPScaleIndex = int8(e.rnd() % 3)
			}
			ix.Seed = int8(e.rnd() % 4)
			ps.indices = ix
			ps.ecPrevSignalType = int(e.rnd() % 3)
			buf := make([]byte, 600)
			rc := celt.NewRangeEncoder(buf)
			encodeIndices(&ps, rc, 0, 0, cond)
			rc.EncDone()
			var sb strings.Builder
			fmt.Fprintf(&sb, "I %d %d %d %d", cond, ps.ecPrevSignalType, ps.ecPrevLagIndex, rc.RangeBytes())
			for i := 0; i < int(rc.RangeBytes()); i++ {
				fmt.Fprintf(&sb, " %02x", buf[i])
			}
			fmt.Fprintf(&sb, " %d", rc.Tell())
			got = append(got, sb.String())

			// LBRR variant using indicesLBRR[1]; LBRR requires typeOffset>=2.
			ixL := ix
			if 2*int(ixL.SignalType)+int(ixL.QuantOffsetType) < 2 {
				ixL.SignalType = typeVoiced
				ixL.QuantOffsetType = 0
			}
			ps.indicesLBRR[1] = ixL
			buf2 := make([]byte, 600)
			rc2 := celt.NewRangeEncoder(buf2)
			encodeIndices(&ps, rc2, 1, 1, cond)
			rc2.EncDone()
			var sb2 strings.Builder
			fmt.Fprintf(&sb2, "L %d %d %d %d", cond, ps.ecPrevSignalType, ps.ecPrevLagIndex, rc2.RangeBytes())
			for i := 0; i < int(rc2.RangeBytes()); i++ {
				fmt.Fprintf(&sb2, " %02x", buf2[i])
			}
			fmt.Fprintf(&sb2, " %d", rc2.Tell())
			got = append(got, sb2.String())
		}
	}

	// --- G: gainsQuant ---
	for it := 0; it < 20; it++ {
		nb := 4
		if it&1 != 0 {
			nb = 2
		}
		cond := (it >> 1) & 1
		var ind [4]int8
		var g [4]int32
		prev := int8(e.rnd() % 64)
		for k := 0; k < nb; k++ {
			g[k] = int32(e.rnd()%(1<<28)) + 1
		}
		gainsQuant(ind[:], g[:], &prev, cond, nb)
		var sb strings.Builder
		fmt.Fprintf(&sb, "G %d %d %d", nb, cond, prev)
		for k := 0; k < nb; k++ {
			fmt.Fprintf(&sb, " %d %d", ind[k], g[k])
		}
		fmt.Fprintf(&sb, " id=%d", gainsID(ind[:], nb))
		got = append(got, sb.String())
	}

	// --- LTP: quantLTPGains ---
	for it := 0; it < 20; it++ {
		nb := 4
		if it&1 != 0 {
			nb = 2
		}
		subfrLen := 40
		if it&2 != 0 {
			subfrLen = 80
		}
		var bQ14 [4 * 5]int16
		var cbk [4]int8
		per := int8(0)
		slg := int32(e.rnd() % 1000)
		pred := 0
		var xx [4 * 25]int32
		var xX [4 * 5]int32
		for i := 0; i < nb*25; i++ {
			xx[i] = int32(e.rnd()%(1<<20)) - (1 << 19)
		}
		for i := 0; i < nb*5; i++ {
			xX[i] = int32(e.rnd()%(1<<20)) - (1 << 19)
		}
		quantLTPGains(bQ14[:], cbk[:], &per, &slg, &pred, xx[:], xX[:], subfrLen, nb)
		var sb strings.Builder
		fmt.Fprintf(&sb, "LTP %d %d %d %d %d", nb, subfrLen, per, slg, pred)
		for j := 0; j < nb; j++ {
			fmt.Fprintf(&sb, " %d", cbk[j])
			for k := 0; k < 5; k++ {
				fmt.Fprintf(&sb, " %d", bQ14[j*5+k])
			}
		}
		got = append(got, sb.String())
	}

	// --- S: stereoLRToMS + stereoEncodePred + stereoEncodeMidOnly ---
	for it := 0; it < 10; it++ {
		fs := 8
		if it&1 != 0 {
			fs = 16
		}
		fl := fs * 20
		st := stereoEncState{}
		for i := 0; i < 2; i++ {
			st.predPrevQ13[i] = int16(int(e.rnd())%32768 - 16384)
			st.sMid[i] = int16(e.rnd()%65536 - 32768)
			st.sSide[i] = int16(e.rnd()%65536 - 32768)
		}
		for i := 0; i < 4; i++ {
			st.midSideAmpQ0[i] = int32(e.rnd() % 65536)
		}
		st.smthWidthQ14 = int16(e.rnd() % 16384)
		st.widthPrevQ14 = int16(e.rnd() % 16384)
		st.silentSideLen = int16(e.rnd() % 10000)
		var x1 [352]int16
		var x2 [352]int16
		for i := 0; i < fl+2; i++ {
			x1[i] = int16(e.rnd()%65536 - 32768)
			x2[i] = int16(e.rnd()%65536 - 32768)
		}
		var ix [2][3]int8
		mof := int8(0)
		var rates [2]int32
		toMono := (it >> 1) & 1
		prevSA := int(e.rnd() % 256)
		totalRate := int32(e.rnd()%200000) + 1000
		stereoLRToMS(&st, x1[:], x2[:], &ix, &mof, rates[:], totalRate, prevSA, toMono, fs, fl)

		buf := make([]byte, 600)
		rc := celt.NewRangeEncoder(buf)
		stereoEncodePred(rc, &ix)
		rc.EncDone()
		var sb strings.Builder
		fmt.Fprintf(&sb, "S %d %d %d %d %d %d", fs, toMono, mof, rates[0], rates[1], prevSA)
		for i := 0; i < 2; i++ {
			for j := 0; j < 3; j++ {
				fmt.Fprintf(&sb, " %d", ix[i][j])
			}
		}
		for i := 0; i < fl+2; i++ {
			fmt.Fprintf(&sb, " %d", x1[i])
		}
		for i := 0; i < fl+2; i++ {
			fmt.Fprintf(&sb, " %d", x2[i])
		}
		fmt.Fprintf(&sb, " %d", rc.RangeBytes())
		for i := 0; i < int(rc.RangeBytes()); i++ {
			fmt.Fprintf(&sb, " %02x", buf[i])
		}
		fmt.Fprintf(&sb, " %d", rc.Tell())

		buf2 := make([]byte, 600)
		rc2 := celt.NewRangeEncoder(buf2)
		stereoEncodeMidOnly(rc2, mof)
		rc2.EncDone()
		fmt.Fprintf(&sb, " %d", rc2.RangeBytes())
		for i := 0; i < int(rc2.RangeBytes()); i++ {
			fmt.Fprintf(&sb, " %02x", buf2[i])
		}
		fmt.Fprintf(&sb, " %d", rc2.Tell())
		fmt.Fprintf(&sb, " %d %d %d %d %d %d %d %d %d %d",
			st.predPrevQ13[0], st.predPrevQ13[1], st.sMid[0], st.sMid[1],
			st.sSide[0], st.sSide[1], st.midSideAmpQ0[0], st.midSideAmpQ0[1],
			st.smthWidthQ14, st.widthPrevQ14)
		got = append(got, sb.String())
	}

	// --- NW: nlsfVQWeightsLaroia ---
	for it := 0; it < 8; it++ {
		d := 10
		if it&1 != 0 {
			d = 16
		}
		var nlsf [16]int16
		acc := int(e.rnd() % 20)
		for i := 0; i < d; i++ {
			acc += 1 + int(e.rnd()%uint32(3000/d))
			if acc > 32000 {
				acc = 32000
			}
			nlsf[i] = int16(acc)
		}
		var w [16]int16
		nlsfVQWeightsLaroia(w[:], nlsf[:], d)
		var sb strings.Builder
		fmt.Fprintf(&sb, "NW %d", d)
		for i := 0; i < d; i++ {
			fmt.Fprintf(&sb, " %d", w[i])
		}
		got = append(got, sb.String())
	}

	// --- NV: nlsfVQ ---
	for it := 0; it < 4; it++ {
		var in [16]int16
		acc := int(e.rnd() % 50)
		for i := 0; i < 16; i++ {
			acc += 1 + int(e.rnd()%1500)
			if acc > 32500 {
				acc = 32500
			}
			in[i] = int16(acc)
		}
		err := make([]int32, nlsfCBWB.NVectors)
		nlsfVQ(err, in[:], nlsfCBWB.CB1NLSFQ8, nlsfCBWB.CB1WghtQ9, int(nlsfCBWB.NVectors), int(nlsfCBWB.Order))
		var sb strings.Builder
		sb.WriteString("NV")
		for i := 0; i < int(nlsfCBWB.NVectors); i++ {
			fmt.Fprintf(&sb, " %d", err[i])
		}
		got = append(got, sb.String())
	}

	// --- ND: nlsfDelDecQuant ---
	for it := 0; it < 6; it++ {
		var xQ10, wQ5, ecIx [16]int16
		var pred [16]uint8
		ind1 := int(e.rnd() % 32)
		nlsfUnpack(ecIx[:], pred[:], &nlsfCBWB, ind1)
		for i := 0; i < 16; i++ {
			xQ10[i] = int16(int(e.rnd()%4000) - 2000)
			wQ5[i] = int16(1 + e.rnd()%1000)
		}
		mu := int32(e.rnd()%20000) + 100
		var indices [16]int8
		rd := nlsfDelDecQuant(indices[:], xQ10[:], wQ5[:], pred[:], ecIx[:], nlsfCBWB.ECRatesQ5,
			int32(nlsfCBWB.QuantStepSizeQ16), nlsfCBWB.InvQuantStepSizeQ6, mu, 16)
		var sb strings.Builder
		fmt.Fprintf(&sb, "ND %d %d %d", ind1, mu, rd)
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&sb, " %d", indices[i])
		}
		got = append(got, sb.String())
	}

	// --- NE: nlsfEncode ---
	for it := 0; it < 6; it++ {
		var nlsf, w [16]int16
		acc := int(e.rnd() % 30)
		for i := 0; i < 16; i++ {
			acc += 1 + int(e.rnd()%1500)
			if acc > 32000 {
				acc = 32000
			}
			nlsf[i] = int16(acc)
		}
		nlsfVQWeightsLaroia(w[:], nlsf[:], 16)
		mu := int(e.rnd()%20000) + 100
		nsurv := 32
		if it&1 != 0 {
			nsurv = 16
		}
		sig := int(e.rnd() % 3)
		var indices [17]int8
		rd := nlsfEncode(indices[:], nlsf[:], &nlsfCBWB, w[:], mu, nsurv, sig)
		var sb strings.Builder
		fmt.Fprintf(&sb, "NE %d %d %d %d", mu, nsurv, sig, rd)
		for i := 0; i < 17; i++ {
			fmt.Fprintf(&sb, " %d", indices[i])
		}
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&sb, " %d", nlsf[i])
		}
		got = append(got, sb.String())
	}

	// --- PN: processNLSFs ---
	for it := 0; it < 6; it++ {
		ps := encoderState{}
		ps.predictLPCOrder = 16
		ps.nbSubfr = 4
		if it >= 3 {
			ps.nbSubfr = 2
		}
		ps.useInterpolatedNLSFs = 0
		if it&1 != 0 {
			ps.useInterpolatedNLSFs = 1
		}
		ps.psNLSFCB = &nlsfCBWB
		ps.nlsfMSVQSurvivors = 32
		if it&2 != 0 {
			ps.nlsfMSVQSurvivors = 16
		}
		ps.speechActivityQ8 = int(e.rnd() % 257)
		ps.indices.SignalType = int8(e.rnd() % 3)
		if ps.useInterpolatedNLSFs != 0 {
			ps.indices.NLSFInterpCoefQ2 = int8(e.rnd() % 5)
		} else {
			ps.indices.NLSFInterpCoefQ2 = 4
		}
		var prev, nlsf [16]int16
		acc := int(e.rnd() % 30)
		for i := 0; i < 16; i++ {
			acc += 1 + int(e.rnd()%1500)
			if acc > 32000 {
				acc = 32000
			}
			prev[i] = int16(acc)
		}
		acc = int(e.rnd() % 30)
		for i := 0; i < 16; i++ {
			acc += 1 + int(e.rnd()%1500)
			if acc > 32000 {
				acc = 32000
			}
			nlsf[i] = int16(acc)
		}
		var pred [2][maxLPCOrder]int16
		processNLSFs(&ps, &pred, nlsf[:], prev[:])
		var sb strings.Builder
		fmt.Fprintf(&sb, "PN %d %d %d %d %d", ps.nbSubfr, ps.useInterpolatedNLSFs, ps.speechActivityQ8,
			ps.nlsfMSVQSurvivors, ps.indices.SignalType)
		for j := 0; j < 2; j++ {
			for i := 0; i < 16; i++ {
				fmt.Fprintf(&sb, " %d", pred[j][i])
			}
		}
		for i := 0; i < 17; i++ {
			fmt.Fprintf(&sb, " %d", ps.indices.NLSFIndices[i])
		}
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&sb, " %d", nlsf[i])
		}
		got = append(got, sb.String())
	}

	// --- BG: burgModifiedFLP ---
	for it := 0; it < 6; it++ {
		var x [384]float32
		for i := 0; i < 384; i++ {
			x[i] = encFrand(e)
		}
		ming := float32(1+e.rnd()%10000) / 100000.0
		if it&4 != 0 {
			ming = 0.01
		}
		var a [16]float32
		nrg := burgModifiedFLP(a[:], x[:], ming, 96, 4, 16)
		var sb strings.Builder
		fmt.Fprintf(&sb, "BG %d %08x", it, math.Float32bits(ming))
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&sb, " %08x", math.Float32bits(a[i]))
		}
		fmt.Fprintf(&sb, " %08x", math.Float32bits(nrg))
		got = append(got, sb.String())
	}

	// --- LC: findLPCFLP over two consecutive frames ---
	for it := 0; it < 4; it++ {
		ps := encoderState{}
		ps.subfrLength = 80
		ps.predictLPCOrder = 16
		ps.nbSubfr = 4
		ps.useInterpolatedNLSFs = 1
		ps.psNLSFCB = &nlsfCBWB
		ps.nlsfMSVQSurvivors = 32
		if it&1 != 0 {
			ps.nlsfMSVQSurvivors = 16
		}
		ps.speechActivityQ8 = int(e.rnd() % 257)
		ps.indices.SignalType = int8(e.rnd() % 3)
		var x [384]float32
		encAR1(e, x[:], 0.95)
		ming := float32(1+e.rnd()%10000) / 100000.0
		var nlsf [16]int16
		var pred [2][maxLPCOrder]int16

		// Frame 0: after reset, no interpolation.
		ps.firstFrameAfterReset = 1
		ps.indices.NLSFInterpCoefQ2 = 4
		findLPCFLP(&ps, nlsf[:], x[:], ming)
		var sb strings.Builder
		fmt.Fprintf(&sb, "LC0 %d %d", it, ps.indices.NLSFInterpCoefQ2)
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&sb, " %d", nlsf[i])
		}
		got = append(got, sb.String())
		processNLSFs(&ps, &pred, nlsf[:], ps.prevNLSFqQ15[:])
		copy(ps.prevNLSFqQ15[:], nlsf[:])

		// Frame 1: interpolation search active.
		ps.firstFrameAfterReset = 0
		findLPCFLP(&ps, nlsf[:], x[:], ming)
		sb.Reset()
		fmt.Fprintf(&sb, "LC1 %d %d %08x", it, ps.indices.NLSFInterpCoefQ2, math.Float32bits(ming))
		for i := 0; i < 16; i++ {
			fmt.Fprintf(&sb, " %d", nlsf[i])
		}
		got = append(got, sb.String())
		processNLSFs(&ps, &pred, nlsf[:], ps.prevNLSFqQ15[:])
		sb.Reset()
		fmt.Fprintf(&sb, "LC2 %d", it)
		for j := 0; j < 2; j++ {
			for i := 0; i < 16; i++ {
				fmt.Fprintf(&sb, " %d", pred[j][i])
			}
		}
		for i := 0; i < 17; i++ {
			fmt.Fprintf(&sb, " %d", ps.indices.NLSFIndices[i])
		}
		got = append(got, sb.String())
	}

	// --- LT: findLTPFLP ---
	for it := 0; it < 4; it++ {
		buf := make([]float32, 512+4*80+16)
		for i := range buf {
			buf[i] = encFrand(e)
		}
		lag := [4]int{16, 33, 49, 64}
		if it&1 != 0 {
			lag = [4]int{20, 40, 60, 80}
		}
		var xx [4 * 25]float32
		var xX [4 * 5]float32
		findLTPFLP(xx[:], xX[:], buf, 512, lag[:], 80, 4)
		var sb strings.Builder
		fmt.Fprintf(&sb, "LT %d %d", it, 80)
		for i := 0; i < 4*25; i++ {
			fmt.Fprintf(&sb, " %08x", math.Float32bits(xx[i]))
		}
		for i := 0; i < 4*5; i++ {
			fmt.Fprintf(&sb, " %08x", math.Float32bits(xX[i]))
		}
		got = append(got, sb.String())
	}

	// --- RE: residualEnergyFLP ---
	for it := 0; it < 4; it++ {
		nbSubfr := 2
		if it&1 != 0 {
			nbSubfr = 4
		}
		var x [384]float32
		for i := 0; i < 384; i++ {
			x[i] = encFrand(e)
		}
		var a [2][maxLPCOrder]float32
		for j := 0; j < 2; j++ {
			for i := 0; i < 16; i++ {
				a[j][i] = encFrand(e) / 4.0
			}
		}
		var gains [4]float32
		for i := 0; i < 4; i++ {
			gains[i] = float32(1+e.rnd()%1000) / 100.0
		}
		var nrgs [4]float32
		residualEnergyFLP(nrgs[:], x[:], [2][]float32{a[0][:], a[1][:]}, gains[:], 80, nbSubfr, 16)
		var sb strings.Builder
		fmt.Fprintf(&sb, "RE %d %d", nbSubfr, 16)
		for i := 0; i < nbSubfr; i++ {
			fmt.Fprintf(&sb, " %08x", math.Float32bits(nrgs[i]))
		}
		got = append(got, sb.String())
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
