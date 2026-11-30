/*
 * Golden reference generator for the tonality analysis (src/analysis.go, a
 * port of src/analysis.c + src/mlp.c).
 *
 * The analysis functions are static or would clash with the archive's
 * analysis.o, so this harness includes the translation unit directly (the same
 * trick tools/silkgen/celt_enc_harness.c uses) and drives run_analysis /
 * tonality_get_info exactly the way opus_encode_native does.
 *
 * Build (from the repo root):
 *
 *   clang -O2 -ffp-contract=off -std=gnu99 -arch arm64 \
 *     -DHAVE_CONFIG_H -DHAVE_LRINT -DHAVE_LRINTF -DVAR_ARRAYS \
 *     -DHAVE_ALLOCA_H -DOPUS_BUILD -DNDEBUG -DDISABLE_DEBUG_FLOAT \
 *     -o /tmp/analysis_harness tools/silkgen/analysis_harness.c \
 *     -Ithirdparty/opus/include -Ithirdparty/opus -Ithirdparty/opus/celt \
 *     -Ithirdparty/opus/src -Ithirdparty/opus/build-nofma \
 *     thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/analysis_harness > src/testdata/analysis_golden.txt
 *
 * Compared verbatim by TestAnalysisGolden in src/analysis_golden_test.go.
 */
#include <stdio.h>
#include <string.h>
#include <stdint.h>

#include "opus_custom.h"

/*
 * mlp.h is pulled in before analysis.c so that the recording macro below only
 * rewrites the call site in the analysis body, not the prototype.
 */
#include "mlp.h"

static float g_features[25];
static int g_have_features;

static void record_features(const AnalysisDenseLayer *layer, const float *in) {
    int i;
    /* Only the first layer takes the 25-element feature vector; the second
       call feeds rnn_state (24) and would clobber the recording. */
    if (layer->nb_inputs != 25) return;
    for (i = 0; i < 25; i++) g_features[i] = in[i];
    g_have_features = 1;
}

#define analysis_compute_dense(layer, output, input) \
    (record_features(layer, input), analysis_compute_dense(layer, output, input))

#include "analysis.c"

/* Bit pattern of a float, so the comparison is exact. */
static unsigned fb(float x) {
    union {
        float f;
        unsigned u;
    } v;
    v.f = x;
    return v.u;
}

#define MAX_FRAME 960

typedef struct {
    unsigned int u;
    unsigned int phase;
} siggen;

/*
 * Segment the run into silence, loud noise, a square tone and quiet noise so
 * that the silence, stationarity, tonality and bandwidth branches all get
 * exercised. Everything is integer arithmetic so the Go twin can reproduce it
 * exactly.
 */
static int16_t next_sample(siggen *g, int fs, int frameIndex) {
    int type;
    unsigned int r;
    int noise;
    int v;

    if (frameIndex < 4) {
        type = 0; /* digital silence */
    } else if (frameIndex < 20) {
        type = 1; /* loud noise */
    } else if (frameIndex < 30) {
        type = 2; /* 1.2 kHz square tone plus a little noise */
    } else {
        type = 3; /* quiet noise, exercises lowECount */
    }
    g->u = g->u * 1664525u + 1013904223u;
    r = g->u >> 16;
    noise = (int)r - 32768;
    if (type == 0) {
        v = 0;
    } else if (type == 1) {
        v = noise;
    } else if (type == 2) {
        int period = fs / 1200;
        int half = period / 2;
        unsigned int ph;
        if (period < 2) {
            period = 2;
            half = 1;
        }
        ph = g->phase % (unsigned int)period;
        g->phase = (g->phase + 1) % (unsigned int)period;
        v = (ph < (unsigned int)half) ? 12000 : -12000;
        v += noise / 16;
    } else {
        v = noise / 512 + ((g->phase++ & 256u) ? 3 : -3);
    }
    return (int16_t)v;
}

static void run_config(int cfg, int Fs, int C, int dur, int useFloat, int lsb, int seed) {
    TonalityAnalysisState st;
    AnalysisInfo info;
    const CELTMode *mode = opus_custom_mode_create(48000, 960, NULL);
    siggen g;
    int frameSize = Fs / dur;
    int nframes = 40;
    int f;
    static opus_int16 pcm16[2 * MAX_FRAME];
    static float pcmf[2 * MAX_FRAME];

    printf("C %d %d %d %d %d %d %d %d\n", cfg, Fs, C, dur, useFloat, lsb, nframes, seed);
    tonality_analysis_init(&st, Fs);
    g.u = (unsigned int)seed;
    g.phase = 0;
    for (f = 0; f < nframes; f++) {
        int i;
        int b;
        g_have_features = 0;
        for (i = 0; i < frameSize * C; i++) {
            int16_t s = next_sample(&g, Fs, f);
            pcm16[i] = s;
            pcmf[i] = (float)s * (1.f / 32768.f);
            if (f >= 4 && f < 20) {
                /* Push the float path past +-1 to reach the +6 dBFS clamp. */
                pcmf[i] *= 2.f;
            }
        }
        if (useFloat) {
            run_analysis(&st, mode, pcmf, frameSize, frameSize, 0, -2, C, Fs, lsb,
                         downmix_float, &info);
        } else {
            run_analysis(&st, mode, pcm16, frameSize, frameSize, 0, -2, C, Fs, lsb,
                         downmix_int, &info);
        }
        printf("A %d %d %d %08x %08x %08x %08x %08x %08x %08x %d %08x %08x",
               cfg, f, info.valid, fb(info.tonality), fb(info.tonality_slope),
               fb(info.noisiness), fb(info.activity), fb(info.music_prob),
               fb(info.music_prob_min), fb(info.music_prob_max), info.bandwidth,
               fb(info.activity_probability), fb(info.max_pitch_ratio));
        for (b = 0; b < LEAK_BANDS; b++) printf(" %u", (unsigned)info.leak_boost[b]);
        printf(" %d %d %d %d %d %d %d %d %08x %08x %08x %08x\n",
               st.count, st.E_count, st.write_pos, st.read_pos, st.read_subframe,
               st.analysis_offset, st.mem_fill, st.prev_bandwidth,
               fb(st.Etracker), fb(st.lowECount), fb(st.prev_tonality),
               fb(st.hp_ener_accum));
        /* MLP input vector, so a divergence can be traced to one feature. */
        if (g_have_features) {
            printf("F %d %d", cfg, f);
            for (i = 0; i < 25; i++) printf(" %08x", fb(g_features[i]));
            printf("\n");
        }
    }
}

int main(void) {
    static const int FsList[3] = {48000, 24000, 16000};
    static const int durList[3] = {400, 100, 50};
    int cfg = 0;
    int fi, ci, di;

    /* int16 path (downmix_int, lsb depth 16). */
    for (fi = 0; fi < 3; fi++) {
        for (ci = 1; ci <= 2; ci++) {
            for (di = 0; di < 3; di++) {
                run_config(cfg++, FsList[fi], ci, durList[di], 0, 16, 0x12345678);
            }
        }
    }
    /* float path (downmix_float, lsb depth 24, clamped input). */
    run_config(cfg++, 48000, 2, 50, 1, 24, 0x2468ace0);
    run_config(cfg++, 48000, 1, 100, 1, 24, 0x13572468);
    run_config(cfg++, 24000, 1, 100, 1, 24, 0x0badc0de);
    run_config(cfg++, 16000, 2, 400, 1, 24, 0xdeadbeef);
    return 0;
}
