/*
 * Golden reference for the encoder read-back ctls (OPUS_GET_*), produced with
 * the public C API:
 *
 *   G <app> <Fs> <ch> <bitrate> <dur10> <frame> <len> <GET_BITRATE>
 *     <GET_BANDWIDTH> <GET_LOOKAHEAD> <GET_FINAL_RANGE>
 *
 * The sequence is deliberately simple: create the encoder, set a fixed
 * configuration, then encode three frames of pseudo-random PCM and report the
 * ctls after each frame. GET_BITRATE is the interesting one: the reference
 * resolves OPUS_AUTO/OPUS_BITRATE_MAX through user_bitrate_to_bitrate() with
 * the *previous* frame size, so the reported value changes as frames are
 * encoded at different durations.
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -o /tmp/ctl_harness tools/silkgen/ctl_harness.c \
 *     -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/ctl_harness > src/testdata/enc_ctl_golden.txt
 */
#include <stdio.h>
#include <string.h>
#include "opus.h"

static unsigned int u = 0x12345678u;
static unsigned int rnd(void) { u = u * 1664525u + 1013904223u; return u; }

static int app_from_index(int app) {
    return app == 0 ? OPUS_APPLICATION_AUDIO
         : app == 1 ? OPUS_APPLICATION_VOIP
         : app == 2 ? OPUS_APPLICATION_RESTRICTED_LOWDELAY
                    : OPUS_APPLICATION_RESTRICTED_CELT;
}

static void get_case(int app, int Fs, int ch, int bitrate, int dur10) {
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    OpusEncoder *enc = opus_encoder_create(Fs, ch, app_from_index(app), &err);
    if (!enc || err != OPUS_OK) {
        printf("GERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_encoder_ctl(enc, OPUS_SET_VBR(0));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));
    for (f = 0; f < 3; f++) {
        int i, n;
        opus_int32 rate = 0, bw = 0, lookahead = 0;
        opus_uint32 rng = 0;
        for (i = 0; i < ch * frameSize; i++)
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        n = opus_encode(enc, pcm, frameSize, buf, 4000);
        opus_encoder_ctl(enc, OPUS_GET_BITRATE(&rate));
        opus_encoder_ctl(enc, OPUS_GET_BANDWIDTH(&bw));
        opus_encoder_ctl(enc, OPUS_GET_LOOKAHEAD(&lookahead));
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("G %d %d %d %d %d %d %d %d %d %d %u\n",
            app, Fs, ch, bitrate, dur10, f, n, (int)rate, (int)bw, (int)lookahead,
            (unsigned)rng);
    }
    opus_encoder_destroy(enc);
}

int main(void) {
    static const int bitrates[3] = {OPUS_AUTO, OPUS_BITRATE_MAX, 64000};
    static const int dur10List[5] = {25, 100, 200, 600, 1200};
    int ai, bi, di, ch;

    for (ai = 0; ai < 4; ai++) {
        for (bi = 0; bi < 3; bi++) {
            for (di = 0; di < 5; di++) {
                for (ch = 1; ch <= 2; ch++) {
                    get_case(ai, 48000, ch, bitrates[bi], dur10List[di]);
                }
            }
        }
    }
    return 0;
}
