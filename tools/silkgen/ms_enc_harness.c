/*
 * Golden reference generator for the multistream (surround) Opus encoder
 * (src/multistream.go). Only the public API is used, so the reference is
 * exactly what an application calling opus_multistream_encode sees: the packet
 * bytes and the final range (the XOR of the per-stream range coder states).
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -o /tmp/ms_enc_harness \
 *     tools/silkgen/ms_enc_harness.c \
 *     -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/ms_enc_harness > src/testdata/ms_enc_golden.txt
 *
 * The matrix covers the Vorbis surround family (1-8 channels, 10/20/60 ms,
 * CBR/VBR, 16/24/48 kHz, a mid-stream reset), the Ambisonics family, family
 * 255 and explicit (family NONE) layouts. max_data_bytes is always 4000 so
 * that the Go encoder's own packet cap matches the reference call.
 *
 * Compared verbatim by TestMultiStreamEncodeGolden in
 * src/test_ms_enc_golden_test.go.
 */
#include <stdio.h>
#include <string.h>
#include "opus.h"
#include "opus_multistream.h"

static unsigned int u = 0x12345678u;
static unsigned int rnd(void) { u = u * 1664525u + 1013904223u; return u; }

/* 0 = AUDIO, 1 = VOIP, 2 = RESTRICTED_LOWDELAY. */
static int application_from_index(int app) {
    return app == 0 ? OPUS_APPLICATION_AUDIO
         : app == 1 ? OPUS_APPLICATION_VOIP
                    : OPUS_APPLICATION_RESTRICTED_LOWDELAY;
}

static void fill_pcm(opus_int16 *pcm, int n) {
    int i;
    for (i = 0; i < n; i++)
        pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
}

static void print_line(const char *tag, int a, int b, int c, int d, int e, int f,
                       int g, int h, int frame, int len, opus_uint32 rng,
                       const unsigned char *buf) {
    int i;
    printf("%s %d %d %d %d %d %d %d %d %d %d %u", tag, a, b, c, d, e, f, g, h, frame, len, (unsigned)rng);
    for (i = 0; i < len; i++)
        printf(" %02x", buf[i]);
    printf("\n");
}

/* Surround family: the stream layout and the channel mapping are derived from
   the family and the channel count. */
static void run_ms_case(int app, int Fs, int ch, int dur10, int fam,
                        int bitrate, int vbr, int resetAfter) {
    static opus_int16 pcm[8 * 5760];
    unsigned char buf[4001];
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    int err = 0, f;
    int streams = 0, coupled = 0;
    unsigned char mapping[256];
    OpusMSEncoder *enc;
    memset(mapping, 0, sizeof(mapping));
    enc = opus_multistream_surround_encoder_create(Fs, ch, fam, &streams, &coupled,
            mapping, application_from_index(app), &err);
    if (!enc || err != OPUS_OK) {
        printf("MERR %d\n", err);
        return;
    }
    opus_multistream_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR(vbr));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_multistream_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));
    for (f = 0; f < 6; f++) {
        int n;
        opus_uint32 rng = 0;
        fill_pcm(pcm, ch * frameSize);
        if (resetAfter > 0 && f == resetAfter)
            opus_multistream_encoder_ctl(enc, OPUS_RESET_STATE);
        memset(buf, 0, sizeof(buf));
        n = opus_multistream_encode(enc, pcm, frameSize, buf, 4000);
        opus_multistream_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        print_line("M", app, Fs, ch, dur10, fam, bitrate, vbr, resetAfter, f, n,
                   (unsigned)rng, buf);
    }
    opus_multistream_encoder_destroy(enc);
}

/* Explicit (mapping family NONE) layout. */
static void run_explicit_case(int app, int Fs, int ch, int streams, int coupled,
                              const unsigned char *mapping, int dur10,
                              int bitrate, int vbr) {
    static opus_int16 pcm[8 * 5760];
    unsigned char buf[4001];
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    int err = 0, f;
    OpusMSEncoder *enc = opus_multistream_encoder_create(Fs, ch, streams, coupled,
            mapping, application_from_index(app), &err);
    if (!enc || err != OPUS_OK) {
        printf("XERR %d\n", err);
        return;
    }
    opus_multistream_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR(vbr));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_multistream_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));
    for (f = 0; f < 6; f++) {
        int n;
        opus_uint32 rng = 0;
        fill_pcm(pcm, ch * frameSize);
        memset(buf, 0, sizeof(buf));
        n = opus_multistream_encode(enc, pcm, frameSize, buf, 4000);
        opus_multistream_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        print_line("X", app, Fs, ch, streams, coupled, dur10, bitrate, vbr, f, n, (unsigned)rng, buf);
    }
    opus_multistream_encoder_destroy(enc);
}

int main(void) {
    int ch;
    /* Vorbis surround, 1-8 channels, 20 ms, automatic bitrate, VBR. */
    for (ch = 1; ch <= 8; ch++)
        run_ms_case(0, 48000, ch, 200, 1, OPUS_AUTO, 1, 0);
    /* Frame durations: 2.5, 10 and 60 ms (the last one is a multi-frame
       CELT-only packet). */
    run_ms_case(0, 48000, 6, 25, 1, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 6, 100, 1, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 6, 600, 1, OPUS_AUTO, 1, 0);
    /* The surround analysis runs at the API rate: 24 kHz and 16 kHz take the
       upsample != 1 path. */
    run_ms_case(0, 24000, 6, 200, 1, OPUS_AUTO, 1, 0);
    run_ms_case(0, 16000, 6, 200, 1, OPUS_AUTO, 1, 0);
    /* Bitrate modes: explicit CBR, explicit VBR, maximum CBR and VoIP. */
    run_ms_case(1, 48000, 6, 200, 1, 128000, 1, 0);
    run_ms_case(0, 48000, 6, 200, 1, 128000, 0, 0);
    run_ms_case(0, 48000, 6, 200, 1, OPUS_BITRATE_MAX, 0, 0);
    run_ms_case(2, 48000, 6, 200, 1, OPUS_AUTO, 1, 0);
    /* OPUS_RESET_STATE in the middle of the run. */
    run_ms_case(0, 48000, 6, 200, 1, OPUS_AUTO, 1, 3);
    /* Ambisonics (family 2): ACN orders 0-3 plus a non-diegetic pair. */
    run_ms_case(0, 48000, 4, 200, 2, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 6, 200, 2, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 9, 200, 2, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 16, 200, 2, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 6, 200, 2, 128000, 0, 0);
    /* Family 255: one mono stream per channel (mapping type NONE). */
    run_ms_case(0, 48000, 3, 200, 255, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 6, 200, 255, 128000, 0, 0);
    /* Family 0: mono and stereo. */
    run_ms_case(0, 48000, 1, 200, 0, OPUS_AUTO, 1, 0);
    run_ms_case(0, 48000, 2, 200, 0, OPUS_AUTO, 1, 0);
    /* Explicit layouts. */
    {
        static const unsigned char m3_c1_m1[] = {0, 1, 2};
        static const unsigned char m4_c2_m0[] = {0, 1, 2, 3};
        static const unsigned char m3_mono[] = {0, 1, 2};
        static const unsigned char m4_coupled[] = {0, 1, 2, 3};
        static const unsigned char m4_ignored[] = {0, 1, 255, 255};
        run_explicit_case(0, 48000, 3, 2, 1, m3_c1_m1, 200, OPUS_AUTO, 1);
        run_explicit_case(0, 48000, 4, 3, 1, m4_c2_m0, 200, OPUS_AUTO, 1);
        run_explicit_case(0, 48000, 3, 3, 0, m3_mono, 200, OPUS_AUTO, 1);
        run_explicit_case(0, 48000, 4, 2, 2, m4_coupled, 200, OPUS_AUTO, 1);
        run_explicit_case(0, 48000, 4, 2, 0, m4_ignored, 200, 128000, 0);
    }
    return 0;
}