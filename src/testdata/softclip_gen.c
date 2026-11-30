#include <stdio.h>
#include <stdlib.h>
#include <stdint.h>
#include <string.h>
#include <math.h>

void opus_pcm_soft_clip_impl(float *_x, int N, int C, float *declip_mem, int arch);

static uint64_t s = 0x9E3779B97F4A7C15ULL;
static uint32_t rnd(void){ s ^= s<<13; s ^= s>>7; s ^= s<<17; return (uint32_t)(s>>16); }
static float frand(void){ return (float)(rnd()&0xFFFFFF)/(float)0x800000 - 1.0f; }

static void smooth_fade(const float *in1, const float *in2, float *out, int overlap, int channels, const float *window, int32_t Fs)
{
   int i, c;
   int inc = 48000/Fs;
   for (c=0;c<channels;c++)
      for (i=0;i<overlap;i++)
      {
         float w = window[i*inc];
         w = w*w;
         out[i*channels+c] = (((w*in2[i*channels+c])+(1.0f-w)*in1[i*channels+c]));
      }
}

static void wi(FILE *f, int32_t v){ fwrite(&v,4,1,f); }
static void wf(FILE *f, const float *p, int n){ fwrite(p,4,n,f); }

int main(void)
{
   FILE *f = fopen("softclip_golden.bin","wb");
   int Ns[] = {1,2,3,5,16,64,160,480,960};
   float scales[] = {0.4f, 1.0f, 1.5f, 2.5f, 6.0f};
   int ncase=0, k, ni, si, C, rep;
   for (rep=0; rep<6; rep++)
   for (ni=0; ni<9; ni++) for (si=0; si<5; si++) for (C=1; C<=2; C++) {
      int N = Ns[ni]; int n=N*C; if (N>=480 && rep>1) continue; float *x = malloc(n*4), *xo = malloc(n*4);
      float mem[2], memo[2];
      for (k=0;k<n;k++) {
         float v = frand()*scales[si];
         if (rep==1 && k<4*C) v = 3.0f*(k&1?-1:1);       /* clip near start */
         if (rep==2) v = scales[si]*sinf(0.05f*(k/C)+0.3f*(k%C));
         if (rep==3 && (rnd()&7)==0) v = 100.0f*frand(); /* far outside */
         x[k]=v;
      }
      for (k=0;k<C;k++) { mem[k] = (rep&1)? 0.0f : frand()*0.3f; }
      if (rep==4) for (k=0;k<C;k++) mem[k] = (k?-1:1)*0.05f;
      memcpy(xo,x,n*4); memcpy(memo,mem,sizeof(mem));
      opus_pcm_soft_clip_impl(xo,N,C,memo,0);
      wi(f,N); wi(f,C); wf(f,mem,C); wf(f,x,n); wf(f,memo,C); wf(f,xo,n);
      ncase++; free(x); free(xo);
   }
   fclose(f); printf("softclip cases %d\n", ncase);

   f = fopen("smoothfade_golden.bin","wb"); ncase=0;
   int Fss[] = {8000,12000,16000,24000,48000};
   for (rep=0; rep<20; rep++) for (si=0; si<5; si++) for (C=1;C<=2;C++) {
      int Fs=Fss[si], ov=Fs/400, inc=48000/Fs, n=ov*C, i;
      float in1[240*2], in2[240*2], out[240*2], win[120+1];
      for (i=0;i<120;i++) win[i]=(float)(rnd()&0xFFFFFF)/(float)0x1000000;
      for (i=0;i<n;i++){ in1[i]=frand()*1.2f; in2[i]=frand()*1.2f; }
      smooth_fade(in1,in2,out,ov,C,win,Fs);
      (void)inc;
      wi(f,Fs); wi(f,ov); wi(f,C); wf(f,win,120); wf(f,in1,n); wf(f,in2,n); wf(f,out,n); ncase++;
   }
   fclose(f); printf("smoothfade cases %d\n", ncase);

   f = fopen("decodegain_golden.bin","wb"); ncase=0;
   int gains[] = {1,-1,255,-256,1000,-1000,12345,-12345,32767,-32768,3,77,-501};
   for (k=0;k<13;k++) {
      float x[64], o[64]; int i; int g=gains[k];
      for (i=0;i<64;i++){ x[i]=frand(); o[i]=x[i]; }
      float gain = (float)exp(0.6931471805599453094*(6.48814081e-4f*g));
      for (i=0;i<64;i++) o[i]=o[i]*gain;
      wi(f,g); wf(f,x,64); wf(f,o,64); ncase++;
   }
   fclose(f); printf("decodegain cases %d\n", ncase);
   return 0;
}
