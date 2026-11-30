/* Reference dump of silk_resampler for the Go port test. Build:
 *   cc -DHAVE_CONFIG_H -I/tmp/b_scalar -I../../thirdparty/opus/include -I../../thirdparty/opus/celt \
 *      -I../../thirdparty/opus/silk -I../../thirdparty/opus resamp_ref.c /tmp/b_scalar/libopus.a -lm -o resamp_ref
 */
#include "config.h"
#include <stdio.h>
#include <stdlib.h>
#include "resampler_private.h"

int main(void) {
    int fins[3] = {8, 12, 16};
    int fouts[5] = {8, 12, 16, 24, 48};
    for (int a = 0; a < 3; a++) {
        for (int b = 0; b < 5; b++) {
            silk_resampler_state_struct S;
            opus_uint32 x = 12345u + 7u * a + 13u * b;
            int fin = fins[a], fout = fouts[b];
            if (silk_resampler_init(&S, fin * 1000, fout * 1000, 0) != 0) { fprintf(stderr, "init fail\n"); return 1; }
            for (int call = 0; call < 3; call++) {
                int inLen = fin * 20, outLen = fout * 20;
                opus_int16 *in = malloc(inLen * sizeof(opus_int16));
                opus_int16 *out = malloc(outLen * sizeof(opus_int16));
                for (int i = 0; i < inLen; i++) {
                    x = x * 196314165u + 907633515u;
                    in[i] = (opus_int16)(x >> 16);
                    if (call == 2) in[i] = (opus_int16)((x >> 16) & 1 ? 32767 : -32768); /* saturation stress */
                }
                silk_resampler(&S, out, in, inLen);
                printf("%d %d %d %d", fin, fout, call, outLen);
                for (int i = 0; i < outLen; i++) printf(" %d", out[i]);
                printf("\n");
                free(in); free(out);
            }
        }
    }
    return 0;
}
