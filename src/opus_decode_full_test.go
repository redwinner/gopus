package opus

// End-to-end verification of the full Opus decoder (CELT, SILK, hybrid,
// multi-frame packets, mode transitions, redundancy, FEC, gain) against C
// libopus. Vectors come from /tmp/opusvec (see gen_full.c); manifest lines are
// "<bit> <pcm> <Fs> <channels> <gainQ8> <lossmode> <fec>".
//
// Clean streams must match within 2 LSB (SILK is integer-exact; CELT differs
// by FMA/NEON rounding). Streams with losses are checked per packet: before
// the first loss <= 2 LSB, afterwards the error energy must stay below 50% of
// the reference energy (CELT/pitch PLC is chaotic at the LSB level, see
// celt_plc_vectors_test.go).

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/redwinner/gopus/internal/celt"
)

func fullPktLost(i int) bool {
	switch i {
	case 5, 12, 13, 20, 21, 22, 23, 30:
		return true
	}
	return false
}

func TestOpusFullVectors(t *testing.T) {
	const dir = "/tmp/opusvec"
	mf, err := os.Open(dir + "/manifest.txt")
	if err != nil {
		t.Skipf("full-decode vectors not present at %s: %v", dir, err)
	}
	defer mf.Close()
	sc := bufio.NewScanner(mf)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 7 {
			continue
		}
		var fs, ch, gain, loss, fec int
		fmt.Sscan(f[2], &fs)
		fmt.Sscan(f[3], &ch)
		fmt.Sscan(f[4], &gain)
		fmt.Sscan(f[5], &loss)
		fmt.Sscan(f[6], &fec)
		name := f[1]
		t.Run(name, func(t *testing.T) {
			bit, err := os.ReadFile(dir + "/" + f[0])
			if err != nil {
				t.Fatal(err)
			}
			ref, err := os.ReadFile(dir + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			var pkts [][]byte
			for pos := 0; pos+4 <= len(bit); {
				n := int(binary.BigEndian.Uint32(bit[pos:]))
				pos += 4
				pkts = append(pkts, bit[pos:pos+n])
				pos += n
			}
			dec, err := NewDecoder(fs, ch)
			if err != nil {
				t.Fatal(err)
			}
			defer dec.Close()
			if gain != 0 {
				if err := dec.SetGain(gain); err != nil {
					t.Fatal(err)
				}
			}
			off := 0
			firstLoss := -1
			for i, pkt := range pkts {
				var pcm []float32
				var n int
				var err error
				nb, _ := PacketGetNbSamples(pkt, fs)
				if loss == 1 && fullPktLost(i) {
					if firstLoss < 0 {
						firstLoss = i
					}
					if fec == 1 && i+1 < len(pkts) && !fullPktLost(i+1) {
						pcm, n, err = dec.decodeNative(pkts[i+1], nb, true, true)
					} else {
						pcm, n, err = dec.decodeNative(nil, nb, false, true)
					}
				} else {
					pcm, n, err = dec.decodeNative(pkt, nb, false, true)
				}
				if err != nil {
					t.Fatalf("packet %d: %v", i, err)
				}
				var e, s float64
				maxd := 0
				for j := 0; j < n*ch; j++ {
					if (off+j)*2+2 > len(ref) {
						t.Fatalf("packet %d: output longer than reference", i)
					}
					want := float64(int16(binary.LittleEndian.Uint16(ref[(off+j)*2:])))
					got := float64(celt.FLOAT2INT16(pcm[j]))
					d := math.Abs(got - want)
					e += d * d
					s += want * want
					if int(d) > maxd {
						maxd = int(d)
					}
				}
				off += n * ch
				if firstLoss < 0 || i < firstLoss {
					if maxd > 2 {
						t.Fatalf("packet %d (clean): maxAbsDiff=%d", i, maxd)
					}
				} else if e > 0.5*s && e > 1e4 {
					t.Errorf("packet %d (after loss): err/sig=%.3f", i, e/(s+1))
				}
			}
			if off*2 != len(ref) {
				t.Fatalf("decoded %d samples, reference %d", off, len(ref)/2)
			}
		})
	}
}
