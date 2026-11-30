package celt

// Port of celt/quant_bands.c for the floating-point build: the decoder-side
// energy de-quantization functions and their static tables.

import "math"

// eMeans mirrors the float-build mean energy table (Q4 converted to float).
var eMeans = [25]float32{
	6.437500, 6.250000, 5.750000, 5.312500, 5.062500,
	4.812500, 4.500000, 4.375000, 4.875000, 4.687500,
	4.562500, 4.437500, 4.875000, 4.625000, 4.312500,
	4.500000, 4.375000, 4.625000, 4.750000, 4.437500,
	3.750000, 3.750000, 3.750000, 3.750000, 3.750000,
}

// predCoef / betaCoef / betaIntra mirror the float-build prediction
// coefficients (Q15 values scaled by 1/32768).
var predCoef = [4]float32{29440.0 / 32768.0, 26112.0 / 32768.0, 21248.0 / 32768.0, 16384.0 / 32768.0}
var betaCoef = [4]float32{30147.0 / 32768.0, 22282.0 / 32768.0, 12124.0 / 32768.0, 6554.0 / 32768.0}
var betaIntra = float32(4915.0 / 32768.0)

// eProbModel mirrors e_prob_model[4][2][42].
var eProbModel = [4][2][42]uint8{
	{ // 120 sample frames.
		{ // Inter
			72, 127, 65, 129, 66, 128, 65, 128, 64, 128, 62, 128, 64, 128,
			64, 128, 92, 78, 92, 79, 92, 78, 90, 79, 116, 41, 115, 40,
			114, 40, 132, 26, 132, 26, 145, 17, 161, 12, 176, 10, 177, 11,
		},
		{ // Intra
			24, 179, 48, 138, 54, 135, 54, 132, 53, 134, 56, 133, 55, 132,
			55, 132, 61, 114, 70, 96, 74, 88, 75, 88, 87, 74, 89, 66,
			91, 67, 100, 59, 108, 50, 120, 40, 122, 37, 97, 43, 78, 50,
		},
	},
	{ // 240 sample frames.
		{ // Inter
			83, 78, 84, 81, 88, 75, 86, 74, 87, 71, 90, 73, 93, 74,
			93, 74, 109, 40, 114, 36, 117, 34, 117, 34, 143, 17, 145, 18,
			146, 19, 162, 12, 165, 10, 178, 7, 189, 6, 190, 8, 177, 9,
		},
		{ // Intra
			23, 178, 54, 115, 63, 102, 66, 98, 69, 99, 74, 89, 71, 91,
			73, 91, 78, 89, 86, 80, 92, 66, 93, 64, 102, 59, 103, 60,
			104, 60, 117, 52, 123, 44, 138, 35, 133, 31, 97, 38, 77, 45,
		},
	},
	{ // 480 sample frames.
		{ // Inter
			61, 90, 93, 60, 105, 42, 107, 41, 110, 45, 116, 38, 113, 38,
			112, 38, 124, 26, 132, 27, 136, 19, 140, 20, 155, 14, 159, 16,
			158, 18, 170, 13, 177, 10, 187, 8, 192, 6, 175, 9, 159, 10,
		},
		{ // Intra
			21, 178, 59, 110, 71, 86, 75, 85, 84, 83, 91, 66, 88, 73,
			87, 72, 92, 75, 98, 72, 105, 58, 107, 54, 115, 52, 114, 55,
			112, 56, 129, 51, 132, 40, 150, 33, 140, 29, 98, 35, 77, 42,
		},
	},
	{ // 960 sample frames.
		{ // Inter
			42, 121, 96, 66, 108, 43, 111, 40, 117, 44, 123, 32, 120, 36,
			119, 33, 127, 33, 134, 34, 139, 21, 147, 23, 152, 20, 158, 25,
			154, 26, 166, 21, 173, 16, 184, 13, 184, 10, 150, 13, 139, 15,
		},
		{ // Intra
			22, 178, 63, 114, 74, 82, 84, 83, 92, 82, 103, 62, 96, 72,
			96, 67, 101, 73, 107, 72, 113, 55, 118, 52, 125, 52, 118, 52,
			117, 55, 135, 49, 137, 39, 157, 32, 145, 29, 97, 33, 77, 40,
		},
	},
}

// smallEnergyIcdf mirrors small_energy_icdf.
var smallEnergyIcdf = [3]byte{2, 1, 0}

// unquantCoarseEnergy mirrors unquant_coarse_energy.
func unquantCoarseEnergy(m *celtMode, start, end int, oldEBands []float32, intra bool, dec *ecDec, C, LM int) {
	probModel := &eProbModel[LM][0]
	if intra {
		probModel = &eProbModel[LM][1]
	}
	var prev [2]float32
	var coef, beta float32
	if intra {
		coef = 0
		beta = betaIntra
	} else {
		beta = betaCoef[LM]
		coef = predCoef[LM]
	}
	budget := int(dec.storage) * 8

	// Decode at a fixed coarse resolution.
	for i := start; i < end; i++ {
		for c := 0; c < C; c++ {
			var qi int
			tell := dec.ecTell()
			if budget-tell >= 15 {
				pi := 2 * imin(i, 20)
				qi = ecLaplaceDecode(dec, uint32(probModel[pi])<<7, int(probModel[pi+1])<<6)
			} else if budget-tell >= 2 {
				qi = dec.ecDecIcdf(smallEnergyIcdf[:], 2)
				qi = (qi >> 1) ^ -(qi & 1)
			} else if budget-tell >= 1 {
				qi = -dec.ecDecBitLogp(1)
			} else {
				qi = -1
			}
			dumpSymf("energy band %d c %d q %d tell %d", i, c, qi, dec.ecTell())
			q := float32(qi)
			idx := i + c*m.nbEBands
			oldEBands[idx] = fmax32(oldEBands[idx], -9.0)
			tmp := coef*oldEBands[idx] + prev[c] + q
			oldEBands[idx] = tmp
			prev[c] = prev[c] + q - beta*q
		}
	}
}

// unquantFineEnergy mirrors unquant_fine_energy.
func unquantFineEnergy(m *celtMode, start, end int, oldEBands []float32, prevQuant, extraQuant []int, dec *ecDec, C int) {
	// Decode finer resolution.
	for i := start; i < end; i++ {
		extra := extraQuant[i]
		if extra <= 0 {
			continue
		}
		if dec.ecTell()+C*extra > int(dec.storage)*8 {
			continue
		}
		prev := 0
		if prevQuant != nil {
			prev = prevQuant[i]
		}
		for c := 0; c < C; c++ {
			q2 := int(dec.ecDecBits(uint(extra)))
			offset := (float32(q2)+0.5)*float32(uint32(1)<<uint(14-extra))*(1.0/16384.0) - 0.5
			offset *= float32(uint32(1)<<uint(14-prev)) * (1.0 / 16384.0)
			oldEBands[i+c*m.nbEBands] += offset
		}
	}
}

// unquantEnergyFinalise mirrors unquant_energy_finalise.
func unquantEnergyFinalise(m *celtMode, start, end int, oldEBands []float32, fineQuant, finePriority []int, bitsLeft int, dec *ecDec, C int) {
	// Use up the remaining bits.
	for prio := 0; prio < 2; prio++ {
		for i := start; i < end && bitsLeft >= C; i++ {
			if fineQuant[i] >= maxFineBits || finePriority[i] != prio {
				continue
			}
			for c := 0; c < C; c++ {
				q2 := int(dec.ecDecBits(1))
				offset := (float32(q2) - 0.5) * float32(uint32(1)<<uint(14-fineQuant[i]-1)) * (1.0 / 16384.0)
				oldEBands[i+c*m.nbEBands] += offset
				bitsLeft--
			}
		}
	}
}

// lossDistortion mirrors loss_distortion: an estimate of the distortion
// introduced by losing the previous frame's energy.
func lossDistortion(eBands, oldEBands []float32, start, end, length, C int) float32 {
	var dist float32
	for c := 0; c < C; c++ {
		for i := start; i < end; i++ {
			d := eBands[i+c*length] - oldEBands[i+c*length]
			dist += mulF32Celt(d, d)
		}
	}
	if dist > 200 {
		return 200
	}
	return dist
}

// quantCoarseEnergyImpl mirrors quant_coarse_energy_impl: encodes the coarse
// energy of each band with a Laplace model. Returns the badness (sum of the
// clamped quantization changes).
func quantCoarseEnergyImpl(m *celtMode, start, end int, eBands, oldEBands []float32,
	budget, tell int32, probModel []uint8, err []float32, enc *ecEnc, C, LM, intra int,
	maxDecay float32, lfe int) int {

	var prev [2]float32
	var coef, beta float32
	badness := 0

	if tell+3 <= budget {
		enc.ecEncBitLogp(intra, 3)
	}
	if intra != 0 {
		coef = 0
		beta = betaIntra
	} else {
		beta = betaCoef[LM]
		coef = predCoef[LM]
	}

	// Encode at a fixed coarse resolution.
	for i := start; i < end; i++ {
		for c := 0; c < C; c++ {
			idx := i + c*m.nbEBands
			x := eBands[idx]
			oldE := oldEBands[idx]
			if oldE < -9 {
				oldE = -9
			}
			f := x - mulF32Celt(coef, oldE) - prev[c]
			// Rounding to nearest integer here is really important!
			qi := int(math.Floor(float64(0.5 + f)))
			dumpSymf("enc energy band %d c %d qi %d tell %d", i, c, qi, enc.ecTell())
			decayBound := oldEBands[idx]
			if decayBound < -28 {
				decayBound = -28
			}
			decayBound -= maxDecay

			// Prevent the energy from going down too quickly (e.g. for bands
			// that have just one bin).
			if qi < 0 && x < decayBound {
				qi += int(decayBound - x)
				if qi > 0 {
					qi = 0
				}
			}
			qi0 := qi

			// If we don't have enough bits to encode all the energy, just
			// assume something safe.
			tell = int32(enc.ecTell())
			bitsLeft := int(budget - tell - int32(3*C*(end-i)))
			if i != start && bitsLeft < 30 {
				if bitsLeft < 24 {
					qi = imin(1, qi)
				}
				if bitsLeft < 16 {
					qi = imax(-1, qi)
				}
			}
			if lfe != 0 && i >= 2 {
				qi = imin(qi, 0)
			}
			if budget-tell >= 15 {
				pi := 2 * imin(i, 20)
				ecLaplaceEncode(enc, &qi, uint32(probModel[pi])<<7, int(probModel[pi+1])<<6)
			} else if budget-tell >= 2 {
				qi = imax(-1, imin(qi, 1))
				v := 2 * qi
				if qi < 0 {
					v = ^v
				}
				enc.ecEncIcdf(v, smallEnergyIcdf[:], 2)
			} else if budget-tell >= 1 {
				qi = imin(0, qi)
				enc.ecEncBitLogp(-qi, 1)
			} else {
				qi = -1
			}
			err[idx] = f - float32(qi)
			badness += abs(qi0 - qi)
			q := float32(qi)

			tmp := mulF32Celt(coef, oldE) + prev[c] + q
			oldEBands[idx] = tmp
			prev[c] = prev[c] + q - mulF32Celt(beta, q)
		}
	}
	if lfe != 0 {
		return 0
	}
	return badness
}

// quantCoarseEnergy mirrors quant_coarse_energy: decides between inter and
// intra prediction (optionally with two passes) and encodes the coarse energy.
func quantCoarseEnergy(m *celtMode, start, end, effEnd int, eBands, oldEBands []float32,
	budget uint32, err []float32, enc *ecEnc, C, LM, nbAvailableBytes, forceIntra int,
	delayedIntra *float32, twoPass, lossRate, lfe int) {

	intra := 0
	if forceIntra != 0 ||
		(twoPass == 0 && *delayedIntra > 2*float32(C*(end-start)) && nbAvailableBytes > (end-start)*C) {
		intra = 1
	}
	intraBias := int32(float32(budget) * *delayedIntra * float32(lossRate) / float32(C*512))
	if dumpSym {
		dumpSymf("enc qce start %d end %d budget %d tell %d intra %d twoPass %d nbAvail %d", start, end, budget, enc.ecTell(), intra, twoPass, nbAvailableBytes)
	}
	newDistortion := lossDistortion(eBands, oldEBands, start, effEnd, m.nbEBands, C)

	tell := uint32(enc.ecTell())
	if int32(tell)+3 > int32(budget) {
		twoPass = 0
		intra = 0
	}

	maxDecay := float32(16)
	if end-start > 10 {
		d := 0.125 * float32(nbAvailableBytes)
		if d < maxDecay {
			maxDecay = d
		}
	}
	if lfe != 0 {
		maxDecay = 3
	}
	encStartState := *enc

	oldEBandsIntra := make([]float32, C*m.nbEBands)
	copy(oldEBandsIntra, oldEBands)
	errIntra := make([]float32, C*m.nbEBands)

	badness1 := 0
	if twoPass != 0 || intra != 0 {
		badness1 = quantCoarseEnergyImpl(m, start, end, eBands, oldEBandsIntra, int32(budget),
			int32(tell), eProbModel[LM][1][:], errIntra, enc, C, LM, 1, maxDecay, lfe)
	}

	if intra == 0 {
		tellIntra := enc.ecTellFrac()
		encIntraState := *enc

		nstartBytes := encStartState.offs + encStartState.endOffs
		nintraBytes := encIntraState.offs + encIntraState.endOffs
		saveBytes := nintraBytes - nstartBytes
		intraBits := make([]byte, saveBytes)
		copy(intraBits, encIntraState.buf[nstartBytes:nintraBytes])

		*enc = encStartState

		badness2 := quantCoarseEnergyImpl(m, start, end, eBands, oldEBands, int32(budget),
			int32(tell), eProbModel[LM][intra][:], err, enc, C, LM, 0, maxDecay, lfe)

		if twoPass != 0 && (badness1 < badness2 ||
			(badness1 == badness2 && int32(enc.ecTellFrac())+intraBias > int32(tellIntra))) {
			*enc = encIntraState
			// Copy the intra bits back to the bit-stream.
			copy(enc.buf[nstartBytes:nintraBytes], intraBits)
			copy(oldEBands, oldEBandsIntra)
			copy(err, errIntra)
			intra = 1
		}
	} else {
		copy(oldEBands, oldEBandsIntra)
		copy(err, errIntra)
	}

	if dumpSym {
		dumpSymf("enc qce final intra %d tellFrac %d", intra, enc.ecTellFrac())
	}
	if intra != 0 {
		*delayedIntra = newDistortion
	} else {
		*delayedIntra = mulF32Celt(mulF32Celt(predCoef[LM], predCoef[LM]), *delayedIntra) + newDistortion
	}
}

// quantFineEnergy mirrors quant_fine_energy: encodes the finer energy
// resolution bits.
func quantFineEnergy(m *celtMode, start, end int, oldEBands, err []float32, prevQuant, extraQuant []int,
	enc *ecEnc, C int) {

	for i := start; i < end; i++ {
		extra := 1 << uint(extraQuant[i])
		if extraQuant[i] <= 0 {
			continue
		}
		if enc.ecTell()+C*extraQuant[i] > int(enc.storage)*8 {
			continue
		}
		prev := 0
		if prevQuant != nil {
			prev = prevQuant[i]
		}
		for c := 0; c < C; c++ {
			idx := i + c*m.nbEBands
			// Has to be without rounding.
			q2 := int(math.Floor(float64((mulF32Celt(err[idx], float32(int32(1)<<uint(prev))) + 0.5) * float32(extra))))
			if q2 > extra-1 {
				q2 = extra - 1
			}
			if q2 < 0 {
				q2 = 0
			}
			enc.ecEncBits(uint32(q2), uint(extraQuant[i]))
			offset := (float32(q2)+0.5)*float32(int32(1)<<uint(14-extraQuant[i]))*(1.0/16384.0) - 0.5
			offset *= float32(int32(1)<<uint(14-prev)) * (1.0 / 16384.0)
			oldEBands[idx] += offset
			err[idx] -= offset
		}
	}
}

// quantEnergyFinalise mirrors quant_energy_finalise: spends the remaining bits
// on one extra bit of energy precision.
func quantEnergyFinalise(m *celtMode, start, end int, oldEBands, err []float32, fineQuant, finePriority []int,
	bitsLeft int, enc *ecEnc, C int) {

	// Use up the remaining bits.
	for prio := 0; prio < 2; prio++ {
		for i := start; i < end && bitsLeft >= C; i++ {
			if fineQuant[i] >= maxFineBits || finePriority[i] != prio {
				continue
			}
			for c := 0; c < C; c++ {
				idx := i + c*m.nbEBands
				q2 := 0
				if err[idx] >= 0 {
					q2 = 1
				}
				enc.ecEncBits(uint32(q2), 1)
				offset := (float32(q2) - 0.5) * float32(int32(1)<<uint(14-fineQuant[i]-1)) * (1.0 / 16384.0)
				if oldEBands != nil {
					oldEBands[idx] += offset
				}
				err[idx] -= offset
				bitsLeft--
			}
		}
	}
}

// celtLog2 mirrors celt_log2 in the float build.
func celtLog2(x float32) float32 {
	return float32(1.442695040888963387 * math.Log(float64(x)))
}

// celtLog2Db mirrors celt_log2_db in the float build.
func celtLog2Db(x float32) float32 { return celtLog2(x) }

// log2Amp mirrors the log2Amp macro: converts Q4 log2 energy to amplitude.
func log2Amp(x float32) float32 {
	return float32(math.Exp(0.5*float64(x))) * (1.0 / 16384.0)
}
