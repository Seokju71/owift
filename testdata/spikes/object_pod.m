// T-spike 2: 100% pure POD `object` C struct + external C function methods
// + value-copy closure capture + memcpy POD safety verification.
//
// Target: -fobjc-arc -mmacosx-version-min=10.9 -framework Foundation

#import <Foundation/Foundation.h>
#include <assert.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

// Owift: object Vec2 { var x: f64; var y: f64; }
typedef struct {
    double x;
    double y;
} _ow_spike_Vec2;

// Owift: object AudioParam { var gain: Vec2; var channel: i32; var active: bool; }
typedef struct {
    _ow_spike_Vec2 gain;
    int32_t channel;
    BOOL active;
} _ow_spike_AudioParam;

// Non-mutating method: func lengthSq() -> f64
static double _ow_spike_Vec2_lengthSq(_ow_spike_Vec2 self) {
    return self.x * self.x + self.y * self.y;
}

// Mutating method: mutating func translate(dx: f64, dy: f64) -> Void
static void _ow_spike_Vec2_translate(_ow_spike_Vec2 *self, double dx, double dy) {
    self->x += dx;
    self->y += dy;
}

// Mutating method on nested POD object
static void _ow_spike_AudioParam_scale(_ow_spike_AudioParam *self, double factor) {
    self->gain.x *= factor;
    self->gain.y *= factor;
}

int main(void) {
    @autoreleasepool {
        // 1. Value-copy assignment independence
        _ow_spike_Vec2 v1 = { .x = 3.0, .y = 4.0 };
        _ow_spike_Vec2 v2 = v1;
        _ow_spike_Vec2_translate(&v2, 10.0, 20.0);

        assert(fabs(v1.x - 3.0) < 1e-9 && fabs(v1.y - 4.0) < 1e-9);
        assert(fabs(v2.x - 13.0) < 1e-9 && fabs(v2.y - 24.0) < 1e-9);
        assert(fabs(_ow_spike_Vec2_lengthSq(v1) - 25.0) < 1e-9);

        // 2. Value-copy closure (Obj-C block) capture independence
        // In Owift, closures capture `object` by value copy (no __block).
        _ow_spike_Vec2 capturedSource = { .x = 3.0, .y = 4.0 };
        double (^snapshotLenSq)(void) = ^double(void) {
            return _ow_spike_Vec2_lengthSq(capturedSource);
        };

        // Mutate original after closure creation
        _ow_spike_Vec2_translate(&capturedSource, 100.0, 200.0);
        assert(fabs(capturedSource.x - 103.0) < 1e-9);
        assert(fabs(capturedSource.y - 204.0) < 1e-9);

        // Closure must still see the captured value copy (3, 4) -> 25.0
        double snap = snapshotLenSq();
        assert(fabs(snap - 25.0) < 1e-9);

        // 3. memcpy / memcmp POD safety (e.g. lock-free ring buffer transfer)
        _ow_spike_AudioParam src = {
            .gain = { .x = 0.5, .y = 0.75 },
            .channel = 2,
            .active = YES
        };
        _ow_spike_AudioParam dst;
        memset(&dst, 0, sizeof(dst));
        memcpy(&dst, &src, sizeof(_ow_spike_AudioParam));

        assert(memcmp(&src, &dst, sizeof(_ow_spike_AudioParam)) == 0);
        _ow_spike_AudioParam_scale(&dst, 2.0);
        assert(fabs(dst.gain.x - 1.0) < 1e-9 && fabs(dst.gain.y - 1.5) < 1e-9);
        assert(fabs(src.gain.x - 0.5) < 1e-9 && fabs(src.gain.y - 0.75) < 1e-9);
    }

    printf("T-spike 2 (object_pod) PASSED\n");
    return 0;
}
