// libmyscreenshot: native helper for mygo-screenshot on macOS.
//
// Built as a dynamic library and loaded from Go with purego, so the Go
// build stays cgo-free. All capture functions return 0 on success and
// hand back a malloc'd BGRA buffer that the caller frees with ms_free.
//
// Permission: macOS Screen Recording (TCC). ms_permission wraps
// CGPreflightScreenCaptureAccess; ms_request_permission wraps
// CGRequestScreenCaptureAccess (one-time prompt; after a denial the user
// must enable it in System Settings).

#include <CoreGraphics/CoreGraphics.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

int ms_permission(void) {
    return CGPreflightScreenCaptureAccess() ? 1 : 0;
}

int ms_request_permission(void) {
    return CGRequestScreenCaptureAccess() ? 1 : 0;
}

static int active_displays(CGDirectDisplayID* ids, uint32_t max, uint32_t* count) {
    CGError err = CGGetActiveDisplayList(max, ids, count);
    return err == kCGErrorSuccess ? 0 : -1;
}

int ms_num_displays(void) {
    uint32_t count = 0;
    if (active_displays(NULL, 0, &count) != 0) {
        return 0;
    }
    return (int)count;
}

// ms_display_info reports display i's bounds in Quartz points (global
// coordinate space, top-left origin, Y down) and its size in pixels.
int ms_display_info(int i, int* x, int* y, int* w, int* h, int* pw, int* ph) {
    uint32_t count = 0;
    CGDirectDisplayID ids[16];
    if (active_displays(ids, 16, &count) != 0 || i < 0 || (uint32_t)i >= count) {
        return -1;
    }
    CGRect b = CGDisplayBounds(ids[i]);
    *x = (int)b.origin.x;
    *y = (int)b.origin.y;
    *w = (int)b.size.width;
    *h = (int)b.size.height;
    *pw = (int)CGDisplayPixelsWide(ids[i]);
    *ph = (int)CGDisplayPixelsHigh(ids[i]);
    return 0;
}

// image_to_bgra renders a CGImage into a fresh BGRA buffer.
static int image_to_bgra(CGImageRef image, uint8_t** out, int* w, int* h, int* stride) {
    size_t width = CGImageGetWidth(image);
    size_t height = CGImageGetHeight(image);
    if (width == 0 || height == 0) {
        return -1;
    }
    size_t bytesPerRow = width * 4;
    uint8_t* buf = (uint8_t*)malloc(bytesPerRow * height);
    if (buf == NULL) {
        return -1;
    }
    CGColorSpaceRef cs = CGColorSpaceCreateDeviceRGB();
    CGContextRef ctx = CGBitmapContextCreate(
        buf, width, height, 8, bytesPerRow, cs,
        kCGImageAlphaPremultipliedFirst | kCGBitmapByteOrder32Little);
    CGColorSpaceRelease(cs);
    if (ctx == NULL) {
        free(buf);
        return -1;
    }
    CGContextDrawImage(ctx, CGRectMake(0, 0, width, height), image);
    CGContextRelease(ctx);
    *out = buf;
    *w = (int)width;
    *h = (int)height;
    *stride = (int)bytesPerRow;
    return 0;
}

int ms_capture_display(int i, uint8_t** out, int* w, int* h, int* stride) {
    uint32_t count = 0;
    CGDirectDisplayID ids[16];
    if (active_displays(ids, 16, &count) != 0 || i < 0 || (uint32_t)i >= count) {
        return -1;
    }
    CGImageRef image = CGDisplayCreateImage(ids[i]);
    if (image == NULL) {
        return -1;
    }
    int rc = image_to_bgra(image, out, w, h, stride);
    CGImageRelease(image);
    return rc;
}

int ms_capture_window(uint32_t windowID, uint8_t** out, int* w, int* h, int* stride) {
    CGImageRef image = CGWindowListCreateImage(
        CGRectNull,
        kCGWindowListOptionIncludingWindow,
        (CGWindowID)windowID,
        kCGWindowImageBoundsIgnoreFraming);
    if (image == NULL) {
        return -1;
    }
    int rc = image_to_bgra(image, out, w, h, stride);
    CGImageRelease(image);
    return rc;
}

void ms_free(uint8_t* p) {
    free(p);
}
