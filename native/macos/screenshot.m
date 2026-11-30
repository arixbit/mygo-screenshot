// libmyscreenshot: native helper for mygo-screenshot on macOS.
//
// Built as a dynamic library and loaded from Go with purego, so the Go
// build stays cgo-free. All capture functions return 0 on success and
// hand back a malloc'd BGRA buffer that the caller frees with ms_free.
//
// Capture paths:
//   - macOS 14+: ScreenCaptureKit (SCScreenshotManager), the only
//     supported path; the old CoreGraphics capture calls were obsoleted
//     in the macOS 15 SDK.
//   - macOS 13: legacy CGDisplayCreateImage / CGWindowListCreateImage,
//     compiled with a 13.0 deployment target so the declarations are
//     available. These symbols are only called on macOS < 14.
//
// Permission: macOS Screen Recording (TCC). ms_permission wraps
// CGPreflightScreenCaptureAccess; ms_request_permission wraps
// CGRequestScreenCaptureAccess (one-time prompt; after a denial the user
// must enable it in System Settings).

#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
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

#pragma mark - ScreenCaptureKit path (macOS 14+)

// shareable_content fetches SCShareableContent synchronously.
static SCShareableContent* shareable_content(void) API_AVAILABLE(macos(12.3)) {
    __block SCShareableContent* result = nil;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    [SCShareableContent getShareableContentWithCompletionHandler:^(SCShareableContent* content, NSError* error) {
        if (error == nil) {
            result = content;
        }
        dispatch_semaphore_signal(sem);
    }];
    if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 15 * NSEC_PER_SEC)) != 0) {
        return nil;
    }
    return result;
}

// sck_capture runs SCScreenshotManager synchronously for the given filter
// and pixel size.
static int sck_capture(SCContentFilter* filter, size_t width, size_t height,
                       uint8_t** out, int* w, int* h, int* stride) API_AVAILABLE(macos(14.0)) {
    SCStreamConfiguration* config = [[SCStreamConfiguration alloc] init];
    config.width = width;
    config.height = height;
    config.showsCursor = NO;

    __block CGImageRef image = NULL;
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    [SCScreenshotManager captureImageWithFilter:filter
                                  configuration:config
                              completionHandler:^(CGImageRef img, NSError* error) {
        if (error == nil && img != NULL) {
            image = CGImageRetain(img);
        }
        dispatch_semaphore_signal(sem);
    }];
    if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 15 * NSEC_PER_SEC)) != 0) {
        return -1;
    }
    if (image == NULL) {
        return -1;
    }
    int rc = image_to_bgra(image, out, w, h, stride);
    CGImageRelease(image);
    return rc;
}

static int capture_display_sck(CGDirectDisplayID displayID, uint8_t** out, int* w, int* h, int* stride) API_AVAILABLE(macos(14.0)) {
    SCShareableContent* content = shareable_content();
    if (content == nil) {
        return -1;
    }
    for (SCDisplay* display in content.displays) {
        if (display.displayID == displayID) {
            SCContentFilter* filter = [[SCContentFilter alloc] initWithDisplay:display
                                                              excludingWindows:@[]];
            return sck_capture(filter,
                               (size_t)CGDisplayPixelsWide(displayID),
                               (size_t)CGDisplayPixelsHigh(displayID),
                               out, w, h, stride);
        }
    }
    return -1;
}

static int capture_window_sck(uint32_t windowID, uint8_t** out, int* w, int* h, int* stride) API_AVAILABLE(macos(14.0)) {
    SCShareableContent* content = shareable_content();
    if (content == nil) {
        return -1;
    }
    for (SCWindow* window in content.windows) {
        if (window.windowID == windowID) {
            SCContentFilter* filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:window];
            CGFloat scale = 2.0;
            if (@available(macOS 14.0, *)) {
                scale = filter.pointPixelScale;
            }
            return sck_capture(filter,
                               (size_t)(window.frame.size.width * scale),
                               (size_t)(window.frame.size.height * scale),
                               out, w, h, stride);
        }
    }
    return -1;
}

#pragma mark - Legacy CoreGraphics path (macOS 13)

static int capture_display_legacy(CGDirectDisplayID displayID, uint8_t** out, int* w, int* h, int* stride) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    CGImageRef image = CGDisplayCreateImage(displayID);
#pragma clang diagnostic pop
    if (image == NULL) {
        return -1;
    }
    int rc = image_to_bgra(image, out, w, h, stride);
    CGImageRelease(image);
    return rc;
}

static int capture_window_legacy(uint32_t windowID, uint8_t** out, int* w, int* h, int* stride) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    CGImageRef image = CGWindowListCreateImage(
        CGRectNull,
        kCGWindowListOptionIncludingWindow,
        (CGWindowID)windowID,
        kCGWindowImageBoundsIgnoreFraming);
#pragma clang diagnostic pop
    if (image == NULL) {
        return -1;
    }
    int rc = image_to_bgra(image, out, w, h, stride);
    CGImageRelease(image);
    return rc;
}

#pragma mark - Public C ABI

int ms_capture_display(int i, uint8_t** out, int* w, int* h, int* stride) {
    uint32_t count = 0;
    CGDirectDisplayID ids[16];
    if (active_displays(ids, 16, &count) != 0 || i < 0 || (uint32_t)i >= count) {
        return -1;
    }
    @autoreleasepool {
        if (@available(macOS 14.0, *)) {
            return capture_display_sck(ids[i], out, w, h, stride);
        }
        return capture_display_legacy(ids[i], out, w, h, stride);
    }
}

int ms_capture_window(uint32_t windowID, uint8_t** out, int* w, int* h, int* stride) {
    @autoreleasepool {
        if (@available(macOS 14.0, *)) {
            return capture_window_sck(windowID, out, w, h, stride);
        }
        return capture_window_legacy(windowID, out, w, h, stride);
    }
}

void ms_free(uint8_t* p) {
    free(p);
}
