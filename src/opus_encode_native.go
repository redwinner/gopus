// Top-level Opus encoder, ported from src/opus_encoder.c: frame size selection,
// the tonality analysis and the mode/bandwidth hints derived from it, the
// SILK/CELT/hybrid mode scheduling and rate split, mono/stereo and bandwidth
// decisions, CBR/VBR rate handling, the delay compensation, the high-pass and
// the packet header. Redundancy frames (mode transitions) are not ported yet.

package opus

import (
	"math"

	"github.com/redwinner/gopus/internal/celt"
	"github.com/redwinner/gopus/internal/silk"
)

const (
	// opusAuto mirrors OPUS_AUTO.
	opusAuto = -1000

	// packetSizeCap mirrors the top-level packet_size_cap (excluding QEXT).
	packetSizeCap = 1276

	// DTX timing from silk/define.h: DTX starts after 10 speech frames
	// (200 ms) of inactivity and lasts at most 20 frames (400 ms).
	nbSpeechFramesBeforeDTX = 10
	maxConsecutiveDTX       = 20

	// verySmall mirrors VERY_SMALL (celt/arch.h) in the float build.
	verySmall = 1e-30
)

// Bandwidth thresholds for CELT-only mode selection, from opus_encoder.c.
var (
	monoVoiceBandwidthThresholds   = [8]int32{9000, 700, 9000, 700, 13500, 1000, 14000, 2000}
	monoMusicBandwidthThresholds   = [8]int32{9000, 700, 9000, 700, 11000, 1000, 12000, 2000}
	stereoVoiceBandwidthThresholds = [8]int32{9000, 700, 9000, 700, 13500, 1000, 14000, 2000}
	stereoMusicBandwidthThresholds = [8]int32{9000, 700, 9000, 700, 11000, 1000, 12000, 2000}

	// fecThresholds mirrors fec_thresholds (rate/hysteresis per bandwidth).
	fecThresholds = [10]int32{12000, 1000, 14000, 1000, 16000, 1000, 20000, 1000, 22000, 1000}
)

const (
	// vadNoDecision mirrors VAD_NO_DECISION.
	vadNoDecision = -1
	// dtxActivityThreshold mirrors DTX_ACTIVITY_THRESHOLD.
	dtxActivityThreshold float32 = 0.1
	// pseudoSNRThreshold mirrors PSEUDO_SNR_THRESHOLD (10^(25/10)).
	pseudoSNRThreshold float32 = 316.23
)

// hybridRateTable mirrors rate_table in compute_silk_rate_for_hybrid.
var hybridRateTable = [7][5]int32{
	{0, 0, 0, 0, 0},
	{12000, 10000, 10000, 11000, 11000},
	{16000, 13500, 13500, 15000, 15000},
	{20000, 16000, 16000, 18000, 18000},
	{24000, 18000, 18000, 21000, 21000},
	{32000, 22000, 22000, 28000, 28000},
	{64000, 38000, 38000, 50000, 50000},
}

// computeSilkRateForHybrid mirrors compute_silk_rate_for_hybrid.
func computeSilkRateForHybrid(rate, bandwidth, frame20ms, vbr, fec, channels int) int32 {
	r := int32(rate / channels)
	entry := 1 + frame20ms + 2*fec
	n := len(hybridRateTable)
	i := 1
	for ; i < n; i++ {
		if hybridRateTable[i][0] > r {
			break
		}
	}
	var silkRate int32
	if i == n {
		silkRate = hybridRateTable[i-1][entry]
		// For now, just give 50% of the extra bits to SILK.
		silkRate += (r - hybridRateTable[i-1][0]) / 2
	} else {
		lo := hybridRateTable[i-1][entry]
		hi := hybridRateTable[i][entry]
		x0 := hybridRateTable[i-1][0]
		x1 := hybridRateTable[i][0]
		silkRate = (lo*(x1-r) + hi*(r-x0)) / (x1 - x0)
	}
	if vbr == 0 {
		// Tiny boost to SILK for CBR.
		silkRate += 100
	}
	if Bandwidth(bandwidth) == BandwidthSuperWideband {
		silkRate += 300
	}
	silkRate *= int32(channels)
	// Small adjustment for stereo (calibrated for 32 kb/s).
	if channels == 2 && rate >= 12000 {
		silkRate -= 1000
	}
	return silkRate
}

// gainFade mirrors gain_fade.
func gainFade(in, out []float32, g1, g2 float32, overlap48, frameSize, channels int,
	window []float32, Fs int32) {
	inc := imaxInt(1, 48000/int(Fs))
	overlap := overlap48 / inc
	for c := 0; c < channels; c++ {
		for i := 0; i < overlap; i++ {
			w := window[i*inc]
			w = mulF32Celt(w, w)
			g := mulF32Celt(w, g2) + mulF32Celt(1-w, g1)
			out[i*channels+c] = mulF32Celt(g, in[i*channels+c])
		}
		for i := overlap; i < frameSize; i++ {
			out[i*channels+c] = mulF32Celt(g2, in[i*channels+c])
		}
	}
}

// computeRedundancyBytes mirrors compute_redundancy_bytes.
func computeRedundancyBytes(maxDataBytes, bitrateBps int32, frameRate, channels int) int {
	baseBits := int32(40*channels + 20)
	// Equivalent rate for 5 ms frames; VBR can afford to spend more.
	redundancyRate := bitrateBps + baseBits*int32(200-frameRate)
	redundancyRate = 3 * redundancyRate / 2
	redundancyBytes := int(redundancyRate / 1600)
	// Max rate we can use given CBR, or VBR with a cap.
	availableBits := maxDataBytes*8 - 2*baseBits
	cap := int((availableBits*240/int32(240+48000/frameRate) + baseBits) / 8)
	if redundancyBytes > cap {
		redundancyBytes = cap
	}
	// If we can't get enough bits for redundancy to be worth it, rely on PLC.
	if redundancyBytes > 4+8*channels {
		if redundancyBytes > 257 {
			redundancyBytes = 257
		}
	} else {
		redundancyBytes = 0
	}
	return redundancyBytes
}

// computeFrameEnergy mirrors compute_frame_energy for the float build: the
// mean of the squared samples.
func computeFrameEnergy(pcm []float32, frameSize, channels int) float32 {
	n := frameSize * channels
	var sum float32
	for _, v := range pcm[:n] {
		sum += mulF32Celt(v, v)
	}
	return sum / float32(n)
}

// Threshold bit-rates for switching between mono and stereo.
const (
	stereoVoiceThreshold = int32(19000)
	stereoMusicThreshold = int32(17000)
)

// modeThresholds mirrors mode_thresholds: SILK/CELT switch rates for mono and
// stereo, interpolated by the stereo width (the reference uses the stereo
// music entry for both terms of mode_music).
var modeThresholds = [2][2]int32{{64000, 10000}, {44000, 10000}}

// stereoWidthState mirrors StereoWidthState (src/opus_encoder.c).
type stereoWidthState struct {
	smoothedWidth float32
	maxFollower   float32
	XX, XY, YY    float32
}

// computeStereoWidth mirrors compute_stereo_width for the float build (in
// which the SHR32 steps are identities and RES2VAL16 passes samples through).
// It only ever runs on stereo input.
func computeStereoWidth(pcm []float32, frameSize int, Fs int32, mem *stereoWidthState) float32 {
	frameRate := int(Fs) / frameSize
	shortAlpha := 25 / float32(imaxInt(50, frameRate))
	var xx, xy, yy float32
	for i := 0; i < frameSize-3; i += 4 {
		var pxx, pxy, pyy float32
		for k := 0; k < 4; k++ {
			x := pcm[2*(i+k)]
			y := pcm[2*(i+k)+1]
			pxx += mulF32Celt(x, x)
			pxy += mulF32Celt(x, y)
			pyy += mulF32Celt(y, y)
		}
		xx += pxx
		xy += pxy
		yy += pyy
	}
	if !(xx < 1e9) || xx != xx || !(yy < 1e9) || yy != yy {
		xx, xy, yy = 0, 0, 0
	}
	mem.XX += mulF32Celt(shortAlpha, xx-mem.XX)
	// Rewritten in the reference to avoid overflows on abrupt sign change.
	mem.XY = mulF32Celt(1-shortAlpha, mem.XY) + mulF32Celt(shortAlpha, xy)
	mem.YY += mulF32Celt(shortAlpha, yy-mem.YY)
	mem.XX = fmax32(0, mem.XX)
	mem.XY = fmax32(0, mem.XY)
	mem.YY = fmax32(0, mem.YY)
	if fmax32(mem.XX, mem.YY) > 8e-4 {
		sqrtXX := float32(math.Sqrt(float64(mem.XX)))
		sqrtYY := float32(math.Sqrt(float64(mem.YY)))
		qrrtXX := float32(math.Sqrt(float64(sqrtXX)))
		qrrtYY := float32(math.Sqrt(float64(sqrtYY)))
		// Inter-channel correlation.
		mem.XY = fmin32(mem.XY, mulF32Celt(sqrtXX, sqrtYY))
		corr := mem.XY / (1e-15 + mulF32Celt(sqrtXX, sqrtYY))
		// Approximate loudness difference.
		ldiff := fabsF32(qrrtXX-qrrtYY) / (1e-15 + qrrtXX + qrrtYY)
		width := mulF32Celt(fmin32(1, float32(math.Sqrt(float64(1-mulF32Celt(corr, corr))))), ldiff)
		// Smoothing over one second.
		mem.smoothedWidth += (width - mem.smoothedWidth) / float32(frameRate)
		// Peak follower.
		mem.maxFollower = fmax32(mem.maxFollower-0.02/float32(frameRate), mem.smoothedWidth)
	}
	return fmin32(1, mulF32Celt(20, mem.maxFollower))
}

// bitrateToBits mirrors bitrate_to_bits (celt/celt.h).
func bitrateToBits(bitrate, Fs, frameSize int32) int32 {
	return bitrate * 6 / (6 * Fs / frameSize)
}

// bitsToBitrate mirrors bits_to_bitrate.
func bitsToBitrate(bits, Fs, frameSize int32) int32 {
	return bits * (6 * Fs / frameSize) / 6
}

// computeEquivRate mirrors compute_equiv_rate.
func computeEquivRate(bitrate int32, channels, frameRate int, vbr, mode, complexity, loss int) int32 {
	equiv := bitrate
	// Take into account overhead from smaller frames.
	if frameRate > 50 {
		equiv -= int32((40*channels + 20) * (frameRate - 50))
	}
	// CBR is about a 8% penalty for both SILK and CELT.
	if vbr == 0 {
		equiv -= equiv / 12
	}
	// Complexity makes about 10% difference (from 0 to 10) in general.
	equiv = equiv * int32(90+complexity) / 100
	if mode == modeSilkOnly || mode == modeHybrid {
		if complexity < 2 {
			equiv = equiv * 4 / 5
		}
		equiv -= equiv * int32(loss) / int32(6*loss+10)
	} else if mode == modeCeltOnly {
		// CELT complexity 0-4 doesn't have the pitch filter, which costs
		// about 10%.
		if complexity < 5 {
			equiv = equiv * 9 / 10
		}
	} else {
		// Mode not known yet: half the SILK loss.
		equiv -= equiv * int32(loss) / int32(12*loss+20)
	}
	return equiv
}

// userBitrateToBitrate mirrors user_bitrate_to_bitrate.
func userBitrateToBitrate(cfg *encoderConfig, frameSize, maxDataBytes int) int32 {
	Fs := int32(cfg.sampleRate)
	if frameSize == 0 {
		frameSize = int(Fs) / 400
	}
	maxBitrate := bitsToBitrate(int32(maxDataBytes*8), Fs, int32(frameSize))
	var userBitrate int32
	switch cfg.userBitrate {
	case Auto:
		userBitrate = 60*Fs/int32(frameSize) + Fs*int32(cfg.channels)
	case BitrateMax:
		userBitrate = 1500000
	default:
		userBitrate = int32(cfg.userBitrate)
	}
	if userBitrate > maxBitrate {
		return maxBitrate
	}
	return userBitrate
}

// genTOC mirrors gen_toc.
func genTOC(mode, frameRate, bandwidth, channels int) byte {
	period := 0
	for frameRate < 400 {
		frameRate <<= 1
		period++
	}
	var toc byte
	switch mode {
	case modeSilkOnly:
		toc = byte((bandwidth - int(BandwidthNarrowband)) << 5)
		toc |= byte((period - 2) << 3)
	case modeCeltOnly:
		tmp := bandwidth - int(BandwidthMediumband)
		if tmp < 0 {
			tmp = 0
		}
		toc = 0x80
		toc |= byte(tmp << 5)
		toc |= byte(period << 3)
	default: // hybrid
		toc = 0x60
		toc |= byte((bandwidth - int(BandwidthSuperWideband)) << 4)
		toc |= byte((period - 2) << 3)
	}
	if channels == 2 {
		toc |= 1 << 2
	}
	return toc
}

// isDigitalSilence mirrors is_digital_silence for the float build.
func isDigitalSilence(pcm []float32, frameSize, channels, lsbDepth int) bool {
	var sampleMax float32
	for i := 0; i < frameSize*channels; i++ {
		a := float32(math.Abs(float64(pcm[i])))
		if a > sampleMax {
			sampleMax = a
		}
	}
	return sampleMax <= 1/float32(uint32(1)<<uint(lsbDepth))
}

// dcReject mirrors the float dc_reject: a first-order DC blocker.
func dcReject(in []float32, cutoffHz int32, out []float32, hpMem *[4]float32, length, channels int, Fs int32) {
	coef := 6.3 * float32(cutoffHz) / float32(Fs)
	coef2 := 1 - coef
	if channels == 2 {
		m0 := hpMem[0]
		m2 := hpMem[2]
		for i := 0; i < length; i++ {
			x0 := in[2*i+0]
			x1 := in[2*i+1]
			out[2*i+0] = x0 - m0
			out[2*i+1] = x1 - m2
			m0 = mulF32Celt(coef, x0) + verySmall + mulF32Celt(coef2, m0)
			m2 = mulF32Celt(coef, x1) + verySmall + mulF32Celt(coef2, m2)
		}
		hpMem[0] = m0
		hpMem[2] = m2
	} else {
		m0 := hpMem[0]
		for i := 0; i < length; i++ {
			x := in[i]
			out[i] = x - m0
			m0 = mulF32Celt(coef, x) + verySmall + mulF32Celt(coef2, m0)
		}
		hpMem[0] = m0
	}
}

// stereoFade mirrors stereo_fade: it cross-feeds the difference signal to
// reduce the stereo width.
func stereoFade(in, out []float32, g1, g2 float32, overlap48, frameSize, channels int,
	window []float32, Fs int32) {
	inc := imaxInt(1, int(48000/Fs))
	overlap := overlap48 / inc
	g1 = 1 - g1
	g2 = 1 - g2
	i := 0
	for ; i < overlap; i++ {
		w := window[i*inc]
		w = mulF32Celt(w, w)
		g := mulF32Celt(w, g2) + mulF32Celt(1-w, g1)
		diff := 0.5 * (in[i*channels] - in[i*channels+1])
		diff = mulF32Celt(g, diff)
		out[i*channels] -= diff
		out[i*channels+1] += diff
	}
	for ; i < frameSize; i++ {
		diff := 0.5 * (in[i*channels] - in[i*channels+1])
		diff = mulF32Celt(g2, diff)
		out[i*channels] -= diff
		out[i*channels+1] += diff
	}
}

// celtMulF32 keeps a float32 multiply from being contracted into an FMA, as in
// the internal/celt package.
func mulF32Celt(a, b float32) float32 {
	return math.Float32frombits(math.Float32bits(a * b))
}

// frameSizeSelect mirrors frame_size_select.
func frameSizeSelect(application Application, frameSize int, variableDuration FrameDuration, Fs int) int {
	if frameSize < Fs/400 {
		return -1
	}
	var newSize int
	if variableDuration == FrameSizeArg {
		newSize = frameSize
	} else if variableDuration >= FrameSize2_5ms && variableDuration <= FrameSize120ms {
		if variableDuration <= FrameSize40ms {
			newSize = (Fs / 400) << uint(variableDuration-FrameSize2_5ms)
		} else {
			newSize = (int(variableDuration) - int(FrameSize2_5ms) - 2) * Fs / 50
		}
	} else {
		return -1
	}
	if newSize > frameSize {
		return -1
	}
	if newSize > Fs {
		return -1
	}
	if 400*newSize != Fs && 200*newSize != Fs && 100*newSize != Fs &&
		50*newSize != Fs && 25*newSize != Fs && 50*newSize != 3*Fs &&
		50*newSize != 4*Fs && 50*newSize != 5*Fs && 50*newSize != 6*Fs {
		return -1
	}
	if application == RestrictedSilk && newSize < Fs/100 {
		return -1
	}
	return newSize
}

// opusPacketPad mirrors opus_packet_pad for the single-frame packets the CELT
// encoder produces: it rewrites the packet as code 3 with trailing padding.
func opusPacketPad(data []byte, length, newLen int) int {
	if length < 1 {
		return -1
	}
	if length == newLen {
		return 0
	}
	if length > newLen {
		return -1
	}
	// Code 3 with one frame: header + payload.
	payload := make([]byte, length-1)
	copy(payload, data[1:])
	toc := data[0] & 0xFC
	totSize := 1*len(payload) + 2
	if totSize > newLen {
		return -1
	}
	out := data[:newLen]
	out[0] = toc | 0x3
	out[1] = 1
	padAmount := newLen - totSize
	ptr := 2
	if padAmount != 0 {
		out[1] |= 0x40
		nb255s := (padAmount - 1) / 255
		for i := 0; i < nb255s; i++ {
			out[ptr] = 255
			ptr++
		}
		out[ptr] = byte(padAmount - 255*nb255s - 1)
		ptr++
	}
	copy(out[ptr:], payload)
	ptr += len(payload)
	if padAmount != 0 {
		onesBegin := totSize + (padAmount-1)/255 + 1
		onesEnd := totSize + padAmount
		for i := onesBegin; i < onesEnd; i++ {
			out[i] = 0x01
		}
	}
	for ptr < newLen {
		out[ptr] = 0
		ptr++
	}
	return 0
}

func iminInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func imaxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func imin32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func imax32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// maxDataBytesFor returns the per-packet buffer size the encoder assumes. For
// VBR the whole packet budget is offered (the encoder picks the size); for CBR
// it matches the rate so that the padding step produces a packet of the
// intended size (mirroring how opus_encode callers size their buffer).
func (e *Encoder) maxDataBytesFor(frameSize int) int {
	if e.cfg.vbr {
		return e.cfg.maxPacketBytes
	}
	Fs := int32(e.cfg.sampleRate)
	// The CBR budget is derived from the caller's packet budget exactly like
	// opus_encode_native does (the per-frame cap of packetSizeCap applies only
	// later, per sub-frame), so a cap above packetSizeCap still lets a long
	// frame use the full budget.
	bitrate := userBitrateToBitrate(&e.cfg, frameSize, e.cfg.maxPacketBytes)
	n := int(bitrate*int32(frameSize)/(8*Fs)) + 1
	if n < 2 {
		n = 2
	}
	if n > e.cfg.maxPacketBytes {
		n = e.cfg.maxPacketBytes
	}
	return n
}

// encodeNative ports opus_encode_native. pcm holds interleaved opus_res
// samples in the +/-1 range. It returns the number of bytes written to data.
// The analysis sees the frame's own channels.
func (e *Encoder) encodeNative(pcm []float32, analysisFrameSize int, data []byte, maxDataBytesIn int, lsbDepth int, floatAPI bool) (int, error) {
	return e.encodeNativeAnalysis(pcm, analysisFrameSize, data, maxDataBytesIn, lsbDepth, floatAPI,
		pcm, 0, -2, e.cfg.channels)
}

// encodeNativeAnalysis ports opus_encode_native. pcm holds interleaved opus_res
// samples in the +/-1 range and is what gets encoded, while analysisPCM is the
// buffer the tonality analysis reads: for a multistream stream it is the full
// mix, with c1/c2 selecting the channels of this stream (c2 == -1 for a mono
// stream, c2 == -2 to downmix all channels) and analysisChannels its channel
// count. It returns the number of bytes written to data.
func (e *Encoder) encodeNativeAnalysis(pcm []float32, analysisFrameSize int, data []byte, maxDataBytesIn int, lsbDepth int, floatAPI bool,
	analysisPCM []float32, c1, c2, analysisChannels int) (int, error) {
	Fs := int32(e.cfg.sampleRate)
	channels := e.cfg.channels

	frameSize := frameSizeSelect(e.cfg.application, analysisFrameSize, e.cfg.expertFrameDuration, int(Fs))
	if frameSize < 0 {
		return 0, optionError("frame-size", ErrBadArg)
	}

	origMaxDataBytes := maxDataBytesIn
	// Just avoid insane packet sizes here, but the real bounds are applied
	// later on (a single Opus frame is capped at packetSizeCap bytes, a packet
	// holding several of them at six times that).
	maxDataBytes := iminInt(origMaxDataBytes, packetSizeCap*6)
	if frameSize <= 0 || maxDataBytes <= 0 {
		return 0, optionError("max-data-bytes", ErrBadArg)
	}
	if maxDataBytes == 1 && int(Fs) == frameSize*10 {
		return 0, optionError("max-data-bytes", ErrBufferTooSmall)
	}
	lsbDepth = iminInt(lsbDepth, e.cfg.lsbDepth)

	if e.celt == nil && e.silk == nil {
		return 0, optionError("encode", ErrInvalidState)
	}

	// Signal analysis and mode/bandwidth hints from it (float build: runs at
	// complexity >= 7, 16-48 kHz, outside restricted SILK).
	isSilence := isDigitalSilence(pcm, frameSize, channels, lsbDepth)
	var analysisInfo analysisInfo
	analysisReadPosBak := -1
	analysisReadSubframeBak := -1
	if e.cfg.complexity >= 7 && Fs >= 16000 && Fs <= 48000 && e.cfg.application != RestrictedSilk {
		analysisReadPosBak = e.analysis.readPos
		analysisReadSubframeBak = e.analysis.readSubframe
		runAnalysis(&e.analysis, analysisPCM, analysisFrameSize, frameSize, c1, c2, analysisChannels, Fs,
			lsbDepth, downmixRes(floatAPI), &analysisInfo)
	} else if e.analysis.initialized != 0 {
		tonalityAnalysisReset(&e.analysis)
	}

	// Reset voice_ratio if this frame is not silent or if analysis is disabled.
	// Otherwise, preserve voice_ratio from the last non-silent frame.
	if !isSilence {
		e.voiceRatio = -1
	}
	e.detectedBandwidth = 0
	if analysisInfo.valid != 0 {
		if e.cfg.signal == AutoSignal {
			var prob float32
			switch e.prevMode {
			case 0:
				prob = analysisInfo.musicProb
			case modeCeltOnly:
				prob = analysisInfo.musicProbMax
			default:
				prob = analysisInfo.musicProbMin
			}
			e.voiceRatio = int(math.Floor(0.5 + float64(100*(1-prob))))
		}
		switch {
		case analysisInfo.bandwidth <= 12:
			e.detectedBandwidth = BandwidthNarrowband
		case analysisInfo.bandwidth <= 14:
			e.detectedBandwidth = BandwidthMediumband
		case analysisInfo.bandwidth <= 16:
			e.detectedBandwidth = BandwidthWideband
		case analysisInfo.bandwidth <= 18:
			e.detectedBandwidth = BandwidthSuperWideband
		default:
			e.detectedBandwidth = BandwidthFullband
		}
	}

	// Track the peak signal energy.
	if analysisInfo.valid == 0 || analysisInfo.activityProbability > dtxActivityThreshold {
		if !isSilence {
			e.peakSignalEnergy = fmax32(mulF32Celt(0.999, e.peakSignalEnergy),
				computeFrameEnergy(pcm, frameSize, channels))
		}
	}

	// Keep the SILK control block in sync with the configured parameters.
	e.silkMode.Complexity = e.cfg.complexity
	e.silkMode.PacketLossPercentage = e.cfg.packetLossPerc
	e.silkMode.UseInBandFEC = b2i(e.cfg.inbandFEC)
	e.silkMode.UseDTX = b2i(e.cfg.dtx && !(analysisInfo.valid != 0 || isSilence))

	bitrateBps := userBitrateToBitrate(&e.cfg, frameSize, maxDataBytes)
	frameRate := int(Fs) / frameSize
	useVBR := 0
	if e.cfg.vbr {
		useVBR = 1
	}
	if !e.cfg.vbr {
		cbrBytes := int(imin32((bitrateToBits(bitrateBps, Fs, int32(frameSize))+4)/8, int32(maxDataBytes)))
		bitrateBps = bitsToBitrate(int32(cbrBytes*8), Fs, int32(frameSize))
		// Make sure we provide at least one byte to avoid failing.
		maxDataBytes = imaxInt(1, cbrBytes)
	}

	if maxDataBytes < 3 || bitrateBps < int32(3*frameRate*8) ||
		(frameRate < 50 && (int32(maxDataBytes)*int32(frameRate) < 300 || bitrateBps < 2400)) {
		// If the space is too low to do something useful, emit a 'PLC' frame.
		tocmode := e.mode
		bw := e.bandwidth
		if bw == 0 {
			bw = BandwidthNarrowband
		}
		packetCode := 0
		numMultiframes := 0
		if tocmode == 0 {
			tocmode = modeSilkOnly
		}
		if frameRate > 100 {
			tocmode = modeCeltOnly
		}
		// 40 ms -> 2 x 20 ms if in CELT-only or hybrid mode.
		if frameRate == 25 && tocmode != modeSilkOnly {
			frameRate = 50
			packetCode = 1
		}
		// >= 60 ms frames.
		if frameRate <= 16 {
			if maxDataBytes == 1 || (tocmode == modeSilkOnly && frameRate != 10) {
				tocmode = modeSilkOnly
				if frameRate <= 12 {
					packetCode = 1
				}
				if frameRate == 12 {
					frameRate = 25
				} else {
					frameRate = 16
				}
			} else {
				numMultiframes = 50 / frameRate
				frameRate = 50
				packetCode = 3
			}
		}
		if tocmode == modeSilkOnly && bw > BandwidthWideband {
			bw = BandwidthWideband
		} else if tocmode == modeCeltOnly && bw == BandwidthMediumband {
			bw = BandwidthNarrowband
		} else if tocmode == modeHybrid && bw <= BandwidthSuperWideband {
			bw = BandwidthSuperWideband
		}
		data[0] = genTOC(tocmode, frameRate, int(bw), e.streamChannels) | byte(packetCode)
		ret := 1
		if packetCode > 1 {
			ret = 2
		}
		if maxDataBytes < ret {
			maxDataBytes = ret
		}
		if packetCode == 3 {
			data[1] = byte(numMultiframes)
		}
		e.rangeFinal = 0
		if !e.cfg.vbr {
			if opusPacketPad(data[:maxDataBytes], ret, maxDataBytes) != 0 {
				return 0, optionError("encode", ErrInternalError)
			}
			ret = maxDataBytes
		}
		e.prevMode = e.mode
		e.prevChannels = e.streamChannels
		e.prevFrameSize = frameSize
		e.first = false
		return ret, nil
	}

	// Equivalent 20-ms rate for mode/channel/bandwidth decisions.
	equivRate := computeEquivRate(bitrateBps, channels, frameRate, useVBR, 0,
		e.cfg.complexity, e.cfg.packetLossPerc)

	voiceEst := 0
	switch e.cfg.signal {
	case SignalVoice:
		voiceEst = 127
	case SignalMusic:
		voiceEst = 0
	default:
		if e.voiceRatio >= 0 {
			voiceEst = e.voiceRatio * 327 >> 8
			// For AUDIO, never be more than 90% confident of having speech.
			if e.cfg.application == Audio {
				voiceEst = iminInt(voiceEst, 115)
			}
		} else if e.cfg.application == VoIP {
			voiceEst = 115
		} else {
			voiceEst = 48
		}
	}

	// Rate-dependent mono/stereo decision.
	if e.cfg.forceChannels != Auto && channels == 2 {
		e.streamChannels = e.cfg.forceChannels
	} else if channels == 2 {
		stereoThreshold := stereoMusicThreshold +
			(int32(voiceEst)*int32(voiceEst)*(stereoVoiceThreshold-stereoMusicThreshold))>>14
		if e.streamChannels == 2 {
			stereoThreshold -= 1000
		} else {
			stereoThreshold += 1000
		}
		if equivRate > stereoThreshold {
			e.streamChannels = 2
		} else {
			e.streamChannels = 1
		}
	} else {
		e.streamChannels = channels
	}
	// Update equivalent rate for the channels decision.
	equivRate = computeEquivRate(bitrateBps, e.streamChannels, frameRate, useVBR, 0,
		e.cfg.complexity, e.cfg.packetLossPerc)

	// Stereo width: it interpolates the SILK/CELT mode thresholds (and is only
	// computed for applications that may choose the mode).
	stereoWidth := float32(0)
	if channels == 2 && e.cfg.forceChannels != 1 {
		stereoWidth = computeStereoWidth(pcm, frameSize, Fs, &e.widthMem)
	}

	// Mode selection. The restricted applications pin the mode; VoIP and Audio
	// pick between SILK-only and CELT-only from the equivalent rate.
	switch e.cfg.application {
	case RestrictedSilk:
		e.mode = modeSilkOnly
	case RestrictedCelt, RestrictedLowDelay:
		e.mode = modeCeltOnly
	default:
		if e.cfg.forceMode != ForceModeAuto {
			e.mode = int(e.cfg.forceMode)
			break
		}
		// Interpolate the thresholds by the stereo width (the reference uses
		// the stereo music entry for both terms of mode_music).
		modeVoice := mulF32Celt(1-stereoWidth, float32(modeThresholds[0][0])) +
			mulF32Celt(stereoWidth, float32(modeThresholds[1][0]))
		modeMusic := mulF32Celt(1-stereoWidth, float32(modeThresholds[1][1])) +
			mulF32Celt(stereoWidth, float32(modeThresholds[1][1]))
		threshold := int32(modeMusic) +
			(int32(voiceEst)*int32(voiceEst)*(int32(modeVoice)-int32(modeMusic)))>>14
		// Bias towards SILK for VoIP because of some useful features.
		if e.cfg.application == VoIP {
			threshold += 8000
		}
		// Hysteresis.
		if e.prevMode == modeCeltOnly {
			threshold -= 4000
		} else if e.prevMode > 0 {
			threshold += 4000
		}
		if equivRate >= threshold {
			e.mode = modeCeltOnly
		} else {
			e.mode = modeSilkOnly
		}
		// When FEC is enabled and there is enough packet loss, use SILK.
		if e.silkMode.UseInBandFEC != 0 && e.silkMode.PacketLossPercentage > (128-voiceEst)>>4 {
			e.mode = modeSilkOnly
		}
		// When encoding voice with DTX, SILK can do it cheaply.
		if e.silkMode.UseDTX != 0 && voiceEst > 100 {
			e.mode = modeSilkOnly
		}
		// If max_data_bytes represents less than 6 kb/s, switch to CELT-only.
		rateFloor := int32(6000)
		if frameRate > 50 {
			rateFloor = 9000
		}
		if int32(maxDataBytes) < bitrateToBits(rateFloor, Fs, int32(frameSize))/8 {
			e.mode = modeCeltOnly
		}
	}

	// Prevent a switch to SILK for frames shorter than 10 ms.
	if e.mode != modeCeltOnly && frameSize < int(Fs)/100 {
		e.mode = modeCeltOnly
	}
	// LFE streams are CELT-only.
	if e.cfg.lfe && e.cfg.application != RestrictedSilk {
		e.mode = modeCeltOnly
	}

	// Mode transitions carry a 5 ms redundancy frame from the old mode.
	redundancy := 0
	celtToSilk := 0
	toCelt := 0
	if e.prevMode > 0 &&
		((e.mode != modeCeltOnly && e.prevMode == modeCeltOnly) ||
			(e.mode == modeCeltOnly && e.prevMode != modeCeltOnly)) {
		redundancy = 1
		celtToSilk = b2i(e.mode != modeCeltOnly)
		if celtToSilk == 0 {
			// Switch to SILK/hybrid if the frame is 10 ms or more.
			if frameSize >= int(Fs)/100 {
				e.mode = e.prevMode
				toCelt = 1
			} else {
				redundancy = 0
			}
		}
	}

	// Delay stereo->mono transitions by two frames so that SILK can do a
	// smooth downmix.
	if e.streamChannels == 1 && e.prevChannels == 2 && e.silkMode.ToMono == 0 &&
		e.mode != modeCeltOnly && e.prevMode != modeCeltOnly {
		e.silkMode.ToMono = 1
		e.streamChannels = 2
	} else {
		e.silkMode.ToMono = 0
	}

	// Update the equivalent rate with the mode decision.
	equivRate = computeEquivRate(bitrateBps, e.streamChannels, frameRate, useVBR, e.mode,
		e.cfg.complexity, e.cfg.packetLossPerc)

	prefill := 0
	if e.mode != modeCeltOnly && e.prevMode == modeCeltOnly {
		// Coming from CELT: the SILK core restarts and the first frame is
		// prefilled so that the switch does not leave a gap.
		var dummy silk.EncControl
		silk.InitEncoder(e.silk, channels, 0, &dummy)
		prefill = 1
	}

	maxRate := bitsToBitrate(int32(maxDataBytes*8), Fs, int32(frameSize))

	// Automatic (rate-dependent) bandwidth selection. Once SILK is running it
	// decides when the bandwidth may switch again.
	if e.mode == modeCeltOnly || e.first || e.silkMode.AllowBandwidthSwitch != 0 {
		voiceBandwidthThresholds := monoVoiceBandwidthThresholds
		musicBandwidthThresholds := monoMusicBandwidthThresholds
		if channels == 2 && e.cfg.forceChannels != 1 {
			voiceBandwidthThresholds = stereoVoiceBandwidthThresholds
			musicBandwidthThresholds = stereoMusicBandwidthThresholds
		}
		var bandwidthThresholds [8]int32
		for i := 0; i < 8; i++ {
			bandwidthThresholds[i] = musicBandwidthThresholds[i] +
				(int32(voiceEst)*int32(voiceEst)*(voiceBandwidthThresholds[i]-musicBandwidthThresholds[i]))>>14
		}
		bandwidth := int(BandwidthFullband)
		for {
			idx := 2 * (bandwidth - int(BandwidthMediumband))
			threshold := bandwidthThresholds[idx]
			hysteresis := bandwidthThresholds[idx+1]
			if !e.first {
				if int(e.autoBandwidth) >= bandwidth {
					threshold -= hysteresis
				} else {
					threshold += hysteresis
				}
			}
			if equivRate >= threshold {
				break
			}
			bandwidth--
			if bandwidth <= int(BandwidthNarrowband) {
				break
			}
		}
		// Mediumband is only used when explicitly requested.
		if bandwidth == int(BandwidthMediumband) {
			bandwidth = int(BandwidthWideband)
		}
		e.bandwidth = Bandwidth(bandwidth)
		e.autoBandwidth = Bandwidth(bandwidth)
		// Prevents any transition to SWB/FB until the SILK layer has fully
		// switched to WB mode and turned the variable LP filter off.
		if !e.first && e.mode != modeCeltOnly && e.silkMode.InWBmodeWithoutVariableLP == 0 &&
			e.bandwidth > BandwidthWideband {
			e.bandwidth = BandwidthWideband
		}
	}

	if e.bandwidth > e.cfg.maxBandwidth {
		e.bandwidth = e.cfg.maxBandwidth
	}
	if e.cfg.userBandwidth != Bandwidth(Auto) {
		e.bandwidth = e.cfg.userBandwidth
	}
	// This prevents us from using hybrid at unsafe CBR/max rates.
	if e.mode != modeCeltOnly && maxRate < 15000 {
		if e.bandwidth > BandwidthWideband {
			e.bandwidth = BandwidthWideband
		}
	}
	// Prevents Opus from wasting bits on frequencies above the input Nyquist.
	if Fs <= 24000 && e.bandwidth > BandwidthSuperWideband {
		e.bandwidth = BandwidthSuperWideband
	}
	if Fs <= 16000 && e.bandwidth > BandwidthWideband {
		e.bandwidth = BandwidthWideband
	}
	if Fs <= 12000 && e.bandwidth > BandwidthMediumband {
		e.bandwidth = BandwidthMediumband
	}
	if Fs <= 8000 && e.bandwidth > BandwidthNarrowband {
		e.bandwidth = BandwidthNarrowband
	}
	if e.cfg.lfe {
		e.bandwidth = BandwidthNarrowband
	}
	// Use detected bandwidth to reduce the encoded bandwidth.
	if e.detectedBandwidth != 0 && e.cfg.userBandwidth == Bandwidth(Auto) {
		var minDetectedBandwidth Bandwidth
		// Makes bandwidth detection more conservative just in case the
		// detector gets it wrong when we could have coded a high bandwidth
		// transparently.
		switch {
		case equivRate <= int32(18000*e.streamChannels) && e.mode == modeCeltOnly:
			minDetectedBandwidth = BandwidthNarrowband
		case equivRate <= int32(24000*e.streamChannels) && e.mode == modeCeltOnly:
			minDetectedBandwidth = BandwidthMediumband
		case equivRate <= int32(30000*e.streamChannels):
			minDetectedBandwidth = BandwidthWideband
		case equivRate <= int32(44000*e.streamChannels):
			minDetectedBandwidth = BandwidthSuperWideband
		default:
			minDetectedBandwidth = BandwidthFullband
		}
		if minDetectedBandwidth > e.detectedBandwidth {
			e.detectedBandwidth = minDetectedBandwidth
		}
		if e.detectedBandwidth < e.bandwidth {
			e.bandwidth = e.detectedBandwidth
		}
	}
	// CELT mode doesn't support mediumband, use wideband instead.
	if e.mode == modeCeltOnly && e.bandwidth == BandwidthMediumband {
		e.bandwidth = BandwidthWideband
	}
	e.silkMode.LBRRCoded = decideFec(e.silkMode.UseInBandFEC, e.silkMode.PacketLossPercentage,
		e.silkMode.LBRRCoded, e.mode, &e.bandwidth, equivRate)
	if e.cfg.application == RestrictedSilk && e.bandwidth > BandwidthWideband {
		e.bandwidth = BandwidthWideband
	}
	e.bitrateBps = bitrateBps

	// SILK plus a bandwidth above WB is coded as hybrid.
	currBandwidth := e.bandwidth
	if e.mode == modeSilkOnly && currBandwidth > BandwidthWideband {
		e.mode = modeHybrid
	}
	if e.mode == modeHybrid && currBandwidth <= BandwidthWideband {
		e.mode = modeSilkOnly
	}
	if e.mode == modeHybrid {
		silkRate := computeSilkRateForHybrid(int(e.bitrateBps), int(currBandwidth),
			b2i(int(Fs) == 50*frameSize), b2i(e.cfg.vbr), e.silkMode.LBRRCoded, e.streamChannels)
		// At very low bitrates the hybrid split can leave CELT with less than
		// its minimum bitrate; use SILK-only instead.
		if e.bitrateBps-silkRate <= 500 {
			e.mode = modeSilkOnly
			e.bandwidth = BandwidthWideband
		}
	}

	// Frames longer than 20 ms are split into sub-frames that the repacketizer
	// packs into a single packet. SILK-only mode can code up to 60 ms at once.
	if (frameSize > int(Fs)/50 && e.mode != modeSilkOnly) || frameSize > 3*int(Fs)/50 {
		return e.encodeMultiFrame(pcm, frameSize, data, maxDataBytes, lsbDepth, floatAPI,
			&analysisInfo, equivRate, analysisReadPosBak, analysisReadSubframeBak,
			redundancy, celtToSilk, toCelt, prefill)
	}
	return e.encodeFrameNative(pcm, frameSize, data, maxDataBytes, lsbDepth, floatAPI,
		&analysisInfo, isSilence, equivRate, false, redundancy, celtToSilk, toCelt, prefill)
}

// decideFec mirrors decide_fec: it returns whether to code LBRR frames and may
// lower *bandwidth to keep FEC affordable.
func decideFec(useInBandFEC, packetLossPerc, lastFec, mode int, bandwidth *Bandwidth, rate int32) int {
	if useInBandFEC == 0 || packetLossPerc == 0 || mode == modeCeltOnly {
		return 0
	}
	origBandwidth := *bandwidth
	for {
		idx := int(*bandwidth - BandwidthNarrowband)
		lbrrRateThresBps := fecThresholds[2*idx]
		hysteresis := fecThresholds[2*idx+1]
		if lastFec == 1 {
			lbrrRateThresBps -= hysteresis
		}
		if lastFec == 0 {
			lbrrRateThresBps += hysteresis
		}
		loss := packetLossPerc
		if loss > 25 {
			loss = 25
		}
		// silk_SMULWB(silk_MUL(thresh, 125-loss), SILK_FIX_CONST(0.01, 16)).
		const fix001 = int64(655) // SILK_FIX_CONST(0.01, 16)
		lbrrRateThresBps = int32((int64(lbrrRateThresBps*int32(125-loss)) * fix001) >> 16)
		// If loss <= 5%, we look at whether we have enough rate to enable FEC.
		// If loss > 5%, we decrease the bandwidth until we can enable FEC.
		if rate > lbrrRateThresBps {
			return 1
		} else if packetLossPerc <= 5 {
			return 0
		} else if *bandwidth > BandwidthNarrowband {
			*bandwidth--
		} else {
			break
		}
	}
	// Couldn't find any bandwidth to enable FEC, keep original bandwidth.
	*bandwidth = origBandwidth
	return 0
}

// encodeMultiFrame mirrors the long-frame branch of opus_encode_native: it
// splits the packet into sub-frames of at most 20 ms and packs them with the
// repacketizer. In CELT-only mode every sub-frame is Fs/50 samples.
func (e *Encoder) encodeMultiFrame(pcm []float32, frameSize int, data []byte, maxDataBytes int,
	lsbDepth int, floatAPI bool, analysisInfo *analysisInfo, equivRate int32,
	analysisReadPosBak, analysisReadSubframeBak, redundancy, celtToSilk, toCelt, prefill int) (int, error) {

	Fs := int32(e.cfg.sampleRate)
	channels := e.cfg.channels
	encFrameSize := int(Fs) / 50
	if e.mode == modeSilkOnly {
		switch frameSize {
		case 2 * int(Fs) / 25: // 80 ms -> 2 x 40 ms
			encFrameSize = int(Fs) / 25
		case 3 * int(Fs) / 25: // 120 ms -> 2 x 60 ms
			encFrameSize = 3 * int(Fs) / 50
		default: // 100 ms -> 5 x 20 ms
			encFrameSize = int(Fs) / 50
		}
	}
	nbFrames := frameSize / encFrameSize

	if analysisReadPosBak != -1 {
		// Reset the analysis position to the beginning of the first frame so it
		// can be used one frame at a time.
		e.analysis.readPos = analysisReadPosBak
		e.analysis.readSubframe = analysisReadSubframeBak
	}

	// Worst cases: 2 frames -> code 2 with different compressed sizes,
	// >2 frames -> code 3 VBR.
	maxHeaderBytes := 3
	if nbFrames != 2 {
		maxHeaderBytes = 2 + (nbFrames-1)*2
	}
	repacketizeLen := maxDataBytes
	maxLenSum := nbFrames + repacketizeLen - maxHeaderBytes

	tmpData := make([]byte, maxLenSum)
	rp := NewRepacketizer()
	totSize := 0
	dtxCount := 0
	for i := 0; i < nbFrames; i++ {
		currMax := int(bitrateToBits(e.bitrateBps, Fs, int32(encFrameSize)) / 8)
		if maxLenSum/nbFrames < currMax {
			currMax = maxLenSum / nbFrames
		}
		if maxLenSum-totSize < currMax {
			currMax = maxLenSum - totSize
		}
		if analysisReadPosBak != -1 {
			// Get the analysis for the current frame.
			tonalityGetInfo(&e.analysis, analysisInfo, encFrameSize)
		}
		sub := pcm[i*channels*encFrameSize:]
		isSilence := isDigitalSilence(sub, encFrameSize, channels, lsbDepth)
		frameToCelt := b2i(toCelt != 0 && i == nbFrames-1)
		frameRedundancy := redundancy
		if frameRedundancy != 0 && !(frameToCelt != 0 || (toCelt == 0 && i == 0)) {
			frameRedundancy = 0
		}
		tmpLen, err := e.encodeFrameNative(sub, encFrameSize, tmpData[totSize:totSize+currMax],
			currMax, lsbDepth, floatAPI, analysisInfo, isSilence, equivRate, i < nbFrames-1,
			frameRedundancy, celtToSilk, frameToCelt, prefill)
		if err != nil {
			return 0, optionError("encode", ErrInternalError)
		}
		if tmpLen == 1 {
			dtxCount++
		}
		if err := rp.Add(tmpData[totSize : totSize+tmpLen]); err != nil {
			return 0, optionError("encode", ErrInternalError)
		}
		totSize += tmpLen
	}
	packet, err := rp.outRange(0, nbFrames, repacketizeLen, false, !e.cfg.vbr && dtxCount != nbFrames)
	if err != nil {
		return 0, optionError("encode", ErrInternalError)
	}
	copy(data, packet)
	return len(packet), nil
}

// encodeFrameNative mirrors opus_encode_frame_native for the CELT-only
// configurations, minus the SILK/hybrid and redundancy handling.
func (e *Encoder) encodeFrameNative(pcm []float32, frameSize int, data []byte, origMaxDataBytes int,
	lsbDepth int, floatAPI bool, analysisInfo *analysisInfo, isSilence bool, equivRate int32,
	nonfinalFrame bool, redundancy, celtToSilk, toCelt, prefill int) (int, error) {

	Fs := int32(e.cfg.sampleRate)
	channels := e.cfg.channels

	maxDataBytes := iminInt(origMaxDataBytes, packetSizeCap)
	e.rangeFinal = 0
	currBandwidth := e.bandwidth
	frameRate := int(Fs) / frameSize

	// Opus-side VAD decision handed to SILK (DTX and the VAD flags).
	activity := vadNoDecision
	if isSilence {
		activity = 0
	} else if analysisInfo.valid != 0 {
		if analysisInfo.activityProbability >= dtxActivityThreshold {
			activity = 1
		} else {
			// Mark as active if this noise frame is sufficiently loud.
			noiseEnergy := computeFrameEnergy(pcm, frameSize, channels)
			if e.peakSignalEnergy < pseudoSNRThreshold*noiseEnergy {
				activity = 1
			}
		}
	} else if e.mode == modeCeltOnly {
		noiseEnergy := computeFrameEnergy(pcm, frameSize, channels)
		// Boosting the peak energy a bit because we didn't just average the
		// active frames.
		if e.peakSignalEnergy < mulF32Celt(pseudoSNRThreshold, 0.5*noiseEnergy) {
			activity = 1
		}
	}

	redundancyBytes := 0
	if e.mode == modeCeltOnly {
		// If we decided to go with CELT, redundancy is off.
		redundancy = 0
	}
	if redundancy != 0 {
		redundancyBytes = computeRedundancyBytes(int32(maxDataBytes), e.bitrateBps, frameRate, e.streamChannels)
		if redundancyBytes == 0 {
			redundancy = 0
		}
	}
	if e.cfg.application == RestrictedSilk {
		redundancy = 0
		redundancyBytes = 0
	}
	bitsTarget := iminInt(8*(maxDataBytes-redundancyBytes),
		int(bitrateToBits(e.bitrateBps, Fs, int32(frameSize)))) - 8

	// TOC placeholder at data[0]; the range coder owns the rest.
	data[0] = 0

	// Delay compensation: the transform sees the tail of the previous frame
	// followed by this one. Restricted applications keep totalBuffer at zero.
	totalBuffer := e.delayCompensation
	pcmBuf := make([]float32, totalBuffer*channels+frameSize*channels)
	copy(pcmBuf, e.delayBuffer[(e.encoderBuffer-totalBuffer)*channels:])
	cur := pcmBuf[totalBuffer*channels:]

	// High-pass at the smoothed cutoff: VoIP uses the variable-cutoff biquad,
	// everything else the fixed 3 Hz DC blocker.
	hpFreqSmth1 := silk.Lin2Log(silk.VariableHPMinCutoffHz) << 8
	if e.mode != modeCeltOnly {
		hpFreqSmth1 = e.silk.VariableHPSmth1Q15()
	}
	e.variableHPSmth2Q15 = silk.SmLawb(e.variableHPSmth2Q15,
		hpFreqSmth1-e.variableHPSmth2Q15, silk.VariableHPSmthCoef2Q16)
	cutoffHz := silk.Log2Lin(e.variableHPSmth2Q15 >> 8)
	if e.cfg.application == VoIP {
		silk.HPCutoff(pcm, cutoffHz, cur, &e.hpMem, frameSize, channels, Fs)
	} else {
		dcReject(pcm, 3, cur, &e.hpMem, frameSize, channels, Fs)
	}
	if floatAPI {
		// Filter out both NaNs and ridiculous signals that could cause NaNs
		// further down.
		var sum float32
		for _, v := range cur {
			sum += v * v
		}
		if !(sum < 1e9) || sum != sum {
			for i := range cur {
				cur[i] = 0
			}
			e.hpMem = [4]float32{}
		}
	}

	// SILK processing: SILK gets all the bits, or its share in hybrid mode.
	var silkEnc *celt.RangeEncoder
	var silkBytes int32
	hbGain := float32(1)
	if e.mode != modeCeltOnly {
		totalBitRate := bitsToBitrate(int32(bitsTarget), Fs, int32(frameSize))
		if e.mode == modeHybrid {
			e.silkMode.BitRate = computeSilkRateForHybrid(int(totalBitRate), int(currBandwidth),
				b2i(int(Fs) == 50*frameSize), b2i(e.cfg.vbr), e.silkMode.LBRRCoded, e.streamChannels)
			// Increasingly attenuate the high band when it gets fewer bits.
			// The surround encoder's energy mask replaces this attenuation.
			if e.energyMasking == nil {
				celtRate := totalBitRate - e.silkMode.BitRate
				hbGain = 1 - celt.Exp2(mulF32Celt(-float32(celtRate), 1.0/1024))
			}
		} else {
			e.silkMode.BitRate = totalBitRate
		}

		// Surround masking for SILK: a conservative rate reduction proportional
		// to how much masking the surround encoder asked for.
		if e.energyMasking != nil && e.cfg.vbr && !e.cfg.lfe {
			maskSum := float32(0)
			end := 17
			srate := float32(16000)
			switch e.bandwidth {
			case BandwidthNarrowband:
				end = 13
				srate = 8000
			case BandwidthMediumband:
				end = 15
				srate = 12000
			}
			for c := 0; c < channels; c++ {
				for i := 0; i < end; i++ {
					mask := fmax32(fmin32(e.energyMasking[21*c+i], 0.5), -2.0)
					if mask > 0 {
						mask = 0.5 * mask
					}
					maskSum += mask
				}
			}
			// Conservative rate reduction, we cut the masking in half.
			maskingDepth := mulF32Celt(maskSum/float32(end), float32(channels)) + 0.2
			rateOffset := int32(srate * maskingDepth)
			rateOffset = imax32(rateOffset, -2*e.silkMode.BitRate/3)
			// Split the rate change between the SILK and CELT part for hybrid.
			if e.bandwidth == BandwidthSuperWideband || e.bandwidth == BandwidthFullband {
				e.silkMode.BitRate += 3 * rateOffset / 5
			} else {
				e.silkMode.BitRate += rateOffset
			}
		}

		e.silkMode.PayloadSizeMs = 1000 * frameSize / int(Fs)
		e.silkMode.NChannelsAPI = int32(channels)
		e.silkMode.NChannelsInternal = int32(e.streamChannels)
		switch currBandwidth {
		case BandwidthNarrowband:
			e.silkMode.DesiredInternalSampleRate = 8000
		case BandwidthMediumband:
			e.silkMode.DesiredInternalSampleRate = 12000
		default:
			e.silkMode.DesiredInternalSampleRate = 16000
		}
		e.silkMode.MinInternalSampleRate = 8000
		e.silkMode.MaxInternalSampleRate = 16000
		if e.mode == modeSilkOnly {
			effectiveMaxRate := bitsToBitrate(int32(maxDataBytes*8), Fs, int32(frameSize))
			if frameRate > 50 {
				effectiveMaxRate = effectiveMaxRate * 2 / 3
			}
			if effectiveMaxRate < 8000 {
				e.silkMode.MaxInternalSampleRate = 12000
				e.silkMode.DesiredInternalSampleRate = int32(iminInt(int(e.silkMode.DesiredInternalSampleRate), 12000))
			}
			if effectiveMaxRate < 7000 {
				e.silkMode.MaxInternalSampleRate = 8000
				e.silkMode.DesiredInternalSampleRate = int32(iminInt(int(e.silkMode.DesiredInternalSampleRate), 8000))
			}
		}
		if e.mode == modeHybrid {
			// Don't allow bandwidth reduction at the lowest bitrates.
			e.silkMode.MinInternalSampleRate = 16000
		}
		e.silkMode.UseCBR = b2i(!e.cfg.vbr)
		// Max bits for SILK, counting the TOC and the redundancy bytes.
		e.silkMode.MaxBits = (maxDataBytes - 1) * 8
		if redundancy != 0 && redundancyBytes >= 2 {
			e.silkMode.MaxBits -= redundancyBytes*8 + 1
			if e.mode == modeHybrid {
				e.silkMode.MaxBits -= 20
			}
		}
		if e.mode == modeHybrid {
			if e.silkMode.UseCBR != 0 {
				// Switch SILK to VBR with a cap so CELT can absorb the
				// variations and the packet still comes out at a CBR.
				otherBits := e.silkMode.MaxBits - int(e.silkMode.BitRate)*frameSize/int(Fs)
				if otherBits < 0 {
					otherBits = 0
				}
				e.silkMode.MaxBits -= otherBits * 3 / 4
				if e.silkMode.MaxBits < 0 {
					e.silkMode.MaxBits = 0
				}
				e.silkMode.UseCBR = 0
			} else {
				// Constrained VBR: cap SILK at the rate its share allows.
				maxBitRate := computeSilkRateForHybrid(int(int32(e.silkMode.MaxBits)*Fs/int32(frameSize)),
					int(currBandwidth), b2i(int(Fs) == 50*frameSize), b2i(e.cfg.vbr),
					e.silkMode.LBRRCoded, e.streamChannels)
				e.silkMode.MaxBits = int(bitrateToBits(maxBitRate, Fs, int32(frameSize)))
			}
		}

		if prefill != 0 && e.cfg.application != RestrictedSilk {
			// Smooth onset through the delay line so that the restart does not
			// leave a gap (the delay buffer is rewritten right below anyway).
			prefillOffset := channels * (e.encoderBuffer - e.delayCompensation - int(Fs)/400)
			gainFade(e.delayBuffer[prefillOffset:], e.delayBuffer[prefillOffset:], 0, 1,
				e.celt.Overlap(), int(Fs)/400, channels, e.celt.Window(), Fs)
			for i := 0; i < prefillOffset; i++ {
				e.delayBuffer[i] = 0
			}
			var zero int32
			e.silk.Encode(&e.silkMode, e.delayBuffer, e.encoderBuffer, nil, &zero, prefill, activity)
			e.silkMode.OpusCanSwitch = 0
		}

		silkEnc = celt.NewRangeEncoder(data[1:origMaxDataBytes])
		if ret := e.silk.Encode(&e.silkMode, cur, frameSize, silkEnc, &silkBytes, 0, activity); ret != 0 {
			return 0, optionError("encode", ErrInternalError)
		}

		// Extract the SILK internal bandwidth for signalling in the first byte.
		if e.mode == modeSilkOnly {
			switch e.silkMode.InternalSampleRate {
			case 8000:
				currBandwidth = BandwidthNarrowband
			case 12000:
				currBandwidth = BandwidthMediumband
			case 16000:
				currBandwidth = BandwidthWideband
			}
		}
		e.silkMode.OpusCanSwitch = b2i(e.silkMode.SwitchReady != 0 && !nonfinalFrame)
		if activity == vadNoDecision {
			// SILK's signal type stands in for the missing VAD decision.
			activity = b2i(e.silkMode.SignalType != 0)
		}
	}

	// CELT prefill for a mode switch reads the delay line before it is
	// refreshed below.
	var tmpPrefill []float32
	if e.mode != modeSilkOnly && e.mode != e.prevMode && e.prevMode > 0 &&
		e.cfg.application != RestrictedCelt {
		off := channels * (e.encoderBuffer - e.delayCompensation - int(Fs)/400)
		tmpPrefill = append([]float32(nil), e.delayBuffer[off:off+channels*(int(Fs)/400)]...)
	}

	// Refresh the delay line (the reference does this before the fades so that
	// the fades never reach the delay buffer).
	if channels*(e.encoderBuffer-(frameSize+totalBuffer)) > 0 {
		copy(e.delayBuffer, e.delayBuffer[channels*frameSize:])
		copy(e.delayBuffer[channels*(e.encoderBuffer-frameSize-totalBuffer):], pcmBuf)
	} else {
		copy(e.delayBuffer, pcmBuf[(frameSize+totalBuffer-e.encoderBuffer)*channels:])
	}

	// High-band gain fade for hybrid: CELT codes a narrower band when SILK
	// took more of the rate.
	if e.celt != nil && (e.prevHBGain < 1 || hbGain < 1) {
		gainFade(pcmBuf, pcmBuf, e.prevHBGain, hbGain, e.celt.Overlap(), frameSize,
			channels, e.celt.Window(), Fs)
	}
	e.prevHBGain = hbGain

	// Stereo width reduction at low rates: it feeds part of the difference
	// signal back into both channels before the transform. The reference only
	// updates the width outside hybrid stereo (SILK has just written its own
	// smoothed width into the same field), and skips the fade entirely when the
	// surround encoder provided an energy mask.
	if e.mode != modeHybrid || e.streamChannels == 1 {
		if equivRate > 32000 {
			e.silkMode.StereoWidthQ14 = 16384
		} else if equivRate < 16000 {
			e.silkMode.StereoWidthQ14 = 0
		} else {
			e.silkMode.StereoWidthQ14 = 16384 - 2048*(32000-int(equivRate))/(int(equivRate)-14000)
		}
	}
	if e.energyMasking == nil && e.cfg.channels == 2 &&
		(e.hybridStereoWidthQ14 < 16384 || e.silkMode.StereoWidthQ14 < 16384) {
		g1 := float32(e.hybridStereoWidthQ14) * (1.0 / 16384)
		g2 := float32(e.silkMode.StereoWidthQ14) * (1.0 / 16384)
		// Restricted SILK has no CELT mode, so the reference skips the fade
		// (it needs the mode's window).
		if e.celt != nil {
			stereoFade(pcmBuf[:frameSize*channels], pcmBuf[:frameSize*channels], g1, g2,
				e.celt.Overlap(), frameSize, channels, e.celt.Window(), Fs)
		}
		e.hybridStereoWidthQ14 = e.silkMode.StereoWidthQ14
	}

	// Redundancy signalling: hybrid carries the flag itself, both modes signal
	// the direction and hybrid also codes the redundancy length.
	if e.mode != modeCeltOnly && silkEnc != nil &&
		silkEnc.Tell()+17+20*b2i(e.mode == modeHybrid) <= 8*(maxDataBytes-1) {
		if e.mode == modeHybrid {
			silkEnc.EncBitLogp(redundancy, 12)
		}
		if redundancy != 0 {
			silkEnc.EncBitLogp(celtToSilk, 1)
			maxRedundancy := (maxDataBytes - 1) - ((silkEnc.Tell() + 7) >> 3)
			if e.mode == modeHybrid {
				// Reserve the 8 bits for the length and a few for CELT.
				maxRedundancy = (maxDataBytes - 1) - ((silkEnc.Tell() + 8 + 3 + 7) >> 3)
			}
			if redundancyBytes > maxRedundancy {
				redundancyBytes = maxRedundancy
			}
			if redundancyBytes < 2 {
				redundancyBytes = 2
			}
			if redundancyBytes > 257 {
				redundancyBytes = 257
			}
			if e.mode == modeHybrid {
				silkEnc.EncUint(uint32(redundancyBytes-2), 256)
			}
		}
	} else {
		redundancy = 0
	}
	if redundancy == 0 {
		redundancyBytes = 0
	}

	// SILK-only: the payload size is whatever the range coder used.
	if e.mode == modeSilkOnly {
		if silkBytes == 0 {
			// DTX: emit a one-byte packet carrying only the TOC.
			e.rangeFinal = 0
			data[0] = genTOC(e.mode, frameRate, int(currBandwidth), e.streamChannels)
			return 1, nil
		}
		e.rangeFinal = silkEnc.Rng()
		silkRet := (silkEnc.Tell() + 7) >> 3
		silkEnc.EncDone()
		data[0] |= genTOC(e.mode, frameRate, int(currBandwidth), e.streamChannels)
		busted := silkEnc.Tell() > (maxDataBytes-1)*8
		if busted {
			// The SILK encoder busted its budget: tell the decoder to PLC.
			if maxDataBytes < 2 {
				return 0, optionError("encode", ErrBufferTooSmall)
			}
			data[1] = 0
			silkRet = 1
		} else if redundancy == 0 {
			// Trailing zero bytes can be stripped in SILK-only mode because
			// the range decoder fills them in (never when redundancy follows).
			for silkRet > 2 && data[silkRet] == 0 {
				silkRet--
			}
		}
		silkRet++ // TOC
		var redundantRng uint32
		if redundancy != 0 {
			// The reference applies its CELT controls on SILK-only frames
			// too (before the SILK call); only the 5 ms redundancy frame
			// below reads that CELT state.
			if e.celt != nil && e.cfg.application != RestrictedSilk {
				e.applyCeltFrameControls(currBandwidth, lsbDepth)
				e.setCeltAnalysis(analysisInfo)
			}
			redundantRng = e.encodeRedundancyFrame(pcmBuf, frameSize, channels, data, silkRet, redundancyBytes, celtToSilk)
			silkRet += redundancyBytes
		}
		// The redundancy range is folded in before the PLC fallback zeroes it.
		e.rangeFinal ^= redundantRng
		if busted {
			e.rangeFinal = 0
		}
		return e.finishFrame(data, silkRet, origMaxDataBytes, frameSize, toCelt, frameRate, currBandwidth, activity)
	}

	celtenc := e.celt
	nbComprBytes := (maxDataBytes - 1) - redundancyBytes
	payloadCap := maxDataBytes - 1
	if payloadCap > len(data)-1 {
		payloadCap = len(data) - 1
	}
	hybrid := e.mode == modeHybrid
	// CELT controls the reference applies before the redundancy frames.
	e.applyCeltFrameControls(currBandwidth, lsbDepth)
	celtenc.SetPrediction(2)
	if hybrid {
		// SILK already wrote into the shared range coder.
		celtenc.SetSilkInfo(celt.SILKInfo{SignalType: e.silkMode.SignalType, Offset: e.silkMode.Offset})
		silkEnc.EncShrink(uint32(nbComprBytes))
	}
	// CELT_SET_ANALYSIS comes before the redundancy frames as well.
	e.setCeltAnalysis(analysisInfo)
	var redundantRng uint32
	if redundancy != 0 && celtToSilk != 0 {
		// CELT -> SILK: the redundancy frame keeps the old CELT state.
		redundantRng = e.encodeRedundancyFrame(pcmBuf, frameSize, channels, data,
			1+nbComprBytes, redundancyBytes, celtToSilk)
	}
	// The redundancy frame leaves the start band at zero; restore it before the
	// prefilling step and the real encode (and before the VBR controls, which
	// the redundancy frame also clears).
	if hybrid {
		celtenc.SetStartBand(17)
	} else {
		celtenc.SetStartBand(0)
	}
	celtenc.SetVBR(e.cfg.vbr)
	if hybrid {
		if e.cfg.vbr {
			bps := e.bitrateBps - e.silkMode.BitRate
			if bps < 501 {
				bps = 501
			}
			celtenc.SetBitrate(bps)
			celtenc.SetVBRConstraint(false)
		}
	} else if e.cfg.vbr {
		celtenc.SetVBRConstraint(e.cfg.vbrConstraint)
		celtenc.SetBitrate(e.bitrateBps)
	}

	if e.mode != e.prevMode && e.prevMode > 0 && e.cfg.application != RestrictedCelt &&
		e.mode != modeSilkOnly {
		// Prefill the CELT core so that the switch does not leave a gap.
		celtenc.Reset()
		dummy := make([]byte, 2)
		celtenc.Encode(tmpPrefill, int(Fs)/400, dummy, 2)
		celtenc.SetPrediction(0)
	}
	ret := 0
	if !hybrid {
		var rng uint32
		ret, rng = celtenc.Encode(pcmBuf, frameSize, data[1:1+payloadCap], nbComprBytes)
		e.rangeFinal = rng
		if ret < 0 {
			return 0, optionError("encode", ErrInternalError)
		}
	} else if silkEnc.Tell() <= 8*nbComprBytes {
		var rng uint32
		ret, rng = celtenc.EncodeWithEc(pcmBuf, frameSize, data[1:], nbComprBytes, silkEnc)
		e.rangeFinal = rng
		if ret < 0 {
			return 0, optionError("encode", ErrInternalError)
		}
	}

	if redundancy != 0 && celtToSilk != 0 && hybrid && nbComprBytes != ret {
		// Put the CELT->SILK redundancy data right after what CELT actually
		// used.
		copy(data[1+ret:], data[1+nbComprBytes:1+nbComprBytes+redundancyBytes])
		nbComprBytes = ret + redundancyBytes
	}
	if redundancy != 0 && celtToSilk == 0 {
		// SILK -> CELT: 5 ms CELT frame appended after the coded payload.
		tail := ret
		if hybrid {
			tail = ret
		}
		redundantRng = e.encodeRedundancyFrame(pcmBuf, frameSize, channels, data,
			1+tail, redundancyBytes, celtToSilk)
	}

	data[0] |= genTOC(e.mode, frameRate, int(currBandwidth), e.streamChannels)
	// The redundancy frame's range is folded in once, whatever the direction.
	e.rangeFinal ^= redundantRng
	if hybrid {
		// The shared range coder is the authoritative budget check.
		if silkEnc.Tell() > (maxDataBytes-1)*8 {
			if maxDataBytes < 2 {
				return 0, optionError("encode", ErrBufferTooSmall)
			}
			data[1] = 0
			ret = 1
			e.rangeFinal = 0
		}
		ret += 1 + redundancyBytes
		return e.finishFrame(data, ret, origMaxDataBytes, frameSize, toCelt, frameRate, currBandwidth, activity)
	}

	// In the unlikely case that the encoder busted its target, tell the
	// decoder to call the PLC.
	if ret > (maxDataBytes - 1) {
		if maxDataBytes < 2 {
			return 0, optionError("encode", ErrBufferTooSmall)
		}
		data[1] = 0
		ret = 1
		e.rangeFinal = 0
	}
	ret += 1 + redundancyBytes
	return e.finishFrame(data, ret, origMaxDataBytes, frameSize, toCelt, frameRate, currBandwidth, activity)
}

// celtEndBandFor maps the coded bandwidth to CELT's end band.
func celtEndBandFor(currBandwidth Bandwidth) int {
	switch currBandwidth {
	case BandwidthNarrowband:
		return 13
	case BandwidthMediumband, BandwidthWideband:
		return 17
	case BandwidthSuperWideband:
		return 19
	}
	return 21
}

// applyCeltFrameControls mirrors the CELT controls the reference applies on
// every frame, including SILK-only ones (where only the redundancy frame that
// may follow reads that state).
func (e *Encoder) applyCeltFrameControls(currBandwidth Bandwidth, lsbDepth int) {
	ce := e.celt
	ce.SetLSBDepth(lsbDepth)
	ce.SetEndBand(celtEndBandFor(currBandwidth))
	ce.SetChannels(e.streamChannels)
	ce.SetBitrate(-1) // OPUS_BITRATE_MAX
}

// setCeltAnalysis hands the tonality analysis to the CELT core.
func (e *Encoder) setCeltAnalysis(a *analysisInfo) {
	e.celt.SetAnalysis(celt.AnalysisInfo{
		Valid:         a.valid,
		Tonality:      a.tonality,
		TonalitySlope: a.tonalitySlope,
		Activity:      a.activity,
		Bandwidth:     a.bandwidth,
		MaxPitchRatio: a.maxPitchRatio,
		LeakBoost:     a.leakBoost,
	})
}

// encodeRedundancyFrame writes the 5 ms redundant CELT frame that carries the
// mode switch. dstOffset is the payload offset (1 + encoded bytes) inside data.
// celtToSilk selects which end of the frame is coded: the new mode starts fresh
// in that case (the old CELT state carries over), otherwise the frame is coded
// from the tail after a reset and a prefilling step.
func (e *Encoder) encodeRedundancyFrame(pcmBuf []float32, frameSize, channels int, data []byte,
	dstOffset, redundancyBytes, celtToSilk int) uint32 {
	Fs := int32(e.cfg.sampleRate)
	n2 := int(Fs) / 200
	n4 := int(Fs) / 400
	ce := e.celt
	ce.SetStartBand(0)
	ce.SetVBR(false)
	ce.SetBitrate(-1) // OPUS_BITRATE_MAX
	if celtToSilk == 0 {
		ce.Reset()
		ce.SetPrediction(0)
		dummy := make([]byte, 2)
		ce.Encode(pcmBuf[(frameSize-n2-n4)*channels:], n4, dummy, 2)
		_, rng := ce.Encode(pcmBuf[(frameSize-n2)*channels:], n2,
			data[dstOffset:dstOffset+redundancyBytes], redundancyBytes)
		return rng
	}
	_, rng := ce.Encode(pcmBuf, n2, data[dstOffset:dstOffset+redundancyBytes], redundancyBytes)
	ce.Reset()
	return rng
}

// decideDtxMode mirrors decide_dtx_mode: once the signal has been inactive
// for more than NB_SPEECH_FRAMES_BEFORE_DTX 20 ms frames, the encoder may
// replace frames with a bare TOC, up to MAX_CONSECUTIVE_DTX frames.
func decideDtxMode(activity int, nbNoActivityMsQ1 *int, frameSizeMsQ1 int) bool {
	if activity == 0 {
		*nbNoActivityMsQ1 += frameSizeMsQ1
		if *nbNoActivityMsQ1 > nbSpeechFramesBeforeDTX*20*2 {
			if *nbNoActivityMsQ1 <= (nbSpeechFramesBeforeDTX+maxConsecutiveDTX)*20*2 {
				return true
			}
			*nbNoActivityMsQ1 = nbSpeechFramesBeforeDTX * 20 * 2
		}
	} else {
		*nbNoActivityMsQ1 = 0
	}
	return false
}

// finishFrame applies the common per-frame bookkeeping: the previous-frame
// fields and the CBR padding.
func (e *Encoder) finishFrame(data []byte, ret, padTarget, frameSize, toCelt, frameRate int,
	currBandwidth Bandwidth, activity int) (int, error) {
	if toCelt != 0 {
		e.prevMode = modeCeltOnly
	} else {
		e.prevMode = e.mode
	}
	e.prevChannels = e.streamChannels
	e.prevFrameSize = frameSize
	e.first = false

	// Generalized DTX replaces the payload with a bare TOC once the signal
	// has been inactive long enough. SILK's own DTX takes over when it is
	// in use, in which case the counter stays cleared.
	if e.cfg.dtx && e.silkMode.UseDTX == 0 {
		if decideDtxMode(activity, &e.nbNoActivityMsQ1, 2*1000*frameSize/int(e.cfg.sampleRate)) {
			e.rangeFinal = 0
			data[0] = genTOC(e.mode, frameRate, int(currBandwidth), e.streamChannels)
			return 1, nil
		}
	} else {
		e.nbNoActivityMsQ1 = 0
	}

	if !e.cfg.vbr {
		// CBR pads up to the frame's budget. Note this is the budget the frame
		// was given, not the per-frame coding cap (packetSizeCap): the coding
		// is limited to 1276 bytes but the padding target can be larger, which
		// is what opus_encode_frame_native does with orig_max_data_bytes.
		if opusPacketPad(data[:padTarget], ret, padTarget) != 0 {
			return 0, optionError("encode", ErrInternalError)
		}
		ret = padTarget
	}
	return ret, nil
}
