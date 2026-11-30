// ogg2wav is a demo that decodes an Ogg Opus file (as produced by the
// encoder demo) into a 16-bit PCM WAV file, using the pure-Go opus decoder.
//
// Usage:
//
//	go run ./demo/cmd/ogg2wav <input.ogg> <output.wav>
//
// The Ogg parser follows RFC 7845: it walks the pages, verifies the CRC and
// page sequence, reassembles packets across pages (a lacing value of 255
// means the packet continues on the next page), reads the pre-skip from the
// OpusHead and trims the corresponding samples from the decoded output.
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"

	opus "github.com/redwinner/gopus"
)

func die(err error, what string) {
	fmt.Fprintf(os.Stderr, "ogg2wav: %s: %v\n", what, err)
	os.Exit(1)
}

// oggPage is one parsed Ogg page.
type oggPage struct {
	headerType byte
	granule    uint64
	serial     uint32
	seq        uint32
	packets    [][]byte // packets completed on this page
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

// readOggPages parses every page of an Ogg file and returns the completed
// packets of the logical stream, plus the first audio page's serial.
func readOggPages(r io.Reader) (packets [][]byte, err error) {
	hdr := make([]byte, 27)
	var pending []byte // bytes of the packet continuing from the last page
	var serial uint32 = 0
	haveSerial := false
	expectSeq := uint32(0)
	pages := 0
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		if string(hdr[0:4]) != "OggS" {
			return nil, fmt.Errorf("page %d: bad capture pattern", pages)
		}
		version := hdr[4]
		if version != 0 {
			return nil, fmt.Errorf("page %d: unsupported stream structure version %d", pages, version)
		}
		headerType := hdr[5]
		granule := binary.LittleEndian.Uint64(hdr[6:14])
		pageSerial := binary.LittleEndian.Uint32(hdr[14:18])
		pageSeq := binary.LittleEndian.Uint32(hdr[18:22])
		storedCRC := binary.LittleEndian.Uint32(hdr[22:26])
		nseg := int(hdr[26])
		segs := make([]byte, nseg)
		if _, err := io.ReadFull(r, segs); err != nil {
			return nil, err
		}
		plen := 0
		for _, s := range segs {
			plen += int(s)
		}
		body := make([]byte, plen)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, err
		}

		// Verify the CRC over the page with the CRC field zeroed.
		full := make([]byte, 0, 27+nseg+plen)
		full = append(full, hdr...)
		full = append(full, segs...)
		full = append(full, body...)
		binary.LittleEndian.PutUint32(full[22:26], 0)
		if got := oggCRC(full); got != storedCRC {
			return nil, fmt.Errorf("page %d: CRC mismatch (got %08x, stored %08x)", pages, got, storedCRC)
		}

		if haveSerial {
			if pageSerial != serial {
				return nil, fmt.Errorf("page %d: serial mismatch", pages)
			}
			if pageSeq != expectSeq {
				return nil, fmt.Errorf("page %d: page sequence %d, expected %d", pages, pageSeq, expectSeq)
			}
		} else {
			serial = pageSerial
			haveSerial = true
		}
		expectSeq++
		_ = granule
		_ = headerType

		// Reassemble packets: a lacing value of 255 means the packet
		// continues on the next page.
		off := 0
		for i := 0; i < nseg; i++ {
			l := int(segs[i])
			pending = append(pending, body[off:off+l]...)
			off += l
			if l < 255 {
				packets = append(packets, pending)
				pending = nil
			}
		}
		pages++
	}
	if len(pending) != 0 {
		return nil, fmt.Errorf("stream ended inside a packet (%d trailing bytes)", len(pending))
	}
	return packets, nil
}

// parseOpusHead validates the ID header and returns channels and pre-skip.
func parseOpusHead(id []byte) (channels, preSkip int, err error) {
	if len(id) < 19 || string(id[0:8]) != "OpusHead" {
		return 0, 0, fmt.Errorf("not an OpusHead")
	}
	if id[8] != 1 {
		return 0, 0, fmt.Errorf("unsupported OpusHead version %d", id[8])
	}
	channels = int(id[9])
	preSkip = int(binary.LittleEndian.Uint16(id[10:12]))
	return channels, preSkip, nil
}

// writeWav writes 16-bit interleaved PCM as a RIFF/WAVE file.
func writeWav(path string, pcm []int16, sampleRate, channels int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	data := make([]byte, len(pcm)*2)
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(v))
	}
	hdr := make([]byte, 44)
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(36+len(data)))
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], uint32(sampleRate*channels*2))
	binary.LittleEndian.PutUint16(hdr[32:34], uint16(channels*2))
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], uint32(len(data)))
	if _, err := f.Write(hdr); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "usage: %s <input.ogg> <output.wav>\n", os.Args[0])
		os.Exit(2)
	}
	inPath, outPath := os.Args[1], os.Args[2]

	f, err := os.Open(inPath)
	if err != nil {
		die(err, "open input")
	}
	defer f.Close()
	packets, err := readOggPages(f)
	if err != nil {
		die(err, "parse ogg")
	}
	if len(packets) < 2 {
		die(fmt.Errorf("only %d packets", len(packets)), "ogg")
	}

	channels, preSkip, err := parseOpusHead(packets[0])
	if err != nil {
		die(err, "OpusHead")
	}
	if channels != 1 && channels != 2 {
		die(fmt.Errorf("channels %d not supported", channels), "OpusHead")
	}
	fmt.Fprintf(os.Stderr, "input: %d ch, pre-skip %d, %d audio packets\n",
		channels, preSkip, len(packets)-2)

	dec, err := opus.NewDecoder(48000, channels)
	if err != nil {
		die(err, "create decoder")
	}
	defer dec.Close()

	// Decode every audio packet (the first two are the ID header and
	// OpusTags) and drop the pre-skip samples from the front.
	pcm := make([]int16, 0, 48000*channels)
	for i, pkt := range packets[2:] {
		out, err := dec.Decode(pkt, false)
		if err != nil {
			die(err, fmt.Sprintf("decode packet %d", i))
		}
		pcm = append(pcm, out...)
	}
	if preSkip > 0 {
		if len(pcm) < preSkip*channels {
			die(fmt.Errorf("decoded shorter than the pre-skip"), "pcm")
		}
		pcm = pcm[preSkip*channels:]
	}
	if err := writeWav(outPath, pcm, 48000, channels); err != nil {
		die(err, "write wav")
	}
	if st, err := os.Stat(outPath); err == nil {
		fmt.Fprintf(os.Stderr, "wrote %s: %d samples (%.3f s), %d bytes\n",
			outPath, len(pcm)/channels, float64(len(pcm)/channels)/48000, st.Size())
	}
}
