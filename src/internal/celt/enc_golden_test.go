// Golden bit-exact test for the CELT encoder PVQ path (alg_quant /
// op_pvq_search), compared against the C harness in
// tools/silkgen/celt_enc_harness.c (non-FMA reference build). Skipped when the
// reference file is absent.
package celt

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// fhashF32 is the FNV-1a hash over float32 bit patterns; the harness uses the
// same one to compare whole buffers compactly.
func fhashF32(v []float32) uint32 {
	h := uint32(2166136261)
	for _, x := range v {
		h = (h ^ math.Float32bits(x)) * 16777619
	}
	return h
}

type celtEncRNG struct{ u uint32 }

func (r *celtEncRNG) rnd() uint32 { r.u = r.u*1664525 + 1013904223; return r.u }

func (r *celtEncRNG) frand() float32 {
	return float32(int(r.rnd()%2001)-1000) / 1000.0
}

func TestCeltEncGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/celt_enc_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string

	ns := []int{2, 4, 8, 16, 32, 64, 128}
	ks := []int{1, 2, 4, 8, 16, 32}
	rng := &celtEncRNG{u: 0x5EEDBEEF}

	for _, n := range ns {
		for _, k := range ks {
			if k > 4*n {
				continue
			}
			// Only test combinations the PVQ table actually tabulates: row
			// min(N,K+1) must exist and cover column max(N,K+1).
			rowLen := [15]int{176, 175, 174, 173, 172, 171, 90, 47, 29, 19, 14, 8, 6, 3, 15}
			lo, hi := n, k+1
			if lo > hi {
				lo, hi = hi, lo
			}
			if lo > 14 || hi >= rowLen[lo] {
				continue
			}
			for spread := 1; spread <= 3; spread++ {
				for b := 1; b <= 3; b++ {
					if n%b != 0 {
						continue
					}
					if b > 1 && n < 8 {
						continue
					}
					for it := 0; it < 2; it++ {
						x := make([]float32, n)
						silence := it == 1 && k == ks[0]
						norm := float32(0)
						for i := 0; i < n; i++ {
							if silence {
								x[i] = 0
							} else {
								x[i] = rng.frand()
							}
							norm += mulF32Celt(x[i], x[i])
						}
						// Normalise to unit length, like quant_band does.
						if norm > 0 {
							g := 1.0 / float32(math.Sqrt(float64(norm)))
							for i := 0; i < n; i++ {
								x[i] = g * x[i]
							}
						}

						buf := make([]byte, 4096)
						enc := &ecEnc{}
						enc.ecEncInit(buf)
						mask := algQuant(x, n, k, spread, b, enc, 1.0, 1)
						enc.ecEncDone()
						nbb := int(enc.offs + enc.endOffs)

						var sb strings.Builder
						fmt.Fprintf(&sb, "A %d %d %d %d %d %d %d %d", n, k, spread, b, it, mask, nbb, enc.Tell())
						for i := 0; i < nbb; i++ {
							fmt.Fprintf(&sb, " %02x", buf[i])
						}
						for i := 0; i < n; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(x[i]))
						}
						got = append(got, sb.String())
					}
				}
			}
		}
	}

	// --- I: stereo_itheta ---
	for st := 0; st <= 1; st++ {
		for n := 2; n <= 32; n *= 2 {
			for it := 0; it < 3; it++ {
				x := make([]float32, n)
				y := make([]float32, n)
				for i := 0; i < n; i++ {
					x[i] = rng.frand()
					y[i] = rng.frand()
				}
				if it == 2 {
					copy(y, x)
				}
				var sb strings.Builder
				fmt.Fprintf(&sb, "I %d %d %d %d", st, n, it, stereoItheta(x, y, st, n))
				for i := 0; i < n; i++ {
					fmt.Fprintf(&sb, " %08x %08x", math.Float32bits(x[i]), math.Float32bits(y[i]))
				}
				got = append(got, sb.String())
			}
		}
	}

	// --- T/TR/TW: static mode tables used by the encoder MDCT ---
	{
		m := staticMode48000_960_120
		// The tables must match C bit for bit, including the negative zero in
		// the first twiddle (see static_modes.go).
		bits := func(v float32) uint32 { return math.Float32bits(v) }
		for sh := 0; sh < 4; sh++ {
			st := m.mdct.kfft[sh]
			var sb strings.Builder
			fmt.Fprintf(&sb, "T%d %d %d %08x", sh, st.nfft, st.shift, bits(st.scale))
			for i := 0; i < 8; i++ {
				fmt.Fprintf(&sb, " %08x", bits(st.twiddles[i].r))
			}
			for i := 0; i < 8; i++ {
				fmt.Fprintf(&sb, " %08x", bits(st.twiddles[i].i))
			}
			for i := 0; i < 8; i++ {
				fmt.Fprintf(&sb, " %d", int(st.bitrev[i]))
			}
			got = append(got, sb.String())
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "TR %d", m.mdct.n)
		for i := 0; i < 12; i++ {
			fmt.Fprintf(&sb, " %08x", bits(m.mdct.trig[i]))
		}
		got = append(got, sb.String())
		sb.Reset()
		fmt.Fprintf(&sb, "TW %d", m.overlap)
		for i := 0; i < 12; i++ {
			fmt.Fprintf(&sb, " %08x", bits(m.window[i]))
		}
		got = append(got, sb.String())
	}

	// --- E0..E4: pre-emphasis (bit-exact) then the MDCT chain (numeric) ---
	{
		m := staticMode48000_960_120
		nb := m.nbEBands
		for lm := 0; lm <= 3; lm++ {
			for C := 1; C <= 2; C++ {
				N := m.shortMdctSize << uint(lm)
				up := 1
				pcm := make([]float32, C*N+2*m.overlap)
				for i := range pcm {
					pcm[i] = rng.frand()
				}
				inp := make([]float32, 4*2048)
				mem := float32(0)
				celtPreemphasis(pcm, inp, N, C, up, m.preemph, &mem, 1)
				var sb strings.Builder
				fmt.Fprintf(&sb, "E0 %d %d %08x", lm, C, math.Float32bits(mem))
				for i := 0; i < N; i++ {
					fmt.Fprintf(&sb, " %08x", math.Float32bits(inp[i]))
				}
				got = append(got, sb.String())

				M := 1 << uint(lm)
				freq := make([]float32, 4*2048)
				computeMdcts(m, 0, inp, freq, C, C, lm, up)
				sb.Reset()
				fmt.Fprintf(&sb, "E1 %d %d", lm, C)
				for i := 0; i < C*N; i++ {
					fmt.Fprintf(&sb, " %08x", math.Float32bits(freq[i]))
				}
				got = append(got, sb.String())

				bandE := make([]float32, 128)
				computeBandEnergies(m, freq, bandE, m.effEBands, C, lm)
				sb.Reset()
				fmt.Fprintf(&sb, "E2 %d %d", lm, C)
				for i := 0; i < C*nb; i++ {
					fmt.Fprintf(&sb, " %08x", math.Float32bits(bandE[i]))
				}
				got = append(got, sb.String())

				Xn := make([]float32, 4*2048)
				normaliseBands(m, freq, Xn, bandE, m.effEBands, C, M)
				sb.Reset()
				fmt.Fprintf(&sb, "E3 %d %d", lm, C)
				for i := 0; i < C*N; i++ {
					fmt.Fprintf(&sb, " %08x", math.Float32bits(Xn[i]))
				}
				got = append(got, sb.String())

				bandLogE := make([]float32, 128)
				amp2Log2(m, m.effEBands, nb, bandE, bandLogE, C)
				sb.Reset()
				fmt.Fprintf(&sb, "E4 %d %d", lm, C)
				for i := 0; i < C*nb; i++ {
					fmt.Fprintf(&sb, " %08x", math.Float32bits(bandLogE[i]))
				}
				got = append(got, sb.String())
			}
		}
	}

	// --- N/F/Z: coarse, fine and finalise energy encoding ---
	{
		m := staticMode48000_960_120
		nb := m.nbEBands
		for lm := 0; lm <= 3; lm++ {
			for C := 1; C <= 2; C++ {
				for intra := 0; intra <= 1; intra++ {
					for twoPass := 0; twoPass <= 1; twoPass++ {
						eB := make([]float32, C*nb)
						oldE := make([]float32, C*nb)
						errE := make([]float32, C*nb)
						for i := 0; i < C*nb; i++ {
							eB[i] = 10.0 * rng.frand()
							oldE[i] = mulF32Celt(20.0, rng.frand()) - 10.0
							errE[i] = 0
						}
						delayedIntra := float32(5.0)
						buf := make([]byte, 1275)
						enc := &ecEnc{}
						enc.ecEncInit(buf)
						quantCoarseEnergy(m, 0, nb, nb, eB, oldE, 8*60, errE, enc, C, lm, 60,
							intra, &delayedIntra, twoPass, 10, 0)
						enc.ecEncDone()
						nbts := int(enc.offs + enc.endOffs)

						var sb strings.Builder
						fmt.Fprintf(&sb, "N %d %d %d %d %d %d %08x", lm, C, intra, twoPass, enc.Tell(), nbts,
							math.Float32bits(delayedIntra))
						for i := 0; i < nbts; i++ {
							fmt.Fprintf(&sb, " %02x", buf[i])
						}
						for i := 0; i < C*nb; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(oldE[i]))
						}
						for i := 0; i < C*nb; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(errE[i]))
						}
						got = append(got, sb.String())

						// Fine energy on the same state.
						extraQ := make([]int, nb)
						prevQ := make([]int, nb)
						errF := make([]float32, C*nb)
						oldF := make([]float32, C*nb)
						for i := 0; i < C*nb; i++ {
							errF[i] = rng.frand() * 0.5
							oldF[i] = oldE[i]
						}
						for i := 0; i < nb; i++ {
							extraQ[i] = int(rng.rnd() % 7)
							prevQ[i] = int(rng.rnd() % 4)
						}
						buf2 := make([]byte, 1275)
						enc2 := &ecEnc{}
						enc2.ecEncInit(buf2)
						quantFineEnergy(m, 0, nb, oldF, errF, prevQ, extraQ, enc2, C)
						enc2.ecEncDone()
						nbts = int(enc2.offs + enc2.endOffs)
						sb.Reset()
						fmt.Fprintf(&sb, "F %d %d %d %d", lm, C, enc2.Tell(), nbts)
						for i := 0; i < nbts; i++ {
							fmt.Fprintf(&sb, " %02x", buf2[i])
						}
						for i := 0; i < C*nb; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(oldF[i]))
						}
						for i := 0; i < C*nb; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(errF[i]))
						}
						got = append(got, sb.String())

						// Finalise.
						fineQ := make([]int, nb)
						fineP := make([]int, nb)
						for i := 0; i < nb; i++ {
							fineQ[i] = int(rng.rnd() % 9)
							fineP[i] = int(rng.rnd() % 2)
						}
						for i := 0; i < C*nb; i++ {
							errF[i] = rng.frand() * 0.5
						}
						buf3 := make([]byte, 1275)
						enc3 := &ecEnc{}
						enc3.ecEncInit(buf3)
						quantEnergyFinalise(m, 0, nb, oldF, errF, fineQ, fineP, 40, enc3, C)
						enc3.ecEncDone()
						nbts = int(enc3.offs + enc3.endOffs)
						sb.Reset()
						fmt.Fprintf(&sb, "Z %d %d %d %d", lm, C, enc3.Tell(), nbts)
						for i := 0; i < nbts; i++ {
							fmt.Fprintf(&sb, " %02x", buf3[i])
						}
						for i := 0; i < C*nb; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(oldF[i]))
						}
						for i := 0; i < C*nb; i++ {
							fmt.Fprintf(&sb, " %08x", math.Float32bits(errF[i]))
						}
						got = append(got, sb.String())
					}
				}
			}
		}
	}

	// --- Q: quant_all_bands, encoder direction ---
	{
		m := staticMode48000_960_120
		nb := m.nbEBands
		full := int(m.eBands[nb])
		rowLen := [15]int{176, 175, 174, 173, 172, 171, 90, 47, 29, 19, 14, 8, 6, 3, 15}
		maxSafeK := func(n int) int {
			best := 0
			for k := 1; k <= 128; k++ {
				lo, hi := n, k+1
				if lo > hi {
					lo, hi = hi, lo
				}
				if lo > 14 || hi >= rowLen[lo] {
					break
				}
				best = k
			}
			return best
		}
		for lm := 0; lm <= 3; lm++ {
			M := 1 << uint(lm)
			for stereo := 0; stereo <= 1; stereo++ {
				for ds := 0; ds <= 1; ds++ {
					if ds != 0 && stereo == 0 {
						continue
					}
					for spread := 1; spread <= 3; spread++ {
						for it := 0; it < 2; it++ {
							C := 1
							if stereo != 0 {
								C = 2
							}
							X := make([]float32, M*full)
							var Y []float32
							if stereo != 0 {
								Y = make([]float32, M*full)
							}
							for ch := 0; ch < C; ch++ {
								B := X
								if ch == 1 {
									B = Y
								}
								for i := 0; i < nb; i++ {
									N := M * int(m.eBands[i+1]-m.eBands[i])
									b := B[M*int(m.eBands[i]):]
									norm := float32(0)
									for j := 0; j < N; j++ {
										b[j] = rng.frand()
										if it == 0 || ch == 0 {
											norm += mulF32Celt(b[j], b[j])
										}
									}
									if it == 1 && ch == 1 {
										// Correlated with mid, like a real stereo pair.
										for j := 0; j < N; j++ {
											b[j] = mulF32Celt(X[M*int(m.eBands[i])+j], 0.5) + mulF32Celt(b[j], 0.5)
										}
										norm = 0
										for j := 0; j < N; j++ {
											norm += mulF32Celt(b[j], b[j])
										}
									}
									if norm > 0 {
										g := 1.0 / float32(math.Sqrt(float64(norm)))
										for j := 0; j < N; j++ {
											b[j] *= g
										}
									}
								}
							}
							bandE := make([]float32, 2*nb)
							for i := 0; i < 2*nb; i++ {
								bandE[i] = 0.1 + 0.01*float32(i%7)
							}
							pulses := make([]int, nb)
							tfRes := make([]int, nb)
							totalBits := 0
							for i := 0; i < nb; i++ {
								N := M * int(m.eBands[i+1]-m.eBands[i])
								kt := 1 + i%4
								if lm >= 2 {
									kt += 2
								}
								if ms := maxSafeK(N); kt > ms {
									kt = ms
								}
								pulses[i] = pulses2bits(m, i, lm, kt)
								totalBits += pulses[i]
								tfRes[i] = 0
							}
							totalBits += 8 * M

							buf := make([]byte, 1275)
							enc := &ecEnc{}
							enc.ecEncInit(buf)
							seed := uint32(12345 + lm*7 + stereo*3 + spread)
							cm := make([]byte, nb*C)
							seed = quantAllBands(true, m, 0, nb, X, Y, cm, bandE, pulses, 0, spread, ds, nb, tfRes,
								int32(totalBits), 0, enc, lm, nb, seed, 10, 0)
							enc.ecEncDone()
							nbytes := int(enc.offs + enc.endOffs)

							var sb strings.Builder
							fmt.Fprintf(&sb, "Q %d %d %d %d %d %d %d", lm, stereo, ds, spread, it, enc.Tell(), nbytes)
							for i := 0; i < nbytes; i++ {
								fmt.Fprintf(&sb, " %02x", buf[i])
							}
							for i := 0; i < nb*C; i++ {
								fmt.Fprintf(&sb, " %d", cm[i])
							}
							for i := 0; i < M*full; i++ {
								fmt.Fprintf(&sb, " %08x", math.Float32bits(X[i]))
							}
							if stereo != 0 {
								for i := 0; i < M*full; i++ {
									fmt.Fprintf(&sb, " %08x", math.Float32bits(Y[i]))
								}
							}
							fmt.Fprintf(&sb, " %d", seed)
							got = append(got, sb.String())
						}
					}
				}
			}
		}
	}

	if len(got) != len(want) {
		t.Fatalf("line count %d != %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			gt, wt := strings.Fields(got[i]), strings.Fields(want[i])
			var diffs []string
			for j := 0; j < len(gt) && j < len(wt); j++ {
				if gt[j] != wt[j] {
					diffs = append(diffs, fmt.Sprintf("%d:%s/%s", j, gt[j], wt[j]))
				}
			}
			if len(diffs) > 0 {
				t.Fatalf("line %d tokens differ: %s\n got  %s\n want %s",
					i, strings.Join(diffs, " "), clipCelt(got[i]), clipCelt(want[i]))
			}
			t.Fatalf("line %d: length differs\n got  %s\n want %s", i, clipCelt(got[i]), clipCelt(want[i]))
		}
	}
}

func clipCelt(s string) string {
	if len(s) > 220 {
		return s[:220] + "..."
	}
	return s
}

// TestCeltPrefilterGolden checks runPrefilter against the C reference. The
// golden file is produced by `celt_enc_harness prefilter` (see
// tools/silkgen/celt_enc_harness.c) and covers the tone-detector branch, the
// pitch-search branch, the disabled branch, the loss-rate gain halvings, the
// bitrate thresholds, the continuity threshold and the stereo cancel_pitch
// decision, together with the resulting signal and encoder state.
func TestCeltPrefilterGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/celt_prefilter_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string

	m := staticMode48000_960_120
	ov := m.overlap
	// Shared pseudo-random state, matching the harness (which resets its rng
	// before the prefilter section).
	u := uint32(0x5EEDBEEF)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }
	frand := func() float32 { return float32(int(rnd()%2001)-1000) / 1000.0 }

	// A smooth periodic base signal: a white period would leave too much
	// high-frequency energy for the 3-tap comb filter to remove.
	raw := make([]float32, 320)
	for i := range raw {
		raw[i] = frand()
	}
	base := make([]float32, 320)
	for i := range base {
		base[i] = mulF32Celt(0.25, raw[(i+319)%320]+raw[(i+1)%320]) + mulF32Celt(0.5, raw[i])
	}

	lms := []int{0, 3}
	prevPeriods := []int{0, 320, 200, 480}
	prevGains := []float32{0, 0.5, 0.3, 0.7}
	tapsets := []int{0, 1, 2, 0}
	lossRates := []int{0, 3, 5, 9}
	tfEstimates := []float32{0.1, 0.5, 0.9, 0.99}
	nbs := []int{100, 60, 40, 10}
	toneishs := []float32{0, 0, 0.995, 0.99}
	toneFreqs := []float32{-1, -1, 0.05, 0.006}
	valids := []int{0, 1, 1, 0}
	ratios := []float32{1, 1.1, 0.9, 1}

	for _, lm := range lms {
		N := m.shortMdctSize << uint(lm)
		for CC := 1; CC <= 2; CC++ {
			for en := 0; en <= 1; en++ {
				for sc := 0; sc < 4; sc++ {
					in := make([]float32, CC*(N+ov))
					for i := range in {
						in[i] = mulF32Celt(3000, base[(1024+i)%320]) + mulF32Celt(60, frand())
					}
					pfm := make([]float32, CC*combFilterMaxPeriod)
					for i := range pfm {
						pfm[i] = mulF32Celt(3000, base[i%320])
					}
					inMem := make([]float32, CC*ov)
					for c := 0; c < CC; c++ {
						copy(inMem[c*ov:(c+1)*ov], pfm[c*combFilterMaxPeriod+combFilterMaxPeriod-ov:(c+1)*combFilterMaxPeriod])
					}
					st := &celtEncoder{
						mode:            m,
						overlap:         ov,
						channels:        CC,
						streamChannels:  CC,
						complexity:      10,
						lossRate:        lossRates[sc],
						prefilterPeriod: prevPeriods[sc],
						prefilterGain:   prevGains[sc],
						prefilterTapset: tapsets[sc],
						analysis:        AnalysisInfo{Valid: valids[sc], Tonality: 0.2, MaxPitchRatio: ratios[sc]},
						inMem:           inMem,
						prefilterMem:    pfm,
					}
					var pitch, qg int
					var gain float32
					pfOn := runPrefilter(st, in, pfm, CC, N, tapsets[sc], &pitch, &gain, &qg,
						en, 10, tfEstimates[sc], nbs[sc], &st.analysis, toneFreqs[sc], toneishs[sc])

					var sb strings.Builder
					fmt.Fprintf(&sb, "R%d %d %d %d %d %08x %d %d", lm, CC, en, sc, pitch,
						math.Float32bits(gain), qg, pfOn)
					got = append(got, sb.String())

					sb.Reset()
					fmt.Fprintf(&sb, "RI %d %d %d %d", lm, CC, en, sc)
					for i := 0; i < CC*(N+ov); i++ {
						fmt.Fprintf(&sb, " %08x", math.Float32bits(in[i]))
					}
					got = append(got, sb.String())

					sb.Reset()
					fmt.Fprintf(&sb, "RM %d %d %d %d", lm, CC, en, sc)
					for i := 0; i < CC*combFilterMaxPeriod; i++ {
						fmt.Fprintf(&sb, " %08x", math.Float32bits(pfm[i]))
					}
					got = append(got, sb.String())

					sb.Reset()
					fmt.Fprintf(&sb, "RS %d %d %d %d", lm, CC, en, sc)
					for i := 0; i < CC*ov; i++ {
						fmt.Fprintf(&sb, " %08x", math.Float32bits(st.inMem[i]))
					}
					got = append(got, sb.String())
				}
			}
		}
	}

	if len(got) != len(want) {
		t.Fatalf("line count %d != %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			gt, wt := strings.Fields(got[i]), strings.Fields(want[i])
			var diffs []string
			for j := 0; j < len(gt) && j < len(wt); j++ {
				if gt[j] != wt[j] {
					diffs = append(diffs, fmt.Sprintf("%d:%s/%s", j, gt[j], wt[j]))
					if len(diffs) > 8 {
						break
					}
				}
			}
			t.Fatalf("line %d tokens differ: %s\n got  %s\n want %s",
				i, strings.Join(diffs, " "), clipCelt(got[i]), clipCelt(want[i]))
		}
	}
}

// TestCeltAnalysisGolden checks transientAnalysis and tfAnalysis against the C
// reference (`celt_enc_harness analysis`). The transient cases cover a
// stationary background, a burst and the low-frequency-tone bail-out, with and
// without weak transients; the TF cases cover LM 0/2/3, both transient modes,
// dense and sparse spectra, two lambdas, two tf estimates and two band counts.
func TestCeltAnalysisGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/celt_analysis_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")
	var got []string

	m := staticMode48000_960_120
	ov := m.overlap
	u := uint32(0x5EEDBEEF)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }
	frand := func() float32 { return float32(int(rnd()%2001)-1000) / 1000.0 }

	tbase := make([]float32, 320)
	for i := range tbase {
		tbase[i] = frand()
	}
	lms := []int{0, 2, 3}

	// --- transient_analysis ---
	for _, lm := range lms {
		N := m.shortMdctSize << uint(lm)
		length := N + ov
		for C := 1; C <= 2; C++ {
			for sc := 0; sc < 3; sc++ {
				for aw := 0; aw <= 1; aw++ {
					in := make([]float32, 2*(960+ov))
					amp := float32(2000)
					if sc == 1 {
						amp = 200
					}
					for c := 0; c < C; c++ {
						for i := 0; i < length; i++ {
							x := mulF32Celt(amp, tbase[(i+c*37)%320])
							burst := (sc == 1 && c == C-1) || sc == 2
							if burst && i >= length/2 && i < length/2+24 {
								sign := float32(1)
								if i&1 != 0 {
									sign = -1
								}
								x = x + mulF32Celt(6000, sign)
							}
							in[c*length+i] = x
						}
					}
					toneFreq := float32(-1)
					toneish := float32(0)
					if sc == 2 {
						toneFreq = 0.02
						toneish = 0.99
					}
					var tfEstimate float32
					tfChan, weak := 0, 0
					isTransient := transientAnalysis(in, length, C, &tfEstimate, &tfChan,
						aw, &weak, toneFreq, toneish)
					var sb strings.Builder
					fmt.Fprintf(&sb, "X %d %d %d %d %d %d %d %08x %08x", lm, C, sc, aw,
						isTransient, weak, tfChan, math.Float32bits(tfEstimate), fhashF32(in[:C*length]))
					got = append(got, sb.String())
				}
			}
		}
	}

	// --- tf_analysis ---
	lens := []int{21, 17}
	tfs := []float32{0, 0.9}
	lambdas := []int{80, 1024}
	for _, lm := range lms {
		N := m.shortMdctSize << uint(lm)
		for C := 1; C <= 2; C++ {
			for it := 0; it <= 1; it++ {
				for isTr := 0; isTr <= 1; isTr++ {
					for ti := 0; ti < 2; ti++ {
						for lb := 0; lb < 2; lb++ {
							for li2 := 0; li2 < 2; li2++ {
								length := lens[li2]
								if length > m.effEBands {
									continue
								}
								X := make([]float32, 2*960)
								nBins := int(m.eBands[length]) << uint(lm)
								for c := 0; c < C; c++ {
									for i := 0; i < nBins; i++ {
										X[c*N+i] = frand()
										if it == 1 && i%3 != 0 {
											X[c*N+i] = 0
										}
									}
								}
								// Normalise each band to unit norm, like normalise_bands.
								for c := 0; c < C; c++ {
									for b := 0; b < length; b++ {
										n := (int(m.eBands[b+1]) - int(m.eBands[b])) << uint(lm)
										base := c*N + int(m.eBands[b])<<uint(lm)
										norm := float32(0)
										for j := 0; j < n; j++ {
											norm += mulF32Celt(X[base+j], X[base+j])
										}
										if norm > 0 {
											g := 1 / float32(math.Sqrt(float64(norm)))
											for j := 0; j < n; j++ {
												X[base+j] *= g
											}
										}
									}
								}
								importance := make([]int, length)
								for i := 0; i < length; i++ {
									importance[i] = 1 + int(rnd()%7)
								}
								tfRes := make([]int, 64)
								for i := range tfRes {
									tfRes[i] = -7
								}
								tfSelect := tfAnalysis(m, length, isTr, tfRes, lambdas[lb], X, N, lm,
									tfs[ti], C-1, importance)

								var sb strings.Builder
								fmt.Fprintf(&sb, "Y %d %d %d %d %d %d %d %08x %08x", lm, C, it, isTr,
									ti, lb, li2, math.Float32bits(tfs[ti]), fhashF32(X[:C*N]))
								fmt.Fprintf(&sb, " %d", tfSelect)
								for i := 0; i < length; i++ {
									fmt.Fprintf(&sb, " %d", tfRes[i])
								}
								for i := 0; i < length; i++ {
									fmt.Fprintf(&sb, " %d", importance[i])
								}
								got = append(got, sb.String())
							}
						}
					}
				}
			}
		}
	}

	// --- tone_detect ---
	u = 0x1234ABCD
	for _, lm := range lms {
		N := m.shortMdctSize << uint(lm)
		length := N + ov
		for C := 1; C <= 2; C++ {
			for sc := 0; sc < 5; sc++ {
				in := make([]float32, 2*(960+ov))
				for c := 0; c < C; c++ {
					for i := 0; i < length; i++ {
						var v float32
						switch sc {
						case 0:
							v = mulF32Celt(3000, tbase[(i+c*37)%320])
						case 1:
							v = 1000
						case 2:
							v = mulF32Celt(3000, frand())
						case 3:
							sign := float32(1)
							if i&1 != 0 {
								sign = -1
							}
							v = mulF32Celt(1000, sign)
						default:
							// ~2.4 kHz triangle wave: a well-behaved tone.
							v = mulF32Celt(3000, absF32(float32(i%20-10))/10-0.5)
						}
						in[c*length+i] = v
					}
				}
				var toneishness float32
				freq := toneDetect(in, C, length, &toneishness, m.Fs)
				var sb strings.Builder
				fmt.Fprintf(&sb, "Z %d %d %d %08x %08x %08x", lm, C, sc,
					math.Float32bits(freq), math.Float32bits(toneishness), fhashF32(in[:C*length]))
				got = append(got, sb.String())
			}
		}
	}

	// --- dynalloc_analysis ---
	dynEbs := []int{10, 100, 400, 400, 400, 50, 50, 50}
	dynVbrs := []int{1, 1, 0, 1, 1, 1, 1, 1}
	dynCvbrs := []int{0, 0, 0, 1, 1, 0, 0, 0}
	dynIsTrs := []int{0, 0, 0, 0, 1, 0, 0, 0}
	dynLfes := []int{0, 0, 0, 0, 0, 1, 0, 0}
	dynLsbs := []int{24, 24, 24, 24, 24, 24, 16, 24}
	dynToneish := []float32{0, 0, 0, 0, 0, 0, 0, 0.995}
	dynToneFreqs := []float32{-1, -1, -1, -1, -1, -1, -1, 0.05}
	dynValids := []int{0, 0, 0, 0, 0, 0, 1, 0}
	u = 0x2468ACE0
	nb := m.nbEBands
	for lm := 0; lm < 4; lm++ {
		for C := 1; C <= 2; C++ {
			for sc := 0; sc < 8; sc++ {
				length := 17
				if sc&1 != 0 {
					length = m.effEBands
				}
				bandLogE := make([]float32, 2*21)
				bandLogE2 := make([]float32, 2*21)
				oldBandE := make([]float32, 2*21)
				surround := make([]float32, 2*21)
				an := &AnalysisInfo{Valid: dynValids[sc]}
				for i := 0; i < leakBands; i++ {
					an.LeakBoost[i] = uint8((i*7 + 3) & 63)
				}
				for i := 0; i < C*nb; i++ {
					bandLogE[i] = mulF32Celt(30, frand()) - 15
					bandLogE2[i] = mulF32Celt(30, frand()) - 15
					oldBandE[i] = mulF32Celt(30, frand()) - 15
				}
				offsets := make([]int, 21)
				importance := make([]int, 21)
				spreadWeight := make([]int, 21)
				for i := 0; i < 21; i++ {
					offsets[i] = -9
					importance[i] = -9
					spreadWeight[i] = -9
				}
				var totBoost int32
				maxDepth := dynallocAnalysis(bandLogE, bandLogE2, oldBandE, nb, 0, length,
					C, offsets, dynLsbs[sc], m.logN, dynIsTrs[sc], dynVbrs[sc], dynCvbrs[sc],
					m.eBands, lm, dynEbs[sc], &totBoost, dynLfes[sc], surround, an,
					importance, spreadWeight, dynToneFreqs[sc], dynToneish[sc])

				var sb strings.Builder
				fmt.Fprintf(&sb, "W %d %d %d %d %08x %d %08x %08x %08x", lm, C, sc, length,
					math.Float32bits(maxDepth), totBoost,
					fhashF32(bandLogE[:C*nb]), fhashF32(bandLogE2[:C*nb]), fhashF32(oldBandE[:C*nb]))
				for i := 0; i < 21; i++ {
					fmt.Fprintf(&sb, " %d", offsets[i])
				}
				for i := 0; i < 21; i++ {
					fmt.Fprintf(&sb, " %d", importance[i])
				}
				for i := 0; i < 21; i++ {
					fmt.Fprintf(&sb, " %d", spreadWeight[i])
				}
				got = append(got, sb.String())
			}
		}
	}

	if len(got) != len(want) {
		t.Fatalf("line count %d != %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			gt, wt := strings.Fields(got[i]), strings.Fields(want[i])
			var diffs []string
			for j := 0; j < len(gt) && j < len(wt); j++ {
				if gt[j] != wt[j] {
					diffs = append(diffs, fmt.Sprintf("%d:%s/%s", j, gt[j], wt[j]))
					if len(diffs) > 8 {
						break
					}
				}
			}
			t.Fatalf("line %d tokens differ: %s\n got  %s\n want %s",
				i, strings.Join(diffs, " "), clipCelt(got[i]), clipCelt(want[i]))
		}
	}
}

// TestCeltEncodeGolden drives the full CELT frame flow (celtEncodeWithEc)
// against the C reference (`celt_enc_harness encode`): 8 CBR frames per case
// over three frame lengths, mono/stereo, two complexities and four signal
// shapes (noise, tone, a transient on frame 3 and silence). The payload, the
// entropy coder range and the encoder state are compared verbatim, and the two
// payloads are also decoded to check that they produce the same PCM.
func TestCeltEncodeGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/celt_encode_golden.txt")
	if err != nil {
		t.Skip("no C reference output")
	}
	want := strings.Split(strings.TrimSpace(string(data)), "\n")

	u := uint32(0x0BADF00D)
	rnd := func() uint32 { u = u*1664525 + 1013904223; return u }
	frand := func() float32 { return float32(int(rnd()%2001)-1000) / 1000.0 }

	lms := []int{0, 2, 3}
	comps := []int{5, 10}
	m := staticMode48000_960_120

	var got []string
	line := 0
	for _, lm := range lms {
		frameSize := m.shortMdctSize << uint(lm)
		for C := 1; C <= 2; C++ {
			for ci := 0; ci < 2; ci++ {
				for sc := 0; sc < 4; sc++ {
					nbytes := 12 << uint(lm)
					st := &celtEncoder{}
					if ret := celtEncoderInit(st, 48000, C); ret != 0 {
						t.Fatalf("encoder init: %d", ret)
					}
					st.complexity = comps[ci]
					st.bitrate = opusBitrateMax
					st.vbr = 0

					decRef := NewCeltDecoder(48000, C)
					decGot := NewCeltDecoder(48000, C)

					pcm := make([]float32, 2*960)
					for f := 0; f < 8; f++ {
						for c := 0; c < C; c++ {
							for i := 0; i < frameSize; i++ {
								var v float32
								switch sc {
								case 0:
									v = mulF32Celt(0.2, frand())
								case 1:
									v = mulF32Celt(0.3, absF32(float32((i+f*7)%40-20))/20-0.5)
								case 2:
									if f == 3 {
										v = mulF32Celt(0.8, frand())
									} else {
										v = mulF32Celt(0.001, frand())
									}
								default:
									v = 0
								}
								pcm[c*frameSize+i] = v
							}
						}
						buf := make([]byte, 1275)
						n := celtEncodeWithEc(st, pcm, frameSize, buf, nbytes, nil)
						if n <= 0 {
							t.Fatalf("line %d: encode returned %d", line, n)
						}
						payload := buf[:n]

						var sb strings.Builder
						fmt.Fprintf(&sb, "P %d %d %d %d %d %d %d %d", lm, C, comps[ci], sc, f, n,
							st.rng, nbytes)
						fmt.Fprintf(&sb, " %d %d %d %d %d %08x %d %08x %d %d", st.lastCodedBands,
							st.intensity, st.spreadDecision, st.tapsetDecision, st.prefilterPeriod,
							math.Float32bits(st.prefilterGain), st.consecTransient,
							math.Float32bits(st.delayedIntra), int(st.vbrOffset), st.tonalAverage)
						fmt.Fprintf(&sb, " %08x", fhashF32(st.oldBandE[:C*m.nbEBands]))
						for _, b := range payload {
							fmt.Fprintf(&sb, " %02x", b)
						}
						got = append(got, sb.String())

						wf := strings.Fields(want[line])
						var wantPayload []byte
						for _, h := range wf[20:] {
							v, _ := strconv.ParseUint(h, 16, 8)
							wantPayload = append(wantPayload, byte(v))
						}
						refOut := make([]float32, C*frameSize)
						gotOut := make([]float32, C*frameSize)
						if ret := decRef.DecodeWithEc(wantPayload, refOut, frameSize); ret < 0 {
							t.Fatalf("line %d: decoding the reference payload failed: %d", line, ret)
						}
						if ret := decGot.DecodeWithEc(payload, gotOut, frameSize); ret < 0 {
							t.Fatalf("line %d: decoding the Go payload failed: %d", line, ret)
						}
						for i := range refOut {
							if refOut[i] != gotOut[i] {
								t.Fatalf("line %d: decoded PCM differs at %d: %v != %v",
									line, i, gotOut[i], refOut[i])
							}
						}
						line++
					}
				}
			}
		}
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
			t.Fatalf("line %d tokens differ: %s", i, strings.Join(diffs, " "))
		}
	}
}
