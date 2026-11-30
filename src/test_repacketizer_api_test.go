package opus

// Port of test_repacketizer_api() from tests/test_opus_api.c of the
// reference implementation. opus_repacketizer_get_size / init(stack) have no
// Go equivalent (the Go allocator manages the state) and are omitted.

import (
	"errors"
	"testing"
)

const repackMaxOut = 1276*48 + 48*2 + 2

func TestRepacketizerOverflowRejects(t *testing.T) {
	rp := NewRepacketizer()
	packet := make([]byte, repackMaxOut)

	if err := rp.Add(packet[:0]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat len0 = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 1
	if err := rp.Add(packet[:2]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code1 odd = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 2
	if err := rp.Add(packet[:1]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code2 len1 = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 3
	if err := rp.Add(packet[:1]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code3 len1 = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 2
	packet[1] = 255
	if err := rp.Add(packet[:2]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code2 size255 = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 2
	packet[1] = 250
	if err := rp.Add(packet[:251]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code2 size250 len251 = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 3
	packet[1] = 0
	if err := rp.Add(packet[:2]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code3 m=0 = %v, want ErrInvalidPacket", err)
	}
	packet[1] = 49
	if err := rp.Add(packet[:100]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat code3 m=49 = %v, want ErrInvalidPacket", err)
	}
	packet[0] = 0
	if err := rp.Add(packet[:3]); err != nil {
		t.Fatalf("cat valid packet = %v", err)
	}
	packet[0] = 1 << 2
	if err := rp.Add(packet[:3]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("cat TOC change = %v, want ErrInvalidPacket", err)
	}
}

// TestRepacketizerCBRLoop mirrors the code-0/1/3 CBR round-trip loop: packets
// are accumulated and re-emitted, exercising Add/Get/GetRange and the
// pad/unpad helpers.
func TestRepacketizerCBRLoop(t *testing.T) {
	packet := make([]byte, repackMaxOut)
	for j := 0; j < 32; j++ {
		rp := NewRepacketizer()
		packet[0] = byte(((j << 1) + (j & 1)) << 2)
		maxi := 960 / packetGetSamplesPerFrame(packet, 8000)
		for i := 1; i <= maxi; i++ {
			maxp := 960 / (i * packetGetSamplesPerFrame(packet, 8000))
			for k := 0; k <= 1275+75; k += 3 {
				if k%i != 0 {
					continue
				}
				for cnt := 0; cnt <= maxp+2; cnt++ {
					if cnt > 0 {
						packet[0] = byte(((j << 1) + (j & 1)) << 2)
						if i > 1 {
							if i == 2 {
								packet[0]++
							} else {
								packet[0] += 3
							}
						}
						if i > 2 {
							packet[1] = byte(i)
						} else {
							packet[1] = 0
						}
						catLen := k
						if i > 2 {
							catLen += 2
						} else {
							catLen++
						}
						err := rp.Add(packet[:catLen])
						if cnt <= maxp && k <= 1275*i {
							if err != nil {
								t.Fatalf("cat(j=%d i=%d k=%d cnt=%d) = %v, want OK", j, i, k, cnt, err)
							}
						} else if !errors.Is(err, ErrInvalidPacket) {
							t.Fatalf("cat(j=%d i=%d k=%d cnt=%d) = %v, want ErrInvalidPacket", j, i, k, cnt, err)
						}
					}
					rcnt := 0
					if k <= 1275*i {
						if cnt < maxp {
							rcnt = cnt
						} else {
							rcnt = maxp
						}
					}
					t.Logf("state j=%d i=%d k=%d cnt=%d maxp=%d NumFrames=%d rcnt=%d", j, i, k, cnt, maxp, rp.NumFrames(), rcnt)
					if rp.NumFrames() != rcnt*i {
						t.Fatalf("NumFrames(j=%d i=%d k=%d cnt=%d) = %d, want %d",
							j, i, k, cnt, rp.NumFrames(), rcnt*i)
					}
					// Pass the exact output length as the cap so the test
					// allocates in proportion to the output, not the C
					// test's fixed max_out buffer.
					wantLen := 0
					if rcnt > 0 {
						wantLen = k*rcnt + boolToInt2(rcnt*i > 2)
					}
					out, err := rp.GetRange(0, rcnt*i, wantLen)
					if rcnt > 0 {
						if err != nil || len(out) != wantLen {
							t.Fatalf("GetRange(j=%d i=%d k=%d cnt=%d) len=%d err=%v, want %d",
								j, i, k, cnt, len(out), err, wantLen)
						}
						total := rcnt * i
						switch {
						case total < 2:
							if out[0]&0x3 != 0 {
								t.Fatalf("code0 expected, got %#x", out[0])
							}
						case total == 2:
							if out[0]&0x3 != 1 {
								t.Fatalf("code1 expected, got %#x", out[0])
							}
						default:
							if out[0]&0x3 != 3 || int(out[1]) != total {
								t.Fatalf("code3 expected, got toc=%#x ch=%d total=%d", out[0], out[1], total)
							}
						}
						// out -> pad/unpad round trips.
						u, err := PacketUnpad(out)
						if err != nil || len(u) != len(out) {
							t.Fatalf("unpad len = %d, err=%v, want %d", len(u), err, len(out))
						}
						p1, err := PacketPad(out, len(out)+1)
						if err != nil || len(p1) != len(out)+1 {
							t.Fatalf("pad+1 = %d, %v", len(p1), err)
						}
						p2, err := PacketPad(p1, len(out)+256)
						if err != nil || len(p2) != len(out)+256 {
							t.Fatalf("pad+256 = %d, %v", len(p2), err)
						}
						u, err = PacketUnpad(p2)
						if err != nil || len(u) != len(out) {
							t.Fatalf("unpad back = %d, %v, want %d", len(u), err, len(out))
						}
						u, err = MultistreamPacketUnpad(out, 1)
						if err != nil || len(u) != len(out) {
							t.Fatalf("ms-unpad len = %d, %v", len(u), err)
						}
						m1, err := MultistreamPacketPad(out, len(out)+1, 1)
						if err != nil || len(m1) != len(out)+1 {
							t.Fatalf("ms-pad+1 = %d, %v", len(m1), err)
						}
						m2, err := MultistreamPacketPad(m1, len(out)+256, 1)
						if err != nil || len(m2) != len(out)+256 {
							t.Fatalf("ms-pad+256 = %d, %v", len(m2), err)
						}
						u, err = MultistreamPacketUnpad(m2, 1)
						if err != nil || len(u) != len(out) {
							t.Fatalf("ms-unpad back = %d, %v, want %d", len(u), err, len(out))
						}
						if _, err := rp.Get(len(out) - 1); !errors.Is(err, ErrBufferTooSmall) {
							t.Fatalf("Get(len-1) = %v, want ErrBufferTooSmall", err)
						}
						if len(out) > 1 {
							if _, err := rp.Get(1); !errors.Is(err, ErrBufferTooSmall) {
								t.Fatalf("Get(1) = %v, want ErrBufferTooSmall", err)
							}
						}
						if _, err := rp.Get(0); !errors.Is(err, ErrBufferTooSmall) {
							t.Fatalf("Get(0) = %v, want ErrBufferTooSmall", err)
						}
					}
				}
				// The reference test re-initializes the repacketizer
				// after every (j, i, k) count sweep.
				rp.Reset()
			}
		}
	}
}

func boolToInt2(b bool) int {
	if b {
		return 2
	}
	return 1
}

// TestRepacketizerCodeChanges mirrors the fixed "change in input count code"
// and "VBR in" cases.
func TestRepacketizerCodeChanges(t *testing.T) {
	packet := make([]byte, repackMaxOut)

	// Change in input count code, CBR out.
	rp := NewRepacketizer()
	packet[0] = 0
	if err := rp.Add(packet[:5]); err != nil {
		t.Fatalf("cat code0 len5 = %v", err)
	}
	packet[0]++
	if err := rp.Add(packet[:9]); err != nil {
		t.Fatalf("cat code1 len9 = %v", err)
	}
	out, err := rp.Get(repackMaxOut)
	if err != nil || len(out) != 4+8+2 {
		t.Fatalf("cbr-out len = %d, %v, want 14", len(out), err)
	}
	if out[0]&0x3 != 3 || out[1]&0x3F != 3 || out[1]>>7 != 0 {
		t.Fatalf("cbr-out framing wrong: %#x %#x", out[0], out[1])
	}
	if o, err := rp.GetRange(0, 1, repackMaxOut); err != nil || len(o) != 5 || o[0]&0x3 != 0 {
		t.Fatalf("GetRange(0,1) = %d, %v", len(o), err)
	}
	if o, err := rp.GetRange(1, 2, repackMaxOut); err != nil || len(o) != 5 || o[0]&0x3 != 0 {
		t.Fatalf("GetRange(1,2) = %d, %v", len(o), err)
	}

	// Change in input count code, VBR out.
	rp.Reset()
	packet[0] = 1
	if err := rp.Add(packet[:9]); err != nil {
		t.Fatalf("cat code1 len9 = %v", err)
	}
	packet[0] = 0
	if err := rp.Add(packet[:3]); err != nil {
		t.Fatalf("cat code0 len3 = %v", err)
	}
	out, err = rp.Get(repackMaxOut)
	if err != nil || len(out) != 2+8+2+2 {
		t.Fatalf("vbr-out len = %d, %v, want 14", len(out), err)
	}
	if out[0]&0x3 != 3 || out[1]&0x3F != 3 || out[1]>>7 != 1 {
		t.Fatalf("vbr-out framing wrong: %#x %#x", out[0], out[1])
	}

	// VBR in, VBR out.
	rp.Reset()
	packet[0] = 2
	packet[1] = 4
	if err := rp.Add(packet[:8]); err != nil {
		t.Fatalf("cat vbr len8 = %v", err)
	}
	if err := rp.Add(packet[:8]); err != nil {
		t.Fatalf("cat vbr len8 #2 = %v", err)
	}
	out, err = rp.Get(repackMaxOut)
	if err != nil || len(out) != 2+1+1+1+4+2+4+2 {
		t.Fatalf("vbr-vbr len = %d, %v, want 17", len(out), err)
	}
	if out[0]&0x3 != 3 || out[1]&0x3F != 4 || out[1]>>7 != 1 {
		t.Fatalf("vbr-vbr framing wrong: %#x %#x", out[0], out[1])
	}

	// VBR in, CBR out.
	rp.Reset()
	packet[0] = 2
	packet[1] = 4
	if err := rp.Add(packet[:10]); err != nil {
		t.Fatalf("cat vbr len10 = %v", err)
	}
	if err := rp.Add(packet[:10]); err != nil {
		t.Fatalf("cat vbr len10 #2 = %v", err)
	}
	out, err = rp.Get(repackMaxOut)
	if err != nil || len(out) != 2+4+4+4+4 {
		t.Fatalf("vbr-cbr len = %d, %v, want 18", len(out), err)
	}
	if out[0]&0x3 != 3 || out[1]&0x3F != 4 || out[1]>>7 != 0 {
		t.Fatalf("vbr-cbr framing wrong: %#x %#x", out[0], out[1])
	}
}

// TestRepacketizerPadErrors mirrors the fixed packet_pad/unpad error cases.
func TestRepacketizerPadErrors(t *testing.T) {
	po := make([]byte, repackMaxOut+256)
	po[0] = 'O'
	po[1] = 'p'

	if _, err := PacketPad(po[:4], 4); err != nil {
		t.Fatalf("pad same-len = %v", err)
	}
	if _, err := MultistreamPacketPad(po[:4], 4, 1); err != nil {
		t.Fatalf("ms-pad same-len = %v", err)
	}
	if _, err := PacketPad(po[:4], 5); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("pad(4,5) = %v, want ErrInvalidPacket", err)
	}
	if _, err := MultistreamPacketPad(po[:4], 5, 1); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("ms-pad(4,5) = %v, want ErrInvalidPacket", err)
	}
	if _, err := PacketPad(nil, 5); !errors.Is(err, ErrBadArg) {
		t.Fatalf("pad(0,5) = %v, want ErrBadArg", err)
	}
	if _, err := MultistreamPacketPad(nil, 5, 1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("ms-pad(0,5) = %v, want ErrBadArg", err)
	}
	if _, err := PacketUnpad(nil); !errors.Is(err, ErrBadArg) {
		t.Fatalf("unpad(0) = %v, want ErrBadArg", err)
	}
	if _, err := MultistreamPacketUnpad(nil, 1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("ms-unpad(0) = %v, want ErrBadArg", err)
	}
	if _, err := PacketUnpad(po[:4]); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("unpad(4) = %v, want ErrInvalidPacket", err)
	}
	if _, err := MultistreamPacketUnpad(po[:4], 1); !errors.Is(err, ErrInvalidPacket) {
		t.Fatalf("ms-unpad(4) = %v, want ErrInvalidPacket", err)
	}
	po[0] = 0
	po[1] = 0
	po[2] = 0
	if _, err := PacketPad(po[:5], 4); !errors.Is(err, ErrBadArg) {
		t.Fatalf("pad(5,4) = %v, want ErrBadArg", err)
	}
	if _, err := MultistreamPacketPad(po[:5], 4, 1); !errors.Is(err, ErrBadArg) {
		t.Fatalf("ms-pad(5,4) = %v, want ErrBadArg", err)
	}
}
