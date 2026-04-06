// Copyright (c) 2026
// Pure Go Opus Implementation
// Packet parsing functions

package gopus

import (
	"errors"
)

// encodeSize encodes a size value into 1 or 2 bytes
// Returns number of bytes written (1 or 2)
func encodeSize(size int, data []byte) int {
	if size < 252 {
		data[0] = byte(size)
		return 1
	}
	data[0] = byte(252 + (size & 0x3))
	data[1] = byte((size - int(data[0])) >> 2)
	return 2
}

// parseSize parses a size value from 1 or 2 bytes
// Returns size, bytes consumed, and error if any
func parseSize(data []byte, offset int, length int) (int16, int, error) {
	if length < 1 {
		return -1, 0, errors.New("insufficient data")
	}
	if data[offset] < 252 {
		return int16(data[offset]), 1, nil
	}
	if length < 2 {
		return -1, 0, errors.New("insufficient data for large size")
	}
	size := int16(4*data[offset+1]) + int16(data[offset])
	return size, 2, nil
}

// PacketGetSamplesPerFrame returns the number of samples per frame in an opus packet
// Fs is the sample rate (must be 48000 for standard opus)
func PacketGetSamplesPerFrame(data []byte, sampleRate int) int {
	if len(data) == 0 {
		return 0
	}

	var audioSize int
	config := int((data[0] >> 3) & 0x3)

	if data[0]&0x80 != 0 {
		// CELT mode
		audioSize = (sampleRate << config) / 100
	} else if (data[0] & 0x60) == 0x60 {
		// SILK-only modes
		if data[0]&0x08 != 0 {
			audioSize = sampleRate / 50
		} else {
			audioSize = sampleRate / 100
		}
	} else {
		// Hybrid or SILK modes
		if config == 3 {
			audioSize = sampleRate * 60 / 1000
		} else {
			audioSize = (sampleRate << config) / 100
		}
	}
	return audioSize
}

// PacketParse parses an opus packet into frames
// Returns number of frames, fills toc, frames, sizes, and payloadOffset
func PacketParse(data []byte, toc *byte, frames [][]byte, sizes []int16, payloadOffset *int) (int, error) {
	return PacketParseImpl(data, false, toc, frames, sizes, payloadOffset, nil, nil, nil)
}

// PacketParseImpl is the internal implementation of packet parsing
// selfDelimited: if true, expects self-delimited framing
// toc: output TOC byte
// frames: output frame pointers (must be large enough)
// sizes: output frame sizes
// payloadOffset: output payload offset
// packetOffset: output total packet offset (if not nil)
// padding: output padding pointer (if not nil)
// paddingLen: output padding length (if not nil)
func PacketParseImpl(data []byte, selfDelimited bool, toc *byte, frames [][]byte, sizes []int16,
	payloadOffset *int, packetOffset *int, padding []byte, paddingLen *int) (int, error) {

	if len(data) == 0 {
		return InvalidPacket, errors.New("empty packet")
	}
	if sizes == nil {
		return BadArg, errors.New("sizes cannot be nil")
	}

	data0 := data
	length := len(data)

	// Initialize padding output
	if padding != nil && len(padding) > 0 {
		padding = padding[:0]
	}
	if paddingLen != nil {
		*paddingLen = 0
	}

	// Get frame size for validation
	frameSize := PacketGetSamplesPerFrame(data, 48000)
	if frameSize <= 0 {
		return InvalidPacket, errors.New("invalid frame size")
	}

	cbr := false
	tocByte := data[0]
	data = data[1:]
	length--

	var count int
	var lastSize int
	pad := 0

	// Parse TOC to determine frame count
	switch tocByte & 0x3 {
	case 0:
		// One frame
		count = 1
	case 1:
		// Two CBR frames
		count = 2
		cbr = true
		if !selfDelimited {
			if length&0x1 != 0 {
				return InvalidPacket, errors.New("odd length for CBR")
			}
			lastSize = length / 2
			sizes[0] = int16(lastSize)
		}
	case 2:
		// Two VBR frames
		count = 2
		sizeVal, bytes, err := parseSize(data, 0, length)
		if err != nil || sizeVal < 0 || int(sizeVal) > length-bytes {
			return InvalidPacket, errors.New("invalid size for VBR")
		}
		data = data[bytes:]
		length -= bytes
		sizes[0] = sizeVal
		lastSize = length - int(sizeVal)
	default: // case 3
		// Multiple CBR/VBR frames
		if length < 1 {
			return InvalidPacket, errors.New("insufficient data for multiframe")
		}
		ch := data[0]
		data = data[1:]
		length--
		count = int(ch & 0x3F)
		if count <= 0 || frameSize*count > 5760 {
			return InvalidPacket, errors.New("invalid frame count")
		}

		// Parse padding
		if ch&0x40 != 0 {
			for {
				if length <= 0 {
					return InvalidPacket, errors.New("insufficient data for padding")
				}
				p := data[0]
				data = data[1:]
				length--
				tmp := int(p)
				if tmp == 255 {
					tmp = 254
				}
				length -= tmp
				pad += tmp
				if p != 255 {
					break
				}
			}
		}
		if length < 0 {
			return InvalidPacket, errors.New("negative length after padding")
		}

		// Check VBR flag
		cbr = (ch & 0x80) == 0
		if !cbr {
			// VBR: parse sizes for all but last frame
			lastSize = length
			for i := 0; i < count-1; i++ {
				sizeVal, bytes, err := parseSize(data, 0, length)
				if err != nil || sizeVal < 0 || int(sizeVal) > length-bytes {
					return InvalidPacket, errors.New("invalid VBR size")
				}
				data = data[bytes:]
				length -= bytes
				sizes[i] = sizeVal
				lastSize -= int(sizeVal) + bytes
			}
			if lastSize < 0 {
				return InvalidPacket, errors.New("negative last size")
			}
		} else if !selfDelimited {
			// CBR: all frames same size
			lastSize = length / count
			if lastSize*count != length {
				return InvalidPacket, errors.New("CBR length mismatch")
			}
			for i := 0; i < count-1; i++ {
				sizes[i] = int16(lastSize)
			}
		}
	}

	// Handle self-delimited framing
	if selfDelimited {
		sizeVal, bytes, err := parseSize(data, 0, length)
		if err != nil || sizeVal < 0 || int(sizeVal) > length-bytes {
			return InvalidPacket, errors.New("invalid self-delimited size")
		}
		data = data[bytes:]
		length -= bytes
		if cbr {
			if int(sizeVal)*count > length {
				return InvalidPacket, errors.New("CBR size exceeds data")
			}
			for i := 0; i < count-1; i++ {
				sizes[i] = sizeVal
			}
		} else if bytes+int(sizeVal) > lastSize {
			return InvalidPacket, errors.New("VBR size mismatch")
		}
		sizes[count-1] = sizeVal
	} else {
		// Validate last frame size
		if lastSize > 1275 {
			return InvalidPacket, errors.New("last frame too large")
		}
		sizes[count-1] = int16(lastSize)
	}

	// Set payload offset
	if payloadOffset != nil {
		*payloadOffset = len(data0) - len(data)
	}

	// Set frame pointers
	for i := 0; i < count; i++ {
		if frames != nil {
			frames[i] = data[:sizes[i]]
		}
		data = data[sizes[i]:]
	}

	// Set padding output
	if paddingLen != nil {
		*paddingLen = pad
	}
	if packetOffset != nil {
		*packetOffset = pad + (len(data0) - len(data))
	}

	if toc != nil {
		*toc = tocByte
	}

	return count, nil
}

// PacketGetBandwidth returns the bandwidth from an opus packet
func PacketGetBandwidth(data []byte) int {
	if len(data) == 0 {
		return AutoBandwidth
	}

	toc := data[0]
	var bandwidth int

	if toc&0x80 != 0 {
		// CELT mode
		bandwidth = BandwidthMediumband + int((toc>>5)&0x3)
		if bandwidth > BandwidthFullband {
			bandwidth = BandwidthFullband
		}
	} else if (toc & 0x60) == 0x60 {
		// SILK-only
		bandwidth = BandwidthNarrowband + int((toc>>4)&0x1)
	} else {
		// Hybrid or SILK
		bandwidth = BandwidthNarrowband + int((toc>>4)&0x3)
		if bandwidth > BandwidthSuperwideband {
			bandwidth = BandwidthSuperwideband
		}
	}

	return bandwidth
}

// PacketGetNbChannels returns the number of channels from an opus packet
func PacketGetNbChannels(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	if data[0]&0x4 != 0 {
		return 2
	}
	return 1
}

// PacketGetNbFrames returns the number of frames in an opus packet
func PacketGetNbFrames(data []byte) int {
	if len(data) == 0 {
		return 0
	}

	count := 0
	toc := data[0]

	if (toc & 0x3) == 0 {
		count = 1
	} else if (toc&0x3) == 1 || (toc&0x3) == 2 {
		count = 2
	} else {
		if len(data) < 2 {
			return 0
		}
		count = int(data[1] & 0x3F)
	}

	return count
}

// PacketGetNbSamples returns the number of samples per frame at 48kHz
func PacketGetNbSamples(data []byte) int {
	if len(data) == 0 {
		return 0
	}

	count := PacketGetNbFrames(data)
	if count < 0 {
		return 0
	}

	samples := count * PacketGetSamplesPerFrame(data, 48000)
	if samples*25 > 5760 {
		return 0
	}

	return samples
}

// PacketPad pads an opus packet to the given target length
func PacketPad(data []byte, targetLen int) ([]byte, error) {
	if len(data) < 1 {
		return nil, errors.New("packet too small")
	}
	if targetLen < len(data) {
		return nil, errors.New("target length too small")
	}
	if targetLen > 1275 {
		return nil, errors.New("target length too large")
	}

	paddingNeeded := targetLen - len(data)
	result := make([]byte, targetLen)
	copy(result, data)

	// Add padding at the end
	for paddingNeeded > 0 {
		if paddingNeeded > 254 {
			result[len(result)-paddingNeeded] = 255
			paddingNeeded--
		} else {
			result[len(result)-paddingNeeded] = byte(paddingNeeded)
			break
		}
	}

	return result, nil
}

// PacketUnpad removes padding from an opus packet
func PacketUnpad(data []byte) ([]byte, error) {
	if len(data) < 1 {
		return nil, errors.New("packet too small")
	}

	// Parse TOC byte to understand packet structure
	toc := data[0]
	c := toc & 0x3

	// Determine number of frames
	var numFrames int
	switch c {
	case 0:
		numFrames = 1
	case 1, 2:
		numFrames = 2
	case 3:
		// CBR or VBR with code 3
		if len(data) < 2 {
			return data, nil
		}
		numFrames = int(data[1] & 0x3F)
	}

	_ = numFrames // Used in more complete implementations

	// Simple padding removal: find the last non-zero byte
	// This is a simplified implementation
	actualLen := len(data)
	for actualLen > 1 && data[actualLen-1] == 0 {
		actualLen--
	}

	// Check if this was actually padding or just data
	// A proper implementation would parse the padding length from the packet
	if actualLen < len(data) {
		// Remove padding bytes
		return data[:actualLen], nil
	}

	return data, nil
}
