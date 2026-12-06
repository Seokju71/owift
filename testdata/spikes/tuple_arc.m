// T-spike 1: ARC __strong fields in C struct tuple return, nested calls, destructuring,
// NSError** bridging, and deterministic dealloc / leak verification.
//
// Target: -fobjc-arc -mmacosx-version-min=10.9 -framework Foundation

#import <Foundation/Foundation.h>
#include <assert.h>
#include <stdint.h>
#include <stdio.h>

static int g_live_tracked = 0;

@interface _ow_spike_TrackedObj : NSObject
@property (nonatomic, assign) int64_t tag;
@property (nonatomic, copy) NSString *label;
- (instancetype)initWithTag:(int64_t)tag label:(NSString *)label;
@end

@implementation _ow_spike_TrackedObj
- (instancetype)initWithTag:(int64_t)tag label:(NSString *)label {
    self = [super init];
    if (self) {
        _tag = tag;
        _label = [label copy];
        g_live_tracked++;
    }
    return self;
}

- (void)dealloc {
    g_live_tracked--;
}
@end

// Owift tuple: (String?, NSError?) -> _ow_tuple_opt_String_opt_NSError
typedef struct {
    NSString * __strong _0;
    NSError * __strong _1;
} _ow_tuple_opt_String_opt_NSError;

// Owift tuple: (TrackedObj?, NSError?) -> _ow_tuple_opt_TrackedObj_opt_NSError
typedef struct {
    _ow_spike_TrackedObj * __strong _0;
    NSError * __strong _1;
} _ow_tuple_opt_TrackedObj_opt_NSError;

// Owift 3-element tuple: (TrackedObj, String?, i64)
typedef struct {
    _ow_spike_TrackedObj * __strong _0;
    NSString * __strong _1;
    int64_t _2;
} _ow_tuple_TrackedObj_opt_String_i64;

// Owift nested tuple: (i64, (TrackedObj, String?))
typedef struct {
    _ow_spike_TrackedObj * __strong _0;
    NSString * __strong _1;
} _ow_tuple_TrackedObj_opt_String;

typedef struct {
    int64_t _0;
    _ow_tuple_TrackedObj_opt_String _1;
} _ow_tuple_i64_tup_TrackedObj_opt_String;

// Simulate Cocoa NSError** bridging wrapper returning tuple struct
static _ow_tuple_opt_String_opt_NSError _ow_spike_read_file(NSString *path) {
    NSError * __autoreleasing err = nil;
    NSString *content = [NSString stringWithContentsOfFile:path
                                                  encoding:NSUTF8StringEncoding
                                                     error:&err];
    return (_ow_tuple_opt_String_opt_NSError){ ._0 = content, ._1 = err };
}

static _ow_tuple_opt_TrackedObj_opt_NSError _ow_spike_load_obj(int64_t tag, BOOL fail) {
    if (fail) {
        NSError *err = [NSError errorWithDomain:@"owift.spike"
                                           code:42
                                       userInfo:@{NSLocalizedDescriptionKey: @"load failed"}];
        return (_ow_tuple_opt_TrackedObj_opt_NSError){ ._0 = nil, ._1 = err };
    }
    _ow_spike_TrackedObj *obj = [[_ow_spike_TrackedObj alloc] initWithTag:tag label:@"loaded"];
    return (_ow_tuple_opt_TrackedObj_opt_NSError){ ._0 = obj, ._1 = nil };
}

static int64_t _ow_spike_consume_tuple(_ow_tuple_opt_TrackedObj_opt_NSError t) {
    if (t._1 != nil) {
        return -t._1.code;
    }
    return t._0.tag * 10;
}

static _ow_tuple_TrackedObj_opt_String_i64 _ow_spike_make_triple(int64_t tag) {
    _ow_spike_TrackedObj *obj = [[_ow_spike_TrackedObj alloc] initWithTag:tag label:@"triple"];
    NSString *msg = [NSString stringWithFormat:@"item-%lld", (long long)tag];
    return (_ow_tuple_TrackedObj_opt_String_i64){ ._0 = obj, ._1 = msg, ._2 = tag + 1 };
}

static _ow_tuple_i64_tup_TrackedObj_opt_String _ow_spike_make_nested(int64_t tag) {
    _ow_spike_TrackedObj *obj = [[_ow_spike_TrackedObj alloc] initWithTag:tag label:@"nested"];
    NSString *msg = [NSString stringWithFormat:@"nested-%lld", (long long)tag];
    _ow_tuple_TrackedObj_opt_String inner = { ._0 = obj, ._1 = msg };
    return (_ow_tuple_i64_tup_TrackedObj_opt_String){ ._0 = tag, ._1 = inner };
}

int main(void) {
    // 1. Destructuring: let (obj, err) = load_obj(7, false);
    @autoreleasepool {
        _ow_tuple_opt_TrackedObj_opt_NSError _tmp = _ow_spike_load_obj(7, NO);
        _ow_spike_TrackedObj *obj = _tmp._0;
        NSError *err = _tmp._1;
        assert(obj != nil);
        assert(obj.tag == 7);
        assert(err == nil);
        assert(g_live_tracked == 1);
    }
    assert(g_live_tracked == 0);

    // 2. Error branch & direct member access: load_obj(8, true)._1
    @autoreleasepool {
        NSError *err = _ow_spike_load_obj(8, YES)._1;
        assert(err != nil);
        assert(err.code == 42);
        assert(g_live_tracked == 0);
    }
    assert(g_live_tracked == 0);

    // 3. Nested call composition: consume(load_obj(9, false))
    @autoreleasepool {
        int64_t r1 = _ow_spike_consume_tuple(_ow_spike_load_obj(9, NO));
        int64_t r2 = _ow_spike_consume_tuple(_ow_spike_load_obj(9, YES));
        assert(r1 == 90);
        assert(r2 == -42);
    }
    assert(g_live_tracked == 0);

    // 4. Discarded return value (ARC must still destroy temporary struct)
    @autoreleasepool {
        (void)_ow_spike_load_obj(11, NO);
        (void)_ow_spike_make_triple(12);
    }
    assert(g_live_tracked == 0);

    // 5. 3-element tuple & nested tuple
    @autoreleasepool {
        _ow_tuple_TrackedObj_opt_String_i64 t3 = _ow_spike_make_triple(20);
        assert(t3._0.tag == 20);
        assert([t3._1 isEqualToString:@"item-20"]);
        assert(t3._2 == 21);
        assert(g_live_tracked == 1);

        _ow_tuple_i64_tup_TrackedObj_opt_String nested = _ow_spike_make_nested(30);
        assert(nested._0 == 30);
        assert(nested._1._0.tag == 30);
        assert([nested._1._1 isEqualToString:@"nested-30"]);
        assert(g_live_tracked == 2);
    }
    assert(g_live_tracked == 0);

    // 6. Cocoa NSError** bridging wrapper
    @autoreleasepool {
        _ow_tuple_opt_String_opt_NSError res = _ow_spike_read_file(@"/nonexistent/owift_spike_file.txt");
        assert(res._0 == nil);
        assert(res._1 != nil);
    }

    printf("T-spike 1 (tuple_arc) PASSED: live_tracked=%d\n", g_live_tracked);
    return 0;
}
