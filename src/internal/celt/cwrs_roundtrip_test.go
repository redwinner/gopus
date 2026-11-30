package celt

import (
	"fmt"
	"testing"
)

// Port of test_unit_cwrs32.c (non-CUSTOM_MODES build): verifies cwrsi/icwrs
// round-trip and the V(n,k) combination count.
func TestCwrsRoundTrip(t *testing.T) {
	pn := []int{2, 3, 4, 6, 8, 9, 11, 12, 16, 18, 22, 24, 32, 36, 44, 48, 64, 72, 88, 96, 144, 176}
	pkmax := []int{128, 128, 128, 88, 36, 26, 18, 16, 12, 11, 9, 9, 7, 7, 6, 6, 5, 5, 5, 5, 4, 4}

	for tIdx, n := range pn {
		for pseudo := 1; pseudo < 41; pseudo++ {
			k := getPulsesTest(pseudo)
			if k > pkmax[tIdx] {
				break
			}
			nc := celtPVQV(n, k)
			inc := nc / 20000
			if inc < 1 {
				inc = 1
			}
			var i uint32
			for ; i < nc; i += inc {
				y := make([]int, n)
				yy := cwrsi(n, k, i, y)
				sy := 0
				for j := 0; j < n; j++ {
					sy += abs(y[j])
				}
				if sy != k {
					t.Fatalf("N=%d pulse count mismatch in cwrsi (%d != %d), i=%d", n, sy, k, i)
				}
				_ = yy
				ii := icwrs(n, y)
				if ii != i {
					t.Fatalf("N=%d combination-index mismatch (%d != %d)", n, ii, i)
				}
				v := celtPVQV(n, k)
				if v != nc {
					t.Fatalf("N=%d combination count mismatch (%d != %d)", n, v, nc)
				}
			}
			fmt.Printf("N=%d K=%d ok\n", n, k)
		}
	}
}

// getPulsesTest mirrors get_pulses from rate.h.
func getPulsesTest(i int) int {
	if i < 8 {
		return i
	}
	return (8 + (i & 7)) << uint((i>>3)-1)
}
