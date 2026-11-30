// Mirrors silk/lin2log.c and silk/log2lin.c.
package silk

// lin2log mirrors silk_lin2log: approximation of 128 * log2().
func lin2log(inLin int32) int32 {
	lz, fracQ7 := clzFrac(inLin)
	// piece-wise parabolic approximation
	return smlawb(fracQ7, fracQ7*(128-fracQ7), 179) + lshift32(31-lz, 7)
}

// log2lin mirrors silk_log2lin: approximation of 2^(), inverse of lin2log.
func log2lin(inLogQ7 int32) int32 {
	if inLogQ7 < 0 {
		return 0
	} else if inLogQ7 >= 3967 {
		return int32Max
	}
	out := lshift32(1, uint(inLogQ7>>7))
	fracQ7 := inLogQ7 & 0x7F
	if inLogQ7 < 2048 {
		out = out + ((out * smlawb(fracQ7, smulbb(fracQ7, 128-fracQ7), -174)) >> 7)
	} else {
		out = mla(out, out>>7, smlawb(fracQ7, smulbb(fracQ7, 128-fracQ7), -174))
	}
	return out
}
