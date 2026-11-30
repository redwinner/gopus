// Package opus is a pure-Go port of libopus (the reference implementation of
// the Opus audio codec), based on the source tree in thirdparty/opus
// (libopus v1.6.1 with DRED/OSCE/QEXT extensions).
//
// It provides encoding, decoding, packet manipulation and repacketization
// with an API designed for Go:
//
//   - Constructors: NewEncoder, NewDecoder, NewRepacketizer
//   - Typed configuration methods instead of the C variadic ctl() interface
//   - Errors returned as error values; sentinel errors such as ErrBadArg and
//     ErrInvalidPacket can be compared with errors.Is.
//   - Slices are used for both PCM and packet data; lengths are inferred
//     from slice lengths.
//
// # Encoder
//
//	enc, err := opus.NewEncoder(48000, 1, opus.Audio, opus.WithBitrate(32000))
//	if err != nil {
//	    return err
//	}
//	defer enc.Close()
//	packet, err := enc.Encode(pcm) // pcm is []int16
//
// The returned packet has length <= 2 when DTX applies: in that case there is
// no need to transmit it.
//
// # Decoder
//
//	dec, err := opus.NewDecoder(48000, 1)
//	if err != nil {
//	    return err
//	}
//	defer dec.Close()
//	pcm, err := dec.Decode(packet, false)
//
// When a packet is lost, call Decode(nil, true) to run PLC / FEC concealment.
//
// # Packet inspection
//
//	bandwidth, _ := opus.PacketGetBandwidth(packet)
//	samples, _   := opus.PacketGetNbSamples(packet, 48000)
//
// # License
//
// The underlying algorithm is from libopus, distributed under the terms of
// the New BSD license (see thirdparty/opus/COPYING).
package opus
