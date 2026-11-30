/*
 * Golden reference for the single-stream decoder (CELT, SILK and hybrid).
 *
 * A deterministic encoder produces packets; the C decoder decodes them and its
 * float PCM goes to stdout, the per-frame bookkeeping to stderr:
 *
 *   E <case> <Fs> <ch> <frame> <len> <bytes...>
 *   P <case> <Fs> <ch> <frame> <samples> <flags>
 *
 * flags: 1 = PLC call (no packet), 2 = decoded the previous packet with FEC.
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -o /tmp/dec_harness tools/silkgen/dec_harness.c \
 *     -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/dec_harness > src/testdata/dec_golden.bin 2> src/testdata/dec_golden.txt
 */
#include <stdio.h>
#include <string.h>
#include "opus.h"

static unsigned int u = 0x12345678u;
static unsigned int rnd(void) { u = u * 1664525u + 1013904223u; return u; }

static int app_from_index(int app) {
    return app == 0 ? OPUS_APPLICATION_AUDIO : OPUS_APPLICATION_VOIP;
}

/* dropFrame < 0 disables the PLC call; fecFrame < 0 disables FEC. */
static void run_case(int cs, int app, int Fs, int ch, int bitrate, int frames,
                     int dropFrame, int fecFrame) {
    static opus_int16 pcm[2 * 5760];
    static float out[2 * 5760];
    unsigned char buf[4001];
    unsigned char prev[4001];
    int prevLen = 0;
    int err = 0;
    int f;
    int frameSize = Fs / 50;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, app_from_index(app), &err);
    OpusDecoder *dec;
    if (!enc || err != OPUS_OK) { fprintf(stderr, "ENCERR %d\n", err); return; }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_encoder_ctl(enc, OPUS_SET_VBR(1));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));
    dec = opus_decoder_create(Fs, ch, &err);
    if (!dec || err != OPUS_OK) {
        fprintf(stderr, "DECERR %d\n", err);
        opus_encoder_destroy(enc);
        return;
    }
    for (f = 0; f < frames; f++) {
        int i, n, d;
        int flags = 0;
        for (i = 0; i < ch * frameSize; i++)
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        n = opus_encode(enc, pcm, frameSize, buf, 4000);
        if (f == fecFrame && prevLen > 0) {
            d = opus_decode_float(dec, prev, prevLen, out, frameSize, 1);
            flags = 2;
        } else if (f == dropFrame) {
            d = opus_decode_float(dec, NULL, 0, out, frameSize, 0);
            flags = 1;
        } else {
            d = opus_decode_float(dec, buf, n, out, frameSize, 0);
        }
        fprintf(stderr, "E %d %d %d %d %d", cs, Fs, ch, f, n);
        for (i = 0; i < n; i++)
            fprintf(stderr, " %02x", buf[i]);
        fprintf(stderr, "\n");
        fprintf(stderr, "P %d %d %d %d %d %d\n", cs, Fs, ch, f, d, flags);
        fwrite(out, sizeof(float), (size_t)(d > 0 ? d : 0) * ch, stdout);
        memcpy(prev, buf, sizeof(unsigned char) * (size_t)(n > 0 ? n : 0));
        prevLen = n;
    }
    opus_decoder_destroy(dec);
    opus_encoder_destroy(enc);
}

/* Mode transitions: the first three frames use one bitrate and the last three
   another, so the decoder runs the redundancy / smooth_fade paths in both
   directions (SILK->CELT and CELT->SILK). */
static void run_switch_case(int cs, int app, int Fs, int ch, int brA, int brB) {
    static opus_int16 pcm[2 * 5760];
    static float out[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    int frameSize = Fs / 50;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, app_from_index(app), &err);
    OpusDecoder *dec;
    if (!enc || err != OPUS_OK) { fprintf(stderr, "ENCERR %d\n", err); return; }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(brA));
    opus_encoder_ctl(enc, OPUS_SET_VBR(1));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(9));
    dec = opus_decoder_create(Fs, ch, &err);
    if (!dec || err != OPUS_OK) {
        fprintf(stderr, "DECERR %d\n", err);
        opus_encoder_destroy(enc);
        return;
    }
    for (f = 0; f < 6; f++) {
        int i, n, d;
        for (i = 0; i < ch * frameSize; i++)
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        opus_encoder_ctl(enc, OPUS_SET_BITRATE(f >= 3 ? brB : brA));
        n = opus_encode(enc, pcm, frameSize, buf, 4000);
        d = opus_decode_float(dec, buf, n, out, frameSize, 0);
        fprintf(stderr, "E %d %d %d %d %d", cs, Fs, ch, f, n);
        for (i = 0; i < n; i++)
            fprintf(stderr, " %02x", buf[i]);
        fprintf(stderr, "\n");
        fprintf(stderr, "P %d %d %d %d %d %d\n", cs, Fs, ch, f, d, 0);
        fwrite(out, sizeof(float), (size_t)(d > 0 ? d : 0) * ch, stdout);
    }
    opus_decoder_destroy(dec);
    opus_encoder_destroy(enc);
}

int main(void) {
    /* CELT, SILK and hybrid packets at every API rate, mono and stereo, plus a
       lost frame (PLC) and an FEC decode. */
    run_case(0, 0, 48000, 2, 64000, 6, -1, -1);   /* CELT stereo */
    run_case(1, 0, 48000, 1, 12000, 6, -1, -1);   /* SILK mono */
    run_case(2, 1, 48000, 1, 16000, 6, -1, -1);   /* VoIP SILK mono */
    run_case(3, 0, 24000, 2, 32000, 6, -1, -1);
    run_case(4, 0, 16000, 1, 16000, 6, -1, -1);
    run_case(5, 0, 12000, 2, 24000, 6, -1, -1);
    run_case(6, 1, 8000, 1, 12000, 6, -1, -1);
    run_case(7, 0, 48000, 2, 96000, 6, 2, -1);    /* PLC in the middle */
    run_case(8, 0, 48000, 1, 64000, 6, -1, 2);    /* FEC for frame 1 */
    run_switch_case(9, 0, 48000, 1, 12000, 64000);  /* SILK -> CELT/hybrid */
    run_switch_case(10, 0, 48000, 1, 64000, 12000); /* CELT/hybrid -> SILK */
    run_switch_case(11, 0, 48000, 2, 16000, 96000);
    return 0;
}
