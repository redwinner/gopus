// Mirrors silk/float/corrMatrix_FLP.c and silk/float/scale_vector_FLP.c.
package silk

import "math"

// mulF32 forces a single-rounded float32 multiply. The Go compiler is allowed to
// contract a*b+c into an FMA (arm64 does so), while the C reference build for the
// encoder is compiled with -ffp-contract=off; the bit-exact golden tests require
// the same rounding, and routing the product through Float32bits prevents the
// contraction.
func mulF32(a, b float32) float32 {
	return math.Float32frombits(math.Float32bits(a * b))
}

// corrVectorFLP mirrors silk_corrVector_FLP: correlation vector X'*t, where x
// holds L+order-1 samples used to build the delayed matrix X.
func corrVectorFLP(x []float32, t []float32, length, order int, xt []float32) {
	ptr1 := order - 1 // First sample of column 0 of X
	for lag := 0; lag < order; lag++ {
		xt[lag] = float32(innerProductFLP(x[ptr1:], t, length))
		ptr1-- // Next column of X
	}
}

// corrMatrixFLP mirrors silk_corrMatrix_FLP: correlation matrix X'*X, written to
// the row-major order x order matrix xx.
func corrMatrixFLP(x []float32, length, order int, xx []float32) {
	var energy float64

	ptr1 := order - 1                    // First sample of column 0 of X
	energy = energyFLP(x[ptr1:], length) // X[:,0]'*X[:,0]
	xx[0] = float32(energy)
	for j := 1; j < order; j++ {
		// Calculate X[:,j]'*X[:,j].
		energy += float64(mulF32(x[ptr1-j], x[ptr1-j]) - mulF32(x[ptr1+length-j], x[ptr1+length-j]))
		xx[j*order+j] = float32(energy)
	}

	ptr2 := order - 2 // First sample of column 1 of X
	for lag := 1; lag < order; lag++ {
		// Calculate X[:,0]'*X[:,lag].
		energy = innerProductFLP(x[ptr1:], x[ptr2:], length)
		xx[lag*order] = float32(energy)
		xx[lag] = float32(energy)
		// Calculate X[:,j]'*X[:,j + lag].
		for j := 1; j < order-lag; j++ {
			energy += float64(mulF32(x[ptr1-j], x[ptr2-j]) - mulF32(x[ptr1+length-j], x[ptr2+length-j]))
			xx[(lag+j)*order+j] = float32(energy)
			xx[j*order+lag+j] = float32(energy)
		}
		ptr2-- // Next column of X
	}
}

// scaleVectorFLP mirrors silk_scale_vector_FLP: multiplies a vector by a
// constant.
func scaleVectorFLP(data []float32, gain float32, dataSize int) {
	for i := 0; i < dataSize; i++ {
		data[i] *= gain
	}
}

// scaleCopyVectorFLP mirrors silk_scale_copy_vector_FLP.
func scaleCopyVectorFLP(dataOut, dataIn []float32, gain float32, dataSize int) {
	for i := 0; i < dataSize; i++ {
		dataOut[i] = gain * dataIn[i]
	}
}
