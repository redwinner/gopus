/*
 * Golden reference generator for the multistream (surround) Opus decoder
 * (src/multistream.go). The reference encodes with the C multistream encoder
 * and decodes with the C multistream decoder, printing the decoded PCM (raw
 * float32) to stdout and a text line with the per-frame sizes:
 *
 *   line: P <case> <frame> <packet_bytes> <decoded_samples> <flags>
 *   flags: 1 if the frame was a PLC call (no packet), 2 if it decoded the
 *   previous packet with FEC.
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -o /tmp/ms_dec_harness \
 *     tools/silkgen/ms_dec_harness.c \
 *     -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/ms_dec_harness > src/testdata/ms_dec_golden.txt \
 *       > src/testdata/ms_dec_golden.bin   (the PCM goes to stdout, the text
 *       to stderr; see the shell redirect in the header of the Go test)
 *
 * Compared by TestMultiStreamDecodeGolden in src/test_ms_dec_golden_test.go.
 */
#include <stdio.h>
#include <string.h>
#include "opus.h"
#include "opus_multistream.h"

static unsigned int u = 0x12345678u;
static unsigned int rnd(void) { u = u * 1664525u + 1013904223u; return u; }

static int app_from_index(int app) {
    return app == 0 ? OPUS_APPLICATION_AUDIO : OPUS_APPLICATION_VOIP;
}

/* dropFrame < 0 disables the PLC call; fecFrame < 0 disables the FEC call. */
static void run_case(int app, int Fs, int ch, int fam, int bitrate, int frames,
                     int dropFrame, int fecFrame) {
    static opus_int16 pcm[8 * 5760];
    static float out[8 * 5760];
    unsigned char buf[4001];
    unsigned char prev[4001];
    int prevLen = 0;
    unsigned char mapping[256];
    int streams = 0, coupled = 0;
    int err = 0, f;
    int frameSize = Fs / 50;
    OpusMSEncoder *enc;
    OpusMSDecoder *dec;

    memset(mapping, 0, sizeof(mapping));
    enc = opus_multistream_surround_encoder_create(Fs, ch, fam, &streams, &coupled,
            mapping, app_from_index(app), &err);
    if (!enc || err != OPUS_OK) {
        fprintf(stderr, "ENCERR %d\n", err);
        return;
    }
    opus_multistream_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR(1));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_multistream_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));
    dec = opus_multistream_decoder_create(Fs, ch, streams, coupled, mapping, &err);
    if (!dec || err != OPUS_OK) {
        fprintf(stderr, "DECERR %d\n", err);
        opus_multistream_encoder_destroy(enc);
        return;
    }
    for (f = 0; f < frames; f++) {
        int i, n, d;
        int flags = 0;
        for (i = 0; i < ch * frameSize; i++)
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        n = opus_multistream_encode(enc, pcm, frameSize, buf, 4000);
        if (f == fecFrame && prevLen > 0) {
            d = opus_multistream_decode_float(dec, prev, prevLen, out, frameSize, 1);
            flags = 2;
        } else if (f == dropFrame) {
            d = opus_multistream_decode_float(dec, NULL, 0, out, frameSize, 0);
            flags = 1;
        } else {
            d = opus_multistream_decode_float(dec, buf, n, out, frameSize, 0);
        }
        fprintf(stderr, "E %d %d %d %d %d %d", app, Fs, ch, fam, f, n);
        for (i = 0; i < n; i++)
            fprintf(stderr, " %02x", buf[i]);
        fprintf(stderr, "\n");
        fprintf(stderr, "P %d %d %d %d %d %d %d\n", app, Fs, ch, fam, f, d, flags);
        fwrite(out, sizeof(float), (size_t)(d > 0 ? d : 0) * ch, stdout);
        memcpy(prev, buf, sizeof(unsigned char) * (size_t)(n > 0 ? n : 0));
        prevLen = n;
    }
    opus_multistream_decoder_destroy(dec);
    opus_multistream_encoder_destroy(enc);
}

int main(void) {
    /* Stereo and 5.1 Vorbis, a 3-channel and a 4-channel layout, 16 kHz and
       family 255; one case loses a frame (PLC) and one decodes with FEC. */
    run_case(0, 48000, 2, 0, 64000, 4, -1, -1);
    run_case(0, 48000, 6, 1, OPUS_AUTO, 4, -1, -1);
    run_case(0, 48000, 3, 1, OPUS_AUTO, 4, 2, -1);
    run_case(0, 48000, 4, 1, OPUS_AUTO, 4, -1, 1);
    run_case(0, 16000, 6, 1, OPUS_AUTO, 3, -1, -1);
    run_case(1, 48000, 4, 255, 128000, 3, -1, -1);
    return 0;
}
