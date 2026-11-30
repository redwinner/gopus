package opus

// smoothFade mirrors the static smooth_fade() of src/opus_decoder.c for the
// float build (ENABLE_RES24 not defined). It cross-fades in1 into in2 over
// `overlap` samples per channel using the squared CELT window, whose stride is
// inc = 48000/Fs.
//
// Every product is wrapped in an explicit float32() conversion so the Go
// compiler cannot fuse multiply-adds (FMA) on arm64; the C reference is
// compiled without contraction.
func smoothFade(in1, in2, out []float32, overlap, channels int, window []float32, Fs int) {
	inc := 48000 / Fs
	for c := 0; c < channels; c++ {
		for i := 0; i < overlap; i++ {
			w := window[i*inc]
			w = float32(w * w)
			a := float32(w * in2[i*channels+c])
			b := float32(float32(1.0)-w) * in1[i*channels+c]
			out[i*channels+c] = a + float32(b)
		}
	}
}
