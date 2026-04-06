# Performance Optimization Guide

This guide provides recommendations for achieving optimal performance with gopus.

## General Recommendations

### 1. Choose Appropriate Settings

**Sample Rate**
- Use the lowest sample rate that meets your quality requirements
- 16 kHz is sufficient for voice communications
- 48 kHz is recommended for music/high-fidelity audio

**Channels**
- Mono (1 channel) uses half the CPU of stereo (2 channels)
- Consider mono for voice-only applications

**Frame Size**
- Larger frame sizes (40ms, 60ms) are more efficient but add latency
- 20ms provides good balance between efficiency and latency
- Avoid very small frame sizes (2.5ms, 5ms) unless low latency is critical

### 2. Bitrate Selection

| Use Case | Recommended Bitrate | Mode |
|----------|-------------------|------|
| VoIP (mono) | 16-24 kbps | SILK |
| VoIP (stereo) | 32-48 kbps | SILK/Hybrid |
| Music streaming | 96-128 kbps | CELT |
| High-fidelity | 160-256 kbps | CELT |

Higher bitrates provide better quality but require more CPU for encoding.

### 3. Complexity Setting

```go
enc.SetComplexity(complexity) // 0-10
```

- **0-3**: Fastest encoding, lower quality
- **4-7**: Balanced (recommended default: 10 for quality, 5 for speed)
- **8-10**: Best quality, highest CPU usage

Adjust based on your CPU budget and quality requirements.

## Application-Specific Optimizations

### VoIP/Real-time Communication

```go
enc, _ := gopus.NewEncoder(16000, 1, gopus.ApplicationVoIP)
enc.SetBitrate(24000)
enc.SetComplexity(5)
enc.SetSignal(gopus.SignalVoice)
enc.SetInBandFEC(true)
enc.SetPacketLossPercent(5)
```

Key optimizations:
- Use `ApplicationVoIP` for optimized speech coding
- Enable FEC for packet loss resilience
- Set expected packet loss percentage
- Lower complexity for reduced CPU usage

### Music Streaming

```go
enc, _ := gopus.NewEncoder(48000, 2, gopus.ApplicationAudio)
enc.SetBitrate(128000)
enc.SetComplexity(10)
enc.SetSignal(gopus.SignalMusic)
```

Key optimizations:
- Use `ApplicationAudio` for music optimization
- Higher bitrate for better quality
- Maximum complexity for best compression efficiency

### Low-Latency Applications

```go
enc, _ := gopus.NewEncoder(48000, 2, gopus.ApplicationRestrictedLowdelay)
enc.SetBitrate(64000)
enc.SetComplexity(3)
```

Key optimizations:
- Use `ApplicationRestrictedLowdelay` mode
- Smaller frame sizes (10ms or less)
- Lower complexity to minimize encoding time

## Memory Optimization

### 1. Reuse Buffers

Avoid allocating new slices for every operation:

```go
// Good - reuse buffers
packetBuf := make([]byte, 1275)
pcmBuf := make([]int16, frameSize*channels)

for {
    // Read into pcmBuf
    packet, _ := enc.Encode(pcmBuf, frameSize)
    // packet references internal buffer
}

// Avoid - allocate every frame
for {
    pcm := make([]int16, frameSize*channels)
    packet := make([]byte, 1275)
    // ...
}
```

### 2. Pool Resources

For high-throughput applications, consider object pooling:

```go
var encoderPool = sync.Pool{
    New: func() interface{} {
        enc, _ := gopus.NewEncoder(48000, 2, gopus.ApplicationAudio)
        return enc
    },
}

func processFrame(pcm []int16) {
    enc := encoderPool.Get().(*gopus.Encoder)
    defer encoderPool.Put(enc)
    
    packet, _ := enc.Encode(pcm, frameSize)
    // ...
}
```

## Concurrent Usage

### Thread Safety

- Each encoder/decoder instance is NOT thread-safe
- Create separate instances per goroutine
- Or use mutex for shared access (not recommended for performance)

### Optimal Concurrency Pattern

```go
func processMultipleStreams(streams []AudioStream) {
    var wg sync.WaitGroup
    
    for _, stream := range streams {
        wg.Add(1)
        go func(s AudioStream) {
            defer wg.Done()
            
            // Each goroutine has its own encoder/decoder
            enc, _ := gopus.NewEncoder(48000, 2, gopus.ApplicationAudio)
            defer enc.Close()
            
            dec, _ := gopus.NewDecoder(48000, 2)
            defer dec.Close()
            
            for frame := range s.Frames {
                packet, _ := enc.Encode(frame, 960)
                decoded, _ := dec.Decode(packet, 960, false)
                // ...
            }
        }(stream)
    }
    
    wg.Wait()
}
```

## Benchmarking

### Run Benchmarks

```bash
# Run all benchmarks
go test -bench=. -benchmem

# Run specific benchmark
go test -bench=BenchmarkEncode -benchmem

# Run with CPU profiling
go test -bench=BenchmarkEncode -cpuprofile=cpu.prof
go tool pprof cpu.prof
```

### Expected Performance

Typical performance on modern hardware (per single stream):

| Configuration | Encode Time | Decode Time | Real-time Factor |
|--------------|-------------|-------------|------------------|
| 48kHz Mono 20ms | 20-30 μs | 15-25 μs | 1000x+ |
| 48kHz Stereo 20ms | 35-50 μs | 25-40 μs | 400x+ |
| 16kHz Mono 20ms | 10-15 μs | 8-12 μs | 2000x+ |

Real-time factor = (frame duration) / (processing time)

## Troubleshooting Performance Issues

### High CPU Usage

1. **Check complexity setting** - Reduce if too high
2. **Verify sample rate** - Lower if possible
3. **Reduce bitrate** - Less work for encoder
4. **Use mono** instead of stereo
5. **Profile the application** to identify bottlenecks

### Memory Leaks

1. Ensure `Close()` is called on encoders/decoders
2. Check for retained references to packet data
3. Use memory profiling to track allocations

### Latency Issues

1. Use smaller frame sizes (but lower efficiency)
2. Reduce complexity
3. Check for GC pauses
4. Consider `GOGC` tuning for your workload

## Advanced Tuning

### Garbage Collection

For latency-sensitive applications:

```go
// Reduce GC frequency (trades memory for CPU)
debug.SetGCPercent(200) // or higher

// Or disable GC during critical sections
runtime.GC()
debug.SetGCPercent(-1)
// ... critical section ...
debug.SetGCPercent(100)
```

### CPU Affinity

For consistent performance, consider setting CPU affinity:

```go
// Linux: pin to specific CPU core
runtime.LockOSThread()
// Use syscall.SchedSetaffinity or similar
```

## Summary

| Priority | Recommendation |
|----------|----------------|
| 1 | Choose appropriate sample rate and channels |
| 2 | Set optimal bitrate for your use case |
| 3 | Tune complexity (5-7 for balance, 10 for quality) |
| 4 | Reuse buffers to minimize allocations |
| 5 | Create encoder/decoder per goroutine |
| 6 | Profile and optimize based on your specific workload |
