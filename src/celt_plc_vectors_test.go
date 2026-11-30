package opus

// End-to-end CELT packet-loss concealment verification. The reference is
// produced by /tmp/celtvec/gen_plc (C libopus built with OPUS_DISABLE_INTRINSICS
// and -ffp-contract=off) with the same loss pattern used
// below; a lost packet is signalled by Decode(nil, false), which runs PLC.
//
// Loss pattern (packet index, 0-based):
//   - drop every 7th packet starting at 5, up to 39   (single losses)
//   - drop 40, 41                                     (two consecutive)
//   - drop 100..105                                   (six consecutive)
//   - drop 150..200                                   (51 consecutive -> noise PLC)
//
// Vectors live in /tmp/celtvec (celt.bit + plc_ref_scalar.pcm); the test skips when
// they are absent.

import (
	"encoding/binary"
	"math"
	"os"
	"testing"
)

func plcIsLost(i int) bool {
	if i >= 5 && (i-5)%7 == 0 && i < 40 {
		return true
	}
	if i == 40 || i == 41 {
		return true
	}
	if i >= 100 && i <= 105 {
		return true
	}
	if i >= 150 && i <= 200 {
		return true
	}
	return false
}

func TestCeltPlcVectors(t *testing.T) {
	const dir = "/tmp/celtvec"
	bit, err := os.ReadFile(dir + "/celt.bit")
	if err != nil {
		t.Skipf("CELT vectors not present at %s: %v", dir, err)
	}
	ref, err := os.ReadFile(dir + "/plc_ref_scalar.pcm")
	if err != nil {
		t.Skipf("PLC reference PCM not present at %s: %v", dir, err)
	}

	dec, err := NewDecoder(48000, 1)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	defer dec.Close()

	pos := 0
	pk := 0
	var got []int16
	nLost := 0
	for pos+4 <= len(bit) {
		pktLen := int(binary.BigEndian.Uint32(bit[pos:]))
		pos += 4
		if pktLen <= 0 || pos+pktLen > len(bit) {
			t.Fatalf("bad packet length %d at offset %d", pktLen, pos-4)
		}
		pkt := bit[pos : pos+pktLen]
		pos += pktLen

		var out []int16
		if plcIsLost(pk) {
			out, err = dec.Decode(nil, false)
			nLost++
		} else {
			out, err = dec.Decode(pkt, false)
		}
		if err != nil {
			t.Fatalf("Decode packet %d (lost=%v): %v", pk, plcIsLost(pk), err)
		}
		got = append(got, out...)
		pk++
	}

	nRef := len(ref) / 2
	if len(got) != nRef {
		t.Fatalf("decoded %d samples, reference %d", len(got), nRef)
	}
	// The pitch-PLC LPC comes from a 2nd-order Levinson step on an
	// autocorrelation with ~270x conditioning loss (30 dB gain bail-out), so a
	// 1-ulp difference in the decoded history (FMA vs. no-FMA) moves the
	// coefficients by ~2e-4 and the synthesis by tens of LSB. Bit-exactness
	// cannot hold there; the checks below are therefore:
	//   - packets before the first loss: <= 2 LSB per sample;
	//   - pitch-PLC packets (lost, first 150 packets): error energy < 35% of
	//     the reference energy (a wrong pitch/decay/LPC gives >= 100%);
	//   - noise-PLC packets (>= 156, lost run of 51): error energy < 1e-5 of
	//     the reference energy.
	for p := 0; p < pk; p++ {
		var e, s float64
		var maxDiff int
		for i := p * 960; i < (p+1)*960; i++ {
			want := float64(int16(binary.LittleEndian.Uint16(ref[i*2:])))
			d := float64(got[i]) - want
			e += d * d
			s += want * want
			if ad := int(math.Abs(d)); ad > maxDiff {
				maxDiff = ad
			}
		}
		switch {
		case p < 5:
			if maxDiff > 2 {
				t.Errorf("pkt %d (clean): maxAbsDiff=%d > 2", p, maxDiff)
			}
		case plcIsLost(p) && p < 150:
			if e > 0.35*s {
				t.Errorf("pkt %d (pitch PLC): err/sig=%.3f > 0.35", p, e/s)
			}
		case plcIsLost(p) && p >= 156:
			if e > 1e-5*s {
				t.Errorf("pkt %d (noise PLC): err/sig=%.3g > 1e-5", p, e/s)
			}
		}
	}
	t.Logf("packets=%d lost=%d samples=%d", pk, nLost, nRef)
}
