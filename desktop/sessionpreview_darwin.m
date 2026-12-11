#import "sessionpreview_darwin.h"
#import <Network/Network.h>
#import <QuartzCore/QuartzCore.h>

// All store and page updates run on the AppKit thread. A Go snapshot retires
// the store even when all of its tabs are parked or already closed.
static NSMutableDictionary<NSString *, NSDictionary *> *routes;
static NSMutableDictionary<NSString *, WKWebsiteDataStore *> *stores;
void lolaSetNativeLease(const char *raw, const char *address, const char *port) {
    NSString *token = [NSString stringWithUTF8String:raw];
    NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:address]];
    NSString *relay = [NSString stringWithUTF8String:port];
    void (^update)(void) = ^{
        if (url.host.length) {
            if (!routes) routes = [NSMutableDictionary new];
            routes[token] = @{@"url":url, @"port":relay};
        } else {
            [routes removeObjectForKey:token];
            [stores removeObjectForKey:token];
            [NSNotificationCenter.defaultCenter postNotificationName:@"LolaPreviewRetired" object:token];
        }
    };
    if (NSThread.isMainThread) update(); else dispatch_async(dispatch_get_main_queue(), update);
}

static BOOL sameSite(NSURL *site, NSURL *url) {
    if (!url.host.length || url.user || url.password) return NO;
    NSNumber *standard = [site.scheme.lowercaseString isEqual:@"https"] ? @443 : @80;
    return [site.scheme.lowercaseString isEqual:url.scheme.lowercaseString] &&
           [site.host.lowercaseString isEqual:url.host.lowercaseString] &&
           [(site.port ?: standard) isEqual:(url.port ?: standard)];
}

WKWebsiteDataStore *lolaSessionStore(NSDictionary *route) {
    // Reopening the same live lease restores its login. A reallocated port or
    // another session gets a new lease even if the site uses the same cookies.
    if (!stores) stores = [NSMutableDictionary new];
    NSString *token = route[@"token"];
    NSURL *url = [NSURL URLWithString:route[@"url"]];
    NSDictionary *authorized = routes[token];
    if (!authorized || !sameSite(authorized[@"url"],url)) return nil;
    WKWebsiteDataStore *store = [stores objectForKey:token];
    if (!store) {
        store = WKWebsiteDataStore.nonPersistentDataStore;
        nw_endpoint_t endpoint = nw_endpoint_create_host("127.0.0.1", [authorized[@"port"] UTF8String]);
        nw_proxy_config_t proxy = nw_proxy_config_create_http_connect(endpoint, nil);
        nw_proxy_config_set_username_and_password(proxy, "lola", token.UTF8String);
        nw_proxy_config_add_match_domain(proxy, url.host.UTF8String);
        nw_proxy_config_set_failover_allowed(proxy, false);
        store.proxyConfigurations = @[proxy];
        [stores setObject:store forKey:token];
    }
    return store;
}

@interface LolaPreviewPage ()
@property(nonatomic, copy) NSArray<NSValue *> *hostControls;
@end

@implementation LolaPreviewPage
- (NSView *)hitTest:(NSPoint)point {
    NSPoint local = [self convertPoint:point fromView:self.superview];
    for (NSValue *box in self.hostControls) if (NSPointInRect(local, box.rectValue)) return nil;
    return [super hitTest:point];
}
- (void)setCutouts:(NSArray *)holes controls:(NSArray *)regions scale:(CGFloat)scale {
    if (!holes.count && !regions.count) {
        self.hostControls = nil;
        self.layer.mask = nil;
        return;
    }
    CGMutablePathRef cutouts = CGPathCreateMutable();
    for (NSDictionary *r in holes) {
        NSRect hole = NSMakeRect([r[@"x"] doubleValue]*scale, [r[@"y"] doubleValue]*scale,
                                 [r[@"w"] doubleValue]*scale, [r[@"h"] doubleValue]*scale);
        if (!self.isFlipped) hole.origin.y = NSHeight(self.bounds) - NSMaxY(hole);

        CGFloat radius = MIN([r[@"radius"] doubleValue]*scale, MIN(NSWidth(hole), NSHeight(hole))/2);
        CGPathAddRoundedRect(cutouts, NULL, hole, radius, radius);
    }
    NSMutableArray *controls = [NSMutableArray new];
    for (NSDictionary *r in regions) {
        NSRect hit = NSMakeRect([r[@"x"] doubleValue]*scale, [r[@"y"] doubleValue]*scale,
                                [r[@"w"] doubleValue]*scale, [r[@"h"] doubleValue]*scale);
        if (!self.isFlipped) hit.origin.y = NSHeight(self.bounds) - NSMaxY(hit);
        [controls addObject:[NSValue valueWithRect:hit]];
    }
    self.hostControls = controls;
    self.wantsLayer = YES;
    CAShapeLayer *mask = [CAShapeLayer layer];
    mask.frame = self.bounds;
    CGPathRef bounds = CGPathCreateWithRect(self.bounds, NULL);
    if (@available(macOS 14.0, *)) {
        CGPathRef visible = CGPathCreateCopyBySubtractingPath(bounds, cutouts, false);
        mask.path = visible;
        if (visible) CGPathRelease(visible);
    } else {
        // Only external tabs run on older macOS, with disjoint toast cards.
        CGPathAddRect(cutouts, NULL, self.bounds);
        mask.fillRule = kCAFillRuleEvenOdd;
        mask.path = cutouts;
    }
    CGPathRelease(bounds);
    self.layer.mask = [holes count] ? mask : nil;
    CGPathRelease(cutouts);
}
@end

@interface LolaSessionPage ()
@property(nonatomic, strong) CALayer *annotationLayer;
@property(nonatomic) BOOL drawing;
@end

@implementation LolaSessionPage

// Draw in the host overlay, but let WebKit scroll the content under the
// pointer, including nested frames. Host controls keep their own wheel input.
- (NSView *)hitTest:(NSPoint)point {
    if (self.drawing && NSApp.currentEvent.type != NSEventTypeScrollWheel) return nil;
    return [super hitTest:point];
}

// Vector annotations stay above WebKit's backing layers while its document
// continues to paint and scroll at the window's native resolution.
- (void)placeInk:(NSArray *)shapes scale:(CGFloat)scale {
    if (!shapes.count) {
        [self.annotationLayer removeFromSuperlayer];
        self.annotationLayer = nil;
        return;
    }
    if (!self.annotationLayer) {
        self.annotationLayer = [CALayer layer];
        self.annotationLayer.zPosition = 1;
        self.annotationLayer.masksToBounds = YES;
        [self.layer addSublayer:self.annotationLayer];
    }
    self.annotationLayer.frame = self.bounds;
    // The host sends CSS points measured down from the viewport's top edge.
    NSColor *color = [NSColor colorWithSRGBRed:124/255.0 green:92/255.0 blue:1 alpha:1];
    NSMutableArray *layers = [NSMutableArray new];
    for (NSDictionary *shape in shapes) {
        NSArray *points = shape[@"points"];
        CGMutablePathRef path = CGPathCreateMutable();
        for (NSUInteger i = 0; i + 1 < points.count; i += 2) {
            CGFloat x = [points[i] doubleValue]*scale, y = [points[i+1] doubleValue]*scale;
            if (!self.isFlipped) y = NSHeight(self.bounds) - y;
            if (i == 0) CGPathMoveToPoint(path, NULL, x, y);
            else CGPathAddLineToPoint(path, NULL, x, y);
        }
        if ([shape[@"closed"] boolValue]) CGPathCloseSubpath(path);
        CAShapeLayer *ink = [CAShapeLayer layer];
        ink.frame = self.annotationLayer.bounds;
        ink.contentsScale = self.window.backingScaleFactor;
        ink.path = path;
        ink.fillColor = [color colorWithAlphaComponent:[shape[@"fill"] doubleValue]].CGColor;
        ink.lineWidth = [shape[@"stroke"] doubleValue]*scale;
        ink.strokeColor = ink.lineWidth > 0 ? color.CGColor : NULL;
        ink.lineJoin = kCALineJoinRound;
        ink.lineCap = kCALineCapRound;
        [layers addObject:ink];
        CGPathRelease(path);
    }
    self.annotationLayer.sublayers = layers;
}

- (BOOL)owns:(NSURL *)url {
    return sameSite(self.site,url);
}
- (void)placeIn:(WKWebView *)host geometry:(NSDictionary *)args {
    CGFloat viewport = [args[@"viewport"] doubleValue], logical = [args[@"logical"] doubleValue];
    if (!(viewport > 0 && logical > 0)) { self.hidden = YES; return; }
    CGFloat scale = NSWidth(host.bounds) / viewport;
    NSRect rect = NSMakeRect([args[@"x"] doubleValue]*scale, [args[@"y"] doubleValue]*scale,
                             [args[@"width"] doubleValue]*scale, [args[@"height"] doubleValue]*scale);
    if (!host.isFlipped) rect.origin.y = NSHeight(host.bounds) - NSMaxY(rect);
    if (NSIsEmptyRect(rect)) { self.hidden = YES; return; }
    if (!NSEqualRects(self.frame, rect)) self.frame = rect;
    CGFloat zoom = NSWidth(rect) / logical;
    if (self.pageZoom != zoom) self.pageZoom = zoom;

    self.wantsLayer = YES;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    self.drawing = [args[@"drawing"] boolValue];
    [self setCutouts:args[@"holes"] controls:args[@"controls"] scale:scale];
    [self placeInk:args[@"ink"] scale:scale];
    [CATransaction commit];
    self.hidden = NO;
}
@end
