package opus

// Repacketizer merges multiple Opus packets into one, or splits a packet,
// ported from src/repacketizer.c of the C reference implementation.
//
// A Repacketizer accumulates frames (from one or more packets) and can then
// emit them re-framed into a single packet. Frames stored inside a
// Repacketizer alias the input packet backing arrays, so input packets must
// not be modified after being added.
type Repacketizer struct {
	toc          byte
	framesize    int
	frames       [][]byte // frame payloads
	lens         []int    // frame sizes in bytes
	paddings     [][]byte // trailing padding of each added packet
	paddingLens  []int
	paddingCount []int // number of frames in the packet each padding belongs to
}

// NewRepacketizer creates an empty Repacketizer.
func NewRepacketizer() *Repacketizer {
	return &Repacketizer{}
}

// Reset clears the Repacketizer state.
func (r *Repacketizer) Reset() error {
	r.frames = r.frames[:0]
	r.lens = r.lens[:0]
	r.paddings = r.paddings[:0]
	r.paddingLens = r.paddingLens[:0]
	r.paddingCount = r.paddingCount[:0]
	return nil
}

// NumFrames returns the number of frames currently stored.
func (r *Repacketizer) NumFrames() int {
	return len(r.frames)
}

// Add appends the frames of a packet to the Repacketizer. The packet's TOC
// must match the first packet added. The combined duration must not exceed
// 120 ms.
func (r *Repacketizer) Add(packet []byte) error {
	return r.addImpl(packet, false)
}

// addImpl mirrors opus_repacketizer_cat_impl.
func (r *Repacketizer) addImpl(packet []byte, selfDelimited bool) error {
	if len(packet) < 1 {
		return ErrInvalidPacket
	}
	if len(r.frames) == 0 {
		r.toc = packet[0]
		r.framesize = packetGetSamplesPerFrame(packet, 8000)
	} else if r.toc&0xFC != packet[0]&0xFC {
		return ErrInvalidPacket
	}
	currNbFrames, err := PacketGetNbFrames(packet)
	if err != nil {
		return err
	}
	if currNbFrames < 1 {
		return ErrInvalidPacket
	}
	// Check the 120 ms maximum packet size (framesize is in samples at 8 kHz).
	if (currNbFrames+len(r.frames))*r.framesize > 960 {
		return ErrInvalidPacket
	}

	_, frames, padding, _, _, count, err := packetParse(packet, selfDelimited)
	if err != nil {
		return err
	}
	if count < 1 {
		return ErrInvalidPacket
	}
	for i := 0; i < count; i++ {
		r.frames = append(r.frames, frames[i])
		r.lens = append(r.lens, len(frames[i]))
		// The padding only belongs to the first frame of each added packet.
		if i == 0 {
			r.paddings = append(r.paddings, padding)
			r.paddingLens = append(r.paddingLens, len(padding))
		} else {
			r.paddings = append(r.paddings, nil)
			r.paddingLens = append(r.paddingLens, 0)
		}
		r.paddingCount = append(r.paddingCount, count)
	}
	return nil
}

// GetRange emits frames [begin, end) as a single packet, with at most
// maxBytes of output. The emitted packet has no padding.
func (r *Repacketizer) GetRange(begin, end, maxBytes int) ([]byte, error) {
	return r.outRange(begin, end, maxBytes, false, false)
}

// Get emits all stored frames as a single packet, with at most maxBytes of
// output.
func (r *Repacketizer) Get(maxBytes int) ([]byte, error) {
	return r.outRange(0, r.NumFrames(), maxBytes, false, false)
}

// encodeSize returns the 1- or 2-byte size header for a frame of size bytes.
func encodeSize(size int) []byte {
	if size < 252 {
		return []byte{byte(size)}
	}
	return []byte{byte(252 + (size & 0x3)), byte((size - (252 + (size & 0x3))) >> 2)}
}

// outRange mirrors opus_repacketizer_out_range_impl without extension
// support: input padding is dropped unless pad is set, in which case the
// output is padded with zeros to maxBytes.
func (r *Repacketizer) outRange(begin, end, maxBytes int, selfDelimited bool, pad bool) ([]byte, error) {
	if begin < 0 || begin >= end || end > r.NumFrames() {
		return nil, ErrBadArg
	}
	count := end - begin
	lens := r.lens[begin:end]
	frames := r.frames[begin:end]

	var onesBegin, onesEnd int

	// Estimate the total size, mirroring the C size computations.
	totSize := 0
	if selfDelimited {
		totSize = 1
		if lens[count-1] >= 252 {
			totSize++
		}
	}
	code := 0
	switch {
	case count == 1:
		code = 0
		totSize += lens[0] + 1
	case count == 2 && lens[1] == lens[0]:
		code = 1
		totSize += 2*lens[0] + 1
	case count == 2:
		code = 2
		totSize += lens[0] + lens[1] + 2
		if lens[0] >= 252 {
			totSize++
		}
	}
	if count > 2 || (pad && totSize < maxBytes) {
		code = 3
	}
	if totSize > maxBytes {
		return nil, ErrBufferTooSmall
	}

	out := make([]byte, maxBytes)
	o := 0
	var padAmount int

	switch code {
	case 0:
		out[o] = r.toc & 0xFC
		o++
	case 1:
		out[o] = r.toc&0xFC | 0x1
		o++
	case 2:
		out[o] = r.toc&0xFC | 0x2
		o++
		o += copy(out[o:], encodeSize(lens[0]))
	case 3:
		// Restart the size computation for the code-3 case.
		if selfDelimited {
			totSize = 1
			if lens[count-1] >= 252 {
				totSize++
			}
		} else {
			totSize = 0
		}
		vbr := false
		for i := 1; i < count; i++ {
			if lens[i] != lens[0] {
				vbr = true
				break
			}
		}
		if vbr {
			totSize += 2
			for i := 0; i < count-1; i++ {
				totSize += 1
				if lens[i] >= 252 {
					totSize++
				}
				totSize += lens[i]
			}
			totSize += lens[count-1]
		} else {
			totSize += count*lens[0] + 2
		}
		if totSize > maxBytes {
			return nil, ErrBufferTooSmall
		}
		out[o] = r.toc&0xFC | 0x3
		o++
		if vbr {
			out[o] = byte(count) | 0x80
		} else {
			out[o] = byte(count)
		}
		o++
		if pad {
			padAmount = maxBytes - totSize
		}
		if padAmount != 0 {
			out[1] |= 0x40
			nb255s := (padAmount - 1) / 255
			if totSize+nb255s+1 > maxBytes {
				return nil, ErrBufferTooSmall
			}
			onesBegin = totSize + nb255s + 1
			onesEnd = totSize + padAmount
			for i := 0; i < nb255s; i++ {
				out[o] = 255
				o++
			}
			out[o] = byte(padAmount - 255*nb255s - 1)
			o++
			totSize += padAmount
		}
		if vbr {
			for i := 0; i < count-1; i++ {
				o += copy(out[o:], encodeSize(lens[i]))
			}
		}
	}

	if selfDelimited {
		o += copy(out[o:], encodeSize(lens[count-1]))
	}
	for i := 0; i < count; i++ {
		o += copy(out[o:], frames[i])
	}
	for i := onesBegin; i < onesEnd; i++ {
		out[i] = 0x01
	}
	if pad {
		// Fill the trailing padding with zeros (overwrites the 0x01 fill in
		// the no-extension case, matching the C output byte-for-byte).
		for ; o < maxBytes; o++ {
			out[o] = 0
		}
	}
	return out[:totSize], nil
}
