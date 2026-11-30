/*
 * Golden reference for the decoder read-back ctls (OPUS_GET_*).
 *
 * A deterministic encoder produces packets; each decoder reports its ctls
 * after every decode:
 *
 *   D <Fs> <ch> <frame> <samples> <GET_BANDWIDTH> <GET_LAST_PACKET_DURATION>
 *     <GET_FINAL_RANGE> <GET_PITCH> <GET_GAIN> <GET_COMPLEXITY>
 *     <GET_PHASE_INVERSION_DISABLED>
 *
 * <frame> is the requested frame size, <samples> what opus_decode returned.
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -o /tmp/ctl_dec_harness \
 *     tools/silkgen/ctl_dec_harness.c \
 *     -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/ctl_dec_harness > src/testdata/dec_ctl_golden.txt
 */
#include <stdio.h>
#include <string.h>
#include "opus.h"
#include "opus_multistream.h"

static unsigned int u = 0x9e3779b9u;
static unsigned int rnd(void) { u = u * 1664525u + 1013904223u; return u; }

static void run_case(int Fs, int ch, int dur10, int bitrate) {
    static opus_int16 pcm[2 * 5760];
    static opus_int16 out[2 * 5760 * 6];
    unsigned char pkt[4001];
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    int err = 0;
    int f;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, OPUS_APPLICATION_AUDIO, &err);
    OpusDecoder *dec;

    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_encoder_ctl(enc, OPUS_SET_VBR(1));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));

    dec = opus_decoder_create(Fs, ch, &err);
    if (!dec || err != OPUS_OK) {
        printf("DECERR %d\n", err);
        opus_encoder_destroy(enc);
        return;
    }
    opus_decoder_ctl(dec, OPUS_SET_COMPLEXITY(3));

    for (f = 0; f < 6; f++) {
        int i, n, samples;
        opus_int32 bw = 0, dur = 0, gain = 0, cplx = 0, inv = 0, pitch = 0;
        opus_uint32 rng = 0;
        for (i = 0; i < ch * frameSize; i++)
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        n = opus_encode(enc, pcm, frameSize, pkt, 4000);
        samples = opus_decode(dec, pkt, n, out, frameSize, 0);
        opus_decoder_ctl(dec, OPUS_GET_BANDWIDTH(&bw));
        opus_decoder_ctl(dec, OPUS_GET_LAST_PACKET_DURATION(&dur));
        opus_decoder_ctl(dec, OPUS_GET_FINAL_RANGE(&rng));
        opus_decoder_ctl(dec, OPUS_GET_PITCH(&pitch));
        opus_decoder_ctl(dec, OPUS_GET_GAIN(&gain));
        opus_decoder_ctl(dec, OPUS_GET_COMPLEXITY(&cplx));
        opus_decoder_ctl(dec, OPUS_GET_PHASE_INVERSION_DISABLED(&inv));
        printf("D %d %d %d %d %d %d %u %d %d %d %d\n",
            Fs, ch, frameSize, samples, (int)bw, (int)dur, (unsigned)rng,
            (int)pitch, (int)gain, (int)cplx, (int)inv);
    }
    opus_decoder_destroy(dec);
    opus_encoder_destroy(enc);
}

/* Multistream: 8 kHz dual-mono encoder decoded at 48 kHz, reporting the
   multistream ctl fan-out (the scalar GETs read stream 0, GET_FINAL_RANGE is
   the XOR of the streams). */
static void run_ms_case(int rc_idx) {
    static opus_int16 pcm[2 * 5760];
    static opus_int16 out[6 * 5760];
    unsigned char mapping[3] = {0, 1, 255};
    unsigned char pkt[4001];
    int frameSize = 160; /* 20 ms at 8 kHz */
    int err = 0;
    int f;
    int streams = 0, coupled = 0;
    OpusMSEncoder *enc;
    OpusMSDecoder *dec;

    enc = opus_multistream_encoder_create(8000, 2, 2, 0, mapping, OPUS_APPLICATION_AUDIO, &err);
    if (!enc || err != OPUS_OK) { printf("MSENCERR %d\n", err); return; }
    dec = opus_multistream_decoder_create(48000, 3, 2, 0, mapping, &err);
    if (!dec || err != OPUS_OK) { printf("MSDECERR %d\n", err); opus_multistream_encoder_destroy(enc); return; }
    opus_multistream_encoder_ctl(enc, OPUS_SET_BITRATE(32000 + rc_idx * 16000));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR(rc_idx != 0));
    opus_multistream_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_multistream_encoder_ctl(enc, OPUS_SET_COMPLEXITY(7));
    opus_multistream_decoder_ctl(dec, OPUS_SET_COMPLEXITY(4));
    opus_multistream_decoder_ctl(dec, OPUS_SET_GAIN(-7));
    (void)streams;
    (void)coupled;

    for (f = 0; f < 4; f++) {
        int i, n, samples;
        opus_int32 ebw = 0, ebitrate = 0, bwd = 0, cplx = 0, gain = 0, dur = 0;
        opus_uint32 erng = 0, drng = 0;
        for (i = 0; i < 2 * frameSize; i++)
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        n = opus_multistream_encode(enc, pcm, frameSize, pkt, 4000);
        samples = opus_multistream_decode(dec, pkt, n, out, frameSize * 6, 0);
        opus_multistream_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&erng));
        opus_multistream_encoder_ctl(enc, OPUS_GET_BITRATE(&ebitrate));
        opus_multistream_encoder_ctl(enc, OPUS_GET_BANDWIDTH(&ebw));
        opus_multistream_decoder_ctl(dec, OPUS_GET_FINAL_RANGE(&drng));
        opus_multistream_decoder_ctl(dec, OPUS_GET_BANDWIDTH(&bwd));
        opus_multistream_decoder_ctl(dec, OPUS_GET_COMPLEXITY(&cplx));
        opus_multistream_decoder_ctl(dec, OPUS_GET_GAIN(&gain));
        opus_multistream_decoder_ctl(dec, OPUS_GET_LAST_PACKET_DURATION(&dur));
        printf("M %d %d %d %d %d %d %d %u %u %d %d %d\n",
            rc_idx, frameSize, samples, n, (int)ebitrate, (int)ebw, (int)bwd,
            (unsigned)erng, (unsigned)drng, (int)cplx, (int)gain, (int)dur);
    }
    opus_multistream_decoder_destroy(dec);
    opus_multistream_encoder_destroy(enc);
}

int main(void) {
    /* CELT-only, SILK-only and hybrid packets, mono and stereo. */
    run_case(48000, 2, 200, 64000);
    run_case(48000, 1, 200, 64000);
    run_case(48000, 1, 200, 12000);
    run_case(16000, 2, 200, 16000);
    run_case(48000, 2, 600, 96000);
    run_case(24000, 1, 100, 32000);
    run_ms_case(0);
    run_ms_case(1);
    run_ms_case(2);
    return 0;
}
