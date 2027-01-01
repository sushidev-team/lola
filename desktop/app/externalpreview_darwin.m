// A standalone WKWebView per external Preview tab. These views have ordinary
// browser navigation and no Wails handlers, proxy cookies or active debugging hooks until the user opens Developer Tools.
#import <Cocoa/Cocoa.h>
#import <QuartzCore/QuartzCore.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#import "sessionpreview_darwin.h"

static BOOL webURL(NSURL *url) {
    return url.host.length && !url.user && !url.password &&
        ([url.scheme.lowercaseString isEqual:@"https"] || [url.scheme.lowercaseString isEqual:@"http"]);
}

static NSArray<NSString *> *observedPageKeys(void) {
    return @[@"URL", @"title", @"canGoBack", @"loading", @"estimatedProgress"];
}

static BOOL downloadURLAllowed(WKWebView *page, NSURL *url) {
    return page && webURL(url) && (![page isKindOfClass:LolaSessionPage.class] || [(LolaSessionPage *)page owns:url]);
}

@interface LolaExternalPreview : NSObject <WKScriptMessageHandler, WKScriptMessageHandlerWithReply, WKUIDelegate, WKNavigationDelegate, WKDownloadDelegate>
@property(nonatomic, weak) WKWebView *host;
@property(nonatomic, copy) NSString *debugSource;
@property(nonatomic, copy) NSString *pageSource;
@property(nonatomic, weak) WKWebView *debugPage;
@property(nonatomic, copy) NSString *debugToken;
@property(nonatomic, strong) NSMutableDictionary<NSNumber *, WKWebView *> *tabs;
@property(nonatomic, strong) WKWebsiteDataStore *siteData;
@property(nonatomic, strong) NSMapTable<WKDownload *, NSURL *> *downloadDestinations;
@end

@implementation LolaExternalPreview
- (void)retireSessionPages:(NSNotification *)note {
    for (NSNumber *key in self.tabs.allKeys) {
        LolaSessionPage *page = (id)self.tabs[key];
        if (![page isKindOfClass:LolaSessionPage.class] || ![page.storeToken isEqual:note.object]) continue;
        [self send:page data:@{@"type":@"error", @"message":@"This session no longer reports this dev server."}];
        [self removeTab:key];
    }
}

- (void)loadSessionPage:(NSDictionary *)route tab:(NSNumber *)tab args:(NSDictionary *)args API_AVAILABLE(macos(14.0)) {
    NSURL *url = [NSURL URLWithString:route[@"url"]];
    if (!webURL(url)) return;
    [self removeTab:tab];
    WKWebsiteDataStore *store = lolaSessionStore(route);
    if (!store) {
        [self emit:@{@"id":tab, @"instance":args[@"instance"], @"type":@"error", @"message":@"This dev server changed. Reopen its preview."}];
        return;
    }
    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
    config.websiteDataStore = store;
    WKContentWorld *world = WKContentWorld.defaultClientWorld;
    NSString *source = [@"(()=>{const lolaNativePage={post:m=>webkit.messageHandlers.lolaPageEvent.postMessage(m),listen:f=>globalThis.lolaReceive=f};" stringByAppendingFormat:@"%@\n})();", self.pageSource];
    WKUserScript *script = [[WKUserScript alloc] initWithSource:source injectionTime:WKUserScriptInjectionTimeAtDocumentEnd forMainFrameOnly:YES inContentWorld:world];
    [config.userContentController addUserScript:script];
    [config.userContentController addScriptMessageHandler:self contentWorld:world name:@"lolaPageEvent"];
    LolaSessionPage *local = [[LolaSessionPage alloc] initWithFrame:NSMakeRect(0,0,800,600) configuration:config];
    local.site = url;
    local.storeToken = route[@"token"];
    local.instance = args[@"instance"];
    local.picker = script;
    local.hidden = YES;
    local.navigationDelegate = self;
    local.UIDelegate = self;
    self.tabs[tab] = local;
    [self.host addSubview:local];
    for (NSString *key in observedPageKeys()) [local addObserver:self forKeyPath:key options:0 context:NULL];
    [local loadRequest:[NSURLRequest requestWithURL:url]];
}

- (void)send:(WKWebView *)page data:(NSDictionary *)data {
    NSNumber *tab = [self.tabs allKeysForObject:page].firstObject;
    if (!tab) return;
    NSMutableDictionary *detail = data.mutableCopy;
    detail[@"id"] = tab;
    if ([page isKindOfClass:LolaSessionPage.class]) detail[@"instance"] = ((LolaSessionPage *)page).instance;
    [self emit:detail];
}
- (void)emit:(NSDictionary *)detail {
    [self.host callAsyncJavaScript:@"window.dispatchEvent(new CustomEvent('lola-external-preview', {detail}))"
        arguments:@{@"detail":detail} inFrame:nil inContentWorld:WKContentWorld.pageWorld completionHandler:nil];
}

- (void)observeValueForKeyPath:(NSString *)key ofObject:(WKWebView *)page change:(NSDictionary *)change context:(void *)context {
    if ([key isEqual:@"loading"] || [key isEqual:@"estimatedProgress"]) {
        [self send:page data:@{@"type":@"progress", @"loading":@(page.isLoading), @"fraction":@(page.estimatedProgress)}];
        return;
    }
    [self send:page data:@{@"type":@"location", @"url":page.URL.absoluteString ?: @"",
                            @"title":page.title ?: @"", @"back":@(page.canGoBack)}];
}

- (void)webView:(WKWebView *)page didFinishNavigation:(WKNavigation *)navigation {
    NSURL *url = page.URL;
    if (!webURL(url)) return;
    if ([page isKindOfClass:LolaSessionPage.class]) { [self send:page data:@{@"type":@"loaded"}]; return; }
    [page evaluateJavaScript:@"document.querySelector('link[rel~=\"icon\" i][href]')?.href?.slice(0, 32769) || ''"
        inFrame:nil inContentWorld:WKContentWorld.defaultClientWorld completionHandler:^(id icon, NSError *error) {
        if (!error && [page.URL isEqual:url] && [icon isKindOfClass:NSString.class])
            [self send:page data:@{@"type":@"favicon", @"url":url.absoluteString, @"icon":icon}];
    }];
}

- (void)webView:(WKWebView *)page decidePolicyForNavigationAction:(WKNavigationAction *)action
        decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
    NSURL *url = action.request.URL;
    if ([page isKindOfClass:LolaSessionPage.class] && action.targetFrame.mainFrame &&
        ![(LolaSessionPage *)page owns:url]) {
        if (!page.hidden && webURL(url) && action.navigationType == WKNavigationTypeLinkActivated)
            [self send:page data:@{@"type":@"new-tab", @"url":url.absoluteString}];
        decide(WKNavigationActionPolicyCancel);
        return;
    }
    if (action.shouldPerformDownload) {
        decide(downloadURLAllowed(page, url) ? WKNavigationActionPolicyDownload : WKNavigationActionPolicyCancel);
        return;
    }
    if (action.targetFrame && action.navigationType == WKNavigationTypeLinkActivated &&
        ((action.modifierFlags & NSEventModifierFlagCommand) || action.buttonNumber == 2) && webURL(url)) {
        if (!page.hidden) [self send:page data:@{@"type":@"new-tab", @"url":url.absoluteString}];
        decide(WKNavigationActionPolicyCancel);
        return;
    }
    decide((webURL(url) || (!action.targetFrame.mainFrame && [url.absoluteString isEqual:@"about:blank"]))
           ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)page decidePolicyForNavigationResponse:(WKNavigationResponse *)response
        decisionHandler:(void (^)(WKNavigationResponsePolicy))decide {
    if ([page isKindOfClass:LolaSessionPage.class] && response.forMainFrame && ![(LolaSessionPage *)page owns:response.response.URL]) {
        [self send:page data:@{@"type":@"error", @"message":@"The dev server redirected outside this session’s preview."}];
        decide(WKNavigationResponsePolicyCancel);
        return;
    }
    if ([response.response isKindOfClass:NSHTTPURLResponse.class]) {
        NSString *header = [(NSHTTPURLResponse *)response.response valueForHTTPHeaderField:@"Content-Disposition"];
        NSString *disposition = [[header componentsSeparatedByString:@";"].firstObject
            stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceCharacterSet];
        if ([disposition.lowercaseString isEqual:@"attachment"]) {
            decide(downloadURLAllowed(page, response.response.URL) ? WKNavigationResponsePolicyDownload : WKNavigationResponsePolicyCancel);
            return;
        }
    }
    decide(WKNavigationResponsePolicyAllow);
}

- (void)webView:(WKWebView *)page navigationAction:(WKNavigationAction *)action didBecomeDownload:(WKDownload *)download {
    download.delegate = self;
}

- (void)webView:(WKWebView *)page navigationResponse:(WKNavigationResponse *)response didBecomeDownload:(WKDownload *)download {
    download.delegate = self;
}

- (void)download:(WKDownload *)download willPerformHTTPRedirection:(NSHTTPURLResponse *)response newRequest:(NSURLRequest *)request
        decisionHandler:(void (^)(WKDownloadRedirectPolicy))decide {
    decide(downloadURLAllowed(download.webView, request.URL) ? WKDownloadRedirectPolicyAllow : WKDownloadRedirectPolicyCancel);
}

- (void)download:(WKDownload *)download decideDestinationUsingResponse:(NSURLResponse *)response suggestedFilename:(NSString *)suggestedFilename
        completionHandler:(void (^)(NSURL *))complete {
    if (!downloadURLAllowed(download.webView, response.URL)) { complete(nil); return; }
    NSFileManager *files = NSFileManager.defaultManager;
    NSError *error = nil;
    NSURL *directory = [files URLForDirectory:NSDownloadsDirectory inDomain:NSUserDomainMask appropriateForURL:nil create:YES error:&error];
    if (!directory) { complete(nil); [download.webView presentError:error]; return; }
    NSString *name = suggestedFilename.lastPathComponent;
    if (!name.length || [name hasPrefix:@"."] || [name isEqual:@"/"]) name = @"Download";
    NSURL *destination = [directory URLByAppendingPathComponent:name isDirectory:NO];
    // Two downloads can request a destination before WebKit creates either file.
    NSSet *pending = [NSSet setWithArray:self.downloadDestinations.objectEnumerator.allObjects];
    for (NSUInteger copy = 2; [files fileExistsAtPath:destination.path] || [pending containsObject:destination]; copy++) {
        NSString *numbered = [NSString stringWithFormat:@"%@ (%lu)", name.stringByDeletingPathExtension, (unsigned long)copy];
        if (name.pathExtension.length) numbered = [numbered stringByAppendingPathExtension:name.pathExtension];
        destination = [directory URLByAppendingPathComponent:numbered isDirectory:NO];
    }
    [self.downloadDestinations setObject:destination forKey:download];
    complete(destination);
}

- (void)downloadDidFinish:(WKDownload *)download {
    [self.downloadDestinations removeObjectForKey:download];
}

- (void)download:(WKDownload *)download didFailWithError:(NSError *)error resumeData:(NSData *)resumeData {
    [self.downloadDestinations removeObjectForKey:download];
    if (![error.domain isEqual:NSURLErrorDomain] || error.code != NSURLErrorCancelled)
        [download.webView presentError:error];
}

- (WKWebView *)webView:(WKWebView *)page createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
    forNavigationAction:(WKNavigationAction *)action windowFeatures:(WKWindowFeatures *)features {
    NSURL *url = action.request.URL;
    if (!page.hidden && webURL(url)) [self send:page data:@{@"type":@"new-tab", @"url":url.absoluteString}];
    return nil;
}

- (void)webView:(WKWebView *)page didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    // WKWebView reports the legacy FrameLoadInterruptedByPolicyChange (102) when a response becomes a download.
    if ([error.domain isEqual:@"WebKitErrorDomain"] && error.code == 102) return;
    if (![error.domain isEqual:NSURLErrorDomain] || error.code != NSURLErrorCancelled)
        [self send:page data:@{@"type":@"error", @"message":error.localizedDescription}];
}

// This handler belongs only to the host main frame. All evaluations below
// explicitly target a separate, visible external page, never the Wails view.
- (void)stopDebugging {
    WKWebView *page = self.debugPage;
    if (!page) return;
    [page.configuration.userContentController removeAllUserScripts];
    if ([page isKindOfClass:LolaSessionPage.class])
        [page.configuration.userContentController addUserScript:((LolaSessionPage *)page).picker];
    [page callAsyncJavaScript:@"if(window.__lolaTools?.token === token){window.__lolaTools.run({op:'close'}); delete window.__lolaTools}"
        arguments:@{@"token":self.debugToken} inFrame:nil inContentWorld:WKContentWorld.pageWorld completionHandler:nil];
    self.debugPage = nil;
    self.debugToken = nil;
}

- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)msg
                 replyHandler:(void (^)(id, NSString *))reply {
    if (!msg.frameInfo.mainFrame || msg.webView != self.host || ![msg.body isKindOfClass:NSDictionary.class]) {
        reply(nil, @"Invalid preview tools request."); return;
    }
    NSDictionary *args = msg.body;
    if ([msg.name isEqual:@"lolaSessionSnapshot"] || [msg.name isEqual:@"lolaAnnotationSnapshot"]) {
        WKWebView *view = self.host;
        CGRect rect;
        BOOL session = [msg.name isEqual:@"lolaSessionSnapshot"];
        if (session) {
            LolaSessionPage *page = (id)self.tabs[args[@"id"]];
            if (![page isKindOfClass:LolaSessionPage.class] || page.hidden || ![page.instance isEqual:args[@"instance"]] ||
                ![page owns:page.URL] || NSIsEmptyRect(page.bounds)) { reply(nil, @"Preview is unavailable."); return; }
            NSDictionary *crop = args[@"crop"];
            CGFloat w = NSWidth(page.bounds), h = NSHeight(page.bounds);
            rect = CGRectIntersection(page.bounds, CGRectMake([crop[@"x"] doubleValue]*w, [crop[@"y"] doubleValue]*h,
                [crop[@"w"] doubleValue]*w, [crop[@"h"] doubleValue]*h));
            view = page;
        } else {
            // The host computes the crop from its own drawing surface. CSS pixels
            // differ from view points at non-default Lola window zoom.
            CGFloat viewport = [args[@"viewport"] doubleValue];
            CGRect bounds = self.host.bounds;
            if (!(viewport > 0)) { reply(nil, @"Preview is unavailable."); return; }
            CGFloat scale = bounds.size.width / viewport;
            rect = CGRectMake([args[@"x"] doubleValue] * scale, [args[@"y"] doubleValue] * scale,
                                     [args[@"w"] doubleValue] * scale, [args[@"h"] doubleValue] * scale);
        }
        if (CGRectIsEmpty(rect) || !CGRectContainsRect(view.bounds, rect)) {
            reply(nil, @"Preview moved during capture."); return;
        }
        WKSnapshotConfiguration *config = [WKSnapshotConfiguration new];
        config.rect = rect;
        config.snapshotWidth = @(rect.size.width * MIN(1.0, 1600.0 / MAX(rect.size.width, rect.size.height)));
        [view takeSnapshotWithConfiguration:config completionHandler:^(NSImage *image, NSError *error) {
            CGImageRef pixels = [image CGImageForProposedRect:NULL context:nil hints:nil];
            if (!pixels || error) { reply(nil, @"Could not capture the marked preview."); return; }
            // Only WebKit samples on the main thread. Encode the immutable crop
            // in the background so typing and drawing can continue.
            CGImageRetain(pixels);
            dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
                NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithCGImage:pixels];
                CGImageRelease(pixels);
                NSData *jpg = [rep representationUsingType:NSBitmapImageFileTypeJPEG properties:@{NSImageCompressionFactor:@0.9}];
                NSString *encoded = jpg.length && jpg.length <= 8*1024*1024 ? [jpg base64EncodedStringWithOptions:0] : nil;
                dispatch_async(dispatch_get_main_queue(), ^{
                    if (session && self.tabs[args[@"id"]] != view) reply(nil, @"Preview changed.");
                    else reply(encoded, encoded ? nil : @"Preview image is unavailable.");
                });
            });
        }];
        return;
    }
    NSString *token = args[@"token"];
    WKWebView *page = self.tabs[args[@"id"]];
    if (![token isKindOfClass:NSString.class] || ![[NSUUID alloc] initWithUUIDString:token] || !page) {
        reply(nil, @"Preview tab is unavailable."); return;
    }
    if ([args[@"op"] isEqual:@"open"] && !page.hidden) {
        [self stopDebugging];
        self.debugPage = page;
        self.debugToken = token;
        NSString *source = [NSString stringWithFormat:@"(()=>{ const token='%@'; if(window.__lolaTools?.token === token) return; %@; window.__lolaTools = {token,run:lolaPreviewDebugger()}; })()", [[NSUUID alloc] initWithUUIDString:token].UUIDString.lowercaseString, self.debugSource];
        WKUserScript *script = [[WKUserScript alloc] initWithSource:source injectionTime:WKUserScriptInjectionTimeAtDocumentStart forMainFrameOnly:YES];
        [page.configuration.userContentController addUserScript:script];
        [page evaluateJavaScript:source completionHandler:^(id result, NSError *err) { reply(@YES, err.localizedDescription); }];
        return;
    }
    if (page != self.debugPage || ![token isEqual:self.debugToken]) { reply(nil, @"Preview tools closed."); return; }
    if ([args[@"op"] isEqual:@"close"]) { [self stopDebugging]; reply(@YES, nil); return; }
    if (page.hidden) { reply(nil, @"Preview tab is hidden."); return; }
    [page callAsyncJavaScript:@"if(window.__lolaTools?.token !== cmd.token) return null; const json=JSON.stringify(window.__lolaTools.run(cmd)); if(json.length>8388608) throw Error('Page response is too large'); return json"
        arguments:@{@"cmd":args} inFrame:nil inContentWorld:WKContentWorld.pageWorld
        completionHandler:^(id result, NSError *err) { reply(result, err.localizedDescription); }];
}

- (void)removeTab:(NSNumber *)tab {
    WKWebView *page = self.tabs[tab];
    if (page && page == self.debugPage) [self stopDebugging];
    for (NSString *key in observedPageKeys()) [page removeObserver:self forKeyPath:key];
    if ([page isKindOfClass:LolaSessionPage.class]) {
        [page.configuration.userContentController removeScriptMessageHandlerForName:@"lolaPageEvent" contentWorld:WKContentWorld.defaultClientWorld];
    }
    [page stopLoading];
    [page removeFromSuperview];
    [self.tabs removeObjectForKey:tab];
    if (!self.tabs.count) self.siteData = nil;
}

- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    if ([message.name isEqual:@"lolaPageEvent"]) {
        LolaSessionPage *page = (id)message.webView;
        if ([page isKindOfClass:LolaSessionPage.class] && message.frameInfo.mainFrame &&
            [page owns:message.frameInfo.request.URL] && [message.body isKindOfClass:NSDictionary.class])
            [self send:page data:@{@"type":@"picker", @"instance":page.instance, @"message":message.body}];
        return;
    }
    if (!message.frameInfo.mainFrame || message.webView != self.host || ![message.body isKindOfClass:NSDictionary.class]) return;
    NSDictionary *args = message.body;
    NSNumber *tab = args[@"id"];
    if (![tab isKindOfClass:NSNumber.class]) return;
    NSString *action = args[@"action"];
    WKWebView *page = self.tabs[tab];
    if ([message.name isEqual:@"lolaSessionPreview"]) {
        if (@available(macOS 14.0, *)) {
            NSDictionary *route = args[@"route"];
            if ([action isEqual:@"load"] && route) {
                [self loadSessionPage:route tab:tab args:args];
                return;
            }
            LolaSessionPage *local = (id)page;
            if (![local isKindOfClass:LolaSessionPage.class] || ![args[@"instance"] isEqual:local.instance]) return;
            if ([action isEqual:@"place"]) { [local placeIn:self.host geometry:args]; return; }
            if ([action isEqual:@"command"]) {
                // Check the location in the destination JS context as well. A
                // navigation can commit between enqueue and execution.
                [local callAsyncJavaScript:@"if(location.origin === origin) globalThis.lolaReceive?.(cmd)"
                    arguments:@{@"origin":args[@"origin"], @"cmd":args[@"cmd"]} inFrame:nil
                    inContentWorld:WKContentWorld.defaultClientWorld completionHandler:nil];
                return;
            }
            if ([action isEqual:@"host-focus"]) { if (!local.hidden) [local.window makeFirstResponder:self.host]; return; }
            if ([action isEqual:@"focus"]) { [local.window makeFirstResponder:local]; return; }
        }
    }
    if (![message.name isEqual:@"lolaSessionPreview"] && [page isKindOfClass:LolaSessionPage.class]) {
        if (![action isEqual:@"load"]) return;
        [self removeTab:tab];
        page = nil;
    }
    if ([action isEqual:@"close"]) { [self removeTab:tab]; return; }
    if ([action isEqual:@"hide"]) { page.hidden = YES; return; }
    if ([action isEqual:@"back"]) { if (page.canGoBack) [page goBack]; return; }
    if ([action isEqual:@"reload"]) { [page reload]; return; }
    if ([action isEqual:@"load"]) {
        NSURL *url = [args[@"url"] isKindOfClass:NSString.class] ? [NSURL URLWithString:args[@"url"]] : nil;
        if (!webURL(url)) return;
        if (!page) {
            WKWebViewConfiguration *config = [WKWebViewConfiguration new];
            if (!self.siteData) self.siteData = [WKWebsiteDataStore nonPersistentDataStore];
            config.websiteDataStore = self.siteData;
            page = [[LolaPreviewPage alloc] initWithFrame:NSZeroRect configuration:config];
            page.hidden = YES;
            page.UIDelegate = self;
            page.navigationDelegate = self;
            self.tabs[tab] = page;
            [self.host addSubview:page];
            for (NSString *key in observedPageKeys()) [page addObserver:self forKeyPath:key options:0 context:NULL];
        }
        [page loadRequest:[NSURLRequest requestWithURL:url]];
    } else if ([action isEqual:@"place"] && page) {
        NSRect bounds = self.host.bounds;
        double width = [args[@"viewport"] doubleValue];
        if (width <= 0) return;
        double scale = NSWidth(bounds) / width;
        NSRect rect = NSMakeRect([args[@"x"] doubleValue]*scale, [args[@"y"] doubleValue]*scale,
                                 [args[@"width"] doubleValue]*scale, [args[@"height"] doubleValue]*scale);
        if (!self.host.isFlipped) rect.origin.y = NSHeight(bounds) - NSMaxY(rect);
        page.frame = NSIntersectionRect(bounds, rect);
        [CATransaction begin];
        [CATransaction setDisableActions:YES];
        [(LolaPreviewPage *)page setCutouts:args[@"holes"] controls:args[@"holes"] scale:scale];
        [CATransaction commit];
        page.hidden = NSIsEmptyRect(page.frame);
    }
}
@end

void lolaInstallExternalPreview(WKWebView *host, NSString *debugSource, NSString *pageSource) {
    static char key;
    if (!host || objc_getAssociatedObject(host, &key)) return;
    LolaExternalPreview *browser = [LolaExternalPreview new];
    browser.host = host;
    browser.debugSource = debugSource;
    browser.pageSource = pageSource;
    [NSNotificationCenter.defaultCenter addObserver:browser selector:@selector(retireSessionPages:) name:@"LolaPreviewRetired" object:nil];
    if (@available(macOS 14.0, *)) {
        [host.configuration.userContentController addScriptMessageHandler:browser name:@"lolaSessionPreview"];
        [host.configuration.userContentController addScriptMessageHandlerWithReply:browser contentWorld:WKContentWorld.pageWorld name:@"lolaSessionSnapshot"];
    }
    [host.configuration.userContentController addScriptMessageHandlerWithReply:browser contentWorld:WKContentWorld.pageWorld name:@"lolaAnnotationSnapshot"];
    [host.configuration.userContentController addScriptMessageHandlerWithReply:browser contentWorld:WKContentWorld.pageWorld name:@"lolaPreviewTools"];
    browser.tabs = [NSMutableDictionary new];
    browser.downloadDestinations = [NSMapTable strongToStrongObjectsMapTable];
    [host.configuration.userContentController addScriptMessageHandler:browser name:@"lolaExternalPreview"];
    objc_setAssociatedObject(host, &key, browser, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
}
