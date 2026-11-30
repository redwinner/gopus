package celt

// EncBuf exposes the output buffer the range encoder writes into. The SILK
// encoder needs it for the bitrate-control loop of silk_encode_frame_FLP, which
// snapshots and restores the bytes written by an earlier iteration
// (ec_enc.buf / ec_enc.offs memcpy in silk/float/encode_frame_FLP.c).
func (e *ecCtx) EncBuf() []byte { return e.buf }
