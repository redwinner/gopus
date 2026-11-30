// Mirrors silk/decode_pitch.c.
package silk

const (
	peMaxNbSubfr = 4
	peMinLagMs   = 2
	peMaxLagMs   = 18
)

// decodePitch reconstructs the pitch lags of all subframes.
func decodePitch(lagIndex int16, contourIndex int8, pitchLags []int, fsKHz int, nbSubfr int) {
	var at func(k, c int) int
	if fsKHz == 8 {
		if nbSubfr == peMaxNbSubfr {
			at = func(k, c int) int { return int(cbLagsStage2[k][c]) }
		} else {
			at = func(k, c int) int { return int(cbLagsStage210Ms[k][c]) }
		}
	} else {
		if nbSubfr == peMaxNbSubfr {
			at = func(k, c int) int { return int(cbLagsStage3[k][c]) }
		} else {
			at = func(k, c int) int { return int(cbLagsStage310Ms[k][c]) }
		}
	}
	minLag := peMinLagMs * fsKHz
	maxLag := peMaxLagMs * fsKHz
	lag := minLag + int(lagIndex)
	for k := 0; k < nbSubfr; k++ {
		l := lag + int(at(k, int(contourIndex)))
		if l < minLag {
			l = minLag
		} else if l > maxLag {
			l = maxLag
		}
		pitchLags[k] = l
	}
}
