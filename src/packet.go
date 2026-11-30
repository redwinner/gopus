package opus

// Packet analysis and manipulation, ported from src/opus.c and
// src/opus_decoder.c of the C reference implementation.

// Packet format modes (src/opus_private.h MODE_*).
const (
	modeSilkOnly = 1000
	modeHybrid   = 1001
	modeCeltOnly = 1002
)

// maxPacketFrames is the maximum number of frames in a single Opus packet.
const maxPacketFrames = 48

// PacketGetBandwidth returns the audio bandwidth of a packet, derived from
// its TOC byte.
func PacketGetBandwidth(packet []byte) (Bandwidth, error) {
	if len(packet) < 1 {
		return 0, ErrInvalidPacket
	}
	var bandwidth Bandwidth
	if packet[0]&0x80 != 0 {
		bandwidth = BandwidthMediumband + Bandwidth((packet[0]>>5)&0x3)
		if bandwidth == BandwidthMediumband {
			bandwidth = BandwidthNarrowband
		}
	} else if packet[0]&0x60 == 0x60 {
		if packet[0]&0x10 != 0 {
			bandwidth = BandwidthFullband
		} else {
			bandwidth = BandwidthSuperWideband
		}
	} else {
		bandwidth = BandwidthNarrowband + Bandwidth((packet[0]>>5)&0x3)
	}
	return bandwidth, nil
}

// PacketGetSamplesPerFrame returns the number of samples per frame contained
// in a packet, based on its TOC byte and the sampling rate Fs.
func PacketGetSamplesPerFrame(packet []byte, Fs int) (int, error) {
	if len(packet) < 1 {
		return 0, ErrInvalidPacket
	}
	return packetGetSamplesPerFrame(packet, Fs), nil
}

// packetGetSamplesPerFrame is the un-checked core of PacketGetSamplesPerFrame.
func packetGetSamplesPerFrame(data []byte, Fs int) int {
	var audiosize int
	if data[0]&0x80 != 0 {
		audiosize = int((data[0] >> 3) & 0x3)
		audiosize = (Fs << audiosize) / 400
	} else if data[0]&0x60 == 0x60 {
		if data[0]&0x08 != 0 {
			audiosize = Fs / 50
		} else {
			audiosize = Fs / 100
		}
	} else {
		audiosize = int((data[0] >> 3) & 0x3)
		if audiosize == 3 {
			audiosize = Fs * 60 / 1000
		} else {
			audiosize = (Fs << audiosize) / 100
		}
	}
	return audiosize
}

// PacketGetNbChannels returns the number of channels (1 or 2) encoded in a
// packet, based on its TOC byte.
func PacketGetNbChannels(packet []byte) (int, error) {
	if len(packet) < 1 {
		return 0, ErrInvalidPacket
	}
	if packet[0]&0x4 != 0 {
		return 2, nil
	}
	return 1, nil
}

// PacketGetNbFrames returns the number of frames contained in a packet.
func PacketGetNbFrames(packet []byte) (int, error) {
	if len(packet) < 1 {
		return 0, ErrBadArg
	}
	count := int(packet[0] & 0x3)
	switch count {
	case 0:
		return 1, nil
	case 1, 2:
		return 2, nil
	default:
		if len(packet) < 2 {
			return 0, ErrInvalidPacket
		}
		return int(packet[1] & 0x3F), nil
	}
}

// PacketGetNbSamples returns the total number of samples (per channel)
// contained in a packet, computed at the sampling rate Fs.
func PacketGetNbSamples(packet []byte, Fs int) (int, error) {
	count, err := PacketGetNbFrames(packet)
	if err != nil {
		return 0, err
	}
	spf, err := PacketGetSamplesPerFrame(packet, Fs)
	if err != nil {
		return 0, err
	}
	samples := count * spf
	// Can't have more than 120 ms.
	if samples*25 > Fs*3 {
		return 0, ErrInvalidPacket
	}
	return samples, nil
}

// packetGetMode returns the coding mode of a packet (SILK/hybrid/CELT).
func packetGetMode(data []byte) int {
	if data[0]&0x80 != 0 {
		return modeCeltOnly
	} else if data[0]&0x60 == 0x60 {
		return modeHybrid
	}
	return modeSilkOnly
}

// PacketHasLBRR reports whether the first frame of the packet contains an
// LBRR (lost-frame robustness) indicator.
func PacketHasLBRR(packet []byte) (bool, error) {
	if len(packet) < 1 {
		return false, ErrInvalidPacket
	}
	if packetGetMode(packet) == modeCeltOnly {
		return false, nil
	}
	packetFrameSize := packetGetSamplesPerFrame(packet, 48000)
	nbFrames := 1
	if packetFrameSize > 960 {
		nbFrames = packetFrameSize / 960
	}
	streamChannels := 1
	if packet[0]&0x4 != 0 {
		streamChannels = 2
	}
	_, frames, _, _, _, _, err := packetParse(packet, false)
	if err != nil {
		return false, err
	}
	if len(frames) == 0 || len(frames[0]) == 0 {
		return false, nil
	}
	lbrr := (frames[0][0] >> uint(7-nbFrames)) & 0x1
	if streamChannels == 2 {
		lbrr = lbrr | ((frames[0][0] >> uint(6-2*nbFrames)) & 0x1)
	}
	return lbrr != 0, nil
}

// parseSize decodes a frame-size header at the head of data (remaining rem
// bytes) and returns the size and the number of header bytes consumed.
// A negative bytes value indicates a malformed header.
func parseSize(data []byte, rem int) (size int, bytes int) {
	if rem < 1 {
		return -1, -1
	}
	if data[0] < 252 {
		return int(data[0]), 1
	}
	if rem < 2 {
		return -1, -1
	}
	return 4*int(data[1]) + int(data[0]), 2
}

// packetParse mirrors opus_packet_parse_impl. It parses the frames of an
// Opus packet. data is the full packet; selfDelimited selects multistream
// self-delimited framing. On success it returns the TOC byte, the frame
// payloads (slices into data), the trailing padding bytes, the payload
// offset (start of the first frame) and the total packet offset (frames plus
// padding).
func packetParse(data []byte, selfDelimited bool) (toc byte, frames [][]byte, padding []byte, payloadOffset int, packetOffset int, count int, err error) {
	if len(data) == 0 {
		return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
	}
	orig := data
	framesize := packetGetSamplesPerFrame(data, 48000)

	cbr := false
	toc = data[0]
	data = data[1:]
	rem := len(data) // remaining bytes, excluding trailing padding
	var pad int      // total trailing padding bytes

	lastSize := rem
	sizes := make([]int, 0, maxPacketFrames)
	count = 1
	switch toc & 0x3 {
	case 0:
		// One frame.
		count = 1
	case 1:
		// Two CBR frames.
		count = 2
		cbr = true
		if !selfDelimited {
			if rem&0x1 != 0 {
				return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
			}
			lastSize = rem / 2
			sizes = append(sizes, lastSize)
		}
	case 2:
		// Two VBR frames.
		count = 2
		size, bytes := parseSize(data, rem)
		if bytes < 0 {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		data = data[bytes:]
		rem -= bytes
		if size < 0 || size > rem {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		sizes = append(sizes, size)
		lastSize = rem - size
	default:
		// Multiple CBR/VBR frames (from 0 to 120 ms).
		if rem < 1 {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		ch := data[0]
		data = data[1:]
		rem--
		count = int(ch & 0x3F)
		if count <= 0 || framesize*count > 5760 {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		var p byte
		// Padding flag is bit 6; padding bytes trail the frames.
		if ch&0x40 != 0 {
			for {
				if rem <= 0 {
					return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
				}
				p = data[0]
				data = data[1:]
				rem--
				tmp := 254
				if p != 255 {
					tmp = int(p)
				}
				rem -= tmp
				pad += tmp
				if p != 255 {
					break
				}
			}
		}
		if rem < 0 {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		// VBR flag is bit 7.
		cbr = ch&0x80 == 0
		if !cbr {
			// VBR case.
			lastSize = rem
			for i := 0; i < count-1; i++ {
				size, bytes := parseSize(data, rem)
				if bytes < 0 {
					return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
				}
				data = data[bytes:]
				rem -= bytes
				if size < 0 || size > rem {
					return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
				}
				sizes = append(sizes, size)
				lastSize -= bytes + size
			}
			if lastSize < 0 {
				return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
			}
		} else if !selfDelimited {
			// CBR case.
			lastSize = rem / count
			if lastSize*count != rem {
				return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
			}
			for i := 0; i < count-1; i++ {
				sizes = append(sizes, lastSize)
			}
		}
	}

	// Self-delimited framing has an extra size for the last frame.
	if selfDelimited {
		size, bytes := parseSize(data, rem)
		if bytes < 0 {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		data = data[bytes:]
		rem -= bytes
		if size < 0 || size > rem {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		if cbr {
			// For CBR packets, apply the size to all the frames.
			if size*count > rem {
				return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
			}
			sizes = sizes[:0]
			for i := 0; i < count; i++ {
				sizes = append(sizes, size)
			}
		} else {
			sizes = append(sizes, size)
			if bytes+size > lastSize {
				return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
			}
		}
	} else {
		// The size of the last frame is not explicitly encoded; reject
		// sizes larger than 1275.
		if lastSize > 1275 {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		sizes = append(sizes, lastSize)
	}

	payloadOffset = len(orig) - len(data) // offset of the first frame

	for i := 0; i < count; i++ {
		if sizes[i] > len(data) {
			return 0, nil, nil, 0, 0, 0, ErrInvalidPacket
		}
		frames = append(frames, data[:sizes[i]])
		data = data[sizes[i]:]
	}

	// The remaining bytes are the trailing padding.
	padding = data
	packetOffset = len(orig) - len(data) + pad
	return toc, frames, padding, payloadOffset, packetOffset, count, nil
}

// PacketPad pads a packet to newLen bytes by appending zero padding. It
// returns ErrBadArg if newLen is smaller than the current packet length.
func PacketPad(packet []byte, newLen int) ([]byte, error) {
	if len(packet) < 1 {
		return nil, ErrBadArg
	}
	if len(packet) == newLen {
		return packet, nil
	} else if len(packet) > newLen {
		return nil, ErrBadArg
	}
	rp := NewRepacketizer()
	if err := rp.Add(packet); err != nil {
		return nil, err
	}
	return rp.outRange(0, rp.NumFrames(), newLen, false, true)
}

// PacketUnpad removes any trailing padding from a packet, returning the
// compact packet.
func PacketUnpad(packet []byte) ([]byte, error) {
	if len(packet) < 1 {
		return nil, ErrBadArg
	}
	rp := NewRepacketizer()
	if err := rp.Add(packet); err != nil {
		return nil, err
	}
	return rp.outRange(0, rp.NumFrames(), len(packet), false, false)
}

// MultistreamPacketPad pads the last stream of a multistream packet to the
// new total length newLen.
func MultistreamPacketPad(packet []byte, newLen, nbStreams int) ([]byte, error) {
	if len(packet) < 1 {
		return nil, ErrBadArg
	}
	if len(packet) == newLen {
		return packet, nil
	} else if len(packet) > newLen {
		return nil, ErrBadArg
	}
	amount := newLen - len(packet)
	// Seek to the last stream.
	data := packet
	for s := 0; s < nbStreams-1; s++ {
		if len(data) <= 0 {
			return nil, ErrInvalidPacket
		}
		_, _, _, _, packetOffset, _, err := packetParse(data, true)
		if err != nil {
			return nil, err
		}
		data = data[packetOffset:]
	}
	padded, err := PacketPad(data, len(data)+amount)
	if err != nil {
		return nil, err
	}
	prefixLen := len(packet) - len(data)
	out := make([]byte, prefixLen+len(padded))
	copy(out, packet[:prefixLen])
	copy(out[prefixLen:], padded)
	return out, nil
}

// MultistreamPacketUnpad removes padding from every stream of a multistream
// packet, returning the compact self-delimited packet.
func MultistreamPacketUnpad(packet []byte, nbStreams int) ([]byte, error) {
	if len(packet) < 1 {
		return nil, ErrBadArg
	}
	data := packet
	var out []byte
	for s := 0; s < nbStreams; s++ {
		if len(data) <= 0 {
			return nil, ErrInvalidPacket
		}
		selfDelimited := s != nbStreams-1
		_, _, _, _, packetOffset, _, err := packetParse(data, selfDelimited)
		if err != nil {
			return nil, err
		}
		rp := NewRepacketizer()
		if err := rp.addImpl(data[:packetOffset], selfDelimited); err != nil {
			return nil, err
		}
		unpadded, err := rp.outRange(0, rp.NumFrames(), len(data), selfDelimited, false)
		if err != nil {
			return nil, err
		}
		out = append(out, unpadded...)
		data = data[packetOffset:]
	}
	return out, nil
}
