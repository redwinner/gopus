/*
 * Golden reference generator for the CELT encoder PVQ path (alg_quant in
 * internal/celt/vq.go), the pitch prefilter (run_prefilter) and the transient
 * and TF analyses (transient_analysis / tf_analysis), all in
 * internal/celt/celt_encoder.go.
 *
 * Build (from the repo root, after configuring thirdparty/opus with
 * -DCMAKE_C_FLAGS="-ffp-contract=off -include stdio.h" into build-nofma):
 *
 *   clang -O2 -ffp-contract=off -DVAR_ARRAYS -DHAVE_ALLOCA_H -DOPUS_BUILD \
 *     -o /tmp/celt_enc_harness tools/silkgen/celt_enc_harness.c \
 *     -Ithirdparty/opus/include -Ithirdparty/opus/celt \
 *     -Ithirdparty/opus/silk -Ithirdparty/opus -Ithirdparty/opus/build-nofma \
 *     thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/celt_enc_harness \
 *     > src/internal/celt/testdata/celt_enc_golden.txt
 *   /tmp/celt_enc_harness prefilter \
 *     > src/internal/celt/testdata/celt_prefilter_golden.txt
 *   /tmp/celt_enc_harness analysis \
 *     > src/internal/celt/testdata/celt_analysis_golden.txt
 *   /tmp/celt_enc_harness encode \
 *     > src/internal/celt/testdata/celt_encode_golden.txt
 *   /tmp/celt_enc_harness fft \
 *     > src/internal/celt/testdata/celt_fft_golden.txt
 *
 * Compared verbatim by the tests in src/internal/celt/enc_golden_test.go and
 * src/internal/celt/fft_golden_test.go.
 */
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include <stdlib.h>
/* Declare celt_encoder.c's translation unit before the first header that
   pulls in opus_custom.h, so that the custom-API declarations line up. */
#define CELT_ENCODER_C
#include "arch.h"
#include "entenc.h"
#include "vq.h"
#include "bands.h"
#include "celt.h"
#include "mdct.h"
#include "kiss_fft.h"
#include "modes.h"
#include "rate.h"
#include "quant_bands.h"
#include "celt.h"
#include "mdct.h"
#include "kiss_fft.h"
/* run_prefilter is static; including the translation unit makes it reachable.
   Keep ENABLE_QEXT off: the Go port mirrors the non-QEXT build. */
#ifdef ENABLE_QEXT
#error "the golden harness assumes a non-QEXT build"
#endif
#include "celt_encoder.c"
#include "kiss_fft.c"

/* Largest number of pulses whose PVQ table entry exists for a band of N bins. */
static int max_safe_k(int N){
  static const int rowLen[15] = {176,175,174,173,172,171,90,47,29,19,14,8,6,3,15};
  int best = 0;
  for (int K = 1; K <= 128; K++) {
    int lo = N < K+1 ? N : K+1, hi = N < K+1 ? K+1 : N;
    if (lo > 14 || hi >= rowLen[lo]) break;
    best = K;
  }
  return best;
}

static uint32_t u = 0x5EEDBEEFu;
static uint32_t rnd(void){ u = u*1664525u + 1013904223u; return u; }
static float frand(void){ return (float)((int)(rnd()%2001)-1000)/1000.0f; }

static uint32_t fbits(float f){ uint32_t b; memcpy(&b,&f,4); return b; }

/* FNV-1a over the bit patterns of a float buffer, for compact goldens. */
static uint32_t fhash(const float *v, int n){
  uint32_t h = 2166136261u;
  for (int i = 0; i < n; i++) { h = (h ^ fbits(v[i])) * 16777619u; }
  return h;
}

int main(int argc, char **argv){
  int prefilterOnly = argc > 1 && strcmp(argv[1], "prefilter") == 0;
  int analysisOnly = argc > 1 && strcmp(argv[1], "analysis") == 0;
  int encodeOnly = argc > 1 && strcmp(argv[1], "encode") == 0;
  int fftOnly = argc > 1 && strcmp(argv[1], "fft") == 0;
  if (!prefilterOnly && !analysisOnly && !encodeOnly && !fftOnly) {
  static const int Ns[] = {2, 4, 8, 16, 32, 64, 128};
  static const int Ks[] = {1, 2, 4, 8, 16, 32};
  for(int ni = 0; ni < (int)(sizeof(Ns)/sizeof(Ns[0])); ni++){
    int N = Ns[ni];
    for(int ki = 0; ki < (int)(sizeof(Ks)/sizeof(Ks[0])); ki++){
      int K = Ks[ki];
      if (K > 4*N) continue;
      /* Only test combinations the PVQ table actually tabulates: row
         min(N,K+1) must be one of the 15 rows and cover column max(N,K+1). */
      {
        static const int rowLen[15] = {176,175,174,173,172,171,90,47,29,19,14,8,6,3,15};
        int lo = N < K+1 ? N : K+1;
        int hi = N < K+1 ? K+1 : N;
        if (lo > 14 || hi >= rowLen[lo]) continue;
      }
      for(int spread = 1; spread <= 3; spread++){
        for(int B = 1; B <= 3; B++){
          if (N % B) continue;
          if (B > 1 && N < 8) continue;
          for(int it = 0; it < 2; it++){
            celt_norm X[256];
            int silence = (it == 1) && (ki == 0);
            float norm = 0.0f;
            for(int i = 0; i < N; i++){
              X[i] = silence ? 0.0f : frand();
              norm += X[i]*X[i];
            }
            /* normalise to unit length, like quant_band does */
            if (norm > 0.0f) {
              float g = 1.0f/(float)sqrt((double)norm);
              for(int i = 0; i < N; i++) X[i] = g*X[i];
            }
            unsigned char buf[4096];
            memset(buf, 0, sizeof(buf));
            ec_enc enc;
            ec_enc_init(&enc, buf, sizeof(buf));
            unsigned mask = alg_quant(X, N, K, spread, B, &enc, 1.0f, 1, 0);
            ec_enc_done(&enc);
            printf("A %d %d %d %d %d %u %d %d", N, K, spread, B, it, mask,
                (int)(enc.offs + enc.end_offs), ec_tell(&enc));
            for(int i = 0; i < (int)(enc.offs + enc.end_offs); i++) printf(" %02x", buf[i]);
            for(int i = 0; i < N; i++) printf(" %08x", fbits(X[i]));
            printf("\n");
          }
        }
      }
    }
  }
  /* stereo_itheta */
  for (int st = 0; st <= 1; st++) {
    for (int N = 2; N <= 32; N *= 2) {
      for (int it = 0; it < 3; it++) {
        celt_norm X[32], Y[32];
        float norm = 0.0f;
        for (int i = 0; i < N; i++) { X[i] = frand(); Y[i] = frand(); norm += X[i]*X[i]; }
        if (it == 2) { for (int i = 0; i < N; i++) Y[i] = X[i]; }
        printf("I %d %d %d %d", st, N, it, stereo_itheta(X, Y, st, N, 0));
        for (int i = 0; i < N; i++) printf(" %08x %08x", fbits(X[i]), fbits(Y[i]));
        printf("\n");
      }
    }
  }

  /* Table spot-check: twiddles, trig, window, and the FFT scale. */
  {
    int err4 = 0;
    const CELTMode *m = opus_custom_mode_create(48000, 960, &err4);
    for (int sh = 0; sh < 4; sh++) {
      const kiss_fft_state *st = m->mdct.kfft[sh];
      printf("T%d %d %d %08x", sh, st->nfft, (int)st->shift, fbits(st->scale));
      for (int i = 0; i < 8; i++) printf(" %08x", fbits(st->twiddles[i].r));
      for (int i = 0; i < 8; i++) printf(" %08x", fbits(st->twiddles[i].i));
      for (int i = 0; i < 8; i++) printf(" %d", (int)st->bitrev[i]);
      printf("\n");
    }
    printf("TR %d", (int)m->mdct.n);
    for (int i = 0; i < 12; i++) printf(" %08x", fbits(m->mdct.trig[i]));
    printf("\n");
    printf("TW %d", m->overlap);
    for (int i = 0; i < 12; i++) printf(" %08x", fbits(m->window[i]));
    printf("\n");
  }

  /* Pre-emphasis -> MDCT -> band energies -> normalise -> log2 */
  {
    int err3 = 0;
    const CELTMode *m = opus_custom_mode_create(48000, 960, &err3);
    int nb = m->nbEBands;
    for (int LM = 0; LM <= 3; LM++) {
      for (int C = 1; C <= 2; C++) {
        for (int CC = C; CC <= C; CC++) {
          int M = 1 << LM;
          int N = m->shortMdctSize << LM;
          int up = 1;
          static celt_sig inp[4*2048], freq[4*2048];
          static celt_norm Xn[4*2048];
          static celt_ener bandE[128];
          static celt_glog bandLogE[128];
          static float pcm[4*2048];
          memset(inp, 0, sizeof(inp));
          memset(freq, 0, sizeof(freq));
          memset(Xn, 0, sizeof(Xn));
          memset(bandE, 0, sizeof(bandE));
          for (int i = 0; i < C*N+2*m->overlap; i++) pcm[i] = frand();
          celt_sig mem = 0.0f;
          celt_preemphasis(pcm, inp, N, C, up, m->preemph, &mem, 1);
          printf("E0 %d %d %08x", LM, C, fbits(mem));
          for (int i = 0; i < N; i++) printf(" %08x", fbits(inp[i]));
          printf("\n");
          /* MDCT chain: compared numerically (tolerance) by the Go test. */
          {
            int Bx = 1;
            int Nx = m->shortMdctSize << LM;
            int shiftx = m->maxLM - LM;
            for (int c = 0; c < CC; c++)
              for (int b = 0; b < Bx; b++)
                clt_mdct_forward(&m->mdct, inp+c*(Bx*Nx+m->overlap)+b*Nx,
                                 freq+b+c*Nx*Bx, m->window, m->overlap, shiftx, Bx, 0);
            if (CC == 2 && C == 1)
              for (int i = 0; i < Bx*Nx; i++) freq[i] = 0.5f*freq[i] + 0.5f*freq[Bx*Nx+i];
          }
          printf("E1 %d %d", LM, C);
          for (int i = 0; i < C*N; i++) printf(" %08x", fbits(freq[i]));
          printf("\n");
          compute_band_energies(m, freq, bandE, m->effEBands, C, LM, 0);
          printf("E2 %d %d", LM, C);
          for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(bandE[i]));
          printf("\n");
          normalise_bands(m, freq, Xn, bandE, m->effEBands, C, M);
          printf("E3 %d %d", LM, C);
          for (int i = 0; i < C*N; i++) printf(" %08x", fbits(Xn[i]));
          printf("\n");
          amp2Log2(m, m->effEBands, nb, bandE, bandLogE, C);
          printf("E4 %d %d", LM, C);
          for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(bandLogE[i]));
          printf("\n");
        }
      }
    }
  }

  /* Coarse / fine / finalise energy encoding */
  {
    int err2 = 0;
    const CELTMode *m = opus_custom_mode_create(48000, 960, &err2);
    int nb = m->nbEBands;
    for (int LM = 0; LM <= 3; LM++) {
      for (int C = 1; C <= 2; C++) {
        for (int intra = 0; intra <= 1; intra++) {
          for (int twoPass = 0; twoPass <= 1; twoPass++) {
            celt_glog eB[128], oldE[128], err[128];
            for (int i = 0; i < C*nb; i++) {
              eB[i] = 10.0f*frand();
              oldE[i] = 20.0f*frand() - 10.0f;
              err[i] = 0.0f;
            }
            celt_glog delayedIntra = 5.0f;
            unsigned char buf[1275];
            memset(buf, 0, sizeof(buf));
            ec_enc enc;
            ec_enc_init(&enc, buf, sizeof(buf));
            quant_coarse_energy(m, 0, nb, nb, eB, oldE, 8*60, err, &enc, C, LM, 60,
                intra, &delayedIntra, twoPass, 10, 0);
            ec_enc_done(&enc);
            int nbts = (int)(enc.offs + enc.end_offs);
            printf("N %d %d %d %d %d %d %08x", LM, C, intra, twoPass, ec_tell(&enc), nbts,
                fbits(delayedIntra));
            for (int i = 0; i < nbts; i++) printf(" %02x", buf[i]);
            for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(oldE[i]));
            for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(err[i]));
            printf("\n");

            /* fine energy on the same state */
            int extraQ[64], prevQ[64];
            celt_glog errF[128], oldF[128];
            for (int i = 0; i < C*nb; i++) { errF[i] = frand()*0.5f; oldF[i] = oldE[i]; }
            for (int i = 0; i < nb; i++) { extraQ[i] = (int)(rnd()%7); prevQ[i] = (int)(rnd()%4); }
            memset(buf, 0, sizeof(buf));
            ec_enc_init(&enc, buf, sizeof(buf));
            quant_fine_energy(m, 0, nb, oldF, errF, prevQ, extraQ, &enc, C);
            ec_enc_done(&enc);
            nbts = (int)(enc.offs + enc.end_offs);
            printf("F %d %d %d %d", LM, C, ec_tell(&enc), nbts);
            for (int i = 0; i < nbts; i++) printf(" %02x", buf[i]);
            for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(oldF[i]));
            for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(errF[i]));
            printf("\n");

            /* finalise */
            int fineQ[64], fineP[64];
            for (int i = 0; i < nb; i++) { fineQ[i] = (int)(rnd()%9); fineP[i] = (int)(rnd()%2); }
            for (int i = 0; i < C*nb; i++) errF[i] = frand()*0.5f;
            memset(buf, 0, sizeof(buf));
            ec_enc_init(&enc, buf, sizeof(buf));
            quant_energy_finalise(m, 0, nb, oldF, errF, fineQ, fineP, 40, &enc, C);
            ec_enc_done(&enc);
            nbts = (int)(enc.offs + enc.end_offs);
            printf("Z %d %d %d %d", LM, C, ec_tell(&enc), nbts);
            for (int i = 0; i < nbts; i++) printf(" %02x", buf[i]);
            for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(oldF[i]));
            for (int i = 0; i < C*nb; i++) printf(" %08x", fbits(errF[i]));
            printf("\n");
          }
        }
      }
    }
  }

  /* quant_all_bands, encoder direction */
  {
    int err = 0;
    const CELTMode *m = opus_custom_mode_create(48000, 960, &err);
    if (!m) { printf("MODEERR %d\n", err); return 1; }
    int nb = m->nbEBands;
    int full = m->eBands[nb];
    for (int LM = 0; LM <= 3; LM++) {
      int M = 1 << LM;
      /* Only the mono path is verified so far: the stereo quantisation still
         diverges by one bit (see .comate/specs/celt-encoder/tasks.md, 3.4). */
      for (int stereo = 0; stereo <= 1; stereo++) {
        for (int ds = 0; ds <= 1; ds++) {
          if (ds && !stereo) continue;
          for (int spread = 1; spread <= 3; spread++) {
            for (int it = 0; it < 2; it++) {
              int C = stereo ? 2 : 1;
              celt_norm *X = (celt_norm*)calloc(M*full, sizeof(celt_norm));
              celt_norm *Y = stereo ? (celt_norm*)calloc(M*full, sizeof(celt_norm)) : NULL;
              celt_ener bandE[64];
              int pulses[64];
              int tfRes[64];
              unsigned char cm[64*2];
              /* fill bands with unit-norm random vectors */
              for (int ch = 0; ch < C; ch++) {
                celt_norm *B = ch ? Y : X;
                for (int i = 0; i < nb; i++) {
                  int N = M*(m->eBands[i+1]-m->eBands[i]);
                  celt_norm *b = B + M*m->eBands[i];
                  float norm = 0.0f;
                  for (int j = 0; j < N; j++) {
                    b[j] = frand();
                    if (it == 0 || ch == 0)
                      norm += b[j]*b[j];
                  }
                  if (it == 1 && ch == 1) {
                    /* correlated with mid, like a real stereo pair */
                    for (int j = 0; j < N; j++) b[j] = X[M*m->eBands[i]+j]*0.5f + b[j]*0.5f;
                    norm = 0.0f;
                    for (int j = 0; j < N; j++) norm += b[j]*b[j];
                  }
                  if (norm > 0.0f) {
                    float g = 1.0f/(float)sqrt((double)norm);
                    for (int j = 0; j < N; j++) b[j] *= g;
                  }
                }
              }
              for (int i = 0; i < 2*nb; i++) bandE[i] = 0.1f + 0.01f*(float)(i%7);
              int totalBits = 0;
              for (int i = 0; i < nb; i++) {
                int N = M*(m->eBands[i+1]-m->eBands[i]);
                int kt = 1 + (i % 4) + (LM >= 2 ? 2 : 0);
                if (kt > max_safe_k(N)) kt = max_safe_k(N);
                pulses[i] = pulses2bits((CELTMode*)m, i, LM, kt);
                totalBits += pulses[i];
                tfRes[i] = 0;
              }
              totalBits += 8*M;
              /* 1275 bytes: the theta-RDO path snapshots the whole remaining
                 encoder buffer, which real CELT always sizes like this. */
              unsigned char buf[1275];
              memset(buf, 0, sizeof(buf));
              ec_enc enc;
              ec_enc_init(&enc, buf, sizeof(buf));
              opus_uint32 seed = 12345u + (opus_uint32)(LM*7 + stereo*3 + spread);
              memset(cm, 0, sizeof(cm));
              quant_all_bands(1, m, 0, nb, X, Y, cm, bandE, pulses, 0, spread, ds, nb, tfRes,
                  totalBits, 0, &enc, LM, nb, &seed, 10, 0, 0);
              ec_enc_done(&enc);
              int nbytes = (int)(enc.offs + enc.end_offs);
              printf("Q %d %d %d %d %d %d %d", LM, stereo, ds, spread, it, ec_tell(&enc), nbytes);
              for (int i = 0; i < nbytes; i++) printf(" %02x", buf[i]);
              for (int i = 0; i < nb*C; i++) printf(" %d", cm[i]);
              for (int i = 0; i < M*full; i++) printf(" %08x", fbits(X[i]));
              if (stereo) for (int i = 0; i < M*full; i++) printf(" %08x", fbits(Y[i]));
              printf(" %u\n", seed);
              free(X); free(Y);
            }
          }
        }
      }
    }
  }
  /* run_prefilter, isolated. celt_encoder.c is included above so that the
     static function is reachable. The four scenarios cover the tone-detector
     branch, the pitch-search branch, the disabled branch, the loss-rate gain
     halvings, the bitrate thresholds, the continuity/gain threshold logic and
     the stereo cancel_pitch decision.

     Run with the "prefilter" argument to emit only this section, into
     testdata/celt_prefilter_golden.txt. The rng is reset so that the section
     does not depend on the cases above. */
  }
  if (analysisOnly) {
    int erra = 0;
    const CELTMode *ma = opus_custom_mode_create(48000, 960, &erra);
    if (!ma) { printf("MODEERR %d\n", erra); return 1; }
    int ov = ma->overlap;
    static const int LMs[3] = {0, 2, 3};
    /* transient_analysis: periodic background, an impulsive burst, and the
       low-frequency-tone bail-out. */
    static float tbase[320];
    u = 0x5EEDBEEFu;
    for (int i = 0; i < 320; i++) tbase[i] = frand();
    for (int li = 0; li < 3; li++) {
      int N = ma->shortMdctSize << LMs[li];
      int len = N + ov;
      for (int C = 1; C <= 2; C++) {
        for (int sc = 0; sc < 3; sc++) {
          for (int aw = 0; aw <= 1; aw++) {
            static celt_sig in[2*(960+120)];
            float amp = (sc == 1) ? 200.f : 2000.f;
            for (int c = 0; c < C; c++)
              for (int i = 0; i < len; i++) {
                float x = amp*tbase[(i + c*37)%320];
                /* sc 1: a burst in the last channel; sc 2: the same burst in
                   both channels but flagged as a low-frequency tone, which
                   must disable the transient. */
                int burst = (sc == 1 && c == C-1) || (sc == 2);
                if (burst && i >= len/2 && i < len/2 + 24)
                  x = x + 6000.f*((i & 1) ? -1.f : 1.f);
                in[c*len + i] = x;
              }
            float tf_estimate = 0;
            int tf_chan = 0, weak = 0;
            float tone_freq = (sc == 2) ? .02f : -1.f;
            float toneishness = (sc == 2) ? .99f : 0.f;
            int is_transient = transient_analysis(in, len, C, &tf_estimate, &tf_chan,
                aw, &weak, tone_freq, toneishness);
            printf("X %d %d %d %d %d %d %d %08x %08x\n", LMs[li], C, sc, aw,
                is_transient, weak, tf_chan, fbits(tf_estimate), fhash(in, C*len));
          }
        }
      }
    }
    /* tf_analysis: unit-norm spectra, several lambdas and tf_estimates. */
    static const int lens[2] = {21, 17};
    static const float tfs[2] = {0.f, .9f};
    static const int lambdas[2] = {80, 1024};
    for (int li = 0; li < 3; li++) {
      int LM = LMs[li];
      int N = ma->shortMdctSize << LM;
      for (int C = 1; C <= 2; C++) {
        for (int it = 0; it <= 1; it++) {
          for (int isTr = 0; isTr <= 1; isTr++) {
            for (int ti = 0; ti < 2; ti++) {
              for (int lb = 0; lb < 2; lb++) {
                for (int li2 = 0; li2 < 2; li2++) {
                  int len = lens[li2];
                  if (len > ma->effEBands) continue;
                  static celt_norm X[2*960];
                  memset(X, 0, sizeof(X));
                  for (int c = 0; c < C; c++)
                    for (int i = 0; i < ma->eBands[len] << LM; i++) {
                      X[c*N + i] = frand();
                      /* it 1: sparse spectrum (every third bin only). */
                      if (it == 1 && (i % 3) != 0) X[c*N + i] = 0;
                    }
                  /* normalise each band to unit norm, like normalise_bands */
                  for (int c = 0; c < C; c++)
                    for (int b = 0; b < len; b++) {
                      int n = (ma->eBands[b+1]-ma->eBands[b]) << LM;
                      float norm = 0;
                      for (int j = 0; j < n; j++) norm += X[c*N + (ma->eBands[b]<<LM) + j]*X[c*N + (ma->eBands[b]<<LM) + j];
                      if (norm > 0) {
                        float g = 1.f/(float)sqrt((double)norm);
                        for (int j = 0; j < n; j++) X[c*N + (ma->eBands[b]<<LM) + j] *= g;
                      }
                    }
                  int importance[64];
                  for (int i = 0; i < len; i++) importance[i] = 1 + (int)(rnd()%7);
                  int tf_res[64];
                  for (int i = 0; i < 64; i++) tf_res[i] = -7;
                  int tf_select = tf_analysis(ma, len, isTr, tf_res,
                      lambdas[lb], X, N, LM, tfs[ti], C-1, importance);
                  printf("Y %d %d %d %d %d %d %d %08x %08x", LM, C, it, isTr, ti, lb, li2,
                      fbits(tfs[ti]), fhash(X, C*N));
                  printf(" %d", tf_select);
                  for (int i = 0; i < len; i++) printf(" %d", tf_res[i]);
                  for (int i = 0; i < len; i++) printf(" %d", importance[i]);
                  printf("\n");
                }
              }
            }
          }
        }
      }
    }
    /* tone_detect: a periodic (tonal) signal, DC, white noise and a Nyquist
       alternation, each in mono and stereo. */
    u = 0x1234ABCDu;
    for (int li = 0; li < 3; li++) {
      int N = ma->shortMdctSize << LMs[li];
      int len = N + ov;
      for (int C = 1; C <= 2; C++) {
        for (int sc = 0; sc < 5; sc++) {
          static celt_sig in[2*(960+120)];
          for (int c = 0; c < C; c++)
            for (int i = 0; i < len; i++) {
              float v;
              switch (sc) {
                case 0: v = 3000.f*tbase[(i + c*37)%320]; break;
                case 1: v = 1000.f; break;
                case 2: v = 3000.f*frand(); break;
                case 3: v = 1000.f*((i & 1) ? -1.f : 1.f); break;
                /* ~2.4 kHz triangle wave: a well-behaved tone. */
                default: v = 3000.f*(fabsf((float)(i%20 - 10))/10.f - .5f); break;
              }
              in[c*len + i] = v;
            }
          opus_val32 toneishness = 0;
          opus_val16 tfreq = tone_detect(in, C, len, &toneishness, ma->Fs);
          printf("Z %d %d %d %08x %08x %08x\n", LMs[li], C, sc, fbits(tfreq),
              fbits(toneishness), fhash(in, C*len));
        }
      }
    }
    /* dynalloc_analysis: eight scenarios over the enable threshold, CBR /
       CVBR / VBR, transients, LFE, lsb depth, tone compensation and the
       analysis leak boost. */
    {
      static const int ebs[8] =      {10, 100, 400, 400, 400, 50, 50, 50};
      static const int vbrs[8] =     { 1,   1,   0,   1,   1,  1,  1,  1};
      static const int cvbrs[8] =    { 0,   0,   0,   1,   1,  0,  0,  0};
      static const int isTrs[8] =    { 0,   0,   0,   0,   1,  0,  0,  0};
      static const int lfes[8] =     { 0,   0,   0,   0,   0,  1,  0,  0};
      static const int lsbs[8] =     {24,  24,  24,  24,  24, 24, 16, 24};
      static const float toneish[8]= { 0,   0,   0,   0,   0,  0,  0, .995f};
      static const float tonefreqs[8]={-1,-1,   -1,  -1,  -1, -1, -1, .05f};
      static const int valids[8] =   { 0,   0,   0,   0,   0,  0,  1,  0};
      u = 0x2468ACE0u;
      for (int li = 0; li < 4; li++) {
        int LM = li;
        for (int C = 1; C <= 2; C++) {
          for (int sc = 0; sc < 8; sc++) {
            int nb = ma->nbEBands;
            int end = (sc & 1) ? ma->effEBands : 17;
            static celt_glog bandLogE[2*21], bandLogE2[2*21], oldBandE[2*21];
            static celt_glog surround[2*21];
            int offsets[21], importance[21], spread_weight[21];
            AnalysisInfo an;
            memset(&an, 0, sizeof(an));
            an.valid = valids[sc];
            for (int i = 0; i < 19; i++) an.leak_boost[i] = (unsigned char)((i*7 + 3) & 63);
            for (int i = 0; i < C*nb; i++) {
              bandLogE[i]  = 30.f*frand() - 15.f;
              bandLogE2[i] = 30.f*frand() - 15.f;
              oldBandE[i]  = 30.f*frand() - 15.f;
            }
            memset(surround, 0, sizeof(surround));
            for (int i = 0; i < 21; i++) { offsets[i] = -9; importance[i] = -9; spread_weight[i] = -9; }
            opus_int32 tot_boost = 0;
            celt_glog maxDepth = dynalloc_analysis(bandLogE, bandLogE2, oldBandE, nb, 0, end,
                C, offsets, lsbs[sc], ma->logN, isTrs[sc], vbrs[sc], cvbrs[sc], ma->eBands,
                LM, ebs[sc], &tot_boost, lfes[sc], surround, &an, importance, spread_weight,
                tonefreqs[sc], toneish[sc]);
            printf("W %d %d %d %d %08x %d %08x %08x %08x", LM, C, sc, end, fbits(maxDepth),
                tot_boost, fhash(bandLogE, C*nb), fhash(bandLogE2, C*nb), fhash(oldBandE, C*nb));
            for (int i = 0; i < 21; i++) printf(" %d", offsets[i]);
            for (int i = 0; i < 21; i++) printf(" %d", importance[i]);
            for (int i = 0; i < 21; i++) printf(" %d", spread_weight[i]);
            printf("\n");
          }
        }
      }
    }
  }
  if (encodeOnly) {
    /* Full frame flow: celt_encode_with_ec on fixed PCM, CBR, several frame
       lengths, complexities and signal shapes. Frame 3 of scenario 2 is a
       transient, scenario 3 is silence. */
    int erre = 0;
    const CELTMode *me = opus_custom_mode_create(48000, 960, &erre);
    if (!me) { printf("MODEERR %d\n", erre); return 1; }
    static const int LMs[3] = {0, 2, 3};
    static const int comps[2] = {5, 10};
    u = 0x0BADF00Du;
    for (int li = 0; li < 3; li++) {
      int LM = LMs[li];
      int frameSize = me->shortMdctSize << LM;
      for (int C = 1; C <= 2; C++) {
        for (int ci = 0; ci < 2; ci++) {
          for (int sc = 0; sc < 4; sc++) {
            int nbytes = 12 << LM;
            CELTEncoder *st = (CELTEncoder*)calloc(1, (size_t)celt_encoder_get_size(C));
            if (!st) { printf("ENCERR\n"); return 1; }
            if (celt_encoder_init(st, 48000, C, 0) != OPUS_OK) { printf("INITERR\n"); return 1; }
            st->complexity = comps[ci];
            st->bitrate = OPUS_BITRATE_MAX;
            st->vbr = 0;
            static float pcm[2*960];
            for (int f = 0; f < 8; f++) {
              for (int c = 0; c < C; c++)
                for (int i = 0; i < frameSize; i++) {
                  float v;
                  switch (sc) {
                    case 0: v = .2f*frand(); break;
                    case 1: v = .3f*(fabsf((float)((i + f*7)%40 - 20))/20.f - .5f); break;
                    case 2: v = (f == 3) ? .8f*frand() : .001f*frand(); break;
                    default: v = 0.f; break;
                  }
                  pcm[c*frameSize + i] = v;
                }
              unsigned char buf[1275];
              memset(buf, 0, sizeof(buf));
              int n = celt_encode_with_ec(st, pcm, frameSize, buf, nbytes, NULL);
              printf("P %d %d %d %d %d %d %u %d", LM, C, comps[ci], sc, f, n, (unsigned)st->rng, nbytes);
              /* Encoder state after the frame, for divergence localisation. */
              printf(" %d %d %d %d %d %08x %d %08x %d %d",
                  st->lastCodedBands, st->intensity, st->spread_decision, st->tapset_decision,
                  st->prefilter_period, fbits(st->prefilter_gain), st->consec_transient,
                  fbits(st->delayedIntra), (int)st->vbr_offset, (int)st->tonal_average);
              {
                celt_glog *obE = (celt_glog*)(st->in_mem + C*(st->mode->overlap + COMBFILTER_MAXPERIOD));
                printf(" %08x", fhash(obE, C*st->mode->nbEBands));
              }
              if (n > 0) for (int i = 0; i < n; i++) printf(" %02x", buf[i]);
              printf("\n");
            }
            free(st);
          }
        }
      }
    }
  }
  if (fftOnly) {
    /* Forward complex FFT, one line per stage: the input after bitrev/scale,
       then the output of each butterfly. Enough to bisect a numeric
       difference down to a single butterfly. */
    int errf = 0;
    const CELTMode *mf = opus_custom_mode_create(48000, 960, &errf);
    if (!mf) { printf("MODEERR %d\n", errf); return 1; }
    u = 0xC0FFEE01u;
    for (int sh = 0; sh < 4; sh++) {
      const kiss_fft_state *st = mf->mdct.kfft[sh];
      int nfft = st->nfft;
      static kiss_fft_cpx fin[960], fout[960];
      for (int i = 0; i < nfft; i++) { fin[i].r = frand(); fin[i].i = frand(); }
      for (int i = 0; i < nfft; i++) {
        kiss_fft_cpx x = fin[i];
        fout[st->bitrev[i]].r = x.r*st->scale;
        fout[st->bitrev[i]].i = x.i*st->scale;
      }
      printf("G %d 0 %08x", sh, fhash((const float*)fout, 2*nfft));
      if (nfft <= 120) for (int i = 0; i < nfft; i++) printf(" %08x %08x", fbits(fout[i].r), fbits(fout[i].i));
      printf("\n");
      {
        int fstride[MAXFACTORS];
        int L = 0, m;
        fstride[0] = 1;
        do {
          int p = st->factors[2*L];
          m = st->factors[2*L+1];
          fstride[L+1] = fstride[L]*p;
          L++;
        } while (m != 1);
        m = st->factors[2*L-1];
        for (int i = L-1; i >= 0; i--) {
          int m2 = (i != 0) ? st->factors[2*i-1] : 1;
          int kind = st->factors[2*i];
          switch (kind) {
            case 2: kf_bfly2(fout, m, fstride[i]); break;
            case 4: kf_bfly4(fout, fstride[i]<<((st->shift>0)?st->shift:0), st, m, fstride[i], m2); break;
            case 3: kf_bfly3(fout, fstride[i]<<((st->shift>0)?st->shift:0), st, m, fstride[i], m2); break;
            case 5: kf_bfly5(fout, fstride[i]<<((st->shift>0)?st->shift:0), st, m, fstride[i], m2); break;
          }
          printf("G %d %d %08x", sh, L-i, fhash((const float*)fout, 2*nfft));
          if (nfft <= 120) for (int j = 0; j < nfft; j++) printf(" %08x %08x", fbits(fout[j].r), fbits(fout[j].i));
          printf("\n");
          m = m2;
        }
      }
    }
  }
  if (prefilterOnly) {
    int errp = 0;
    u = 0x5EEDBEEFu;
    const CELTMode *mp = opus_custom_mode_create(48000, 960, &errp);
    if (!mp) { printf("MODEERR %d\n", errp); return 1; }
    int ov = mp->overlap;
    static const int LMs[2] = {0, 3};
    static const int prevPeriods[4] = {0, 320, 200, 480};
    static const float prevGains[4] = {0.f, .5f, .3f, .7f};
    static const int tapsets[4] = {0, 1, 2, 0};
    static const int lossRates[4] = {0, 3, 5, 9};
    static const float tfEstimates[4] = {.1f, .5f, .9f, .99f};
    static const int nbs[4] = {100, 60, 40, 10};
    static const float toneishs[4] = {0.f, 0.f, .995f, .99f};
    static const float toneFreqs[4] = {-1.f, -1.f, .05f, .006f};
    static const int valids[4] = {0, 1, 1, 0};
    static const float ratios[4] = {1.f, 1.1f, .9f, 1.f};
    static float raw[320], base[320];
    for (int i = 0; i < 320; i++) raw[i] = frand();
    /* Smooth the period so that the 3-tap comb filter can actually remove
       energy: a white periodic signal has too much high-frequency content. */
    for (int i = 0; i < 320; i++)
      base[i] = .25f*(raw[(i+319)%320] + raw[(i+1)%320]) + .5f*raw[i];
    for (int li = 0; li < 2; li++) {
      int N = mp->shortMdctSize << LMs[li];
      for (int CC = 1; CC <= 2; CC++) {
        for (int en = 0; en <= 1; en++) {
          for (int sc = 0; sc < 4; sc++) {
            static celt_sig in[2*(960+120)];
            /* Production-sized allocation: in_mem is followed by the
               prefilter history in the same block. The custom-API create
               helpers are not compiled in this build, so do it by hand. */
            CELTEncoder *st = (CELTEncoder*)calloc(1, (size_t)celt_encoder_get_size(CC));
            if (!st) { printf("ENCERR\n"); return 1; }
            celt_sig *pfm = st->in_mem + CC*ov;
            st->mode = mp;
            for (int i = 0; i < CC*(N+ov); i++)
              in[i] = 3000.f*base[(1024+i)%320] + 60.f*frand();
            for (int i = 0; i < CC*COMBFILTER_MAXPERIOD; i++)
              pfm[i] = 3000.f*base[i%320];
            /* in_mem continues the prefilter history, as in production. */
            for (int c = 0; c < CC; c++)
              memcpy(st->in_mem + c*ov,
                     pfm + c*COMBFILTER_MAXPERIOD + COMBFILTER_MAXPERIOD - ov,
                     sizeof(celt_sig)*ov);
            st->arch = 0;
            st->complexity = 10;
            st->loss_rate = lossRates[sc];
            st->prefilter_period = prevPeriods[sc];
            st->prefilter_gain = prevGains[sc];
            st->prefilter_tapset = tapsets[sc];
            st->analysis.valid = valids[sc];
            st->analysis.tonality = .2f;
            st->analysis.max_pitch_ratio = ratios[sc];
            int pitch_index = 0, qg = 0;
            opus_val16 gain1 = 0;
            int pf_on = run_prefilter(st, in, pfm, CC, N, tapsets[sc],
                &pitch_index, &gain1, &qg, en, 10, tfEstimates[sc], nbs[sc],
                &st->analysis, toneFreqs[sc], toneishs[sc]);
            printf("R%d %d %d %d %d %08x %d %d", LMs[li], CC, en, sc,
                pitch_index, fbits(gain1), qg, pf_on);
            printf("\n");
            printf("RI %d %d %d %d", LMs[li], CC, en, sc);
            for (int i = 0; i < CC*(N+ov); i++) printf(" %08x", fbits(in[i]));
            printf("\n");
            printf("RM %d %d %d %d", LMs[li], CC, en, sc);
            for (int i = 0; i < CC*COMBFILTER_MAXPERIOD; i++) printf(" %08x", fbits(pfm[i]));
            printf("\n");
            printf("RS %d %d %d %d", LMs[li], CC, en, sc);
            for (int i = 0; i < CC*ov; i++) printf(" %08x", fbits(st->in_mem[i]));
            printf("\n");
            free(st);
          }
        }
      }
    }
  }
  return 0;
}
