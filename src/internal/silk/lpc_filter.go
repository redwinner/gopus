// Ported from silk/LPC_analysis_filter.c, silk/sum_sqr_shift.c, silk/interpolate.c
// and silk/inner_prod_aligned.c (the float build compiles the fixed-point silk/*.c versions).

package silk

// lpcAnalysisFilter mirrors silk_LPC_analysis_filter (non-CELT-FIR path).
func lpcAnalysisFilter(out, in, B []int16, length, d int) {
	for ix := d; ix < length; ix++ {
		p := ix - 1
		out32Q12 := smulbb(int32(in[p]), int32(B[0]))
		out32Q12 = smlabbOvflw(out32Q12, int32(in[p-1]), int32(B[1]))
		out32Q12 = smlabbOvflw(out32Q12, int32(in[p-2]), int32(B[2]))
		out32Q12 = smlabbOvflw(out32Q12, int32(in[p-3]), int32(B[3]))
		out32Q12 = smlabbOvflw(out32Q12, int32(in[p-4]), int32(B[4]))
		out32Q12 = smlabbOvflw(out32Q12, int32(in[p-5]), int32(B[5]))
		for j := 6; j < d; j += 2 {
			out32Q12 = smlabbOvflw(out32Q12, int32(in[p-j]), int32(B[j]))
			out32Q12 = smlabbOvflw(out32Q12, int32(in[p-j-1]), int32(B[j+1]))
		}
		out32Q12 = sub32Ovflw(lshift32(int32(in[p+1]), 12), out32Q12)
		out[ix] = int16(sat16(rshiftRound(out32Q12, 12)))
	}
	for i := 0; i < d; i++ {
		out[i] = 0
	}
}

// sumSqrShift mirrors silk_sum_sqr_shift.
func sumSqrShift(x []int16, length int) (energy int32, shift int) {
	shft := uint(31 - clz32(int32(length)))
	nrg := uint32(length)
	i := 0
	for ; i < length-1; i += 2 {
		t := uint32(smulbb(int32(x[i]), int32(x[i])))
		t = uint32(smlabbOvflw(int32(t), int32(x[i+1]), int32(x[i+1])))
		nrg += t >> shft
	}
	if i < length {
		t := uint32(smulbb(int32(x[i]), int32(x[i])))
		nrg += t >> shft
	}
	shft = uint(max32(0, int32(shft)+3-clz32(int32(nrg))))
	nrg = 0
	for i = 0; i < length-1; i += 2 {
		t := uint32(smulbb(int32(x[i]), int32(x[i])))
		t = uint32(smlabbOvflw(int32(t), int32(x[i+1]), int32(x[i+1])))
		nrg += t >> shft
	}
	if i < length {
		t := uint32(smulbb(int32(x[i]), int32(x[i])))
		nrg += t >> shft
	}
	return int32(nrg), int(shft)
}

// interpolate mirrors silk_interpolate.
func interpolate(xi, x0, x1 []int16, ifactQ2, d int) {
	for i := 0; i < d; i++ {
		xi[i] = int16(int32(x0[i]) + smulbb(int32(x1[i])-int32(x0[i]), int32(ifactQ2))>>2)
	}
}

// innerProdAlignedScale mirrors silk_inner_prod_aligned_scale.
func innerProdAlignedScale(in1, in2 []int16, scale uint, length int) int32 {
	var sum int32
	for i := 0; i < length; i++ {
		sum += smulbb(int32(in1[i]), int32(in2[i])) >> scale
	}
	return sum
}
