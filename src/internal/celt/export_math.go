package celt

// Exp2 is the exported form of celtExp2, mirroring
// `#define celt_exp2(x) ((float)exp(0.6931471805599453094*(x)))`.
// It exists so that the top-level opus package can reproduce the decode-gain
// computation of opus_decode_frame bit-exactly.
func Exp2(x float32) float32 { return celtExp2(x) }
