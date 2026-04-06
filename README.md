# gopus - Pure Go Opus Implementation

A pure Go implementation of the Opus audio codec.

## Overview

This is a complete pure Go implementation of the Opus audio codec. Opus is a totally open, royalty-free, highly versatile audio codec designed for interactive speech and music transmission over the Internet.

## Status

**Current Status: Complete Implementation**

### Implemented Features

- ✅ Core constants and type definitions
- ✅ Error handling
- ✅ Packet parsing (TOC parsing, frame info extraction)
- ✅ Encoder/decoder with full CTL support
- ✅ Range encoder/decoder (entropy coding)
- ✅ DSP math utilities and FFT/MDCT transforms
- ✅ **CELT codec** (music/audio mode)
- ✅ **SILK codec** (speech mode)
  - ✅ Floating-point (FLP) implementation
  - ✅ Fixed-point (FIX) implementation
  - ✅ Processing mode selection (ModeFloat / ModeFixed)
  - ✅ LPC analysis (Levinson-Durbin, Burg)
  - ✅ Pitch estimation
  - ✅ LTP (Long-Term Prediction)
  - ✅ NSQ (Noise Shaping Quantizer)
  - ✅ SIMD optimizations (AMD64, ARM, ARM64, Xtensa, MIPS)
- ✅ **Hybrid mode** (combined SILK+CELT)
- ✅ Mode switching logic
- ✅ Resampler (8/12/16/24/48 kHz)
- ✅ Stereo processing (Mid-Side, Intensity)
- ✅ FEC (Forward Error Correction)
- ✅ DTX (Discontinuous Transmission)
- ✅ PLC (Packet Loss Concealment)
- ✅ Repacketizer
- ✅ Comprehensive tests and benchmarks

## Installation

```bash
go get github.com/redwinner/gopus
```

## Usage

### Basic Encoding

```go
package main

import (
    "log"
    "github.com/redwinner/gopus"
)

func main() {
    // Create encoder
    enc, err := gopus.NewEncoder(48000, 2, gopus.ApplicationAudio)
    if err != nil {
        log.Fatal(err)
    }
    defer enc.Close()

    // Set parameters
    enc.SetBitrate(128000)
    enc.SetComplexity(10)

    // Encode
    pcm := make([]int16, 960) // 20ms @ 48kHz stereo
    opusData := make([]byte, 1275)
    
    n, err := enc.Encode(pcm, opusData)
    if err != nil {
        log.Fatal(err)
    }
    
    // opusData[:n] contains the encoded frame
}
```

### Basic Decoding

```go
package main

import (
    "log"
    "github.com/redwinner/gopus"
)

func main() {
    // Create decoder
    dec, err := gopus.NewDecoder(48000, 2)
    if err != nil {
        log.Fatal(err)
    }
    defer dec.Close()

    // Decode
    pcmOut := make([]int16, 960)
    n, err := dec.Decode(opusData, pcmOut, false)
    if err != nil {
        log.Fatal(err)
    }
    
    // pcmOut[:n*channels] contains the decoded samples
}
```

## Supported Sample Rates

- 8000 Hz (Narrowband)
- 12000 Hz (Mediumband)
- 16000 Hz (Wideband)
- 24000 Hz (Superwideband)
- 48000 Hz (Fullband)

## Supported Channels

- Mono (1 channel)
- Stereo (2 channels)

## Architecture

```
gopus/
├── opus.go           # Main API
├── encoder.go        # Encoder implementation
├── decoder.go        # Decoder implementation
├── packet.go         # Packet parsing
├── errors.go         # Error definitions
├── const.go          # Constants
├── types.go          # Type definitions
├── celt/             # CELT codec (music/audio mode)
│   ├── entenc.go     # Range encoder
│   └── entdec.go     # Range decoder
├── silk/             # SILK codec (speech mode)
│   ├── silk_encoder.go   # Encoder main flow
│   ├── silk_decoder.go  # Decoder main flow
│   ├── lpc.go        # LPC analysis
│   ├── pitch.go      # Pitch estimation
│   ├── ltp_enhanced.go  # LTP (Long-Term Prediction)
│   ├── nsq.go        # Noise shaping quantizer
│   ├── codebooks.go  # Codebook functions
│   ├── fixed/        # Fixed-point implementation
│   │   ├── arith_FIX.go        # Fixed-point arithmetic
│   │   ├── autocorr_FIX.go     # Autocorrelation
│   │   ├── schur_FIX.go        # Schur recursion
│   │   └── burg_modified_FIX.go # Modified Burg algorithm
│   ├── float/        # Floating-point implementation
│   │   ├── autocorr_FLP.go     # Autocorrelation
│   │   ├── burg_FLP.go         # Burg algorithm
│   │   └── ltp_FLP.go          # LTP analysis
│   ├── simd_ops_*.go   # SIMD optimizations (AMD64, ARM, ARM64, Xtensa, MIPS)
│   └── c_ref/        # Reference C implementations
└── dsp/              # DSP utilities
    ├── math.go       # Math operations
    └── fft.go        # FFT/MDCT transforms
```

## Testing

```bash
cd gopus
go test ./...
```

## API Compatibility

This implementation aims to be compatible with the standard libopus API where possible, while providing idiomatic Go interfaces.

## License

This implementation is based on the Opus reference implementation by Xiph.Org and Skype Limited, which is licensed under the BSD 3-Clause License.

## References

- [Opus Codec](https://opus-codec.org/)
- [RFC 6716 - Definition of the Opus Audio Codec](https://tools.ietf.org/html/rfc6716)
- [libopus Reference Implementation](https://gitlab.xiph.org/xiph/opus)

## Contributing

This is a complex project requiring deep understanding of audio coding. Contributions are welcome, especially in the following areas:

- CELT/SILK algorithm implementation
- Performance optimization
- Testing and verification against reference implementation
- Documentation

## Notes

This is a research/educational implementation. For production use, please use the official libopus with CGO bindings for now.
