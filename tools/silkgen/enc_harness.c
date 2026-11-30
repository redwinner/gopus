/*
 * Golden reference generator for the SILK encoder port (internal/silk).
 *
 * Build (from the repo root, after configuring thirdparty/opus with
 * -DCMAKE_C_FLAGS="-ffp-contract=off -include stdio.h" into build-nofma):
 *
 *   clang -O2 -o /tmp/enc_harness tools/silkgen/enc_harness.c \
 *     -Ithirdparty/opus/include -Ithirdparty/opus/silk \
 *     -Ithirdparty/opus/silk/float -Ithirdparty/opus/celt \
 *     -Ithirdparty/opus/build-nofma thirdparty/opus/build-nofma/libopus.a -lm
 *   /tmp/enc_harness > src/internal/silk/testdata/enc_golden.txt
 *
 * The reference library must be built with -ffp-contract=off: the Go port
 * forces single-rounded float32 multiplies (see mulF32) to match a scalar,
 * non-FMA C build. Integer paths are bit-exact regardless.
 *
 * Every line here is compared verbatim by TestEncGolden in
 * src/internal/silk/enc_golden_test.go.
 */
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include "main.h"
#include "main_FLP.h"
#include "SigProc_FLP.h"
#include "tables.h"

static uint32_t u = 0x12345678u;
static uint32_t rnd(void){ u = u*1664525u + 1013904223u; return u; }

/* float bit pattern, for bit-exact comparisons */
static uint32_t fbits(float f){ uint32_t b; memcpy(&b,&f,4); return b; }

static float frand(void){ return (float)((int)(rnd()%2001)-1000)/1000.0f; }

/* AR(1) correlated signal, to make the NLSF interpolation search meaningful */
static void ar1(silk_float *out, int n, silk_float rho){
  silk_float v = 0.0f;
  for(int i=0;i<n;i++){ v = rho*v + (1.0f-rho)*frand(); out[i] = v; }
}

static void dump_bytes(const unsigned char *b, int n){
  printf(" %d", n);
  for(int i=0;i<n;i++) printf(" %02x", b[i]);
}

/* Test 1: silk_encode_pulses (+ signs, shell) */
static void t_pulses(void){
  int cases[][3] = {{0,0,80},{0,0,160},{1,0,160},{2,0,160},{2,1,160},{2,0,240},{2,1,320},{1,1,320},{0,1,120},{2,0,120}};
  for(int ci=0; ci<(int)(sizeof(cases)/sizeof(cases[0])); ci++){
    int st = cases[ci][0], qo = cases[ci][1], fl = cases[ci][2];
    int8_t pulses[352]; memset(pulses,0,sizeof(pulses));
    for(int i=0;i<fl;i++){ int v=(int)(rnd()%17)-8; pulses[i]=(int8_t)v; }
    unsigned char buf[600]; memset(buf,0,sizeof(buf));
    ec_enc enc; ec_enc_init(&enc,buf,sizeof(buf));
    silk_encode_pulses(&enc, st, qo, pulses, fl);
    ec_enc_done(&enc);
    printf("P %d %d %d", st, qo, fl);
    dump_bytes(buf, (int)(enc.offs + enc.end_offs));
    printf(" %d\n", ec_tell(&enc));
  }
}

/* Test 2: silk_encode_indices (uses a minimal encoder state) */
static void t_indices(void){
  /* construct a silk_encoder_state: zero everything, set the used fields */
  silk_encoder_state ps; memset(&ps,0,sizeof(ps));
  ps.nb_subfr = 4; ps.fs_kHz = 16; ps.predictLPCOrder = 16;
  ps.psNLSF_CB = &silk_NLSF_CB_WB;
  ps.pitch_lag_low_bits_iCDF = silk_uniform8_iCDF;
  ps.pitch_contour_iCDF = silk_pitch_contour_iCDF;
  int conds[] = {0, 2};
  for(int c=0;c<2;c++){
    for(int it=0; it<12; it++){
      int cond = conds[c];
      /* reset ec_prev */
      ps.ec_prevSignalType = (int)(rnd()%3);
      ps.ec_prevLagIndex = (int16_t)(rnd()%200);
      /* build random indices */
      SideInfoIndices ix; memset(&ix,0,sizeof(ix));
      ix.signalType = (opus_int8)(rnd()%3);
      ix.quantOffsetType = (opus_int8)(rnd()%2);
      /* GainsIndices[0] must be < 41 for delta coding; others too */
      for(int k=0;k<4;k++){ ix.GainsIndices[k]=(opus_int8)(rnd()%41); }
      ix.NLSFIndices[0] = (opus_int8)(rnd()%32);
      for(int k=1;k<=16;k++){ ix.NLSFIndices[k]=(opus_int8)((int)(rnd()%21)-10); }
      ix.NLSFInterpCoef_Q2 = (opus_int8)(rnd()%5);
      if(ix.signalType==2){
        ix.lagIndex = (opus_int16)(rnd()%200);
        ix.contourIndex = (opus_int8)(rnd()%34);
        ix.PERIndex = (opus_int8)(rnd()%3);
        for(int k=0;k<4;k++){ ix.LTPIndex[k]=(opus_int8)(rnd()%(8<<ix.PERIndex)); }
        ix.LTP_scaleIndex = (opus_int8)(rnd()%3);
      }
      ix.Seed = (opus_int8)(rnd()%4);
      ps.indices = ix;
      ps.ec_prevSignalType = (int)(rnd()%3);
      unsigned char buf[600]; memset(buf,0,sizeof(buf));
      ec_enc enc; ec_enc_init(&enc,buf,sizeof(buf));
      silk_encode_indices(&ps,&enc,0,0,cond);
      ec_enc_done(&enc);
      printf("I %d %d %d", cond, ps.ec_prevSignalType, ps.ec_prevLagIndex);
      dump_bytes(buf,(int)(enc.offs + enc.end_offs));
      printf(" %d\n", ec_tell(&enc));
      /* also LBRR variant using indices_LBRR[1]; LBRR requires typeOffset>=2 */
      SideInfoIndices ixL = ix;
      if( 2*ixL.signalType + ixL.quantOffsetType < 2 ){ ixL.signalType = 2; ixL.quantOffsetType = 0; }
      ps.indices_LBRR[1] = ixL;
      unsigned char buf2[600]; memset(buf2,0,sizeof(buf2));
      ec_enc enc2; ec_enc_init(&enc2,buf2,sizeof(buf2));
      silk_encode_indices(&ps,&enc2,1,1,cond);
      ec_enc_done(&enc2);
      printf("L %d %d %d", cond, ps.ec_prevSignalType, ps.ec_prevLagIndex);
      dump_bytes(buf2,(int)(enc2.offs + enc2.end_offs));
      printf(" %d\n", ec_tell(&enc2));
    }
  }
}

/* Test 3: silk_gains_quant */
static void t_gains(void){
  for(int it=0; it<20; it++){
    int nb = (it&1)?2:4;
    int cond = (it>>1)&1;
    int8_t ind[4]; int32_t g[4]; int8_t prev=(int8_t)(rnd()%64);
    for(int k=0;k<nb;k++){ g[k]=(int32_t)(rnd()%(1<<28)) + 1; }
    silk_gains_quant(ind,g,&prev,cond,nb);
    printf("G %d %d %d", nb, cond, prev);
    for(int k=0;k<nb;k++) printf(" %d %d", ind[k], g[k]);
    printf(" id=%d\n", silk_gains_ID(ind,nb));
  }
}

/* Test 4: silk_quant_LTP_gains (+ VQ_WMat_EC) */
static void t_ltp(void){
  for(int it=0; it<20; it++){
    int nb = (it&1)?2:4;
    int subfr_len = (it&2)?80:40;
    int16_t B[4*5];
    int8_t cbk[4]; int8_t per=0; int32_t slg=(int32_t)(rnd()%1000);
    int pred=0;
    int32_t XX[4*25]; int32_t xX[4*5];
    for(int i=0;i<nb*25;i++) XX[i]=(int32_t)(rnd()%(1<<20))-(1<<19);
    for(int i=0;i<nb*5;i++) xX[i]=(int32_t)(rnd()%(1<<20))-(1<<19);
    silk_quant_LTP_gains(B,cbk,&per,&slg,&pred,XX,xX,subfr_len,nb,0);
    printf("LTP %d %d %d %d %d", nb, subfr_len, per, slg, pred);
    for(int j=0;j<nb;j++){ printf(" %d", cbk[j]); for(int k=0;k<5;k++) printf(" %d", B[j*5+k]); }
    printf("\n");
  }
}

/* Test 5: stereo_LR_to_MS + stereo_quant_pred + encode_pred/mid_only */
static void t_stereo(void){
  for(int it=0; it<10; it++){
    int fs = (it&1)?16:8;
    int fl = fs*20;
    stereo_enc_state st; memset(&st,0,sizeof(st));
    for(int i=0;i<2;i++){ st.pred_prev_Q13[i]=(int16_t)((int)(rnd()%32768)-16384); st.sMid[i]=(int16_t)(rnd()%65536-32768); st.sSide[i]=(int16_t)(rnd()%65536-32768); }
    for(int i=0;i<4;i++) st.mid_side_amp_Q0[i]=(int32_t)(rnd()%65536);
    st.smth_width_Q14=(int16_t)(rnd()%16384);
    st.width_prev_Q14=(int16_t)(rnd()%16384);
    st.silent_side_len=(int16_t)(rnd()%10000);
    int16_t x1[352]; int16_t x2[352];
    for(int i=0;i<fl+2;i++){ x1[i]=(int16_t)(rnd()%65536-32768); x2[i]=(int16_t)(rnd()%65536-32768); }
    int8_t ix[2][3]; int8_t mof=0; int32_t rates[2];
    int toMono = (it>>1)&1;
    int prevSA = (int)(rnd()%256);
    int totalRate = (int)(rnd()%200000)+1000;
    silk_stereo_LR_to_MS(&st, x1+2, x2+2, ix, &mof, rates, totalRate, prevSA, toMono, fs, fl);
    /* encode pred */
    unsigned char buf[600]; memset(buf,0,sizeof(buf));
    ec_enc enc; ec_enc_init(&enc,buf,sizeof(buf));
    silk_stereo_encode_pred(&enc, ix);
    ec_enc_done(&enc);
    printf("S %d %d %d %d %d %d", fs, toMono, mof, rates[0], rates[1], prevSA);
    for(int i=0;i<2;i++) for(int j=0;j<3;j++) printf(" %d", ix[i][j]);
    for(int i=0;i<fl+2;i++) printf(" %d", x1[i]);
    for(int i=0;i<fl+2;i++) printf(" %d", x2[i]);
    dump_bytes(buf,(int)(enc.offs + enc.end_offs));
    printf(" %d", ec_tell(&enc));
    /* encode mid only */
    unsigned char buf2[600]; memset(buf2,0,sizeof(buf2));
    ec_enc enc2; ec_enc_init(&enc2,buf2,sizeof(buf2));
    silk_stereo_encode_mid_only(&enc2, mof);
    ec_enc_done(&enc2);
    dump_bytes(buf2,(int)(enc2.offs + enc2.end_offs));
    printf(" %d", ec_tell(&enc2));
    printf(" %d %d %d %d %d %d %d %d %d %d\n",
      st.pred_prev_Q13[0],st.pred_prev_Q13[1],st.sMid[0],st.sMid[1],st.sSide[0],st.sSide[1],
      st.mid_side_amp_Q0[0],st.mid_side_amp_Q0[1],st.smth_width_Q14,st.width_prev_Q14);
  }
}

/* Test 6: silk_NLSF_VQ_weights_laroia */
static void t_nlsf_weights(void){
  for(int it=0; it<8; it++){
    int D = (it&1)?16:10;
    int16_t nlsf[16];
    int acc = (int)(rnd()%20);
    for(int i=0;i<D;i++){ acc += 1 + (int)(rnd()%(3000/D)); if(acc>32000) acc=32000; nlsf[i]=(int16_t)acc; }
    int16_t w[16];
    silk_NLSF_VQ_weights_laroia(w, nlsf, D);
    printf("NW %d", D);
    for(int i=0;i<D;i++) printf(" %d", w[i]);
    printf("\n");
  }
}

/* Test 7: silk_NLSF_VQ (first stage errors) */
static void t_nlsf_vq(void){
  for(int it=0; it<4; it++){
    int16_t in[16];
    int acc=(int)(rnd()%50);
    for(int i=0;i<16;i++){ acc += 1 + (int)(rnd()%1500); if(acc>32500) acc=32500; in[i]=(int16_t)acc; }
    int32_t err[32];
    silk_NLSF_VQ(err, in, silk_NLSF_CB_WB.CB1_NLSF_Q8, silk_NLSF_CB_WB.CB1_Wght_Q9,
        silk_NLSF_CB_WB.nVectors, silk_NLSF_CB_WB.order);
    printf("NV");
    for(int i=0;i<silk_NLSF_CB_WB.nVectors;i++) printf(" %d", err[i]);
    printf("\n");
  }
}

/* Test 8: silk_NLSF_del_dec_quant */
static void t_nlsf_deldec(void){
  int order = 16;
  for(int it=0; it<6; it++){
    int16_t x_Q10[16], w_Q5[16], ec_ix[16];
    uint8_t pred[16];
    int ind1 = (int)(rnd()%32);
    silk_NLSF_unpack(ec_ix, pred, &silk_NLSF_CB_WB, ind1);
    for(int i=0;i<order;i++){
      x_Q10[i] = (int16_t)((int)(rnd()%4000)-2000);
      w_Q5[i] = (int16_t)(1+(int)(rnd()%1000));
    }
    int32_t mu = (int32_t)(rnd()%20000)+100;
    int8_t indices[16];
    int32_t rd = silk_NLSF_del_dec_quant(indices, x_Q10, w_Q5, pred, ec_ix, silk_NLSF_CB_WB.ec_Rates_Q5,
        silk_NLSF_CB_WB.quantStepSize_Q16, silk_NLSF_CB_WB.invQuantStepSize_Q6, mu, order);
    printf("ND %d %d %d", ind1, mu, rd);
    for(int i=0;i<order;i++) printf(" %d", indices[i]);
    printf("\n");
  }
}

/* Test 9: silk_NLSF_encode */
static void t_nlsf_encode(void){
  for(int it=0; it<6; it++){
    int16_t nlsf[16], w[16];
    int acc=(int)(rnd()%30);
    for(int i=0;i<16;i++){ acc += 1 + (int)(rnd()%1500); if(acc>32000) acc=32000; nlsf[i]=(int16_t)acc; }
    silk_NLSF_VQ_weights_laroia(w, nlsf, 16);
    int mu = (int)(rnd()%20000)+100;
    int nsurv = (it&1)?16:32;
    int sig = (int)(rnd()%3);
    int8_t indices[17];
    int32_t rd = silk_NLSF_encode(indices, nlsf, &silk_NLSF_CB_WB, w, mu, nsurv, sig);
    printf("NE %d %d %d %d", mu, nsurv, sig, rd);
    for(int i=0;i<17;i++) printf(" %d", indices[i]);
    for(int i=0;i<16;i++) printf(" %d", nlsf[i]);
    printf("\n");
  }
}

/* Test 10: silk_process_NLSFs */
static void t_process_nlsfs(void){
  for(int it=0; it<6; it++){
    silk_encoder_state ps; memset(&ps,0,sizeof(ps));
    ps.predictLPCOrder = 16;
    ps.nb_subfr = (it>=3)?2:4;
    ps.useInterpolatedNLSFs = (it&1)?1:0;
    ps.psNLSF_CB = &silk_NLSF_CB_WB;
    ps.NLSF_MSVQ_Survivors = (it&2)?16:32;
    ps.speech_activity_Q8 = (opus_int)(rnd()%257);
    ps.indices.signalType = (opus_int8)(rnd()%3);
    ps.indices.NLSFInterpCoef_Q2 = (opus_int8)((ps.useInterpolatedNLSFs)?(rnd()%5):4);
    int16_t prev[16], nlsf[16];
    int acc=(int)(rnd()%30);
    for(int i=0;i<16;i++){ acc += 1 + (int)(rnd()%1500); if(acc>32000) acc=32000; prev[i]=(int16_t)acc; }
    acc=(int)(rnd()%30);
    for(int i=0;i<16;i++){ acc += 1 + (int)(rnd()%1500); if(acc>32000) acc=32000; nlsf[i]=(int16_t)acc; }
    int16_t pred[2][MAX_LPC_ORDER];
    silk_process_NLSFs(&ps, pred, nlsf, prev);
    printf("PN %d %d %d %d %d", ps.nb_subfr, ps.useInterpolatedNLSFs, ps.speech_activity_Q8,
        ps.NLSF_MSVQ_Survivors, ps.indices.signalType);
    for(int j=0;j<2;j++) for(int i=0;i<16;i++) printf(" %d", pred[j][i]);
    for(int i=0;i<17;i++) printf(" %d", ps.indices.NLSFIndices[i]);
    for(int i=0;i<16;i++) printf(" %d", nlsf[i]);
    printf("\n");
  }
}

/* Test 11: silk_burg_modified_FLP */
static void t_burg(void){
  int order = 16, subfr_length = 96, nb_subfr = 4;
  for(int it=0; it<6; it++){
    silk_float x[384];
    for(int i=0;i<384;i++) x[i] = frand();
    silk_float ming = (silk_float)(1+(int)(rnd()%10000))/100000.0f;
    if(it&4) ming = 1.0f/100.0f;
    silk_float A[16];
    silk_float nrg = silk_burg_modified_FLP(A, x, ming, subfr_length, nb_subfr, order, 0);
    printf("BG %d %08x", it, fbits(ming));
    for(int i=0;i<16;i++) printf(" %08x", fbits(A[i]));
    printf(" %08x\n", fbits(nrg));
  }
}

/* Test 12: silk_find_LPC_FLP (two consecutive frames, so that the NLSF
   interpolation search has a meaningful previous frame) */
static void t_find_lpc(void){
  for(int it=0; it<4; it++){
    silk_encoder_state ps; memset(&ps,0,sizeof(ps));
    ps.subfr_length = 80;
    ps.predictLPCOrder = 16;
    ps.nb_subfr = 4;
    ps.useInterpolatedNLSFs = 1;
    ps.psNLSF_CB = &silk_NLSF_CB_WB;
    ps.NLSF_MSVQ_Survivors = (it&1)?16:32;
    ps.speech_activity_Q8 = (opus_int)(rnd()%257);
    ps.indices.signalType = (opus_int8)(rnd()%3);
    silk_float x[384];
    ar1(x, 384, 0.95f);
    silk_float ming = (silk_float)(1+(int)(rnd()%10000))/100000.0f;
    int16_t nlsf[16], pred[2][MAX_LPC_ORDER];

    /* Frame 0: after reset, no interpolation. */
    ps.first_frame_after_reset = 1;
    ps.indices.NLSFInterpCoef_Q2 = 4;
    silk_find_LPC_FLP(&ps, nlsf, x, ming, 0);
    printf("LC0 %d %d", it, ps.indices.NLSFInterpCoef_Q2);
    for(int i=0;i<16;i++) printf(" %d", nlsf[i]);
    printf("\n");
    silk_process_NLSFs(&ps, pred, nlsf, ps.prev_NLSFq_Q15);
    memcpy(ps.prev_NLSFq_Q15, nlsf, sizeof(nlsf));

    /* Frame 1: interpolation search active. */
    ps.first_frame_after_reset = 0;
    silk_find_LPC_FLP(&ps, nlsf, x, ming, 0);
    printf("LC1 %d %d %08x", it, ps.indices.NLSFInterpCoef_Q2, fbits(ming));
    for(int i=0;i<16;i++) printf(" %d", nlsf[i]);
    printf("\n");
    silk_process_NLSFs(&ps, pred, nlsf, ps.prev_NLSFq_Q15);
    printf("LC2 %d", it);
    for(int j=0;j<2;j++) for(int i=0;i<16;i++) printf(" %d", pred[j][i]);
    for(int i=0;i<17;i++) printf(" %d", ps.indices.NLSFIndices[i]);
    printf("\n");
  }
}

/* Test 13: silk_find_LTP_FLP */
static void t_find_ltp(void){
  int subfr_length = 80, nb_subfr = 4;
  for(int it=0; it<4; it++){
    silk_float buf[512+4*80+16];
    for(int i=0;i<512+4*80+16;i++) buf[i]=frand();
    silk_float *r = buf+512;
    opus_int lag[4];
    if(it&1){ lag[0]=20; lag[1]=40; lag[2]=60; lag[3]=80; }
    else { lag[0]=16; lag[1]=33; lag[2]=49; lag[3]=64; }
    silk_float XX[4*25], xX[4*5];
    silk_find_LTP_FLP(XX, xX, r, lag, subfr_length, nb_subfr, 0);
    printf("LT %d %d", it, subfr_length);
    for(int i=0;i<4*25;i++) printf(" %08x", fbits(XX[i]));
    for(int i=0;i<4*5;i++) printf(" %08x", fbits(xX[i]));
    printf("\n");
  }
}

/* Test 14: silk_residual_energy_FLP */
static void t_res_nrg(void){
  for(int it=0; it<4; it++){
    int subfr_length = 80, nb_subfr = (it&1)?4:2, order = 16;
    silk_float x[384];
    for(int i=0;i<384;i++) x[i]=frand();
    silk_float a[2][MAX_LPC_ORDER];
    for(int j=0;j<2;j++) for(int i=0;i<order;i++) a[j][i]=frand()/4.0f;
    silk_float gains[4];
    for(int i=0;i<4;i++) gains[i]=(silk_float)(1+(int)(rnd()%1000))/100.0f;
    silk_float nrgs[4]={0,0,0,0};
    silk_residual_energy_FLP(nrgs, x, a, gains, subfr_length, nb_subfr, order);
    printf("RE %d %d", nb_subfr, order);
    for(int i=0;i<nb_subfr;i++) printf(" %08x", fbits(nrgs[i]));
    printf("\n");
  }
}

int main(void){
  t_pulses();
  t_indices();
  t_gains();
  t_ltp();
  t_stereo();
  t_nlsf_weights();
  t_nlsf_vq();
  t_nlsf_deldec();
  t_nlsf_encode();
  t_process_nlsfs();
  t_burg();
  t_find_lpc();
  t_find_ltp();
  t_res_nrg();
  return 0;
}
