package opus

// End-to-end SILK-only decode verification against C libopus. Vectors come
// from /tmp/silkvec (gen_silk.c): manifest.txt lists
// "<bitstream> <reference pcm> <Fs> <decoder channels> <lossmode>". With
// lossmode 1 a fixed packet-loss pattern is applied (Decode(nil)). SILK is
// integer arithmetic, so the output must match exactly.

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"
)

func silkPktLost(i int) bool {
	return i == 5 || i == 12 || i == 13 || (i >= 20 && i <= 23) || i == 30
}

func TestSilkVectors(t *testing.T) {
	const dir = "/tmp/silkvec"
	mf, err := os.Open(dir + "/manifest.txt")
	if err != nil {
		t.Skipf("SILK vectors not present at %s: %v", dir, err)
	}
	defer mf.Close()
	sc := bufio.NewScanner(mf)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 5 {
			continue
		}
		var fs, ch, loss int
		fmt.Sscan(f[2], &fs)
		fmt.Sscan(f[3], &ch)
		fmt.Sscan(f[4], &loss)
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
			dec, err := NewDecoder(fs, ch)
			if err != nil {
				t.Fatal(err)
			}
			defer dec.Close()
			pos, pk, off := 0, 0, 0
			for pos+4 <= len(bit) {
				n := int(binary.BigEndian.Uint32(bit[pos:]))
				pos += 4
				pkt := bit[pos : pos+n]
				pos += n
				var out []int16
				if loss == 1 && silkPktLost(pk) {
					out, err = dec.Decode(nil, false)
				} else {
					out, err = dec.Decode(pkt, false)
				}
				if err != nil {
					t.Fatalf("packet %d: %v", pk, err)
				}
				for i, v := range out {
					if (off+i)*2+2 > len(ref) {
						t.Fatalf("packet %d: output longer than reference", pk)
					}
					want := int16(binary.LittleEndian.Uint16(ref[(off+i)*2:]))
					if v != want {
						t.Fatalf("packet %d sample %d: got %d want %d", pk, i, v, want)
					}
				}
				off += len(out)
				pk++
			}
			if off*2 != len(ref) {
				t.Fatalf("decoded %d samples, reference %d", off, len(ref)/2)
			}
		})
	}
}
