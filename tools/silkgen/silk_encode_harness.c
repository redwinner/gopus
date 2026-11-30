/*
 * Golden reference generator for silk_Encode (internal/silk/enc_api.go).
 *
 * Build (from the repo root, after configuring thirdparty/opus with
 * -DCMAKE_C_FLAGS="-ffp-contract=off -include stdio.h" into build-nofma):
 *
 *   clang -O2 -o /tmp/silk_enc_harness tools/silkgen/silk_encode_harness.c \
 *     -Ithirdparty/opus/include -Ithirdparty/opus/silk \
 *     -Ithirdparty/opus/silk/float -Ithirdparty/opus/celt \
 *     -Ithirdparty/opus/build-nofma thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/silk_enc_harness > src/internal/silk/testdata/enc_api_golden.txt
 *
 * Compared verbatim by TestSilkEncodeGolden in
 * src/internal/silk/enc_api_test.go.
 */
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include "main.h"
#include "main_FLP.h"
#include "API.h"
#include "control.h"
#include "structs.h"

static uint32_t u = 0xDEADBEEFu;
static uint32_t rnd(void){ u = u*1664525u + 1013904223u; return u; }
static float frand(void){ return (float)((int)(rnd()%2001)-1000)/1000.0f; }

typedef struct {
  int fs, channels, payloadMs, bitrate, cbr, complexity, fec, dtx, loss;
  /* Hybrid-style extras: SILK's share of a hybrid packet. */
  int maxBits, canSwitch, minInt, desInt;
  /* Rate change from packet 5 on (0 = none). */
  int bitrateB;
} cfg_t;

static cfg_t cfgs[] = {
  { 8000, 1, 20, 10000, 1, 10, 0, 0, 0, 0, 0, 0, 0, 0 },
  { 16000, 1, 20, 24000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0 },
  { 16000, 1, 10, 20000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0 },
  { 16000, 2, 20, 32000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0 },
  { 16000, 1, 60, 20000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0 },
  { 48000, 1, 20, 48000, 0, 10, 0, 0, 0, 0, 0, 0, 0, 0 },
  { 16000, 1, 20, 24000, 0, 10, 1, 0, 10, 0, 0, 0, 0, 0 },
  { 16000, 1, 20, 24000, 0, 10, 0, 1, 0, 0, 0, 0, 0, 0 },
  /* SILK's share of a 48 kHz hybrid frame (see opus_encode_frame_native). */
  { 48000, 1, 20, 31300, 0, 9, 0, 0, 0, 5220, 0, 16000, 16000, 0 },
  /* Mid-stream rate change (as in a SILK/CELT mode transition). */
  { 48000, 1, 20, 12000, 0, 9, 0, 0, 0, 0, 0, 0, 0, 63600 },
};

static silk_encoder psEnc;
static silk_EncControlStruct encControl;

static void setup_control(cfg_t *c){
  memset(&encControl, 0, sizeof(encControl));
  encControl.nChannelsAPI = c->channels;
  encControl.nChannelsInternal = c->channels;
  encControl.API_sampleRate = c->fs;
  encControl.maxInternalSampleRate = 16000;
  encControl.minInternalSampleRate = c->minInt ? c->minInt : 8000;
  encControl.desiredInternalSampleRate = c->desInt ? c->desInt : ((c->fs == 8000) ? 8000 : 16000);
  encControl.payloadSize_ms = c->payloadMs;
  encControl.bitRate = c->bitrate;
  encControl.packetLossPercentage = c->loss;
  encControl.complexity = c->complexity;
  encControl.useInBandFEC = c->fec;
  encControl.useDRED = 0;
  encControl.useDTX = c->dtx;
  encControl.useCBR = c->cbr;
  encControl.maxBits = c->maxBits ? c->maxBits : 100000;
  encControl.toMono = 0;
  encControl.opusCanSwitch = c->canSwitch;
  encControl.reducedDependency = 0;
}

int main(void){
  static float samples[2 * 48000 / 1000 * 60];
  for(int ci = 0; ci < (int)(sizeof(cfgs)/sizeof(cfgs[0])); ci++){
    cfg_t *c = &cfgs[ci];
    setup_control(c);
    silk_InitEncoder(&psEnc, c->channels, 0, &encControl);
    setup_control(c);
    printf("C %d %d %d %d %d %d %d %d %d %d %d %d %d %d\n", c->fs, c->channels, c->payloadMs, c->bitrate,
        c->cbr, c->complexity, c->fec, c->dtx, c->loss, c->maxBits, c->canSwitch, c->minInt, c->desInt,
        c->bitrateB);

    int nSamples = c->fs / 1000 * c->payloadMs;
    float v = 0.0f;
    for(int pkt = 0; pkt < 10; pkt++){
      for(int i = 0; i < nSamples * c->channels; i++){
        if (c->dtx && pkt >= 5) {
          v = 0.0f;
          samples[i] = 0.0f;
        } else {
          v = 0.9f * v + 0.4f * frand();
          samples[i] = 0.2f * v;
        }
      }
      if (c->bitrateB && pkt >= 5) encControl.bitRate = c->bitrateB;
      unsigned char buf[1500];
      memset(buf, 0, sizeof(buf));
      ec_enc enc;
      ec_enc_init(&enc, buf, sizeof(buf));
      opus_int32 nBytesOut = 1500;
      int activity = 1;
      int ret = silk_Encode(&psEnc, &encControl, samples, nSamples, &enc, &nBytesOut, 0, activity);
      ec_enc_done(&enc);
      int n = (int)(enc.offs + enc.end_offs);
      printf("E %d %d %d %d %d %d %d %d %d", ci, pkt, ret, (int)nBytesOut, ec_tell(&enc),
          encControl.internalSampleRate, encControl.signalType, encControl.offset,
          encControl.stereoWidth_Q14);
      for(int i = 0; i < n; i++) printf(" %02x", buf[i]);
      printf("\n");
    }
  }

  /* prefill: 10 ms of audio, then regular packets */
  for(int pf = 1; pf <= 2; pf++){
    cfg_t *c = &cfgs[1];
    setup_control(c);
    silk_InitEncoder(&psEnc, c->channels, 0, &encControl);
    setup_control(c);
    printf("P %d %d %d %d\n", pf, c->fs, c->channels, c->payloadMs);
    float v = 0.0f;
    int nSamples = c->fs / 100 * 0 + c->fs / 100; /* 10 ms */
    for(int pkt = 0; pkt < 4; pkt++){
      int isPrefill = (pkt < 2);
      int n = isPrefill ? nSamples : c->fs / 1000 * c->payloadMs;
      for(int i = 0; i < n * c->channels; i++){
        v = 0.9f * v + 0.4f * frand();
        samples[i] = 0.2f * v;
      }
      if (c->bitrateB && pkt >= 5) encControl.bitRate = c->bitrateB;
      unsigned char buf[1500];
      memset(buf, 0, sizeof(buf));
      ec_enc enc;
      ec_enc_init(&enc, buf, sizeof(buf));
      opus_int32 nBytesOut = 1500;
      int ret = silk_Encode(&psEnc, &encControl, samples, n, &enc, &nBytesOut,
          isPrefill ? pf : 0, 1);
      ec_enc_done(&enc);
      int nb = (int)(enc.offs + enc.end_offs);
      printf("F %d %d %d %d %d %d %d %d", pf, pkt, ret, (int)nBytesOut, ec_tell(&enc),
          encControl.internalSampleRate, encControl.signalType, encControl.offset);
      for(int i = 0; i < nb; i++) printf(" %02x", buf[i]);
      printf("\n");
    }
  }
  return 0;
}
