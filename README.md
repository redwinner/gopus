# rtc-libopus-go

A pure-Go port of [libopus](https://gitlab.xiph.org/xiph/opus) — the reference
implementation of the Opus audio codec (RFC 6716, v1.6.1 sources). No CGO, no
external dependencies: the decoder and encoder are written from scratch in Go
and verified bit-exactly against the C reference.

```go
import opus "github.com/redwinner/gopus"
```

## Status

| Area | Status | Notes |
| --- | --- | --- |
| Top-level encoder (SILK / CELT / hybrid) | Implemented | Mode, bandwidth and rate decisions, tonality analysis + MLP music/speech decision, CBR/VBR/CVBR, DTX, in-band FEC |
| Top-level decoder | Implemented | SILK / CELT / hybrid, PLC, in-band FEC, resampling to 8/12/16/24 kHz |
| PCM formats | Implemented | `int16`, 24-bit in `int32`, `float32` (±1.0) for both encoder and decoder |
| Multistream / surround | Implemented | Mapping families 0 (mono/stereo), 1 (Vorbis 1–8 ch), 2 (Ambisonics), 255 (discrete) |
| Packet analysis, padding, repacketizer | Implemented | `PacketGet*`, `PacketPad/Unpad`, `Repacketizer` |
| DRED / OSCE / DNN | API only | Constructors succeed; parse/process/decode return `ErrUnimplemented` |
| QEXT | API only | CTLs accepted; extension not wired into the bitstream |
| Ambisonics projection codec | API only | `ProjectionEncoder` / `ProjectionDecoder` validate arguments, encode/decode return `ErrUnimplemented` |
| Redundancy frames on mode switches | Not ported | Only 5 ms redundancy for SILK↔CELT transitions is missing |
| SIMD / assembly | Not present | Plain Go; floats follow the C build's `-ffp-contract=off` semantics so results match bit for bit |
| Fixed-point build | Not present | The port follows the float build of libopus |

## Requirements

- Go 1.21 or newer
- No third-party dependencies, no CGO, no cgo toolchain

## Install

```bash
go get github.com/redwinner/gopus
```

## Quick start

### Encoding

```go
package main

import (
	"log"

	opus "github.com/redwinner/gopus"
)

func main() {
	enc, err := opus.NewEncoder(48000, 2, opus.Audio,
		opus.WithBitrate(64000), opus.WithVBR(true), opus.WithComplexity(10))
	if err != nil {
		log.Fatal(err)
	}
	defer enc.Close()

	// One 20 ms frame of interleaved stereo PCM at 48 kHz.
	frame := make([]int16, 960*2)

	pkt, err := enc.Encode(frame)
	if err != nil {
		log.Fatal(err)
	}
	if len(pkt) <= 2 {
		// DTX: the frame was suppressed, nothing needs to be transmitted.
		return
	}
	_ = pkt // send pkt
}
```

`Encode`, `Encode24` and `EncodeFloat` take one frame and return a freshly
allocated packet. The frame duration is derived from `len(pcm)/channels` and
must be 2.5, 5, 10, 20, 40 or 60 ms.

### Decoding

```go
dec, err := opus.NewDecoder(48000, 2)
if err != nil {
	log.Fatal(err)
}
defer dec.Close()

pcm, err := dec.Decode(pkt, false) // []int16, interleaved
if err != nil {
	log.Fatal(err)
}

// On packet loss, ask for concealment from the next packet's in-band FEC:
pcm, err = dec.Decode(nil, true)
```

Use `DecodeTo` / `Decode24To` / `DecodeFloatTo` to decode into a caller-owned
slice and avoid an allocation per packet. The returned sample count is
`len(pcm)/channels`.

### Errors

Errors are typed and comparable with `errors.Is`; the negative error codes of
the C API are preserved:

```go
if errors.Is(err, opus.ErrBadArg) {
	// invalid sample rate, channel count, frame size, ...
}
code := opus.ErrorCode(err) // 0, -1 (ErrBadArg), -4 (ErrInvalidPacket), ...
```

Sentinel values: `ErrOK`, `ErrBadArg`, `ErrBufferTooSmall`, `ErrInternalError`,
`ErrInvalidPacket`, `ErrUnimplemented`, `ErrInvalidState`, `ErrAllocFail`.

## API overview

Constructors and configuration follow Go conventions: functional options
instead of the C variadic `opus_encoder_ctl`, typed `Set*`/getter methods
instead of numeric request codes.

### Encoder

| Symbol | Description |
| --- | --- |
| `NewEncoder(rate, channels, app, opts...)` | 8/12/16/24/48 kHz, 1–2 channels |
| `Encode` / `Encode24` / `EncodeFloat` | Encode one frame |
| `Lookahead`, `MaxPacketBytes`, `SampleRate`, `Channels` | Static properties |
| `SetBitrate`, `SetVBR`, `SetVBRConstraint`, `SetComplexity` | Rate control |
| `SetApplication`, `SetBandwidth`, `SetMaxBandwidth`, `SetSignal` | Coding mode hints |
| `SetForceMode`, `SetForceChannels`, `SetExpertFrameDuration` | Expert controls |
| `SetInbandFEC`, `SetPacketLossPerc`, `SetDTX`, `InDTX` | Loss/D TX behaviour |
| `SetGain`, `SetLSBDepth`, `SetPhaseInversionDisabled`, `SetPredictionDisabled`, `SetLFE`, `SetEnergyMask` | Fine tuning |
| `FinalRange`, `VoiceRatio`, `Reset`, `Close` | Diagnostics and lifecycle |

`EncoderOption` values mirror the same settings: `WithBitrate`, `WithVBR`,
`WithVBRConstraint`, `WithComplexity`, `WithBandwidth`,
`WithMaxBandwidth`, `WithSignal`, `WithInbandFEC`, `WithPacketLossPerc`,
`WithDTX`, `WithForceMode`, `WithForceChannels`, `WithLSBDepth`,
`WithExpertFrameDuration`, `WithGain`, `WithMaxPacketBytes`,
`WithPhaseInversionDisabled`, `WithPredictionDisabled`, `WithIgnoreExtensions`,
plus the not-yet-wired `WithDREDDuration`, `WithDNNBlob` and `WithQEXT`.

### Decoder

| Symbol | Description |
| --- | --- |
| `NewDecoder(rate, channels)` | 8/12/16/24/48 kHz, 1–2 channels |
| `Decode`, `Decode24`, `DecodeFloat` | Decode a packet, allocating the output |
| `DecodeTo`, `Decode24To`, `DecodeFloatTo` | Decode into a caller slice |
| `SetGain`, `Gain`, `SetComplexity`, `Complexity` | Runtime settings |
| `SetPhaseInversionDisabled`, `SetIgnoreExtensions` | Bitstream tolerance |
| `LastPacketDuration`, `Pitch`, `Bandwidth`, `FinalRange`, `GetNbSamples` | Diagnostics |
| `Reset`, `Close` | Lifecycle |

### Multistream

| Symbol | Description |
| --- | --- |
| `NewMultiStreamEncoder(rate, ch, streams, coupled, mapping, app, opts...)` | Explicit stream layout |
| `NewSurroundMultiStreamEncoder(rate, ch, mappingFamily, app, opts...)` | 5.1/7.1 (family 1), Ambisonics (family 2), discrete (255) |
| `NewMultiStreamDecoder(rate, ch, streams, coupled, mapping)` | Matching decoder |
| `EncoderState(i)` / `DecoderState(i)` | Per-stream `Encoder` / `Decoder` for CTLs |

### Packets and repacketization

| Symbol | Description |
| --- | --- |
| `PacketGetBandwidth`, `PacketGetNbChannels`, `PacketGetNbFrames` | Parse the TOC byte |
| `PacketGetSamplesPerFrame`, `PacketGetNbSamples`, `PacketHasLBRR` | Frame/decoder information |
| `PacketPad`, `PacketUnpad` | CBR padding |
| `MultistreamPacketPad`, `MultistreamPacketUnpad` | Padding for multistream packets |
| `NewRepacketizer`, `Add`, `Get`, `GetRange`, `NumFrames`, `Reset` | Merge/split packets |

## Supported parameters

- **Sample rates**: 8000, 12000, 16000, 24000, 48000 Hz
- **Channels**: 1–2 for the plain encoder/decoder; up to 255 via multistream
- **Frame durations**: 2.5, 5, 10, 20, 40, 60 ms
- **Applications**: `VoIP`, `Audio`, `RestrictedLowDelay`, `RestrictedSilk`, `RestrictedCelt`
- **Bandwidths**: `BandwidthNarrowband` … `BandwidthFullband`
- **Constants**: `Auto` (-1000) and `BitrateMax` (-1) are accepted wherever the C API accepts `OPUS_AUTO` / `OPUS_BITRATE_MAX`; numeric enum values match `opus_defines.h`

## Repository layout

```
src/                          Go module (the library)
├── opus.go                   Package documentation
├── opus_encoder.go           Encoder + EncoderOption
├── opus_encode_native.go     Top-level encode flow (opus_encoder.c)
├── opus_decoder.go           Decoder
├── opus_decode_frame.go      Frame decode / PLC / FEC (opus_decoder.c)
├── analysis.go               Tonality analysis (analysis.c, float build)
├── mlp.go                    Music/speech decision network (mlp.c)
├── packet.go                 TOC parsing, padding, packet helpers
├── repacketizer.go           Merge/split packets
├── multistream.go            Multistream + surround/Ambisonics mapping
├── projection.go             Ambisonics projection (stub, ErrUnimplemented)
├── dred.go                   DRED decoder (stub, ErrUnimplemented)
├── opus_defines.go           Applications, bandwidths, signals, frame sizes
├── opus_errors.go            OpusError and Err* sentinels
├── opus_softclip.go          Soft clipper
├── opus_smooth_fade.go       Fade helpers
├── internal/celt/            CELT: entropy coder, MDCT/FFT, bands, rate, VQ, PLC
├── internal/silk/            SILK: encoder, decoder, resampler, NSQ, LPC, PLC/CNG
└── testdata/                 Golden data generated from the C reference

demo/                         Separate Go module (replace ../src)
├── cmd/main.go               WAV -> Ogg Opus (RFC 7845)
├── cmd/ogg2wav/main.go       Ogg Opus -> WAV
└── res/                      Sample audio: source .mp3, 48 kHz .wav, encoded .ogg, decoded .wav

tools/silkgen/                C reference harnesses and generators
├── *_harness.c               Emit golden output with the C libopus
├── gen_silk_tables.py        Regenerate SILK tables
└── resamp_ref.c              Resampler reference
```

## Bit-exact testing

The test suite compares Go output byte for byte against the C reference. Golden
files live in `src/testdata` and are produced by the harnesses in
`tools/silkgen` (encoder, decoder, ctl, multistream, analysis). The encoder
golden matrix covers 8/12/24/48 kHz, mono/stereo, 2.5/10/20 ms frames,
complexity 5/7/9, all applications and mid-stream bitrate switches; decoded PCM
and `final range` are compared as well.

```bash
cd src
go test ./...
```

To regenerate a golden file you need the libopus source tree with a static
library plus a C compiler; the tree is not vendored in this repository:

```bash
clang -O2 -ffp-contract=off -o /tmp/opus_enc_harness \
  tools/silkgen/opus_enc_harness.c \
  -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
/tmp/opus_enc_harness > src/testdata/opus_enc_golden.txt
```

`-ffp-contract=off` matters: the Go port keeps every product separate so that
FMA contraction on arm64 cannot change the last bits.

## Demos

`demo` is its own module and points at `src` with a `replace` directive, so run
the commands from `demo/`:

```bash
cd demo

# WAV (16-bit PCM, 8/12/16/24/48 kHz, mono/stereo) -> Ogg Opus
go run ./cmd res/jiejiao_48k.wav /tmp/jiejiao.ogg 64000

# Ogg Opus -> WAV (verifies page CRCs and trims the pre-skip)
go run ./cmd/ogg2wav /tmp/jiejiao.ogg /tmp/jiejiao_dec.wav
```

The demos implement the minimal Ogg Opus mapping of RFC 7845: an `OpusHead`
page, an `OpusTags` page, one page per packet and an EOS page with the granule
position. The bundled `demo/res` audio is about 100 MB; it is only needed to run
the demos, not to build or test the library.

## Limitations

- DRED / OSCE / DNN: `DREDDecoder`, `Encoder.SetDREDDuration`,
  `Encoder.SetDNNBlob` and `Decoder.DREDDecode*` exist for API compatibility but
  return `ErrUnimplemented`.
- QEXT: the option is accepted and reported back, but the extension is not
  encoded.
- Ambisonics projection: `ProjectionEncoder` / `ProjectionDecoder` validate
  their arguments, but `Encode*` / `Decode*` return `ErrUnimplemented`.
- Redundancy frames emitted when the encoder switches between SILK and CELT are
  not ported; in-band FEC for a packet loss is.
- Multistream family 0 with more than two channels and mapping families other
  than 0/1/2/255 are rejected with `ErrUnimplemented`.
- No assembly, no fixed-point build: this is the float build ported line by
  line, which is what makes the bit-exact comparison possible.

## License

The algorithms come from libopus (Xiph.Org Foundation and Skype Limited),
distributed under the 3-clause BSD license. This repository currently ships no
`LICENSE` file of its own; the upstream terms are in
`thirdparty/opus/COPYING` of the parent tree.

## References

- [RFC 6716 — Definition of the Opus Audio Codec](https://www.rfc-editor.org/rfc/rfc6716)
- [RFC 7845 — Ogg Encapsulation for the Opus Audio Codec](https://www.rfc-editor.org/rfc/rfc7845)
- [opus-codec.org](https://opus-codec.org/)
- [libopus reference implementation](https://gitlab.xiph.org/xiph/opus)
