/*
 * Golden reference generator for the top-level Opus encoder
 * (src/opus_encode_native.go). Only the public API is used, so the reference
 * is exactly what an application calling opus_encode sees: TOC byte, payload,
 * CBR padding and final range.
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -o /tmp/opus_enc_harness \
 *     tools/silkgen/opus_enc_harness.c \
 *     -Ithirdparty/opus/include thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/opus_enc_harness > src/testdata/opus_enc_golden.txt
 *
 * The configuration matrix spans complexity 5 (analysis off) and 7/9 (tonality
 * analysis on), so the analysis wiring is covered end to end. The `S` lines
 * (run_switch_case) change the bitrate mid-stream so that the SILK<->CELT mode
 * transitions and their 5 ms redundancy frames are exercised in both
 * directions, including hybrid, stereo, 10 ms and VoIP variants.
 *
 * Compared verbatim by TestOpusEncodeGolden in src/opus_enc_golden_test.go.
 */
#include <stdio.h>
#include <string.h>
#include "opus.h"

static unsigned int u = 0x12345678u;
static unsigned int rnd(void) { u = u * 1664525u + 1013904223u; return u; }

static const int bitrates[4] = {32000, 64000, OPUS_AUTO, 12000};
static const int vbrs[4] = {1, 0, 1, 1};
static const int cplxs[4] = {5, 7, 9, 9};

static void run_case_ex(int app, int Fs, int ch, int dur10, int ci, int resetAfter);

/* dur10 is the frame duration in tenths of a millisecond. app indexes
   0 = RESTRICTED_CELT, 1 = RESTRICTED_LOWDELAY, 2 = RESTRICTED_SILK. */
static void run_case(int app, int Fs, int ch, int dur10, int ci) {
    run_case_ex(app, Fs, ch, dur10, ci, 0);
}

static int application_from_index(int app) {
    return app == 0 ? OPUS_APPLICATION_RESTRICTED_CELT
         : app == 1 ? OPUS_APPLICATION_RESTRICTED_LOWDELAY
         : app == 2 ? OPUS_APPLICATION_RESTRICTED_SILK
         : app == 3 ? OPUS_APPLICATION_AUDIO
                    : OPUS_APPLICATION_VOIP;
}

/* resetAfter > 0 inserts an OPUS_RESET_STATE after that many frames. */
static void run_case_ex(int app, int Fs, int ch, int dur10, int ci, int resetAfter) {
    int application = application_from_index(app);
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, application, &err);
    int maxDataBytes;
    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrates[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR(vbrs[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(cplxs[ci]));
    maxDataBytes = vbrs[ci] ? 4000 : bitrates[ci] * frameSize / (8 * Fs) + 1;
    if (maxDataBytes < 2) maxDataBytes = 2;
    if (maxDataBytes > 4000) maxDataBytes = 4000;
    for (f = 0; f < 6; f++) {
        int i;
        int n;
        opus_uint32 rng = 0;
        for (i = 0; i < ch * frameSize; i++) {
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        }
        if (resetAfter > 0 && f == resetAfter) {
            opus_encoder_ctl(enc, OPUS_RESET_STATE);
        }
        memset(buf, 0, sizeof(buf));
        n = opus_encode(enc, pcm, frameSize, buf, maxDataBytes);
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("O %d %d %d %d %d %d %d %d %u",
            app, Fs, ch, dur10, ci, f, n, maxDataBytes, (unsigned)rng);
        if (n > 0) for (i = 0; i < n; i++) printf(" %02x", buf[i]);
        printf("\n");
    }
    opus_encoder_destroy(enc);
}

/* Mode-transition scenario: the first three frames use one bitrate, the last
   three another, so the SILK/CELT mode switches and both sides of the
   redundancy path get exercised. */
static void run_switch_case(int app, int Fs, int ch, int dur10, int bitrateA, int bitrateB) {
    int application = application_from_index(app);
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, application, &err);
    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_VBR(1));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(9));
    for (f = 0; f < 6; f++) {
        int i, n;
        opus_uint32 rng = 0;
        opus_encoder_ctl(enc, OPUS_SET_BITRATE(f < 3 ? bitrateA : bitrateB));
        for (i = 0; i < ch * frameSize; i++) {
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        }
        memset(buf, 0, sizeof(buf));
        n = opus_encode(enc, pcm, frameSize, buf, 4000);
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("S %d %d %d %d %d %d %d %d %u", app, Fs, ch, dur10, bitrateA, bitrateB, f, n, (unsigned)rng);
        if (n > 0) for (i = 0; i < n; i++) printf(" %02x", buf[i]);
        printf("\n");
    }
    opus_encoder_destroy(enc);
}

/* Forced mode: OPUS_SET_FORCE_MODE lives in opus_private.h, so use the raw
   request number. modeA applies to the first three frames, modeB (when
   non-zero) to the last three, which also exercises a forced mode switch. */
#define FORCE_MODE_REQUEST 11002

static void run_force_case(int app, int Fs, int ch, int dur10, int ci, int modeA, int modeB) {
    int application = application_from_index(app);
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    opus_int32 maxDataBytes;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, application, &err);
    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrates[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR(vbrs[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(cplxs[ci]));
    maxDataBytes = vbrs[ci] ? 4000 : bitrates[ci] * frameSize / (8 * Fs) + 1;
    if (maxDataBytes < 2) maxDataBytes = 2;
    if (maxDataBytes > 4000) maxDataBytes = 4000;
    for (f = 0; f < 6; f++) {
        int i, n;
        opus_uint32 rng = 0;
        int forced = (modeB && f >= 3) ? modeB : modeA;
        opus_encoder_ctl(enc, FORCE_MODE_REQUEST, forced);
        for (i = 0; i < ch * frameSize; i++) {
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        }
        memset(buf, 0, sizeof(buf));
        n = opus_encode(enc, pcm, frameSize, buf, maxDataBytes);
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("M %d %d %d %d %d %d %d %d %d %d %u", app, Fs, ch, dur10, ci, modeA, modeB, f, n, maxDataBytes, (unsigned)rng);
        if (n > 0) for (i = 0; i < n; i++) printf(" %02x", buf[i]);
        printf("\n");
    }
    opus_encoder_destroy(enc);
}

/* DTX scenario: the first `silent_from` frames carry random audio, the rest
   is digital silence. Once the 200 ms no-activity gate is passed the encoder
   replaces the payload with a bare TOC (one-byte packets). */
static void run_dtx_case(int app, int Fs, int ch, int dur10, int ci, int frames, int silent_from) {
    int application = application_from_index(app);
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    opus_int32 maxDataBytes;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, application, &err);
    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrates[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR(vbrs[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(cplxs[ci]));
    opus_encoder_ctl(enc, OPUS_SET_DTX(1));
    maxDataBytes = vbrs[ci] ? 4000 : bitrates[ci] * frameSize / (8 * Fs) + 1;
    if (maxDataBytes < 2) maxDataBytes = 2;
    if (maxDataBytes > 4000) maxDataBytes = 4000;
    for (f = 0; f < frames; f++) {
        int i, n;
        opus_uint32 rng = 0;
        if (f >= silent_from) {
            memset(pcm, 0, sizeof(opus_int16) * ch * frameSize);
        } else {
            for (i = 0; i < ch * frameSize; i++) {
                pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
            }
        }
        memset(buf, 0, sizeof(buf));
        n = opus_encode(enc, pcm, frameSize, buf, maxDataBytes);
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("D %d %d %d %d %d %d %d %d %d %d %u", app, Fs, ch, dur10, ci, frames, silent_from, f,
            n, maxDataBytes, (unsigned)rng);
        if (n > 0) for (i = 0; i < n; i++) printf(" %02x", buf[i]);
        printf("\n");
    }
    opus_encoder_destroy(enc);
}

/* Extra ctl coverage: in-band FEC with packet loss, signal hints and LSB
   depth. Any of them may be zero to leave the ctl at its default. */
static void run_ctl_case(int app, int Fs, int ch, int dur10, int ci,
                         int fec, int loss, int signal, int lsb) {
    int application = application_from_index(app);
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    opus_int32 maxDataBytes;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, application, &err);
    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrates[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR(vbrs[ci]));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(cplxs[ci]));
    if (fec) {
        opus_encoder_ctl(enc, OPUS_SET_INBAND_FEC(1));
        opus_encoder_ctl(enc, OPUS_SET_PACKET_LOSS_PERC(loss));
    }
    if (signal) opus_encoder_ctl(enc, OPUS_SET_SIGNAL(signal));
    if (lsb) opus_encoder_ctl(enc, OPUS_SET_LSB_DEPTH(lsb));
    maxDataBytes = vbrs[ci] ? 4000 : bitrates[ci] * frameSize / (8 * Fs) + 1;
    if (maxDataBytes < 2) maxDataBytes = 2;
    if (maxDataBytes > 4000) maxDataBytes = 4000;
    for (f = 0; f < 6; f++) {
        int i, n;
        opus_uint32 rng = 0;
        for (i = 0; i < ch * frameSize; i++) {
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        }
        memset(buf, 0, sizeof(buf));
        n = opus_encode(enc, pcm, frameSize, buf, maxDataBytes);
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("X %d %d %d %d %d %d %d %d %d %d %d %d %u", app, Fs, ch, dur10, ci, fec, loss,
            signal, lsb, f, n, maxDataBytes, (unsigned)rng);
        if (n > 0) for (i = 0; i < n; i++) printf(" %02x", buf[i]);
        printf("\n");
    }
    opus_encoder_destroy(enc);
}

/* Explicit per-call packet budget (`max_data_bytes` of opus_encode), which is
   what the Go API expresses as WithMaxPacketBytes. The caps below bind for the
   given bitrate/frame size, so the C and Go budgets are identical (for CBR the
   Go encoder derives the same min(bitrate budget, cap)). */
static void run_cap_case(int app, int Fs, int ch, int dur10, int bitrate, int vbr, int cap) {
    int application = application_from_index(app);
    int frameSize = (int)((long long)Fs * dur10 / 10000);
    static opus_int16 pcm[2 * 5760];
    unsigned char buf[4001];
    int err = 0;
    int f;
    OpusEncoder *enc = opus_encoder_create(Fs, ch, application, &err);
    if (!enc || err != OPUS_OK) {
        printf("ENCERR %d\n", err);
        return;
    }
    opus_encoder_ctl(enc, OPUS_SET_BITRATE(bitrate));
    opus_encoder_ctl(enc, OPUS_SET_VBR(vbr));
    opus_encoder_ctl(enc, OPUS_SET_VBR_CONSTRAINT(1));
    opus_encoder_ctl(enc, OPUS_SET_COMPLEXITY(9));
    for (f = 0; f < 6; f++) {
        int i, n;
        opus_uint32 rng = 0;
        for (i = 0; i < ch * frameSize; i++) {
            pcm[i] = (opus_int16)((int)(rnd() % 65536) - 32768);
        }
        memset(buf, 0, sizeof(buf));
        n = opus_encode(enc, pcm, frameSize, buf, cap);
        opus_encoder_ctl(enc, OPUS_GET_FINAL_RANGE(&rng));
        printf("C %d %d %d %d %d %d %d %d %d %u", app, Fs, ch, dur10, bitrate, vbr, cap, f, n,
            (unsigned)rng);
        if (n > 0) for (i = 0; i < n; i++) printf(" %02x", buf[i]);
        printf("\n");
    }
    opus_encoder_destroy(enc);
}

int main(void) {
    static const int FsList[4] = {48000, 24000, 16000, 8000};
    static const int dur10List[3] = {25, 100, 200}; /* 2.5/10/20 ms */
    int app, fi, ch, di, ci;

    for (app = 0; app < 2; app++) {
        for (fi = 0; fi < 4; fi++) {
            for (ch = 1; ch <= 2; ch++) {
                for (di = 0; di < 3; di++) {
                    for (ci = 0; ci < 3; ci++) {
                        run_case(app, FsList[fi], ch, dur10List[di], ci);
                    }
                }
            }
        }
    }

    /* Long frames: 40 ms (2 sub-frames) and 120 ms (6 sub-frames). */
    {
        static const int FsLong[2] = {48000, 16000};
        static const int dur10Long[2] = {400, 1200};
        for (app = 0; app < 2; app++) {
            for (fi = 0; fi < 2; fi++) {
                for (ch = 1; ch <= 2; ch++) {
                    for (di = 0; di < 2; di++) {
                        for (ci = 1; ci < 3; ci++) {
                            run_case(app, FsLong[fi], ch, dur10Long[di], ci);
                        }
                    }
                }
            }
        }
    }

    /* Restricted SILK (SILK-only mode, 10-60 ms frames). */
    {
        static const int FsSilk[2] = {48000, 16000};
        static const int dur10Silk[3] = {100, 200, 600};
        for (fi = 0; fi < 2; fi++) {
            for (ch = 1; ch <= 2; ch++) {
                for (di = 0; di < 3; di++) {
                    for (ci = 0; ci < 3; ci++) {
                        run_case(2, FsSilk[fi], ch, dur10Silk[di], ci);
                    }
                }
            }
        }
        /* 120 ms -> 2 x 60 ms sub-frames packed by the repacketizer (VBR). */
        for (fi = 0; fi < 2; fi++) {
            for (ch = 1; ch <= 2; ch++) {
                run_case(2, FsSilk[fi], ch, 1200, 2);
            }
        }
    }
    /* Audio application: the mode (SILK-only or CELT-only) comes from the
       automatic mode selection. */
    run_case(3, 48000, 1, 200, 0);
    run_case(3, 48000, 1, 200, 1);
    run_case(3, 48000, 1, 200, 2);
    run_case(3, 48000, 2, 200, 2);
    run_case(3, 16000, 1, 200, 2);
    run_case(3, 48000, 1, 600, 2);
    /* Low rates make the Audio application choose SILK-only at 48 kHz. */
    run_case(3, 48000, 1, 200, 3);
    run_case(3, 48000, 2, 200, 3);
    run_case(3, 16000, 1, 200, 3);
    run_case(3, 48000, 1, 600, 3);
    run_case(3, 48000, 1, 100, 3);
    /* VoIP application (variable high-pass cutoff). */
    run_case(4, 48000, 1, 200, 3);
    run_case(4, 16000, 1, 200, 3);
    run_case(4, 48000, 1, 600, 3);
    run_case(4, 48000, 1, 100, 3);
    run_case(4, 48000, 2, 200, 3);
    run_case(4, 16000, 2, 200, 3);
    /* Hybrid: SILK on the low band, CELT above WB. */
    run_case(4, 48000, 1, 200, 2);
    run_case(4, 48000, 2, 200, 2);
    run_case(4, 48000, 1, 600, 2);
    run_case(4, 48000, 1, 100, 2);
    run_case(4, 24000, 1, 200, 2);
    run_case(4, 24000, 2, 200, 2);
    /* Mode transitions (SILK<->CELT) with redundancy frames. */
    run_switch_case(3, 48000, 1, 200, 12000, 64000);
    run_switch_case(3, 48000, 1, 200, 64000, 12000);
    run_switch_case(3, 48000, 2, 200, 12000, 64000);
    run_switch_case(3, 16000, 2, 200, 12000, 64000);
    run_switch_case(3, 24000, 1, 200, 12000, 64000);
    run_switch_case(3, 48000, 1, 100, 12000, 64000);
    run_switch_case(4, 48000, 1, 200, 12000, 64000);
    /* OPUS_RESET_STATE halfway through the run. */
    run_case_ex(0, 48000, 2, 200, 2, 3);
    run_case_ex(2, 16000, 1, 200, 2, 3);
    run_case_ex(2, 16000, 2, 600, 1, 3);
    run_case_ex(2, 48000, 1, 200, 2, 3);
    /* Previously unverified combinations: hybrid CBR, hybrid 40 ms and
       restricted SILK 48 kHz CBR at 120 ms. */
    run_case(4, 48000, 1, 200, 1);
    run_case(4, 48000, 1, 400, 2);
    run_case(2, 48000, 1, 1200, 1);
    /* Forced modes (OPUS_SET_FORCE_MODE): constant and mid-stream switches. */
    run_force_case(3, 48000, 1, 200, 2, 1000, 0);
    run_force_case(3, 48000, 1, 200, 2, 1001, 0);
    run_force_case(4, 48000, 1, 200, 2, 1002, 0);
    run_force_case(3, 48000, 2, 200, 2, 1002, 0);
    run_force_case(3, 16000, 1, 200, 2, 1002, 0);
    run_force_case(3, 48000, 1, 200, 2, 1000, 1002);
    /* DTX: generalized DTX (VBR and CBR) and the SILK-internal DTX path. */
    run_dtx_case(3, 48000, 1, 200, 2, 20, 5);
    run_dtx_case(3, 48000, 1, 200, 1, 20, 5);
    run_dtx_case(4, 16000, 1, 200, 0, 20, 5);
    /* In-band FEC, signal hints and LSB depth. */
    run_ctl_case(3, 48000, 1, 200, 2, 1, 20, 0, 0);
    run_ctl_case(4, 16000, 1, 200, 2, 1, 30, 0, 0);
    run_ctl_case(3, 48000, 2, 200, 2, 1, 10, 0, 0);
    run_ctl_case(3, 48000, 1, 200, 2, 0, 0, 3001, 0);
    run_ctl_case(3, 48000, 1, 200, 2, 0, 0, 3002, 0);
    run_ctl_case(4, 48000, 1, 200, 3, 0, 0, 3002, 0);
    run_ctl_case(3, 48000, 1, 200, 2, 0, 0, 0, 8);
    run_ctl_case(3, 48000, 1, 100, 2, 0, 0, 0, 8);
    run_ctl_case(0, 48000, 1, 200, 2, 0, 0, 0, 8);
    /* Frame durations that the main matrix does not cover. */
    run_case(0, 48000, 1, 50, 1);
    run_case(0, 48000, 2, 50, 2);
    run_case(0, 48000, 1, 800, 1);
    run_case(0, 48000, 2, 800, 2);
    run_case(0, 48000, 1, 1000, 1);
    run_case(0, 48000, 2, 1000, 2);
    run_case(1, 48000, 2, 800, 2);
    /* 12 kHz API rate, which the main matrix skips. */
    run_case(0, 12000, 1, 200, 1);
    run_case(0, 12000, 2, 200, 2);
    run_case(2, 12000, 1, 200, 2);
    run_case(3, 12000, 1, 200, 2);
    run_case(4, 12000, 2, 100, 2);
    /* Explicit packet budget (max_data_bytes) below the natural size. */
    run_cap_case(0, 48000, 2, 600, 512000, 1, 1500);
    run_cap_case(0, 48000, 2, 600, 512000, 0, 1500);
    run_cap_case(0, 48000, 1, 200, 128000, 1, 500);
    run_cap_case(0, 48000, 2, 200, 256000, 0, 600);
    run_cap_case(0, 48000, 1, 200, 64000, 1, 40);
    run_cap_case(3, 48000, 2, 600, 256000, 1, 1500);
    return 0;
}
