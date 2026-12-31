#import <WebKit/WebKit.h>

// A native page occupies the CSS viewport. Holes let Lola's existing DOM
// annotations and their pointer handlers appear above it.
@interface LolaPreviewPage : WKWebView
- (void)setCutouts:(NSArray *)holes controls:(NSArray *)controls scale:(CGFloat)scale;
@end

@interface LolaSessionPage : LolaPreviewPage
@property(nonatomic, copy) NSString *instance;
@property(nonatomic, copy) NSString *storeToken;
@property(nonatomic, strong) NSURL *site;
@property(nonatomic, strong) WKUserScript *picker;
- (void)placeIn:(WKWebView *)host geometry:(NSDictionary *)args;
- (BOOL)owns:(NSURL *)url;
@end

WKWebsiteDataStore *lolaSessionStore(NSDictionary *route) API_AVAILABLE(macos(14.0));
