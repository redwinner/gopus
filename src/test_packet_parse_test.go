package opus

// Port of test_parse() from tests/test_opus_api.c of the reference
// implementation: exhaustive opus_packet_parse testing over all TOC codes.
//
// Note: the C test's code-3 CBR sweep iterates every payload size
// (sz from 2 to (j+2)*1275), ~10^8 invocations. The parse outcome is a pure
// function of (sz-2)%j and (sz-2)/j, so this port keeps the full sweep over
// the valid multiples and their immediate invalid neighbours, which preserves
// the same semantic coverage with a bounded runtime.

import (
	"errors"
	"testing"
)

func parsePacketForTest(data []byte) (toc byte, sizes []int, payloadOffset int, count int, err error) {
	toc, frames, _, payloadOffset, _, count, err := packetParse(data, false)
	if err != nil {
		return 0, nil, 0, 0, err
	}
	sizes = make([]int, len(frames))
	for i, f := range frames {
		sizes[i] = len(f)
	}
	return toc, sizes, payloadOffset, count, nil
}

// TestPacketParseCode0 covers "code 0": a single frame whose size is the
// whole payload.
func TestPacketParseCode0(t *testing.T) {
	packet := make([]byte, 4)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i << 2)
		toc, sizes, payloadOffset, count, err := parsePacketForTest(packet)
		if err != nil {
			t.Fatalf("code0 i=%d: err=%v", i, err)
		}
		if count != 1 || sizes[0] != 3 || payloadOffset != 1 || int(toc>>2) != i {
			t.Fatalf("code0 i=%d: count=%d sizes=%v off=%d toc>>2=%d",
				i, count, sizes, payloadOffset, toc>>2)
		}
	}
}

// TestPacketParseCode1 covers "code 1": two CBR frames.
func TestPacketParseCode1(t *testing.T) {
	packet := make([]byte, 1275*2+4)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 1
		for jj := 0; jj <= 1275*2+3; jj++ {
			toc, sizes, _, count, err := parsePacketForTest(packet[:jj])
			// Pass iff the total length is odd (even payload) and each frame
			// fits in 1275 bytes.
			if jj&1 == 1 && jj <= 2551 {
				if err != nil || count != 2 {
					t.Fatalf("code1 i=%d jj=%d: count=%d err=%v", i, jj, count, err)
				}
				if sizes[0] != (jj-1)>>1 || sizes[1] != (jj-1)>>1 {
					t.Fatalf("code1 i=%d jj=%d: sizes=%v", i, jj, sizes)
				}
				if int(toc>>2) != i {
					t.Fatalf("code1 i=%d jj=%d: toc=%#x", i, jj, toc)
				}
			} else if !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code1 i=%d jj=%d: err=%v, want ErrInvalidPacket", i, jj, err)
			}
		}
	}
}

// TestPacketParseCode2 covers "code 2": two VBR frames with an explicit size
// header, plus the one-too-short/one-too-long/second-zero variants.
func TestPacketParseCode2(t *testing.T) {
	packet := make([]byte, 1276*2+4)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 2
		// Length code overflow with a single byte.
		if _, _, _, _, err := parsePacketForTest(packet[:1]); !errors.Is(err, ErrInvalidPacket) {
			t.Fatalf("code2 i=%d len1: err=%v", i, err)
		}
		packet[1] = 252
		if _, _, _, _, err := parsePacketForTest(packet[:2]); !errors.Is(err, ErrInvalidPacket) {
			t.Fatalf("code2 i=%d len2(252): err=%v", i, err)
		}
		for j := 0; j < 1275; j++ {
			if j < 252 {
				packet[1] = byte(j)
			} else {
				packet[1] = byte(252 + (j & 3))
				packet[2] = byte((j - 252) >> 2)
			}
			l := j + 2
			if j >= 252 {
				l = j + 3
			}
			// One too short.
			if _, _, _, _, err := parsePacketForTest(packet[:l-1]); !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code2 i=%d j=%d too-short: err=%v", i, j, err)
			}
			// One too long (last frame exceeds 1275 bytes).
			if _, _, _, _, err := parsePacketForTest(packet[:l+1276]); !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code2 i=%d j=%d too-long: err=%v", i, j, err)
			}
			// Second frame zero-sized.
			toc, sizes, _, count, err := parsePacketForTest(packet[:l])
			if err != nil || count != 2 {
				t.Fatalf("code2 i=%d j=%d second-zero: count=%d err=%v", i, j, count, err)
			}
			if sizes[0] != j || sizes[1] != 0 {
				t.Fatalf("code2 i=%d j=%d sizes=%v", i, j, sizes)
			}
			if int(toc>>2) != i {
				t.Fatalf("code2 i=%d j=%d toc=%#x", i, j, toc)
			}
			// Normal: the two frames split the payload.
			toc, sizes, _, count, err = parsePacketForTest(packet[:(j<<1)+4])
			expLast := (j << 1) + 3 - j - 1
			if j >= 252 {
				expLast--
			}
			if err != nil || count != 2 {
				t.Fatalf("code2 i=%d j=%d normal: count=%d err=%v", i, j, count, err)
			}
			if sizes[0] != j || sizes[1] != expLast {
				t.Fatalf("code2 i=%d j=%d normal sizes=%v (want [%d,%d])", i, j, sizes, j, expLast)
			}
			if int(toc>>2) != i {
				t.Fatalf("code2 i=%d j=%d toc=%#x", i, j, toc)
			}
		}
	}
}

// TestPacketParseCode3MTruncation covers code 3 packets too short to carry
// the count byte.
func TestPacketParseCode3MTruncation(t *testing.T) {
	packet := make([]byte, 2)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 3
		if _, _, _, _, err := parsePacketForTest(packet[:1]); !errors.Is(err, ErrInvalidPacket) {
			t.Fatalf("code3 i=%d len1: err=%v", i, err)
		}
	}
}

// TestPacketParseCode3MInvalid covers code 3 with a frame count of 0 or
// 49-63 (all CBR/VBR/padding combinations must fail).
func TestPacketParseCode3MInvalid(t *testing.T) {
	packet := make([]byte, 1275)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 3
		for jj := 49; jj <= 64; jj++ {
			for _, ch := range []byte{
				byte(0 + (jj & 63)),        // CBR, no padding
				byte(128 + (jj & 63)),      // VBR, no padding
				byte(64 + (jj & 63)),       // CBR, padding
				byte(128 + 64 + (jj & 63)), // VBR, padding
			} {
				packet[1] = ch
				if _, _, _, _, err := parsePacketForTest(packet[:1275]); !errors.Is(err, ErrInvalidPacket) {
					t.Fatalf("code3 i=%d m=%d ch=%#x: err=%v", i, jj, ch, err)
				}
			}
		}
	}
}

// TestPacketParseCode3M1CBR covers code 3 with a single CBR frame over all
// payload sizes 0..1275.
func TestPacketParseCode3M1CBR(t *testing.T) {
	packet := make([]byte, 1276+2)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 3
		packet[1] = 1
		for j := 0; j < 1276; j++ {
			toc, sizes, _, count, err := parsePacketForTest(packet[:j+2])
			if err != nil || count != 1 || sizes[0] != j {
				t.Fatalf("code3 m1cbr i=%d j=%d: count=%d sizes=%v err=%v", i, j, count, sizes, err)
			}
			if int(toc>>2) != i {
				t.Fatalf("code3 m1cbr i=%d j=%d: toc=%#x", i, j, toc)
			}
		}
		if _, _, _, _, err := parsePacketForTest(packet[:1276+2]); !errors.Is(err, ErrInvalidPacket) {
			t.Fatalf("code3 m1cbr i=%d oversized: err=%v", i, err)
		}
	}
}

// TestPacketParseCode3MCBR covers code 3 with 2..48 CBR frames. It sweeps
// every valid payload multiple (frame count 0..1274) plus the immediately
// adjacent invalid size, preserving the semantics of the C sweep.
func TestPacketParseCode3MCBR(t *testing.T) {
	packet := make([]byte, 1275*50+4)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 3
		frameSamp := packetGetSamplesPerFrame(packet, 48000)
		for j := 2; j < 49; j++ {
			packet[1] = byte(j)
			tooLong := frameSamp*j > 5760
			maxSz := (j + 2) * 1275
			// Every valid payload size is a multiple of j starting at 2.
			for sz := 2; sz < maxSz; sz += j {
				if tooLong || (sz-2)/j >= 1276 {
					if _, _, _, _, err := parsePacketForTest(packet[:sz]); !errors.Is(err, ErrInvalidPacket) {
						t.Fatalf("code3 mcbr i=%d j=%d sz=%d: err=%v", i, j, sz, err)
					}
				} else {
					toc, sizes, _, count, err := parsePacketForTest(packet[:sz])
					if err != nil || count != j {
						t.Fatalf("code3 mcbr i=%d j=%d sz=%d: count=%d err=%v", i, j, sz, count, err)
					}
					if int(toc>>2) != i {
						t.Fatalf("code3 mcbr i=%d j=%d sz=%d: toc=%#x", i, j, sz, toc)
					}
					for f := 1; f < count; f++ {
						if sizes[f] != sizes[f-1] {
							t.Fatalf("code3 mcbr i=%d j=%d sz=%d: sizes=%v", i, j, sz, sizes)
						}
					}
					if sizes[0] != (sz-2)/j {
						t.Fatalf("code3 mcbr i=%d j=%d sz=%d: size=%d want %d",
							i, j, sz, sizes[0], (sz-2)/j)
					}
				}
				// Non-multiple payload sizes must be rejected.
				if sz+1 < maxSz {
					if _, _, _, _, err := parsePacketForTest(packet[:sz+1]); !errors.Is(err, ErrInvalidPacket) {
						t.Fatalf("code3 mcbr i=%d j=%d sz=%d+1: err=%v", i, j, sz, err)
					}
				}
			}
		}
		// Super-jumbo packet: every frame at the 1275-byte limit.
		packet[1] = byte(5760 / frameSamp)
		_, sizes, _, count, err := parsePacketForTest(packet[:1275*int(packet[1])+2])
		if err != nil || count != int(packet[1]) {
			t.Fatalf("code3 jumbo i=%d: count=%d err=%v", i, count, err)
		}
		for f := 0; f < count; f++ {
			if sizes[f] != 1275 {
				t.Fatalf("code3 jumbo i=%d: size[%d]=%d want 1275", i, f, sizes[f])
			}
		}
	}
}

// TestPacketParseCode3MVBR covers code 3 with 1..48 VBR frames.
func TestPacketParseCode3MVBR(t *testing.T) {
	packet := make([]byte, 1276*50)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 3
		// VBR, m=1: all payload sizes 0..1275.
		packet[1] = 128 + 1
		frameSamp := packetGetSamplesPerFrame(packet, 48000)
		for jj := 0; jj < 1276; jj++ {
			toc, sizes, _, count, err := parsePacketForTest(packet[:2+jj])
			if err != nil || count != 1 || sizes[0] != jj {
				t.Fatalf("code3 vbr1 i=%d jj=%d: count=%d sizes=%v err=%v", i, jj, count, sizes, err)
			}
			if int(toc>>2) != i {
				t.Fatalf("code3 vbr1 i=%d jj=%d: toc=%#x", i, jj, toc)
			}
		}
		if _, _, _, _, err := parsePacketForTest(packet[:2+1276]); !errors.Is(err, ErrInvalidPacket) {
			t.Fatalf("code3 vbr1 i=%d oversized: err=%v", i, err)
		}
		for j := 2; j < 49; j++ {
			packet[1] = byte(128 + j)
			// Length code overflow.
			if _, _, _, _, err := parsePacketForTest(packet[:2+j-2]); !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code3 vbr i=%d j=%d overflow: err=%v", i, j, err)
			}
			packet[2] = 252
			packet[3] = 0
			for jj := 4; jj < 2+j; jj++ {
				packet[jj] = 0
			}
			if _, _, _, _, err := parsePacketForTest(packet[:2+j]); !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code3 vbr i=%d j=%d 252-header: err=%v", i, j, err)
			}
			// One byte too short.
			for jj := 2; jj < 2+j; jj++ {
				packet[jj] = 0
			}
			if _, _, _, _, err := parsePacketForTest(packet[:2+j-2]); !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code3 vbr i=%d j=%d short: err=%v", i, j, err)
			}
			// One byte too short thanks to length coding.
			packet[2] = 252
			packet[3] = 0
			for jj := 4; jj < 2+j; jj++ {
				packet[jj] = 0
			}
			if _, _, _, _, err := parsePacketForTest(packet[:2+j+252-1]); !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code3 vbr i=%d j=%d 252-short: err=%v", i, j, err)
			}
			// Most expensive way of coding zeros.
			for jj := 2; jj < 2+j; jj++ {
				packet[jj] = 0
			}
			toc, sizes, _, count, err := parsePacketForTest(packet[:2+j-1])
			if frameSamp*j <= 5760 {
				if err != nil || count != j {
					t.Fatalf("code3 vbr i=%d j=%d zeros: count=%d err=%v", i, j, count, err)
				}
				for f := 0; f < j; f++ {
					if sizes[f] != 0 {
						t.Fatalf("code3 vbr i=%d j=%d zeros: sizes=%v", i, j, sizes)
					}
				}
				if int(toc>>2) != i {
					t.Fatalf("code3 vbr i=%d j=%d zeros: toc=%#x", i, j, toc)
				}
			} else if !errors.Is(err, ErrInvalidPacket) {
				t.Fatalf("code3 vbr i=%d j=%d zeros: err=%v", i, j, err)
			}
			// Quasi-CBR use of mode 3.
			tsz := [8]int{50, 201, 403, 700, 1472, 5110, 20400, 61298}
			for sz := 0; sz < 8; sz++ {
				as := (tsz[sz] + i - j - 2) / j
				pos := 0
				for jj := 0; jj < j-1; jj++ {
					if as < 252 {
						packet[2+pos] = byte(as)
						pos++
					} else {
						packet[2+pos] = byte(252 + (as & 3))
						packet[3+pos] = byte((as - 252) >> 2)
						pos += 2
					}
				}
				toc, sizes, _, count, err := parsePacketForTest(packet[:tsz[sz]+i])
				if frameSamp*j <= 5760 && as < 1276 && (tsz[sz]+i-2-pos-as*(j-1)) < 1276 {
					if err != nil || count != j {
						t.Fatalf("code3 vbr i=%d j=%d quasi sz=%d: count=%d err=%v", i, j, sz, count, err)
					}
					for jj := 0; jj < j-1; jj++ {
						if sizes[jj] != as {
							t.Fatalf("code3 vbr i=%d j=%d quasi sz=%d: sizes=%v as=%d", i, j, sz, sizes, as)
						}
					}
					if sizes[j-1] != tsz[sz]+i-2-pos-as*(j-1) {
						t.Fatalf("code3 vbr i=%d j=%d quasi sz=%d: last=%d want %d",
							i, j, sz, sizes[j-1], tsz[sz]+i-2-pos-as*(j-1))
					}
					if int(toc>>2) != i {
						t.Fatalf("code3 vbr i=%d j=%d quasi sz=%d: toc=%#x", i, j, sz, toc)
					}
				} else if !errors.Is(err, ErrInvalidPacket) {
					t.Fatalf("code3 vbr i=%d j=%d quasi sz=%d: err=%v", i, j, sz, err)
				}
			}
		}
	}
}

// TestPacketParseCode3Padding covers code 3 with the padding flag, including
// the padding-length overflow and "more padding than room" cases.
func TestPacketParseCode3Padding(t *testing.T) {
	// The C test parses with len up to 2+65024+1275+63+pos; keep the buffer
	// at least that large.
	packet := make([]byte, 70000)
	for i := 0; i < 64; i++ {
		packet[0] = byte(i<<2) | 3
		packet[1] = 128 + 1 + 64
		// Overflow the length coding: 125 marker bytes of 0xff.
		for jj := 2; jj < 127; jj++ {
			packet[jj] = 255
		}
		if _, _, _, _, err := parsePacketForTest(packet[:127]); !errors.Is(err, ErrInvalidPacket) {
			t.Fatalf("code3 pad i=%d overflow: err=%v", i, err)
		}
		tsz := [4]int{0, 72, 512, 1275}
		for sz := 0; sz < 4; sz++ {
			for jj := sz; jj < 65025; jj += 11 {
				pos := jj / 254
				for p := 0; p < pos; p++ {
					packet[2+p] = 255
				}
				packet[2+pos] = byte(jj % 254)
				pos++
				if sz == 0 && i == 63 {
					// Code more padding than there is room in the packet.
					if _, _, _, _, err := parsePacketForTest(packet[:2+jj+pos-1]); !errors.Is(err, ErrInvalidPacket) {
						t.Fatalf("code3 pad i=%d jj=%d more-pad: err=%v", i, jj, err)
					}
				}
				toc, sizes, _, count, err := parsePacketForTest(packet[:2+jj+tsz[sz]+i+pos])
				if tsz[sz]+i < 1276 {
					if err != nil || count != 1 || sizes[0] != tsz[sz]+i {
						t.Fatalf("code3 pad i=%d sz=%d jj=%d: count=%d sizes=%v err=%v",
							i, sz, jj, count, sizes, err)
					}
					if int(toc>>2) != i {
						t.Fatalf("code3 pad i=%d sz=%d jj=%d: toc=%#x", i, sz, jj, toc)
					}
				} else if !errors.Is(err, ErrInvalidPacket) {
					t.Fatalf("code3 pad i=%d sz=%d jj=%d: err=%v", i, sz, jj, err)
				}
			}
		}
	}
}
