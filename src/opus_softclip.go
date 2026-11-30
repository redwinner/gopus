package opus

import (
	"math"

	"github.com/redwinner/gopus/internal/celt"
)

// softClip mirrors opus_pcm_soft_clip_impl() of src/opus.c (float build,
// generic C opus_limit2_checkwithin1_c, i.e. no NEON hint: the "all samples
// within [-1,1]" shortcut is never taken). pcm is interleaved with `channels`
// channels and holds at least frameSize*channels samples; declipMem holds one
// float per channel and is updated in place.
//
// All products are wrapped in explicit float32() conversions to prevent FMA
// fusion on arm64, matching the C reference built with -ffp-contract=off.
func softClip(pcm []float32, frameSize, channels int, declipMem []float32) {
	N, C := frameSize, channels
	if C < 1 || N < 1 || pcm == nil || declipMem == nil {
		return
	}

	// opus_limit2_checkwithin1_c: clamp to [-2, 2] with the FMAX/FMIN ternary
	// macros. NaN passes through because both comparisons are false.
	for i := 0; i < N*C; i++ {
		v := pcm[i]
		if -2.0 > v { // FMAX(-2.0f, v)
			v = -2.0
		}
		if 2.0 < v { // FMIN(2.0f, v)
			v = 2.0
		}
		pcm[i] = v
	}

	for c := 0; c < C; c++ {
		x := pcm[c:]
		a := declipMem[c]
		// Continue applying the non-linearity from the previous frame.
		for i := 0; i < N; i++ {
			if float32(x[i*C]*a) >= 0 {
				break
			}
			v := x[i*C]
			x[i*C] = v + float32(float32(a*v)*v)
		}

		curr := 0
		x0 := x[0]
		for {
			var i int
			for i = curr; i < N; i++ {
				if x[i*C] > 1 || x[i*C] < -1 {
					break
				}
			}
			if i == N {
				a = 0
				break
			}
			peakPos := i
			start, end := i, i
			maxval := abs16f(x[i*C])
			// First zero crossing before clipping.
			for start > 0 && float32(x[i*C]*x[(start-1)*C]) >= 0 {
				start--
			}
			// First zero crossing after clipping, tracking later peaks.
			for end < N && float32(x[i*C]*x[end*C]) >= 0 {
				if abs16f(x[end*C]) > maxval {
					maxval = abs16f(x[end*C])
					peakPos = end
				}
				end++
			}
			special := start == 0 && float32(x[i*C]*x[0]) >= 0

			// a such that maxval + a*maxval^2 = 1.
			a = float32(maxval-1) / float32(maxval*maxval)
			// Boost a by ~2^-22 (see C comment).
			a += float32(a * 2.4e-7)
			if x[i*C] > 0 {
				a = -a
			}
			for j := start; j < end; j++ {
				v := x[j*C]
				x[j*C] = v + float32(float32(a*v)*v)
			}

			if special && peakPos >= 2 {
				// Linear ramp from the first sample to the signal peak.
				offset := x0 - x[0]
				delta := offset / float32(peakPos)
				for j := curr; j < peakPos; j++ {
					offset -= delta
					x[j*C] += offset
					v := x[j*C]
					// MAX16(-1.f, MIN16(1.f, v))
					if 1 < v { // MIN16(1.f, v)
						v = 1
					}
					if -1 > v { // MAX16(-1.f, .)
						v = -1
					}
					x[j*C] = v
				}
			}
			curr = end
			if curr == N {
				break
			}
		}
		declipMem[c] = a
	}
}

// abs16f mirrors ABS16 in the float build: (float)fabs(x).
func abs16f(x float32) float32 {
	return float32(math.Abs(float64(x)))
}

// applyDecodeGain mirrors the decode_gain block at the end of
// opus_decode_frame (float build, ENABLE_RES24 not defined):
//
//	gain = celt_exp2(MULT16_16_P15(QCONST16(6.48814081e-4f,25), decode_gain));
//	pcm[i] = MULT16_32_P16(pcm[i], gain)   // SATURATE is a no-op in float
//
// In the float build MULT16_16_P15 and MULT16_32_P16 are plain products. It
// scales the first n samples of pcm (n = frame_size*channels). A zero
// decodeGainQ8 is a no-op, as in the C code.
func applyDecodeGain(pcm []float32, n int, decodeGainQ8 int) {
	if decodeGainQ8 == 0 {
		return
	}
	gain := celt.Exp2(float32(float32(6.48814081e-4) * float32(decodeGainQ8)))
	for i := 0; i < n; i++ {
		pcm[i] = float32(pcm[i] * gain)
	}
}
