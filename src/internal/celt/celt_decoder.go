package celt

import (
	"fmt"
	"os"
)

// dumpSym prints the decoded symbol stream when OPUS_DUMP_SYMBOLS is set
// (temporary aid for bisecting hybrid-mode divergence against the C decoder).
var dumpSym = os.Getenv("OPUS_DUMP_SYMBOLS") != ""

func dumpSymf(format string, args ...any) {
	if dumpSym {
		fmt.Fprintf(os.Stderr, "SYM "+format+"\n", args...)
	}
}

// Port of celt/celt_decoder.c for the floating-point build (non-custom,
// non-QEXT, non-DEEP_PLC). The pitch-based PLC path is exercised only on
// packet loss and is implemented minimally; clean-packet decoding is the
// focus of this port.

// Decoder state sizes.
const (
	maxPeriod           = 1024 // MAX_PERIOD
	decPitchBufSize     = 2048 // DEC_PITCH_BUF_SIZE
	combFilterMaxPeriod = 1024
	sigSat              = 536870911 // SIG_SAT
	plcPitchLagMax      = 720
	plcPitchLagMin      = 100
)

// celtDecoder mirrors struct OpusCustomDecoder.
type celtDecoder struct {
	mode           *celtMode
	overlap        int
	channels       int
	streamChannels int
	downsample     int
	start          int
	end            int
	signalling     int
	disableInv     int
	complexity     int
	arch           int

	// Cleared on reset.
	rng                 uint32
	err                 int
	lastPitchIndex      int
	plcDecay            [2]float32
	lossDuration        int
	plcDuration         int
	lastFrameType       int
	skipPlc             int
	postfilterPeriod    int
	postfilterPeriodOld int
	postfilterGain      float32
	postfilterGainOld   float32
	postfilterTapset    int
	postfilterTapsetOld int
	prefilterAndFold    int
	preemphMemD         [2]float32

	// State buffers.
	decodeMem      []float32 // channels*(decPitchBufSize+overlap)
	oldBandE       []float32 // 2*nbEBands
	oldLogE        []float32
	oldLogE2       []float32
	backgroundLogE []float32
	lpc            []float32 // channels*celtLpcOrder
}

// celtDecoderInit mirrors celt_decoder_init.
func celtDecoderInit(st *celtDecoder, mode *celtMode, channels int) int {
	st.mode = mode
	st.overlap = mode.overlap
	st.channels = channels
	st.streamChannels = channels
	st.downsample = 1
	st.start = 0
	st.end = mode.nbEBands
	st.signalling = 1
	st.disableInv = 0
	if channels == 1 {
		st.disableInv = 1 // C: disable_inv = channels == 1
	}
	st.complexity = 0
	st.arch = 0

	// Reset the decoder state.
	celtDecoderReset(st)
	return 0
}

// celtDecoderReset clears the resettable decoder state.
func celtDecoderReset(st *celtDecoder) {
	st.rng = 0
	st.err = 0
	st.lastPitchIndex = 0
	st.plcDecay[0] = 0
	st.plcDecay[1] = 0
	st.lossDuration = 0
	st.plcDuration = 0
	st.lastFrameType = 0 // FRAME_NONE
	st.skipPlc = 1       // C: st->skip_plc = 1 on reset
	st.postfilterPeriod = 0
	st.postfilterPeriodOld = 0
	st.postfilterGain = 0
	st.postfilterGainOld = 0
	st.postfilterTapset = 0
	st.postfilterTapsetOld = 0
	st.prefilterAndFold = 0
	st.preemphMemD[0] = 0
	st.preemphMemD[1] = 0
	for i := range st.decodeMem {
		st.decodeMem[i] = 0
	}
	for i := range st.oldBandE {
		st.oldBandE[i] = 0
	}
	// The C reset zeroes everything from `rng` on, then re-initialises the
	// log-energy history to -28 dB.
	for i := range st.oldLogE {
		st.oldLogE[i] = -28
	}
	for i := range st.oldLogE2 {
		st.oldLogE2[i] = -28
	}
	for i := range st.backgroundLogE {
		st.backgroundLogE[i] = 0
	}
	for i := range st.lpc {
		st.lpc[i] = 0
	}
}

// sig2res mirrors SIG2RES.
func sig2res(a float32) float32 { return a * (1.0 / CELT_SIG_SCALE) }

// res2sig mirrors RES2SIG.
func res2sig(a float32) float32 { return a * CELT_SIG_SCALE }

// saturateSigs mirrors SATURATE(x, SIG_SAT).
func saturateSigs(x float32) float32 {
	if x > sigSat {
		return sigSat
	}
	if x < -sigSat {
		return -sigSat
	}
	return x
}

// deemphasis mirrors deemphasis for the standard (non-custom modes) case,
// including the integer down-sampling path used when the decoder runs at a
// rate below 48 kHz.
func deemphasis(in [][]float32, pcm []float32, N, C, downsample int, coef []float32, mem []float32, accum bool) {
	coef0 := coef[0]
	if downsample > 1 {
		Nd := N / downsample
		scratch := make([]float32, N)
		for c := 0; c < C; c++ {
			m := mem[c]
			x := in[c]
			for j := 0; j < N; j++ {
				tmp := saturateSigs(x[j] + VerySmall + m)
				m = coef0 * tmp
				scratch[j] = tmp
			}
			mem[c] = m
			for j := 0; j < Nd; j++ {
				v := sig2res(scratch[j*downsample])
				if accum {
					pcm[j*C+c] += v
				} else {
					pcm[j*C+c] = v
				}
			}
		}
		return
	}
	if accum {
		for c := 0; c < C; c++ {
			m := mem[c]
			x := in[c]
			for j := 0; j < N; j++ {
				tmp := saturateSigs(x[j] + m + VerySmall)
				m = coef0 * tmp
				pcm[j*C+c] += sig2res(tmp)
			}
			mem[c] = m
		}
		return
	}
	for c := 0; c < C; c++ {
		m := mem[c]
		x := in[c]
		if C == 1 {
			for j := 0; j < N; j++ {
				tmp := saturateSigs(x[j] + VerySmall + m)
				m = coef0 * tmp
				pcm[j] = sig2res(tmp)
			}
		} else {
			for j := 0; j < N; j++ {
				tmp := saturateSigs(x[j] + VerySmall + m)
				m = coef0 * tmp
				pcm[j*C+c] = sig2res(tmp)
			}
		}
		mem[c] = m
	}
}

// celtSynthesis mirrors celt_synthesis (float build, no QEXT).
func celtSynthesis(mode *celtMode, X []float32, outSyn [][]float32, oldBandE []float32,
	start, effEnd, C, CC, isTransient, LM, downsample int, silence bool) {

	overlap := mode.overlap
	nbEBands := mode.nbEBands
	N := mode.shortMdctSize << uint(LM)
	freq := make([]float32, N)
	M := 1 << uint(LM)
	var B, NB, shift int
	if isTransient != 0 {
		B = M
		NB = mode.shortMdctSize
		shift = mode.maxLM
	} else {
		B = 1
		NB = mode.shortMdctSize << uint(LM)
		shift = mode.maxLM - LM
	}

	if CC == 2 && C == 1 {
		// Copying a mono stream to two channels.
		denormaliseBands(mode, X, freq, oldBandE, start, effEnd, M, downsample, silence)
		freq2 := outSyn[1][overlap/2:]
		copy(freq2[:N], freq[:N])
		for b := 0; b < B; b++ {
			cltMdctBackward(&mode.mdct, freq2[b:], outSyn[0][NB*b:], mode.window, overlap, shift, B)
		}
		for b := 0; b < B; b++ {
			cltMdctBackward(&mode.mdct, freq[b:], outSyn[1][NB*b:], mode.window, overlap, shift, B)
		}
	} else if CC == 1 && C == 2 {
		// Downmixing a stereo stream to mono.
		freq2 := outSyn[0][overlap/2:]
		denormaliseBands(mode, X, freq, oldBandE, start, effEnd, M, downsample, silence)
		denormaliseBands(mode, X[N:], freq2, oldBandE[nbEBands:], start, effEnd, M, downsample, silence)
		for i := 0; i < N; i++ {
			freq[i] = 0.5*freq[i] + 0.5*freq2[i]
		}
		for b := 0; b < B; b++ {
			cltMdctBackward(&mode.mdct, freq[b:], outSyn[0][NB*b:], mode.window, overlap, shift, B)
		}
	} else {
		// Normal case (mono or stereo).
		for c := 0; c < CC; c++ {
			denormaliseBands(mode, X[c*N:], freq, oldBandE[c*nbEBands:], start, effEnd, M, downsample, silence)
			if debugCelt != 0 && c == 0 {
				s := "DBG freq:"
				for i := 0; i < 16; i++ {
					s += " " + fmt.Sprint(freq[i])
				}
				println(s)
				s = "DBG freq2:"
				for i := 16; i < 48; i++ {
					s += " " + fmt.Sprint(freq[i])
				}
				println(s)
			}
			for b := 0; b < B; b++ {
				cltMdctBackward(&mode.mdct, freq[b:], outSyn[c][NB*b:], mode.window, overlap, shift, B)
			}
		}
	}
	// Saturate IMDCT output.
	for c := 0; c < CC; c++ {
		for i := 0; i < N; i++ {
			outSyn[c][i] = sigSatVal(outSyn[c][i])
		}
	}
}

// sigSatVal mirrors SATURATE(x, SIG_SAT). In the float build SIG_SAT is
// 2^29-1 (arch.h), not the +/-32768 of the 16-bit API: the synthesis output
// may legitimately overshoot +/-32768 (e.g. the IMDCT of a loud band) and
// must be preserved so the postfilter and de-emphasis see the same values
// as the C reference.
func sigSatVal(x float32) float32 {
	if x > sigSat {
		return sigSat
	}
	if x < -sigSat {
		return -sigSat
	}
	return x
}

// tfDecode mirrors tf_decode.
func tfDecode(start, end, isTransient int, tfRes []int, LM int, dec *ecDec) {
	budget := int(dec.storage) * 8
	tell := dec.ecTell()
	logp := 2
	if isTransient == 0 {
		logp = 4
	}
	tfSelectRsv := 0
	if LM > 0 && tell+logp+1 <= budget {
		tfSelectRsv = 1
	}
	budget -= tfSelectRsv
	tfChanged := 0
	curr := 0
	for i := start; i < end; i++ {
		if tell+logp <= budget {
			curr ^= dec.ecDecBitLogp(uint32(logp))
			tell = dec.ecTell()
			tfChanged |= curr
		}
		tfRes[i] = curr
		if isTransient != 0 {
			logp = 4
		} else {
			logp = 5
		}
	}
	tfSelect := 0
	if tfSelectRsv != 0 &&
		tfSelectTable[LM][4*isTransient+0+tfChanged] !=
			tfSelectTable[LM][4*isTransient+2+tfChanged] {
		tfSelect = dec.ecDecBitLogp(1)
	}
	for i := start; i < end; i++ {
		tfRes[i] = int(tfSelectTable[LM][4*isTransient+2*tfSelect+tfRes[i]])
	}
}

// prefilterAndFold mirrors prefilter_and_fold.
func prefilterAndFold(st *celtDecoder, N int) {
	overlap := st.overlap
	CC := st.channels
	decodeBufSize := decPitchBufSize
	etmp := make([]float32, overlap)
	window := st.mode.window
	for c := 0; c < CC; c++ {
		base := c * (decodeBufSize + overlap)
		// Apply the pre-filter to the MDCT overlap for the next frame.
		combFilter(etmp, st.decodeMem, base+decodeBufSize-N,
			st.postfilterPeriodOld, st.postfilterPeriod, overlap,
			-st.postfilterGainOld, -st.postfilterGain,
			st.postfilterTapsetOld, st.postfilterTapset, nil, 0)
		// Simulate TDAC on the concealed audio.
		for i := 0; i < overlap/2; i++ {
			st.decodeMem[base+decodeBufSize-N+i] =
				window[i]*etmp[overlap-1-i] + window[overlap-i-1]*etmp[i]
		}
	}
}

// tapsetIcdf / spreadIcdf / trimIcdf tables.
var tapsetIcdf = [3]byte{2, 1, 0}
var spreadIcdf = [4]byte{25, 23, 2, 0}
var trimIcdf = [11]byte{126, 124, 119, 109, 87, 41, 19, 9, 4, 2, 0}

// celtDecodeWithEc mirrors celt_decode_with_ec for the clean-packet path.
func celtDecodeWithEc(st *celtDecoder, data []byte, pcm []float32, frameSize int, dec *ecDec, accum bool) int {
	if dumpSym && dec != nil {
		dumpSymf("celt entry tell %d start %d end %d len %d", dec.ecTell(), st.start, st.end, len(data))
	}
	var X []float32
	var fineQuant, pulses, cap, offsets, finePriority, tfRes []int
	var collapseMasks []byte
	mode := st.mode
	nbEBands := mode.nbEBands
	overlap := mode.overlap
	eBands := mode.eBands
	start := st.start
	end := st.end
	CC := st.channels
	decodeBufSize := decPitchBufSize

	frameSize *= st.downsample

	// Determine LM from the frame size.
	LM := 0
	for ; LM <= mode.maxLM; LM++ {
		if mode.shortMdctSize<<uint(LM) == frameSize {
			break
		}
	}
	if LM > mode.maxLM {
		return errBadArgCode
	}
	M := 1 << uint(LM)

	// len(data)==0 denotes a lost packet (PLC); otherwise the payload must fit
	// in a single CELT frame.
	if len(data) > 1275 || pcm == nil {
		return errBadArgCode
	}
	N := M * mode.shortMdctSize

	decodeMem := make([][]float32, CC)
	outSyn := make([][]float32, CC)
	for c := 0; c < CC; c++ {
		decodeMem[c] = st.decodeMem[c*(decodeBufSize+overlap):]
		outSyn[c] = decodeMem[c][decodeBufSize-N:]
	}

	effEnd := end
	if effEnd > mode.effEBands {
		effEnd = mode.effEBands
	}

	if len(data) <= 1 {
		// Packet loss: run PLC (noise-based or pitch-based).
		celtDecodeLost(st, N, LM)
		deemphasis(outSyn, pcm, N, CC, st.downsample, mode.preemph[:], st.preemphMemD[:], accum)
		return frameSize / st.downsample
	}

	if st.lossDuration == 0 {
		st.skipPlc = 0
	}

	var localDec ecDec
	if dec == nil {
		localDec.ecDecInit(data)
		dec = &localDec
	}

	C := st.streamChannels
	if C == 1 {
		for i := 0; i < nbEBands; i++ {
			st.oldBandE[i] = fmax32(st.oldBandE[i], st.oldBandE[nbEBands+i])
		}
	}

	totalBits := len(data) * 8
	tell := dec.ecTell()

	silence := false
	if tell >= totalBits {
		silence = true
	} else if tell == 1 {
		silence = dec.ecDecBitLogp(15) != 0
	}
	if silence {
		tell = len(data) * 8
		dec.nbitsTotal += tell - dec.ecTell()
	}

	postfilterGain := float32(0)
	postfilterPitch := 0
	postfilterTapset := 0
	if start == 0 && tell+16 <= totalBits {
		if dec.ecDecBitLogp(1) != 0 {
			octave := int(dec.ecDecUint(6))
			postfilterPitch = (16 << uint(octave)) + int(dec.ecDecBits(uint(4+octave))) - 1
			qg := int(dec.ecDecBits(3))
			if dec.ecTell()+2 <= totalBits {
				postfilterTapset = dec.ecDecIcdf(tapsetIcdf[:], 2)
			}
			postfilterGain = 0.09375 * float32(qg+1)
		}
		tell = dec.ecTell()
	}

	isTransient := 0
	if LM > 0 && tell+3 <= totalBits {
		isTransient = dec.ecDecBitLogp(3)
		dumpSymf("isTransient %d tell %d", isTransient, dec.ecTell())
		tell = dec.ecTell()
	}
	shortBlocks := 0
	if isTransient != 0 {
		shortBlocks = M
	}
	if debugCelt != 0 {
		println("PKT len=", len(data), " LM=", LM, " transient=", isTransient, " pf_gain=", postfilterGain, " pitch=", postfilterPitch, " silence=", silence, " total_bits=", totalBits)
	}

	// Decode the global flags.
	intraEner := 0
	if tell+3 <= totalBits {
		intraEner = dec.ecDecBitLogp(3)
		dumpSymf("intra %d tell %d", intraEner, dec.ecTell())
	}
	// If recovering from packet loss, make the energy prediction safe to
	// reduce the risk of loud artifacts.
	if intraEner == 0 && st.lossDuration != 0 {
		for c := 0; c < 2; c++ {
			var safety float32
			missing := imin(10, st.lossDuration>>uint(LM))
			if LM == 0 {
				safety = 1.5
			} else if LM == 1 {
				safety = 0.5
			}
			for i := start; i < end; i++ {
				idx := c*nbEBands + i
				if st.oldBandE[idx] < fmax32(st.oldLogE[idx], st.oldLogE2[idx]) {
					// If energy is going down already, continue the trend.
					E0 := st.oldBandE[idx]
					E1 := st.oldLogE[idx]
					E2 := st.oldLogE2[idx]
					slope := fmax32(E1-E0, 0.5*(E2-E0))
					slope = fmin32(slope, 2.0)
					E0 -= fmax32(0, float32(1+missing)*slope)
					st.oldBandE[idx] = fmax32(-20.0, E0)
				} else {
					// Otherwise take the min of the last frames.
					st.oldBandE[idx] = fmin32(fmin32(st.oldBandE[idx], st.oldLogE[idx]), st.oldLogE2[idx])
				}
				// Shorter frames have more natural fluctuations: play it safe.
				st.oldBandE[idx] -= safety
			}
		}
	}

	// Get band energies.
	if debugCelt != 0 {
		println("DBG before unquant_coarse: tell=", dec.ecTell(), " rng=", dec.rng, " silence=", silence, " intraEner=", intraEner, " LM=", LM, " len=", len(data))
	}
	unquantCoarseEnergy(mode, start, end, st.oldBandE, intraEner != 0, dec, C, LM)
	if debugCelt != 0 {
		println("DBG after unquant_coarse: tell=", dec.ecTell(), " rng=", dec.rng, " band0=", st.oldBandE[0])
	}

	tfRes = make([]int, nbEBands)
	tfDecode(start, end, isTransient, tfRes, LM, dec)

	tell = dec.ecTell()
	spreadDecision := spreadNormal
	if tell+4 <= totalBits {
		spreadDecision = dec.ecDecIcdf(spreadIcdf[:], 5)
		dumpSymf("spread %d tell %d", spreadDecision, dec.ecTell())
	}

	cap = make([]int, nbEBands)
	initCaps(mode, cap, LM, C)

	offsets = make([]int, nbEBands)
	dynallocLogp := 6
	totalBits <<= uint(bitres)
	tell = int(dec.ecTellFrac())
	for i := start; i < end; i++ {
		width := C * (int(eBands[i+1]) - int(eBands[i])) << uint(LM)
		quanta := imin(width<<uint(bitres), imax(6<<uint(bitres), width))
		dynallocLoopLogp := dynallocLogp
		boost := 0
		for tell+(dynallocLoopLogp<<uint(bitres)) < totalBits && boost < cap[i] {
			flag := dec.ecDecBitLogp(uint32(dynallocLoopLogp))
			dumpSymf("dynalloc band %d flag %d tell %d", i, flag, dec.ecTell())
			tell = int(dec.ecTellFrac())
			if flag == 0 {
				break
			}
			boost += quanta
			totalBits -= quanta
			dynallocLoopLogp = 1
		}
		offsets[i] = boost
		if boost > 0 {
			dynallocLogp = imax(2, dynallocLogp-1)
		}
	}

	fineQuant = make([]int, nbEBands)
	allocTrim := 5
	if tell+(6<<uint(bitres)) <= totalBits {
		allocTrim = dec.ecDecIcdf(trimIcdf[:], 7)
		dumpSymf("allocTrim %d tell %d", allocTrim, dec.ecTell())
	}

	bits := (len(data)*8)<<uint(bitres) - int(dec.ecTellFrac()) - 1
	antiCollapseRsv := 0
	if isTransient != 0 && LM >= 2 && bits >= (LM+2)<<uint(bitres) {
		antiCollapseRsv = 1 << uint(bitres)
	}
	bits -= antiCollapseRsv

	pulses = make([]int, nbEBands)
	finePriority = make([]int, nbEBands)
	var balance int32
	intensity := 0
	dualStereo := 0
	codedBands := cltComputeAllocation(mode, start, end, offsets, cap, allocTrim,
		&intensity, &dualStereo, int32(bits), &balance, pulses, fineQuant, finePriority,
		C, LM, dec, false, 0, 0)
	if debugCelt != 0 {
		println("DBG after alloc: tell=", dec.ecTell(), " tf=", dec.ecTellFrac(), " rng=", dec.rng, " codedBands=", codedBands, " balance=", balance, " bits=", bits)
		s := "DBG fineQuant:"
		for i := start; i < end; i++ {
			s += " " + fmt.Sprint(fineQuant[i])
		}
		println(s)
		s = "DBG finePriority:"
		for i := start; i < end; i++ {
			s += " " + fmt.Sprint(finePriority[i])
		}
		println(s)
		println("DBG codedBands=", codedBands, " tell=", dec.ecTell())
	}

	unquantFineEnergy(mode, start, end, st.oldBandE, nil, fineQuant, dec, C)
	if debugCelt != 0 {
		println("DBG after fine_energy: tell=", dec.ecTell(), " rng=", dec.rng, " offs=", dec.offs, " nbt=", dec.nbitsTotal, " band0=", st.oldBandE[0], " band1=", st.oldBandE[1])
	}

	X = make([]float32, C*N)

	// Move the decode memory forward.
	for c := 0; c < CC; c++ {
		copy(decodeMem[c][:decodeBufSize-N+overlap], decodeMem[c][N:decodeBufSize-N+overlap+N])
		// zero the rest
		// (the C uses OPUS_MOVE which is memmove over [N, decode_buffer_size-N+overlap+N))
	}

	collapseMasks = make([]byte, C*nbEBands)
	var seed uint32
	seed = st.rng
	seed = quantAllBands(false, mode, start, end, X, YOf(C, X), collapseMasks,
		nil, pulses, shortBlocks, spreadDecision, dualStereo, intensity, tfRes,
		int32(len(data))<<uint(bitres+3)-int32(antiCollapseRsv), balance, dec, LM,
		codedBands, seed, 10, st.disableInv)
	st.rng = seed

	antiCollapseOn := false
	if antiCollapseRsv > 0 {
		antiCollapseOn = dec.ecDecBits(1) != 0
	}
	unquantEnergyFinalise(mode, start, end, st.oldBandE, fineQuant, finePriority,
		len(data)*8-dec.ecTell(), dec, C)
	if debugCelt != 0 {
		s := "DBG anticollapse_on="
		if antiCollapseOn {
			s += "1"
		} else {
			s += "0"
		}
		s += " masks:"
		for i := 0; i < end; i++ {
			s += " " + fmt.Sprint(int(collapseMasks[i]))
		}
		println(s)
	}

	// DEBUG: dump spectrum energy after band unquantisation.
	if debugCelt != 0 {
		var xe float64
		for i := 0; i < C*N; i++ {
			xe += float64(X[i]) * float64(X[i])
		}
		println("DBG X energy=", xe, "C=", C, "N=", N)
		s := "DBG X:"
		for i := 0; i < 16; i++ {
			s += " " + fmt.Sprint(X[i])
		}
		println(s)
		for i := 0; i < nbEBands; i++ {
			println("  band", i, "pulses=", pulses[i], "oldBandE=", st.oldBandE[i])
		}
	}
	if debugCelt != 0 {
		println("DBG after finalise: tell=", dec.ecTell(), " band0=", st.oldBandE[0], " band1=", st.oldBandE[1])
	}
	if antiCollapseOn {
		_ = antiCollapse(mode, X, collapseMasks, LM, C, N, start, end,
			st.oldBandE, st.oldLogE, st.oldLogE2, pulses, st.rng, false)
	}

	if silence {
		for i := 0; i < C*nbEBands; i++ {
			st.oldBandE[i] = -28.0
		}
	}
	if debugCelt != 0 {
		s := "DBG Xpost:"
		for i := 590; i < 620; i++ {
			s += " " + fmt.Sprint(X[i])
		}
		println(s)
	}
	if st.prefilterAndFold != 0 {
		prefilterAndFold(st, N)
	}
	celtSynthesis(mode, X, outSyn, st.oldBandE, start, effEnd,
		C, CC, isTransient, LM, st.downsample, silence)

	for c := 0; c < CC; c++ {
		st.postfilterPeriod = imax(st.postfilterPeriod, combFilterMinPeriod)
		st.postfilterPeriodOld = imax(st.postfilterPeriodOld, combFilterMinPeriod)
		combFilter(outSyn[c], decodeMem[c], decodeBufSize-N,
			st.postfilterPeriodOld, st.postfilterPeriod, mode.shortMdctSize,
			st.postfilterGainOld, st.postfilterGain, st.postfilterTapsetOld, st.postfilterTapset,
			mode.window, overlap)
		if LM != 0 {
			combFilter(outSyn[c][mode.shortMdctSize:], decodeMem[c], decodeBufSize-N+mode.shortMdctSize,
				st.postfilterPeriod, postfilterPitch, N-mode.shortMdctSize,
				st.postfilterGain, postfilterGain, st.postfilterTapset, postfilterTapset,
				mode.window, overlap)
		}
	}
	st.postfilterPeriodOld = st.postfilterPeriod
	st.postfilterGainOld = st.postfilterGain
	st.postfilterTapsetOld = st.postfilterTapset
	st.postfilterPeriod = postfilterPitch
	st.postfilterGain = postfilterGain
	st.postfilterTapset = postfilterTapset
	if LM != 0 {
		st.postfilterPeriodOld = st.postfilterPeriod
		st.postfilterGainOld = st.postfilterGain
		st.postfilterTapsetOld = st.postfilterTapset
	}

	if C == 1 {
		copy(st.oldBandE[nbEBands:], st.oldBandE[:nbEBands])
	}
	if isTransient == 0 {
		copy(st.oldLogE2, st.oldLogE[:2*nbEBands])
		copy(st.oldLogE, st.oldBandE[:2*nbEBands])
	} else {
		for i := 0; i < 2*nbEBands; i++ {
			st.oldLogE[i] = fmin32(st.oldLogE[i], st.oldBandE[i])
		}
	}
	maxBackgroundIncrease := fmin32(160, float32(st.lossDuration+M)) * 0.001
	for i := 0; i < 2*nbEBands; i++ {
		st.backgroundLogE[i] = fmin32(st.backgroundLogE[i]+maxBackgroundIncrease, st.oldBandE[i])
	}
	for c := 0; c < 2; c++ {
		for i := 0; i < start; i++ {
			st.oldBandE[c*nbEBands+i] = 0
			st.oldLogE[c*nbEBands+i] = -28.0
			st.oldLogE2[c*nbEBands+i] = -28.0
		}
		for i := end; i < nbEBands; i++ {
			st.oldBandE[c*nbEBands+i] = 0
			st.oldLogE[c*nbEBands+i] = -28.0
			st.oldLogE2[c*nbEBands+i] = -28.0
		}
	}
	st.rng = dec.rng

	deemphasis(outSyn, pcm, N, CC, st.downsample, mode.preemph[:], st.preemphMemD[:], accum)
	if debugCelt != 0 {
		println("DBG deemph mem=", st.preemphMemD[0], " coef0=", mode.preemph[0])
		s := "DBG outsyn:"
		for i := 0; i < 16; i++ {
			s += " " + fmt.Sprint(outSyn[0][i])
		}
		println(s)
	}
	st.lossDuration = 0
	st.plcDuration = 0
	st.lastFrameType = frameNormal
	st.prefilterAndFold = 0

	if dec.ecTell() > 8*len(data) {
		return errInternalCode
	}
	if dec.ecGetError() != 0 {
		st.err = 1
	}
	return frameSize / st.downsample
}

// YOf returns Y for stereo (X+N slice), or nil for mono.
func YOf(C int, X []float32) []float32 {
	if C == 2 {
		return X[len(X)/2:]
	}
	return nil
}

const (
	errBadArgCode   = -1
	errInternalCode = -3
)

// debugCelt enables temporary intermediate-state dumps (0 = off).
const debugCelt = 0

// CeltDecoder is the exported wrapper for the internal CELT decoder, used by
// the opus package.
type CeltDecoder = celtDecoder

// resamplingFactor mirrors resampling_factor: the CELT layer always runs the
// 48 kHz mode and decimates the output by this factor.
func resamplingFactor(rate int) int {
	switch rate {
	case 48000:
		return 1
	case 24000:
		return 2
	case 16000:
		return 3
	case 12000:
		return 4
	case 8000:
		return 6
	}
	return 0
}

// NewCeltDecoder creates a CELT decoder for the given output sampling rate
// (8/12/16/24/48 kHz). Returns nil for unsupported rates.
func NewCeltDecoder(sampleRate, channels int) *CeltDecoder {
	downsample := resamplingFactor(sampleRate)
	if downsample == 0 {
		return nil
	}
	mode := getStaticMode(48000, 960)
	d := &celtDecoder{}
	bs := channels * (decPitchBufSize + mode.overlap)
	d.decodeMem = make([]float32, bs)
	d.oldBandE = make([]float32, 2*mode.nbEBands)
	d.oldLogE = make([]float32, 2*mode.nbEBands)
	d.oldLogE2 = make([]float32, 2*mode.nbEBands)
	d.backgroundLogE = make([]float32, 2*mode.nbEBands)
	d.lpc = make([]float32, channels*celtLpcOrder)
	celtDecoderInit(d, mode, channels)
	d.downsample = downsample
	return d
}

// DecodeWithEc decodes a single CELT frame into pcm (interleaved float, in
// the +/-1 normalized range scaled by 1/32768 of the internal resolution),
// returning the number of samples per channel.
func (d *CeltDecoder) DecodeWithEc(data []byte, pcm []float32, frameSize int) int {
	var dec *ecDec
	return celtDecodeWithEc(d, data, pcm, frameSize, dec, false)
}

// DecodeFrame decodes one CELT frame, optionally continuing from a range
// decoder that already consumed the SILK part (hybrid) and optionally
// accumulating into pcm instead of overwriting it.
func (d *CeltDecoder) DecodeFrame(data []byte, pcm []float32, frameSize int, rc *RangeDecoder, accum bool) int {
	return celtDecodeWithEc(d, data, pcm, frameSize, rc, accum)
}

// SetStartBand sets the first coded band (CELT_SET_START_BAND).
func (d *CeltDecoder) SetStartBand(start int) int {
	if start < 0 || start >= d.mode.nbEBands {
		return errBadArgCode
	}
	d.start = start
	return 0
}

// Window returns the MDCT window of the decoder mode.
func (d *CeltDecoder) Window() []float32 { return d.mode.window }

// Reset resets the decoder state.
func (d *CeltDecoder) Reset() {
	celtDecoderReset(d)
}

// SetChannels sets the decoder stream channels (CELT_SET_CHANNELS).
func (d *CeltDecoder) SetChannels(ch int) int {
	if ch < 1 || ch > 2 {
		return errBadArgCode
	}
	if d.streamChannels != ch {
		d.streamChannels = ch
	}
	return 0
}

// SetEndBand sets the highest coded band (CELT_SET_END_BAND).
func (d *CeltDecoder) SetEndBand(endBand int) int {
	if endBand < 1 || endBand > d.mode.nbEBands {
		return errBadArgCode
	}
	d.end = endBand
	return 0
}

// RNG returns the decoder's range-coder final value.
func (d *CeltDecoder) RNG() uint32 { return d.rng }

// SetComplexity sets the decoder complexity (CELT_SET_COMPLEXITY). It is used
// by the pitch-based PLC (complexity >= 5).
func (d *CeltDecoder) SetComplexity(c int) {
	if c < 0 {
		c = 0
	}
	if c > 10 {
		c = 10
	}
	d.complexity = c
}

// Complexity returns the decoder complexity (CELT_GET_COMPLEXITY).
func (d *CeltDecoder) Complexity() int { return d.complexity }

// SetDisableInv sets the phase-inversion-disabled flag
// (CELT_SET_PHASE_INVERSION_DISABLED). Note that a mono decoder starts with
// phase inversion disabled, mirroring celt_decoder_init.
func (d *CeltDecoder) SetDisableInv(v bool) {
	if v {
		d.disableInv = 1
	} else {
		d.disableInv = 0
	}
}

// DisableInv reports whether phase inversion is disabled
// (CELT_GET_PHASE_INVERSION_DISABLED).
func (d *CeltDecoder) DisableInv() bool { return d.disableInv != 0 }
