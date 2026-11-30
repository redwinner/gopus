package celt

// Port of celt/celt.c for the floating-point build (decoder-side): the comb
// post-filter, init_caps and the tf_select table.

import "math"

// combFilterMinPeriod mirrors COMBFILTER_MINPERIOD.
const combFilterMinPeriod = 15

// combFilterGains mirrors the gains table in comb_filter.
var combFilterGains = [3][3]float32{
	{0.3066406250, 0.2170410156, 0.1296386719},
	{0.4638671875, 0.2680664062, 0.0},
	{0.7998046875, 0.1000976562, 0.0},
}

// combFilterConst mirrors comb_filter_const_c (float build). x is the full
// per-channel buffer; xBase is the offset of the frame start within x, so
// C's x[-T-2] is x[xBase-T-2]. y receives the filtered output.
func combFilterConst(y, x []float32, xBase, T, N int, g10, g11, g12 float32) {
	x4 := x[xBase-T-2]
	x3 := x[xBase-T-1]
	x2 := x[xBase-T]
	x1 := x[xBase-T+1]
	for i := 0; i < N; i++ {
		x0 := x[xBase+i-T+2]
		t := x[xBase+i] +
			mulF32Celt(g10, x2) +
			mulF32Celt(g11, x1+x3) +
			mulF32Celt(g12, x0+x4)
		y[i] = sigSatVal(t)
		x4 = x3
		x3 = x2
		x2 = x1
		x1 = x0
	}
}

// combFilter mirrors comb_filter (float build). y receives the filtered
// output; x is the full per-channel buffer with xBase marking the frame
// start (C's x[0]), so the filter history at x[-T] is x[xBase-T].
func combFilter(y, x []float32, xBase, T0, T1, N int, g0, g1 float32, tapset0, tapset1 int,
	window []float32, overlap int) {

	if g0 == 0 && g1 == 0 {
		if x != nil && y != nil {
			copy(y[:N], x[xBase:xBase+N])
		}
		return
	}
	// When the gain is zero, T0 and/or T1 is set to zero.
	T0 = imax(T0, combFilterMinPeriod)
	T1 = imax(T1, combFilterMinPeriod)
	g00 := g0 * combFilterGains[tapset0][0]
	g01 := g0 * combFilterGains[tapset0][1]
	g02 := g0 * combFilterGains[tapset0][2]
	g10 := g1 * combFilterGains[tapset1][0]
	g11 := g1 * combFilterGains[tapset1][1]
	g12 := g1 * combFilterGains[tapset1][2]
	x1 := x[xBase-T1+1]
	x2 := x[xBase-T1]
	x3 := x[xBase-T1-1]
	x4 := x[xBase-T1-2]
	// If the filter didn't change, we don't need the overlap.
	if g0 == g1 && T0 == T1 && tapset0 == tapset1 {
		overlap = 0
	}
	for i := 0; i < overlap; i++ {
		x0 := x[xBase+i-T1+2]
		f := mulF32Celt(window[i], window[i])
		omf := 1 - f
		t := x[xBase+i] +
			mulF32Celt(mulF32Celt(omf, g00), x[xBase+i-T0]) +
			mulF32Celt(mulF32Celt(omf, g01), x[xBase+i-T0+1]+x[xBase+i-T0-1]) +
			mulF32Celt(mulF32Celt(omf, g02), x[xBase+i-T0+2]+x[xBase+i-T0-2]) +
			mulF32Celt(mulF32Celt(f, g10), x2) +
			mulF32Celt(mulF32Celt(f, g11), x1+x3) +
			mulF32Celt(mulF32Celt(f, g12), x0+x4)
		y[i] = sigSatVal(t)
		x4 = x3
		x3 = x2
		x2 = x1
		x1 = x0
	}
	if g1 == 0 {
		copy(y[overlap:overlap+N-overlap], x[xBase+overlap:xBase+N])
		return
	}
	// Compute the part with the constant filter.
	combFilterConst(y[overlap:overlap+N-overlap], x, xBase+overlap, T1, N-overlap, g10, g11, g12)
}

// tfSelectTable mirrors tf_select_table.
var tfSelectTable = [4][8]int8{
	{0, -1, 0, -1, 0, -1, 0, -1}, // 2.5 ms
	{0, -1, 0, -2, 1, 0, 1, -1},  // 5 ms
	{0, -2, 0, -3, 2, 0, 1, -1},  // 10 ms
	{0, -2, 0, -3, 3, 0, 1, -1},  // 20 ms
}

// initCaps mirrors init_caps.
func initCaps(m *celtMode, cap []int, LM, C int) {
	for i := 0; i < m.nbEBands; i++ {
		N := (int(m.eBands[i+1]) - int(m.eBands[i])) << uint(LM)
		cap[i] = (int(m.cache.caps[m.nbEBands*(2*LM+C-1)+i]) + 64) * C * N >> 2
	}
}

var _ = math.Sqrt
