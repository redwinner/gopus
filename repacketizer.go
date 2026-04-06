// Copyright (c) 2026
// Pure Go Opus Implementation
// Repacketizer for combining/splitting opus packets

package gopus

import (
	"errors"
)

// Repacketizer combines multiple opus packets into one
// or splits a combined packet into multiple packets
type Repacketizer struct {
	// Buffer for accumulating frames
	Frames [][]byte
	
	// TOC byte (must be same for all frames)
	TOC byte
	
	// Counters
	FrameCount int
	MaxFrames  int
}

// NewRepacketizer creates a new repacketizer
func NewRepacketizer() *Repacketizer {
	return &Repacketizer{
		Frames:     make([][]byte, 0, 48),
		MaxFrames:  48,
		FrameCount: 0,
	}
}

// AddFrame adds a frame to the repacketizer
// Returns error if frame cannot be added (TOC mismatch, too many frames)
func (r *Repacketizer) AddFrame(data []byte) error {
	if len(data) == 0 {
		return errors.New("empty frame")
	}
	
	if r.FrameCount >= r.MaxFrames {
		return errors.New("too many frames")
	}
	
	// Parse TOC from this frame
	toc := data[0]
	
	if r.FrameCount == 0 {
		// First frame - store TOC
		r.TOC = toc
	} else {
		// Check TOC compatibility
		if (toc & 0xF8) != (r.TOC & 0xF8) {
			return errors.New("TOC mismatch")
		}
	}
	
	// Store frame (without TOC, will be re-added later)
	frame := make([]byte, len(data))
	copy(frame, data)
	r.Frames = append(r.Frames, frame)
	r.FrameCount++
	
	return nil
}

// GetPacket combines all added frames into a single packet
func (r *Repacketizer) GetPacket() ([]byte, error) {
	if r.FrameCount == 0 {
		return nil, errors.New("no frames")
	}
	
	if r.FrameCount == 1 {
		// Single frame - return as-is
		return r.Frames[0], nil
	}
	
	// Multi-frame packet
	// Calculate total size
	totalSize := 1 // TOC byte
	if r.FrameCount == 2 {
		// Two frames - use CBR or VBR mode
		if r.isCBR() {
			// CBR mode
			totalSize += len(r.Frames[0]) + len(r.Frames[1]) - 2 // -2 for TOC bytes
		} else {
			// VBR mode with size byte
			totalSize += 1 + len(r.Frames[0]) - 1 + len(r.Frames[1]) - 1
		}
	} else {
		// Multiple frames - use mode 3
		totalSize += 1 // Frame count byte
		// Size bytes for all but last frame
		for i := 0; i < r.FrameCount-1; i++ {
			totalSize += getSizeBytes(len(r.Frames[i]) - 1)
		}
		// Frame data (minus TOC)
		for _, frame := range r.Frames {
			totalSize += len(frame) - 1
		}
	}
	
	output := make([]byte, 0, totalSize)
	
	// Set TOC
	toc := r.TOC
	if r.FrameCount == 2 {
		// Mode 1 or 2
		toc = (toc & 0xFC) | 0x01 // Mode 1 (CBR) by default
		if !r.isCBR() {
			toc = (toc & 0xFC) | 0x02 // Mode 2 (VBR)
		}
	} else if r.FrameCount > 2 {
		// Mode 3
		toc = (toc & 0xFC) | 0x03
	}
	output = append(output, toc)
	
	if r.FrameCount == 2 {
		if r.isCBR() {
			// CBR - just append frames
			output = append(output, r.Frames[0][1:]...)
			output = append(output, r.Frames[1][1:]...)
		} else {
			// VBR - add size
			size1 := len(r.Frames[0]) - 1
			sizeBytes := encodeSizeCompact(size1)
			output = append(output, sizeBytes...)
			output = append(output, r.Frames[0][1:]...)
			output = append(output, r.Frames[1][1:]...)
		}
	} else {
		// Mode 3
		// Frame count byte
		countByte := byte(r.FrameCount) & 0x3F
		output = append(output, countByte)
		
		// Encode sizes
		for i := 0; i < r.FrameCount-1; i++ {
			size := len(r.Frames[i]) - 1
			sizeBytes := encodeSizeCompact(size)
			output = append(output, sizeBytes...)
		}
		
		// Frame data
		for _, frame := range r.Frames {
			output = append(output, frame[1:]...)
		}
	}
	
	return output, nil
}

// isCBR checks if all frames have same size
func (r *Repacketizer) isCBR() bool {
	if r.FrameCount < 2 {
		return true
	}
	firstSize := len(r.Frames[0])
	for i := 1; i < r.FrameCount; i++ {
		if len(r.Frames[i]) != firstSize {
			return false
		}
	}
	return true
}

// Reset clears the repacketizer
func (r *Repacketizer) Reset() {
	r.Frames = r.Frames[:0]
	r.FrameCount = 0
	r.TOC = 0
}

// SplitPacket splits a multi-frame packet into individual frames
func SplitPacket(packet []byte) ([][]byte, error) {
	if len(packet) == 0 {
		return nil, errors.New("empty packet")
	}
	
	toc := packet[0]
	mode := toc & 0x03
	
	switch mode {
	case 0:
		// Single frame
		return [][]byte{packet}, nil
		
	case 1:
		// Two CBR frames
		if len(packet) < 3 {
			return nil, errors.New("packet too short for 2 CBR frames")
		}
		frameSize := (len(packet) - 1) / 2
		frames := make([][]byte, 2)
		for i := 0; i < 2; i++ {
			frame := make([]byte, frameSize+1)
			frame[0] = toc
			copy(frame[1:], packet[1+i*frameSize:1+(i+1)*frameSize])
			frames[i] = frame
		}
		return frames, nil
		
	case 2:
		// Two VBR frames
		if len(packet) < 3 {
			return nil, errors.New("packet too short for 2 VBR frames")
		}
		// Parse first frame size
		size1, sizeLen := parseSizeCompact(packet[1:])
		offset := 1 + sizeLen
		
		frame1 := make([]byte, size1+1)
		frame1[0] = toc
		copy(frame1[1:], packet[offset:offset+size1])
		
		frame2 := make([]byte, len(packet)-offset-size1+1)
		frame2[0] = toc
		copy(frame2[1:], packet[offset+size1:])
		
		return [][]byte{frame1, frame2}, nil
		
	case 3:
		// Multiple frames
		if len(packet) < 2 {
			return nil, errors.New("packet too short for multi-frame")
		}
		
		countByte := packet[1]
		frameCount := int(countByte & 0x3F)
		paddingFlag := (countByte & 0x40) != 0
		vbrFlag := (countByte & 0x80) != 0
		
		offset := 2
		
		// Skip padding if present
		if paddingFlag {
			for offset < len(packet) && packet[offset] == 0xFF {
				offset++
			}
			if offset < len(packet) {
				offset++
			}
		}
		
		// Parse frame sizes
		sizes := make([]int, frameCount)
		if vbrFlag {
			for i := 0; i < frameCount-1 && offset < len(packet); i++ {
				size, sizeLen := parseSizeCompact(packet[offset:])
				sizes[i] = size
				offset += sizeLen
			}
			// Last frame size is implicit
			sizes[frameCount-1] = len(packet) - offset
		} else {
			// CBR - all frames same size
			frameSize := (len(packet) - offset) / frameCount
			for i := range sizes {
				sizes[i] = frameSize
			}
		}
		
		// Extract frames
		frames := make([][]byte, frameCount)
		for i := 0; i < frameCount; i++ {
			frame := make([]byte, sizes[i]+1)
			frame[0] = toc
			copy(frame[1:], packet[offset:offset+sizes[i]])
			frames[i] = frame
			offset += sizes[i]
		}
		
		return frames, nil
	}
	
	return nil, errors.New("unknown mode")
}

// encodeSizeCompact encodes size for multi-frame packet (simplified)
func encodeSizeCompact(size int) []byte {
	if size < 252 {
		return []byte{byte(size)}
	}
	return []byte{252 + byte(size%4), byte((size - 252) / 4)}
}

// parseSizeCompact parses size from multi-frame packet
func parseSizeCompact(data []byte) (size int, bytesRead int) {
	if len(data) == 0 {
		return 0, 0
	}
	if data[0] < 252 {
		return int(data[0]), 1
	}
	if len(data) < 2 {
		return int(data[0]), 1
	}
	return int(data[0]) + 4*int(data[1]), 2
}

// getSizeBytes returns number of bytes needed to encode size
func getSizeBytes(size int) int {
	if size < 252 {
		return 1
	}
	return 2
}

// MultiStreamRepacketizer handles multistream repacketization
type MultiStreamRepacketizer struct {
	Streams []*Repacketizer
	NbStreams int
}

// NewMultiStreamRepacketizer creates multistream repacketizer
func NewMultiStreamRepacketizer(nbStreams int) *MultiStreamRepacketizer {
	streams := make([]*Repacketizer, nbStreams)
	for i := range streams {
		streams[i] = NewRepacketizer()
	}
	return &MultiStreamRepacketizer{
		Streams:   streams,
		NbStreams: nbStreams,
	}
}

// AddFrame adds frame to specific stream
func (msr *MultiStreamRepacketizer) AddFrame(streamIdx int, data []byte) error {
	if streamIdx < 0 || streamIdx >= msr.NbStreams {
		return errors.New("invalid stream index")
	}
	return msr.Streams[streamIdx].AddFrame(data)
}

// GetPackets gets packets from all streams
func (msr *MultiStreamRepacketizer) GetPackets() ([][]byte, error) {
	packets := make([][]byte, msr.NbStreams)
	for i, stream := range msr.Streams {
		packet, err := stream.GetPacket()
		if err != nil {
			return nil, err
		}
		packets[i] = packet
	}
	return packets, nil
}

// RepacketizerRange specifies range of frames to extract
type RepacketizerRange struct {
	StartFrame int
	EndFrame   int
}

// ExtractRange extracts a range of frames from a repacketized packet
func ExtractRange(packet []byte, r RepacketizerRange) ([]byte, error) {
	frames, err := SplitPacket(packet)
	if err != nil {
		return nil, err
	}
	
	if r.StartFrame < 0 || r.EndFrame > len(frames) || r.StartFrame >= r.EndFrame {
		return nil, errors.New("invalid range")
	}
	
	// Create new repacketizer with selected frames
	rep := NewRepacketizer()
	for i := r.StartFrame; i < r.EndFrame; i++ {
		if err := rep.AddFrame(frames[i]); err != nil {
			return nil, err
		}
	}
	
	return rep.GetPacket()
}

// PadPacket adds padding to a packet
func PadPacket(packet []byte, targetLen int) ([]byte, error) {
	if len(packet) >= targetLen {
		return packet, nil
	}

	padded := make([]byte, targetLen)
	copy(padded, packet)
	
	// Add padding bytes
	for i := len(packet); i < targetLen; i++ {
		padded[i] = 0
	}
	
	return padded, nil
}

// RemovePadding removes padding from a packet
func RemovePadding(packet []byte) ([]byte, error) {
	if len(packet) == 0 {
		return packet, nil
	}
	
	toc := packet[0]
	mode := toc & 0x03
	
	if mode != 3 {
		// No padding in modes 0-2
		return packet, nil
	}
	
	// Find actual end of payload
	end := len(packet)
	for end > 0 && packet[end-1] == 0 {
		end--
	}
	
	if end == len(packet) {
		return packet, nil
	}
	
	return packet[:end], nil
}