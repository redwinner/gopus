// Ported from silk/bwexpander.c, silk/bwexpander_32.c and silk/LPC_fit.c.

package silk

// bwexpander mirrors silk_bwexpander.
func bwexpander(ar []int16, d int, chirpQ16 int32) {
	chirpMinusOne := chirpQ16 - 65536
	for i := 0; i < d-1; i++ {
		ar[i] = int16(rshiftRound(chirpQ16*int32(ar[i]), 16))
		chirpQ16 += rshiftRound(chirpQ16*chirpMinusOne, 16)
	}
	ar[d-1] = int16(rshiftRound(chirpQ16*int32(ar[d-1]), 16))
}

// bwexpander32 mirrors silk_bwexpander_32.
func bwexpander32(ar []int32, d int, chirpQ16 int32) {
	chirpMinusOne := chirpQ16 - 65536
	for i := 0; i < d-1; i++ {
		ar[i] = smulww(chirpQ16, ar[i])
		chirpQ16 += rshiftRound(chirpQ16*chirpMinusOne, 16)
	}
	ar[d-1] = smulww(chirpQ16, ar[d-1])
}

// lpcFit mirrors silk_LPC_fit.
func lpcFit(aQOUT []int16, aQIN []int32, qOut, qIn int, d int) {
	var idx int
	var i int
	for i = 0; i < 10; i++ {
		var maxabs int32
		for k := 0; k < d; k++ {
			absval := abs32(aQIN[k])
			if absval > maxabs {
				maxabs = absval
				idx = k
			}
		}
		maxabs = rshiftRound(maxabs, uint(qIn-qOut))
		if maxabs > 32767 {
			maxabs = min32(maxabs, 163838)
			// SILK_FIX_CONST(0.999, 16) = 65470
			chirp := int32(65470) - lshift32(maxabs-32767, 14)/((maxabs*int32(idx+1))>>2)
			bwexpander32(aQIN, d, chirp)
		} else {
			break
		}
	}
	if i == 10 {
		for k := 0; k < d; k++ {
			aQOUT[k] = int16(sat16(rshiftRound(aQIN[k], uint(qIn-qOut))))
			aQIN[k] = lshift32(int32(aQOUT[k]), uint(qIn-qOut))
		}
	} else {
		for k := 0; k < d; k++ {
			aQOUT[k] = int16(rshiftRound(aQIN[k], uint(qIn-qOut)))
		}
	}
}
