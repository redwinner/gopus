// demo is a small example that converts a WAV file (16-bit PCM, any of the
// Opus sample rates) into an Ogg Opus file using the pure-Go opus encoder.
//
// Usage:
//
//	go run ./demo/cmd <input.wav> <output.ogg> [bitrate]
//
// The Ogg mapping follows RFC 7845: an ID header followed by one page per
// Opus packet, then an EOS page with the granule position. Only the simple
// single-Opus-stream, single-page-per-packet form is produced (no optional
// header/comments beyond the mandatory OpusTags page).
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"

	opus "github.com/redwinner/gopus"
)

const (
	// preSkip is the encoder lookahead in 48 kHz samples; the decoder must
	// discard this many samples. The wrapper exposes the value the encoder
	// reports.
	magicID  = "OpusHead"
	magicTag = "OpusTags"
)

func die(err error, what string) {
	fmt.Fprintf(os.Stderr, "demo: %s: %v\n", what, err)
	os.Exit(1)
}

// readWav parses a RIFF/WAVE file and returns 16-bit interleaved PCM, the
// sample rate and the channel count. Only the PCM formats produced by
// afconvert (fmt chunk 1) are supported.
func readWav(path string) (pcm []int16, sampleRate, channels int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer f.Close()
	hdr := make([]byte, 12)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return nil, 0, 0, fmt.Errorf("read RIFF header: %w", err)
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return nil, 0, 0, fmt.Errorf("not a RIFF/WAVE file")
	}
	for {
		ch := make([]byte, 8)
		if _, err := io.ReadFull(f, ch); err != nil {
			if err == io.EOF {
				return nil, 0, 0, fmt.Errorf("no data chunk found")
			}
			return nil, 0, 0, err
		}
		id := string(ch[0:4])
		size := int(binary.LittleEndian.Uint32(ch[4:8]))
		switch id {
		case "fmt ":
			b := make([]byte, size)
			if _, err := io.ReadFull(f, b); err != nil {
				return nil, 0, 0, err
			}
			if binary.LittleEndian.Uint16(b[0:2]) != 1 {
				return nil, 0, 0, fmt.Errorf("only 16-bit PCM WAV is supported")
			}
			channels = int(binary.LittleEndian.Uint16(b[2:4]))
			sampleRate = int(binary.LittleEndian.Uint32(b[4:8]))
			bits := int(binary.LittleEndian.Uint16(b[14:16]))
			if bits != 16 {
				return nil, 0, 0, fmt.Errorf("expected 16-bit samples, got %d", bits)
			}
		case "data":
			b := make([]byte, size)
			if _, err := io.ReadFull(f, b); err != nil {
				return nil, 0, 0, err
			}
			pcm = make([]int16, len(b)/2)
			for i := range pcm {
				pcm[i] = int16(binary.LittleEndian.Uint16(b[i*2:]))
			}
			if channels == 0 {
				return nil, 0, 0, fmt.Errorf("data chunk before fmt chunk")
			}
			return pcm, sampleRate, channels, nil
		default:
			// skip unknown chunk
			if _, err := f.Seek(int64(size), io.SeekCurrent); err != nil {
				return nil, 0, 0, err
			}
		}
	}
}

// writeOggPages wraps the Opus packets in an Ogg container (RFC 7845): the
// ID header page, one OpusTags page, then one page per packet. granulePos is
// the end position in 48 kHz samples of the audio contained so far.
func writeOggPages(w io.Writer, serial uint32, preSkip int, channels int, packets [][]byte, samplesPerPacket int, totalSamples int) error {
	// writePage emits one Ogg page carrying payload as a single packet. A
	// packet longer than 255 bytes needs multiple lacing segments
	// (255, 255, ..., remainder); a 255-terminated packet continues on the
	// next page, which never happens here because one packet per page always
	// fits (a 20 ms Opus packet is at most 1275 bytes < 64 kB page limit).
	writePage := func(headerType byte, granule uint64, seq uint32, payload []byte) error {
		// Lacing: full 255s followed by a terminating segment. The final
		// segment value is len%255, which is 0 when the packet length is an
		// exact multiple of 255 — a trailing 255 would mean "continues on
		// the next page" and breaks framing, so always emit the terminator.
		nseg := len(payload)/255 + 1
		page := make([]byte, 27+nseg+len(payload))
		page[0], page[1], page[2], page[3] = 'O', 'g', 'g', 'S'
		page[4] = 0 // stream structure version, must be 0
		page[5] = headerType
		binary.LittleEndian.PutUint64(page[6:14], granule)
		binary.LittleEndian.PutUint32(page[14:18], serial)
		binary.LittleEndian.PutUint32(page[18:22], seq)
		page[26] = byte(nseg)
		off := 27
		rem := len(payload)
		for rem >= 255 {
			page[off] = 255
			off++
			rem -= 255
		}
		page[off] = byte(rem)
		off++
		copy(page[off:], payload)
		binary.LittleEndian.PutUint32(page[22:26], oggCRC(page))
		_, err := w.Write(page)
		return err
	}

	// ID header.
	id := make([]byte, 19)
	copy(id, magicID)
	id[8] = 1 // version
	id[9] = byte(channels)
	binary.LittleEndian.PutUint16(id[10:12], uint16(preSkip))
	binary.LittleEndian.PutUint32(id[12:16], 48000) // input sample rate
	// gain (0) and mapping family (0) stay zero.
	if err := writePage(2, 0, 0, id); err != nil {
		return err
	}

	// OpusTags: vendor string only.
	tags := []byte(magicTag)
	vendor := "rtc-libopus-go demo"
	var tagBuf []byte
	tagBuf = append(tagBuf, tags...)
	tagBuf = binary.LittleEndian.AppendUint32(tagBuf, uint32(len(vendor)))
	tagBuf = append(tagBuf, vendor...)
	tagBuf = binary.LittleEndian.AppendUint32(tagBuf, 0) // no user comments
	if err := writePage(0, 0, 1, tagBuf); err != nil {
		return err
	}

	seq := uint32(2)
	pos := uint64(0)
	for i, pkt := range packets {
		pos += uint64(samplesPerPacket)
		if i == len(packets)-1 {
			pos = uint64(totalSamples)
		}
		ht := byte(0)
		if i == len(packets)-1 {
			ht = 4 // EOS
		}
		if err := writePage(ht, pos, seq, pkt); err != nil {
			return err
		}
		seq++
	}
	return nil
}

// oggCRC computes the Ogg page CRC (CRC-32 with the Ogg polynomial 0x04c11db7,
// non-reflected, initial value 0, no final xor).
func oggCRC(page []byte) uint32 {
	var table [256]uint32
	for i := 0; i < 256; i++ {
		r := uint32(i) << 24
		for j := 0; j < 8; j++ {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		table[i] = r
	}
	crc := uint32(0)
	for _, b := range page {
		crc = crc<<8 ^ table[byte(crc>>24)^b]
	}
	return crc
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintf(os.Stderr, "usage: %s <input.wav> <output.ogg> [bitrate]\n", os.Args[0])
		os.Exit(2)
	}
	inPath, outPath := os.Args[1], os.Args[2]
	bitrate := 64000
	if len(os.Args) > 3 {
		if _, err := fmt.Sscan(os.Args[3], &bitrate); err != nil {
			die(err, "parse bitrate")
		}
	}

	pcm, rate, channels, err := readWav(inPath)
	if err != nil {
		die(err, "read wav")
	}
	if rate != 48000 && rate != 24000 && rate != 16000 && rate != 12000 && rate != 8000 {
		die(fmt.Errorf("sample rate %d not supported (use 8/12/16/24/48 kHz)", rate), "wav")
	}
	if channels != 1 && channels != 2 {
		die(fmt.Errorf("channels %d not supported", channels), "wav")
	}
	fmt.Fprintf(os.Stderr, "input: %d Hz, %d ch, %d samples (%.2f s)\n",
		rate, channels, len(pcm)/channels, float64(len(pcm)/channels)/float64(rate))

	enc, err := opus.NewEncoder(rate, channels, opus.Audio,
		opus.WithBitrate(bitrate), opus.WithVBR(true), opus.WithComplexity(10))
	if err != nil {
		die(err, "create encoder")
	}
	defer enc.Close()

	// 20 ms frames.
	frameSize := rate / 50
	preSkip := enc.Lookahead()

	var packets [][]byte
	n := len(pcm) / (channels * frameSize)
	for i := 0; i < n; i++ {
		frame := pcm[i*channels*frameSize : (i+1)*channels*frameSize]
		pkt, err := enc.Encode(frame)
		if err != nil {
			die(err, fmt.Sprintf("encode frame %d", i))
		}
		packets = append(packets, pkt)
	}
	totalSamples := n * frameSize
	fmt.Fprintf(os.Stderr, "encoded %d frames, pre-skip %d\n", n, preSkip)

	out, err := os.Create(outPath)
	if err != nil {
		die(err, "create output")
	}
	if err := writeOggPages(out, 0x12345678, preSkip, channels, packets, frameSize, totalSamples); err != nil {
		die(err, "write ogg")
	}
	if err := out.Close(); err != nil {
		die(err, "close output")
	}
	if st, err := os.Stat(outPath); err == nil {
		fmt.Fprintf(os.Stderr, "wrote %s (%d bytes)\n", outPath, st.Size())
	}
}
