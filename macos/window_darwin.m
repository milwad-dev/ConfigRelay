#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>

@interface RelayWindow : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate, WKScriptMessageHandler>
@property(nonatomic, strong) NSWindow *window;
@property(nonatomic, strong) NSURL *startURL;
@property(nonatomic, strong) WKWebView *view;
@property(nonatomic, strong) NSStatusItem *tray;
@property(nonatomic, strong) NSMenuItem *summary, *visibility, *check, *linksItem, *service, *subscription;
@end

@implementation RelayWindow
- (void)showWindow {
    if (self.window.miniaturized) [self.window deminiaturize:nil];
    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
    self.visibility.title = @"Hide ConfigRelay";
}

- (void)toggleWindow:(id)sender {
    if (!self.window.visible || self.window.miniaturized) [self showWindow];
    else [self.window performClose:nil];
}

- (BOOL)windowShouldClose:(NSWindow *)window {
    [window orderOut:nil];
    self.visibility.title = @"Show ConfigRelay";
    return NO;
}

- (void)windowDidMiniaturize:(NSNotification *)note { self.visibility.title = @"Show ConfigRelay"; }
- (void)windowDidDeminiaturize:(NSNotification *)note { self.visibility.title = @"Hide ConfigRelay"; }
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
    [self showWindow];
    return NO;
}

- (void)trayAction:(NSMenuItem *)item {
    NSString *command = item.representedObject;
    if ([command isEqualToString:@"updates"]) [self showWindow];
    // Commands are constants from the menu, never strings supplied by a source.
    [self.view callAsyncJavaScript:@"window.relayTray(command)" arguments:@{@"command":command}
        inFrame:nil inContentWorld:WKContentWorld.pageWorld completionHandler:^(id value, NSError *error) {
            if (error) [self showWindow];
        }];
}

- (NSMenuItem *)addAction:(NSString *)title command:(NSString *)command {
    NSMenuItem *item = [self.tray.menu addItemWithTitle:title action:@selector(trayAction:) keyEquivalent:@""];
    item.representedObject = command;
    item.target = self;
    item.enabled = NO;
    return item;
}

- (void)createTray {
    self.tray = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
    self.tray.button.image = [NSImage imageWithSystemSymbolName:@"square.stack.3d.up" accessibilityDescription:@"ConfigRelay"];
    self.tray.button.toolTip = @"ConfigRelay";
    self.tray.menu = [NSMenu new];
    NSMenu *menu = self.tray.menu;
    menu.autoenablesItems = NO;
    self.summary = [menu addItemWithTitle:@"Starting ConfigRelay…" action:nil keyEquivalent:@""];
    self.summary.enabled = NO;
    self.visibility = [menu addItemWithTitle:@"Hide ConfigRelay" action:@selector(toggleWindow:) keyEquivalent:@""];
    self.visibility.target = self;
    [menu addItem:NSMenuItem.separatorItem];
    self.check = [self addAction:@"Run Check" command:@"run"];
    self.linksItem = [self addAction:@"Copy Verified Links" command:@"copy"];
    [menu addItem:NSMenuItem.separatorItem];
    self.service = [self addAction:@"Start Saved Service" command:@"service"];
    self.subscription = [self addAction:@"Copy Subscription URL" command:@"subscription"];
    [menu addItem:NSMenuItem.separatorItem];
    [self addAction:@"Software Updates…" command:@"updates"].enabled = YES;
    [menu addItemWithTitle:@"Quit ConfigRelay" action:@selector(terminate:) keyEquivalent:@"q"].target = NSApp;
}

- (void)updateTray:(NSDictionary *)state {
    BOOL checking = [state[@"checking"] boolValue];
    BOOL running = [state[@"running"] boolValue];
    NSInteger count = [state[@"verified"] integerValue];
    self.summary.title = checking ? @"Checking links…" :
        [NSString stringWithFormat:@"%ld verified in window", (long)count];
    self.check.title = checking ? @"Stop Check" : @"Run Check";
    self.check.enabled = [state[@"canRun"] boolValue];
    self.linksItem.enabled = count > 0;
    self.service.enabled = [state[@"canToggle"] boolValue];
    self.service.title = running ? @"Stop Background Service" : @"Start Saved Service";
    self.subscription.enabled = running;
    NSString *status = @"Service stopped";
    if (running) {
        status = [state[@"serviceChecking"] boolValue] ? @"Refreshing subscription" :
            ([state[@"serviceFailed"] boolValue] ? @"Last refresh failed" : @"Service running");
    }
    self.tray.button.toolTip = [NSString stringWithFormat:@"ConfigRelay · %@ · %@", self.summary.title, status];
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    [self createTray];
    NSMenu *bar = [NSMenu new];
    NSMenu *app = [NSMenu new];
    [bar addItemWithTitle:@"" action:nil keyEquivalent:@""].submenu = app;
    [app addItemWithTitle:@"Quit ConfigRelay" action:@selector(terminate:) keyEquivalent:@"q"];
    NSMenu *windowMenu = [[NSMenu alloc] initWithTitle:@"Window"];
    [bar addItemWithTitle:@"Window" action:nil keyEquivalent:@""].submenu = windowMenu;
    [windowMenu addItemWithTitle:@"Close to Menu Bar" action:@selector(performClose:) keyEquivalent:@"w"];
    NSMenu *edit = [[NSMenu alloc] initWithTitle:@"Edit"];
    [bar addItemWithTitle:@"Edit" action:nil keyEquivalent:@""].submenu = edit;
    [edit addItemWithTitle:@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
    [edit addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
    [edit addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
    [edit addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
    [edit addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
    NSApp.mainMenu = bar;

    WKWebViewConfiguration *config = [WKWebViewConfiguration new];
    config.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
    for (NSString *name in @[@"trayState", @"copyText", @"saveLinks", @"saveReport"])
        [config.userContentController addScriptMessageHandler:self name:name];
    WKWebView *view = [[WKWebView alloc] initWithFrame:NSZeroRect configuration:config];
    self.view = view;
    view.UIDelegate = self;
    view.navigationDelegate = self;
    self.window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0,0,1120,760)
        styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable | NSWindowStyleMaskMiniaturizable
        backing:NSBackingStoreBuffered defer:NO];
    self.window.releasedWhenClosed = NO;
    self.window.delegate = self;
    self.window.title = @"ConfigRelay";
    self.window.contentMinSize = NSMakeSize(460, 420);
    self.window.contentView = view;
    [self.window center];
    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
    [view loadRequest:[NSURLRequest requestWithURL:self.startURL]];
}

- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender {
    return NO;
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action
    decisionHandler:(void (^)(WKNavigationActionPolicy))decision {
    NSURL *url = action.request.URL;
    if (action.navigationType == WKNavigationTypeLinkActivated &&
        ([url.absoluteString isEqualToString:@"https://github.com/milwad-dev/ConfigRelay/releases"] ||
         [url.absoluteString isEqualToString:@"https://github.com/milwad-dev/ConfigRelay/releases/latest/download/ConfigRelay-macOS.dmg"]))
        [NSWorkspace.sharedWorkspace openURL:url];
    BOOL local = [url.scheme isEqualToString:@"http"] && [url.host isEqualToString:self.startURL.host]
        && [url.port isEqual:self.startURL.port];
    decision(local ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webView:(WKWebView *)webView runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
    initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))completion {
    NSOpenPanel *panel = NSOpenPanel.openPanel;
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result) {
        completion(result == NSModalResponseOK ? panel.URLs : nil);
    }];
}

- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    WKSecurityOrigin *origin = message.frameInfo.securityOrigin;
    if (!message.frameInfo.mainFrame || ![origin.protocol isEqualToString:@"http"] ||
        ![origin.host isEqualToString:self.startURL.host] || origin.port != self.startURL.port.integerValue) return;
    if ([message.name isEqualToString:@"trayState"]) {
        if ([message.body isKindOfClass:NSDictionary.class]) [self updateTray:message.body];
        return;
    }
    if (![message.body isKindOfClass:NSString.class]) return;
    if ([message.name isEqualToString:@"copyText"]) {
        NSPasteboard *board = NSPasteboard.generalPasteboard;
        [board clearContents];
        [board setString:message.body forType:NSPasteboardTypeString];
        return;
    }
    BOOL report = [message.name isEqualToString:@"saveReport"];
    if (!report && ![message.name isEqualToString:@"saveLinks"]) return;
    NSSavePanel *panel = NSSavePanel.savePanel;
    panel.nameFieldStringValue = report ? @"diagnostics.json" : @"verified.txt";
    [panel beginSheetModalForWindow:self.window completionHandler:^(NSModalResponse result) {
        if (result != NSModalResponseOK) return;
        NSError *error = nil;
        if (![message.body writeToURL:panel.URL atomically:YES encoding:NSUTF8StringEncoding error:&error])
            [NSApp presentError:error];
    }];
}
@end

void runWindow(const char *url) {
    @autoreleasepool {
        NSApplication *app = NSApplication.sharedApplication;
        __attribute__((objc_precise_lifetime)) RelayWindow *delegate = [RelayWindow new];
        delegate.startURL = [NSURL URLWithString:@(url)];
        app.delegate = delegate;
        [app run];
    }
}

void showError(const char *message) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        NSAlert *alert = [NSAlert new];
        alert.messageText = @"ConfigRelay could not start";
        alert.informativeText = @(message);
        [alert runModal];
    }
}
