// T-spike 3: @noarc pure C DSP function + POD object + extern "C" / @cFn interop.
// Verifies that compiling with `-fobjc-arc -O2 -mmacosx-version-min=10.9 -c` produces
// ZERO Objective-C runtime / ARC symbols (objc_retain, objc_release, objc_msgSend,
// objc_autoreleasePool*) in the resulting object file.

#import <Foundation/Foundation.h>
#include <math.h>
#include <stddef.h>
#include <stdint.h>

// POD object: object OnePoleState { var a0: f32; var b1: f32; var z1: f32; }
typedef struct {
    float a0;
    float b1;
    float z1;
} _ow_dsp_OnePoleState;

// @cFn(f32) -> f32
typedef float (*_ow_cFn_shaper)(float);

// extern "C" external math symbol
extern float tanhf(float x);

// @noarc func init_one_pole*(cutoff_norm: f32) -> OnePoleState
_ow_dsp_OnePoleState _ow_dsp_init_one_pole(float cutoff_norm) {
    float b1 = expf(-6.28318530718f * cutoff_norm);
    _ow_dsp_OnePoleState st = {
        .a0 = 1.0f - b1,
        .b1 = b1,
        .z1 = 0.0f
    };
    return st;
}

// @noarc func soft_clip*(x: f32) -> f32
float _ow_dsp_soft_clip(float x) {
    return tanhf(x);
}

// @noarc func process_block*(state: @cPtr, buf: @cPtr, frames: i32, gain: f32, shaper: @cFn(f32) -> f32) -> Void
void _ow_dsp_process_block(
    _ow_dsp_OnePoleState *state,
    float *buf,
    int32_t frames,
    float gain,
    _ow_cFn_shaper shaper
) {
    if (state == NULL || buf == NULL || frames <= 0) {
        return;
    }
    float a0 = state->a0;
    float b1 = state->b1;
    float z1 = state->z1;

    for (int32_t i = 0; i < frames; i++) {
        float x = buf[i] * gain;
        z1 = x * a0 + z1 * b1;
        buf[i] = (shaper != NULL) ? shaper(z1) : z1;
    }
    state->z1 = z1;
}

#ifdef OWIFT_SPIKE3_MAIN
#include <assert.h>
#include <stdio.h>

int main(void) {
    _ow_dsp_OnePoleState st = _ow_dsp_init_one_pole(0.1f);
    float samples[8] = { 1.0f, 1.0f, 1.0f, 1.0f, 1.0f, 1.0f, 1.0f, 1.0f };

    _ow_dsp_process_block(&st, samples, 8, 1.5f, _ow_dsp_soft_clip);

    // Monotonically rising toward soft-clipped steady state, bounded in (0, 1)
    for (int i = 0; i < 8; i++) {
        assert(samples[i] > 0.0f && samples[i] < 1.0f);
        if (i > 0) {
            assert(samples[i] >= samples[i - 1]);
        }
    }
    printf("T-spike 3 (noarc_dsp) PASSED: last_sample=%.6f\n", samples[7]);
    return 0;
}
#endif
