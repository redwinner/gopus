// Port of src/mlp.c (the small neural network that turns the tonality
// analysis features into speech/music probabilities). The float build runs
// it with -ffp-contract=off, so the multiply-accumulates are wrapped in
// mulF32Celt to keep Go from fusing them into FMAs.

package opus

const (
	// weightsScale mirrors WEIGHTS_SCALE.
	weightsScale float32 = 1.0 / 128
	// maxNeurons mirrors MAX_NEURONS.
	maxNeurons = 32
)

// analysisDenseLayer mirrors AnalysisDenseLayer.
type analysisDenseLayer struct {
	bias         []int8
	inputWeights []int8
	nbInputs     int
	nbNeurons    int
	sigmoid      int
}

// analysisGRULayer mirrors AnalysisGRULayer.
type analysisGRULayer struct {
	bias             []int8
	inputWeights     []int8
	recurrentWeights []int8
	nbInputs         int
	nbNeurons        int
}

var (
	layer0 = analysisDenseLayer{layer0Bias[:], layer0Weights[:], 25, 32, 0}
	layer1 = analysisGRULayer{layer1Bias[:], layer1Weights[:], layer1RecurWeights[:], 32, 24}
	layer2 = analysisDenseLayer{layer2Bias[:], layer2Weights[:], 24, 2, 1}
)

// tansigApprox mirrors tansig_approx.
func tansigApprox(x float32) float32 {
	const (
		n0 = 952.52801514
		n1 = 96.39235687
		n2 = 0.60863042
		d0 = 952.72399902
		d1 = 413.36801147
		d2 = 11.88600922
	)
	x2 := mulF32Celt(x, x)
	num := mulF32Celt(n2, x2) + n1
	num = mulF32Celt(num, x2) + n0
	den := mulF32Celt(d2, x2) + d1
	den = mulF32Celt(den, x2) + d0
	num = num * x / den
	return fmax32(-1, fmin32(1, num))
}

// sigmoidApprox mirrors sigmoid_approx.
func sigmoidApprox(x float32) float32 {
	return 0.5 + mulF32Celt(0.5, tansigApprox(mulF32Celt(0.5, x)))
}

// gemmAccum mirrors gemm_accum.
func gemmAccum(out []float32, weights []int8, rows, cols, colStride int, x []float32) {
	for i := 0; i < rows; i++ {
		for j := 0; j < cols; j++ {
			out[i] += mulF32Celt(float32(weights[j*colStride+i]), x[j])
		}
	}
}

// analysisComputeDense mirrors analysis_compute_dense.
func analysisComputeDense(layer *analysisDenseLayer, output, input []float32) {
	m := layer.nbInputs
	n := layer.nbNeurons
	stride := n
	for i := 0; i < n; i++ {
		output[i] = float32(layer.bias[i])
	}
	gemmAccum(output, layer.inputWeights, n, m, stride, input)
	for i := 0; i < n; i++ {
		output[i] *= weightsScale
	}
	if layer.sigmoid != 0 {
		for i := 0; i < n; i++ {
			output[i] = sigmoidApprox(output[i])
		}
	} else {
		for i := 0; i < n; i++ {
			output[i] = tansigApprox(output[i])
		}
	}
}

// analysisComputeGRU mirrors analysis_compute_gru.
func analysisComputeGRU(gru *analysisGRULayer, state, input []float32) {
	var tmp, z, r, h [maxNeurons]float32
	m := gru.nbInputs
	n := gru.nbNeurons
	stride := 3 * n

	// Compute update gate.
	for i := 0; i < n; i++ {
		z[i] = float32(gru.bias[i])
	}
	gemmAccum(z[:], gru.inputWeights, n, m, stride, input)
	gemmAccum(z[:], gru.recurrentWeights, n, n, stride, state)
	for i := 0; i < n; i++ {
		z[i] = sigmoidApprox(mulF32Celt(weightsScale, z[i]))
	}

	// Compute reset gate.
	for i := 0; i < n; i++ {
		r[i] = float32(gru.bias[n+i])
	}
	gemmAccum(r[:], gru.inputWeights[n:], n, m, stride, input)
	gemmAccum(r[:], gru.recurrentWeights[n:], n, n, stride, state)
	for i := 0; i < n; i++ {
		r[i] = sigmoidApprox(mulF32Celt(weightsScale, r[i]))
	}

	// Compute output.
	for i := 0; i < n; i++ {
		h[i] = float32(gru.bias[2*n+i])
	}
	for i := 0; i < n; i++ {
		tmp[i] = mulF32Celt(state[i], r[i])
	}
	gemmAccum(h[:], gru.inputWeights[2*n:], n, m, stride, input)
	gemmAccum(h[:], gru.recurrentWeights[2*n:], n, n, stride, tmp[:])
	for i := 0; i < n; i++ {
		h[i] = mulF32Celt(z[i], state[i]) + mulF32Celt(1-z[i], tansigApprox(mulF32Celt(weightsScale, h[i])))
	}
	for i := 0; i < n; i++ {
		state[i] = h[i]
	}
}
