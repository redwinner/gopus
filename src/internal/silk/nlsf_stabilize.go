// Ported from silk/NLSF_stabilize.c and silk/sort.c (decoder variant only).

package silk

const nlsfMaxLoops = 20

// nlsfStabilize mirrors silk_NLSF_stabilize.
func nlsfStabilize(nlsfQ15 []int16, deltaMinQ15 []int16, L int) {
	var I int
	for loops := 0; loops < nlsfMaxLoops; loops++ {
		minDiff := int32(nlsfQ15[0]) - int32(deltaMinQ15[0])
		I = 0
		for i := 1; i <= L-1; i++ {
			diff := int32(nlsfQ15[i]) - (int32(nlsfQ15[i-1]) + int32(deltaMinQ15[i]))
			if diff < minDiff {
				minDiff = diff
				I = i
			}
		}
		diff := int32(1<<15) - (int32(nlsfQ15[L-1]) + int32(deltaMinQ15[L]))
		if diff < minDiff {
			minDiff = diff
			I = L
		}
		if minDiff >= 0 {
			return
		}
		if I == 0 {
			nlsfQ15[0] = deltaMinQ15[0]
		} else if I == L {
			nlsfQ15[L-1] = int16(int32(1<<15) - int32(deltaMinQ15[L]))
		} else {
			var minCenter int32
			for k := 0; k < I; k++ {
				minCenter += int32(deltaMinQ15[k])
			}
			minCenter += int32(deltaMinQ15[I]) >> 1
			maxCenter := int32(1 << 15)
			for k := L; k > I; k-- {
				maxCenter -= int32(deltaMinQ15[k])
			}
			maxCenter -= int32(deltaMinQ15[I]) >> 1
			center := int16(limit32(rshiftRound(int32(nlsfQ15[I-1])+int32(nlsfQ15[I]), 1), minCenter, maxCenter))
			nlsfQ15[I-1] = int16(int32(center) - int32(deltaMinQ15[I])>>1)
			nlsfQ15[I] = nlsfQ15[I-1] + deltaMinQ15[I]
		}
	}

	// Fallback: insertion sort, then enforce minimum distances.
	insertionSortIncreasingAllValuesInt16(nlsfQ15, L)
	nlsfQ15[0] = int16(maxInt(int(nlsfQ15[0]), int(deltaMinQ15[0])))
	for i := 1; i < L; i++ {
		nlsfQ15[i] = int16(maxInt(int(nlsfQ15[i]), int(addSat16(nlsfQ15[i-1], deltaMinQ15[i]))))
	}
	nlsfQ15[L-1] = int16(minInt(int(nlsfQ15[L-1]), (1<<15)-int(deltaMinQ15[L])))
	for i := L - 2; i >= 0; i-- {
		nlsfQ15[i] = int16(minInt(int(nlsfQ15[i]), int(nlsfQ15[i+1])-int(deltaMinQ15[i+1])))
	}
}

// insertionSortIncreasingAllValuesInt16 mirrors silk_insertion_sort_increasing_all_values_int16.
func insertionSortIncreasingAllValuesInt16(a []int16, L int) {
	for i := 1; i < L; i++ {
		value := a[i]
		j := i - 1
		for ; j >= 0 && value < a[j]; j-- {
			a[j+1] = a[j]
		}
		a[j+1] = value
	}
}
