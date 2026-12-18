//go:build darwin && cgo

// The localplace window: the command center page in a native window, dark
// like the page, reused when it's opened again. Links that leave this
// computer (localplace.dev, GitHub) open in the default browser.

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

@interface LPWindow : NSObject <NSWindowDelegate, WKNavigationDelegate, WKUIDelegate>
@property(strong) NSWindow *win;
@property(strong) WKWebView *web;
@property(copy) NSString *home; // http://127.0.0.1:port
@end

static LPWindow *lpShared;

static BOOL lpIsLocal(NSURL *u, NSString *home) {
    return u && [[NSString stringWithFormat:@"%@://%@:%@", u.scheme, u.host, u.port] isEqualToString:home];
}

static NSMenu *lpMenu(NSString *title, NSArray *items) {
    NSMenu *m = [[NSMenu alloc] initWithTitle:title];
    for (NSArray *it in items) {
        if (it.count == 0) { [m addItem:[NSMenuItem separatorItem]]; continue; }
        [m addItemWithTitle:it[0] action:NSSelectorFromString(it[1]) keyEquivalent:it[2]];
    }
    return m;
}

static void lpEnsureMenu(void) {
    // Copy, paste, reload and close need menu items, even in a menu bar app.
    if (!NSApp.mainMenu) {
        NSApp.mainMenu = [NSMenu new];
        NSMenuItem *appItem = [NSMenuItem new];
        appItem.submenu = [[NSMenu alloc] initWithTitle:@"localplace"];
        [NSApp.mainMenu addItem:appItem];
    }
    if ([NSApp.mainMenu itemWithTitle:@"Edit"]) return;
    NSArray *menus = @[
        @[@"Edit", @[@[@"Undo", @"undo:", @"z"], @[@"Redo", @"redo:", @"Z"], @[], @[@"Cut", @"cut:", @"x"], @[@"Copy", @"copy:", @"c"], @[@"Paste", @"paste:", @"v"], @[@"Select All", @"selectAll:", @"a"]]],
        @[@"View", @[@[@"Reload", @"reload:", @"r"]]],
        @[@"Window", @[@[@"Close Window", @"performClose:", @"w"], @[@"Minimize", @"performMiniaturize:", @"m"]]],
    ];
    for (NSArray *m in menus) {
        NSMenuItem *item = [[NSMenuItem alloc] initWithTitle:m[0] action:nil keyEquivalent:@""];
        item.submenu = lpMenu(m[0], m[1]);
        [NSApp.mainMenu addItem:item];
    }
}

@implementation LPWindow
- (void)build {
    NSRect frame = NSMakeRect(0, 0, 920, 860);
    self.win = [[NSWindow alloc] initWithContentRect:frame
                                           styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
                                             backing:NSBackingStoreBuffered defer:NO];
    self.win.title = @"localplace";
    self.win.titlebarAppearsTransparent = YES;
    self.win.titleVisibility = NSWindowTitleHidden;
    self.win.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    self.win.backgroundColor = [NSColor colorWithSRGBRed:0.027 green:0.039 blue:0.11 alpha:1];
    self.win.releasedWhenClosed = NO;
    self.win.delegate = self;
    self.win.minSize = NSMakeSize(480, 420);
    [self.win center];
    [self.win setFrameAutosaveName:@"localplace-command-center"];

    WKWebViewConfiguration *cfg = [WKWebViewConfiguration new];
    cfg.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
    self.web = [[WKWebView alloc] initWithFrame:self.win.contentView.bounds configuration:cfg];
    self.web.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    self.web.navigationDelegate = self;
    self.web.UIDelegate = self;
    [self.web setValue:@NO forKey:@"drawsBackground"]; // the window's sky shows until the page paints
    [self.win.contentView addSubview:self.web];
}

- (void)show:(NSString *)url {
    NSURL *u = [NSURL URLWithString:url];
    NSString *home = [NSString stringWithFormat:@"%@://%@:%@", u.scheme, u.host, u.port];
    if (!self.win) [self build];
    if (![home isEqualToString:self.home] || !self.web.URL) {
        self.home = home;
        [self.web loadRequest:[NSURLRequest requestWithURL:u]];
    }
    // A real app while its window is open: in the Dock and Cmd-Tab.
    [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
    lpEnsureMenu();
    [self.win makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
}

- (void)reload:(id)sender { [self.web reload]; }

// Closed: back to just the @ in the menu bar.
- (void)windowWillClose:(NSNotification *)n {
    [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
}

// Leaving this computer: open it in the browser instead.
- (void)webView:(WKWebView *)w decidePolicyForNavigationAction:(WKNavigationAction *)a decisionHandler:(void (^)(WKNavigationActionPolicy))done {
    NSURL *u = a.request.URL;
    if (lpIsLocal(u, self.home) || [u.scheme isEqualToString:@"about"]) { done(WKNavigationActionPolicyAllow); return; }
    if ([u.scheme isEqualToString:@"http"] || [u.scheme isEqualToString:@"https"]) [[NSWorkspace sharedWorkspace] openURL:u];
    done(WKNavigationActionPolicyCancel);
}

- (WKWebView *)webView:(WKWebView *)w createWebViewWithConfiguration:(WKWebViewConfiguration *)c forNavigationAction:(WKNavigationAction *)a windowFeatures:(WKWindowFeatures *)f {
    NSURL *u = a.request.URL;
    if ([u.scheme isEqualToString:@"http"] || [u.scheme isEqualToString:@"https"]) [[NSWorkspace sharedWorkspace] openURL:u];
    return nil;
}
@end

void lpShowWindow(const char *url) {
    NSString *s = [NSString stringWithUTF8String:url];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!lpShared) lpShared = [LPWindow new];
        [lpShared show:s];
    });
}
