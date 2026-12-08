//go:build darwin && cgo

// The macOS app: a menu bar icon and the settings window as a window of its own (WebKit), so no browser is needed.
// Cocoa only runs on the main thread, so the program's work runs beside it (RunMain). Only the macOS build contains
// this file; without cgo (cross-compiling), tray_other.go and the browser window are used instead.
package winsys

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=11.0
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework UserNotifications -mmacosx-version-min=11.0
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <UserNotifications/UserNotifications.h>
#include <stdatomic.h>
#include <stdlib.h>

static NSStatusItem *item;
static NSMenuItem *statusLine, *toggleItem, *hideItem, *streamItem;
static NSWindow *window;
static WKWebView *web;
static atomic_int pending; // the menu command waiting for the Go side: 1 open, 2 start/stop, 3 quit, 4 hide what is watched, 5 the title on streams

@interface MRController : NSObject <NSApplicationDelegate, NSWindowDelegate, WKUIDelegate, WKNavigationDelegate, UNUserNotificationCenterDelegate>
@end

@implementation MRController
- (void)act:(NSMenuItem *)sender { atomic_store(&pending, (int)sender.tag); }

// The app is opened again (Finder, Dock, Spotlight) while it runs: macOS does not start a second copy but tells this
// one, which shows its window.
- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
	atomic_store(&pending, 1);
	return NO;
}

- (void)windowWillClose:(NSNotification *)n { window = nil; web = nil; }

// A click on one of the program's notifications opens the settings window.
- (void)userNotificationCenter:(UNUserNotificationCenter *)c didReceiveNotificationResponse:(UNNotificationResponse *)r
	withCompletionHandler:(void (^)(void))done {
	if ([r.actionIdentifier isEqualToString:UNNotificationDefaultActionIdentifier]) atomic_store(&pending, 1);
	done();
}
// The app counts as in front while its window is: show the notification all the same.
- (void)userNotificationCenter:(UNUserNotificationCenter *)c willPresentNotification:(UNNotification *)n
	withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
	done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}

// alert() and confirm() from the page (WebKit shows nothing unless the app does)
- (void)webView:(WKWebView *)v runJavaScriptAlertPanelWithMessage:(NSString *)message initiatedByFrame:(WKFrameInfo *)frame
	completionHandler:(void (^)(void))done {
	if (!window) { done(); return; } // WebKit needs an answer even when the window has gone
	NSAlert *a = [NSAlert new];
	a.messageText = message;
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) { done(); }];
}
- (void)webView:(WKWebView *)v runJavaScriptConfirmPanelWithMessage:(NSString *)message initiatedByFrame:(WKFrameInfo *)frame
	completionHandler:(void (^)(BOOL))done {
	if (!window) { done(NO); return; }
	NSAlert *a = [NSAlert new];
	a.messageText = message;
	[a addButtonWithTitle:@"OK"];
	[a addButtonWithTitle:@"Cancel"];
	[a beginSheetModalForWindow:window completionHandler:^(NSModalResponse r) { done(r == NSAlertFirstButtonReturn); }];
}
// window.open (the release page): the user's browser
- (WKWebView *)webView:(WKWebView *)v createWebViewWithConfiguration:(WKWebViewConfiguration *)c
	forNavigationAction:(WKNavigationAction *)a windowFeatures:(WKWindowFeatures *)f {
	if (a.request.URL) [[NSWorkspace sharedWorkspace] openURL:a.request.URL];
	return nil;
}
// window.close() from the page (the program has quit)
- (void)webViewDidClose:(WKWebView *)v { [window close]; }
// the window only shows the program's own page; any other link opens in the browser
- (void)webView:(WKWebView *)v decidePolicyForNavigationAction:(WKNavigationAction *)a
	decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
	NSURL *u = a.request.URL;
	if ([u.host isEqualToString:@"127.0.0.1"] || [u.scheme isEqualToString:@"about"]) {
		decide(WKNavigationActionPolicyAllow);
		return;
	}
	if (u) [[NSWorkspace sharedWorkspace] openURL:u];
	decide(WKNavigationActionPolicyCancel);
}
@end

static MRController *controller;

// A menu that is never shown (the app has no menu bar of its own) but gives the window copy, paste and Cmd+W.
static void mainMenu(void) {
	NSMenu *bar = [NSMenu new];
	NSMenuItem *appItem = [bar addItemWithTitle:@"" action:nil keyEquivalent:@""];
	NSMenu *app = [NSMenu new];
	[app addItemWithTitle:@"Close Window" action:@selector(performClose:) keyEquivalent:@"w"];
	appItem.submenu = app;
	NSMenuItem *editItem = [bar addItemWithTitle:@"" action:nil keyEquivalent:@""];
	NSMenu *edit = [[NSMenu alloc] initWithTitle:@"Edit"];
	[edit addItemWithTitle:@"Undo" action:NSSelectorFromString(@"undo:") keyEquivalent:@"z"];
	[edit addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
	[edit addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
	[edit addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
	[edit addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
	editItem.submenu = edit;
	NSApp.mainMenu = bar;
}

static void macRunApp(void) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		controller = [MRController new];
		NSApp.delegate = controller;
		// The notification centre needs a bundle identifier: a bare program (a test build) has none, and asking for
		// the centre would stop it with an exception. The delegate is set before the app runs, as a click must find it.
		if ([NSBundle mainBundle].bundleIdentifier) [UNUserNotificationCenter currentNotificationCenter].delegate = controller;
		mainMenu();
		[NSApp run];
	}
}

static NSMenuItem *menuItem(NSMenu *m, NSString *title, NSString *key, int tag) {
	NSMenuItem *i = [m addItemWithTitle:title action:@selector(act:) keyEquivalent:key];
	i.target = controller;
	i.tag = tag;
	return i;
}

static void macTrayCreate(const void *png, int len, const char *tip) {
	NSData *data = [NSData dataWithBytes:png length:len];
	NSString *text = [NSString stringWithUTF8String:tip];
	dispatch_async(dispatch_get_main_queue(), ^{
		item = [[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength];
		NSImage *img = [[NSImage alloc] initWithData:data];
		img.size = NSMakeSize(18, 18);
		img.template = YES; // drawn in the menu bar's own colour, light or dark
		item.button.image = img;
		item.button.toolTip = text;
		NSMenu *m = [NSMenu new];
		m.autoenablesItems = NO;
		statusLine = [m addItemWithTitle:text action:nil keyEquivalent:@""];
		statusLine.enabled = NO;
		[m addItem:[NSMenuItem separatorItem]];
		menuItem(m, @"Open settings", @",", 1);
		toggleItem = menuItem(m, @"Stop showing on Discord", @"", 2);
		hideItem = menuItem(m, @"Hide what I'm watching", @"", 4);
		streamItem = menuItem(m, @"Show the title on my streams", @"", 5);
		[m addItem:[NSMenuItem separatorItem]];
		menuItem(m, @"Quit MPRP", @"q", 3);
		item.menu = m;
	});
}

static void macTraySetState(const char *tip, int running, int hidden, int streams) {
	NSString *text = [NSString stringWithUTF8String:tip];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!item) return;
		item.button.toolTip = text;
		statusLine.title = text;
		toggleItem.title = running ? @"Stop showing on Discord" : @"Show on Discord";
		hideItem.state = hidden ? NSControlStateValueOn : NSControlStateValueOff;
		streamItem.state = streams ? NSControlStateValueOn : NSControlStateValueOff;
	});
}

static void macTraySetImage(const void *png, int len) {
	NSData *data = [NSData dataWithBytes:png length:len];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!item) return;
		NSImage *img = [[NSImage alloc] initWithData:data];
		img.size = NSMakeSize(18, 18);
		img.template = YES;
		item.button.image = img;
	});
}

static int macTrayTakeAction(void) { return atomic_exchange(&pending, 0); }

static void macTrayRemove(void) {
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		if (item) [[NSStatusBar systemStatusBar] removeStatusItem:item];
		item = nil;
		dispatch_semaphore_signal(done);
	});
	dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 1500 * NSEC_PER_MSEC));
}

static void macShowWindow(const char *url) {
	NSURL *u = [NSURL URLWithString:[NSString stringWithUTF8String:url]];
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!window) {
			window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 660, 760)
				styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
				backing:NSBackingStoreBuffered defer:NO];
			window.releasedWhenClosed = NO;
			window.title = @"MPRP";
			window.delegate = controller;
			window.minSize = NSMakeSize(420, 400);
			// minimized, the window shows in the Dock as the app's logo (a web view's snapshot comes out blank). Read
			// from the app's own icon file: NSApp.applicationIconImage asks macOS's icon service and waits for its
			// answer here, on the main thread, and on a Mac whose icon service did not answer (an Intel Mac on CI)
			// the window never came (and the main thread, which also runs the menu, waited for good).
			NSString *icon = [[NSBundle mainBundle] pathForResource:@"MPRP" ofType:@"icns"];
			if (icon) window.miniwindowImage = [[NSImage alloc] initWithContentsOfFile:icon];
			[window center];
			[window setFrameAutosaveName:@"Settings"];
			web = [[WKWebView alloc] initWithFrame:window.contentView.bounds configuration:[WKWebViewConfiguration new]];
			web.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
			web.UIDelegate = controller;
			web.navigationDelegate = controller;
			window.contentView = web;
			[web loadRequest:[NSURLRequest requestWithURL:u]];
		}
		[window makeKeyAndOrderFront:nil];
		[window orderFrontRegardless]; // also when another app is active (opening the app again from the Finder)
		[NSApp activateIgnoringOtherApps:YES];
	});
}

// macNotify shows a notification: macOS asks the user once whether the app may (the answer is kept in System
// Settings > Notifications). It returns 0 when the program cannot notify at all (not an app bundle); whether the
// user allows it is known only later, so 1 means handed to macOS.
static int macNotify(const char *title, const char *text) {
	if (![NSBundle mainBundle].bundleIdentifier) return 0; // see macRunApp
	NSString *t = [NSString stringWithUTF8String:title], *b = [NSString stringWithUTF8String:text];
	UNUserNotificationCenter *center = [UNUserNotificationCenter currentNotificationCenter];
	[center requestAuthorizationWithOptions:UNAuthorizationOptionAlert completionHandler:^(BOOL granted, NSError *err) {
		if (!granted) return;
		UNMutableNotificationContent *m = [UNMutableNotificationContent new];
		m.title = t ? t : @"MPRP";
		m.body = b ? b : @"";
		UNNotificationRequest *r = [UNNotificationRequest requestWithIdentifier:[NSUUID UUID].UUIDString content:m trigger:nil];
		[center addNotificationRequest:r withCompletionHandler:nil];
	}];
	return 1;
}

static void macCloseWindow(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ [window close]; });
}
*/
import "C"

import (
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

// Cocoa wants the main thread: keep the main goroutine on it until RunMain hands it over.
func init() { runtime.LockOSThread() }

// macApp is true where this file is built: the menu bar icon and the window of its own exist.
const macApp = true

// The menu loop looks for a menu command every macTickEvery and refreshes the status every macRefreshTicks ticks; after a
// command it refreshes on the next tick. The commands are the numbers C.macTrayTakeAction returns (see pending above).
const (
	macTickEvery    = 250 * time.Millisecond
	macRefreshTicks = 4
	macCmdOpen      = 1
	macCmdToggle    = 2
	macCmdQuit      = 3
	macCmdHide      = 4
	macCmdStream    = 5
)

// RunMain runs the program (f) beside the Cocoa event loop, which takes over the main thread; the process ends when
// f returns.
func RunMain(f func()) {
	go func() {
		f()
		os.Exit(0)
	}()
	C.macRunApp()
}

// openNativeWindow shows the settings page in the app's own window.
func openNativeWindow(url string) bool {
	c := C.CString(url)
	defer C.free(unsafe.Pointer(c))
	C.macShowWindow(c)
	return true
}

// closeNativeWindow closes that window (when the program quits).
func closeNativeWindow() { C.macCloseWindow() }

// Tray is the menu bar icon.
type Tray struct {
	o    TrayOptions
	stop chan struct{}
	once sync.Once
}

// StartTray puts the icon in the menu bar. Its menu shows the status, Open settings, Show on Discord / Stop showing on Discord,
// Hide what I'm watching, Show the title on my streams and Quit.
func StartTray(o TrayOptions) *Tray {
	t := &Tray{o: o, stop: make(chan struct{})}
	icon := menuBarIcon(36, t.badge())
	p := C.CBytes(icon)
	defer C.free(p)
	st := t.state()
	c := C.CString(st.tip)
	defer C.free(unsafe.Pointer(c))
	C.macTrayCreate(p, C.int(len(icon)), c)
	t.push(st)
	go t.loop()
	return t
}

func (t *Tray) badge() bool { return t.o.Badge != nil && t.o.Badge() }

// setIcon shows the icon with or without the update dot.
func (t *Tray) setIcon(dot bool) {
	icon := menuBarIcon(36, dot)
	p := C.CBytes(icon)
	defer C.free(p)
	C.macTraySetImage(p, C.int(len(icon)))
}

// menuState is what the menu shows: the status line and the three things its items say or tick.
type menuState struct {
	tip                      string
	running, hidden, streams bool
}

func (t *Tray) state() menuState {
	st := menuState{tip: "MPRP"}
	if t.o.Tooltip != nil {
		st.tip = t.o.Tooltip()
	}
	if t.o.Running != nil {
		st.running = t.o.Running()
	}
	if t.o.Hidden != nil {
		st.hidden = t.o.Hidden()
	}
	if t.o.Streams != nil {
		st.streams = t.o.Streams()
	}
	return st
}

func (t *Tray) push(st menuState) {
	c := C.CString(st.tip)
	defer C.free(unsafe.Pointer(c))
	flag := func(on bool) C.int {
		if on {
			return 1
		}
		return 0
	}
	C.macTraySetState(c, flag(st.running), flag(st.hidden), flag(st.streams))
}

// loop hands menu commands to the program and keeps the status line current.
func (t *Tray) loop() {
	tick := time.NewTicker(macTickEvery) // menu commands wait at most this long
	defer tick.Stop()
	var last menuState
	n := 0
	lastBadge := t.badge()
	for {
		select {
		case <-t.stop:
			return
		case <-tick.C:
		}
		var f func()
		switch C.macTrayTakeAction() {
		case macCmdOpen:
			f = t.o.OnOpen
		case macCmdToggle:
			f = t.o.OnToggle
		case macCmdQuit:
			f = t.o.OnQuit
		case macCmdHide:
			f = t.o.OnHide
		case macCmdStream:
			f = t.o.OnStream
		}
		if f != nil {
			go f()
			n = macRefreshTicks - 1 // show the result soon
		}
		if n++; n >= macRefreshTicks {
			n = 0
			if st := t.state(); st != last {
				last = st
				t.push(st)
			}
			if b := t.badge(); b != lastBadge {
				lastBadge = b
				t.setIcon(b)
			}
		}
	}
}

// Close removes the icon.
func (t *Tray) Close() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		close(t.stop)
		C.macTrayRemove()
	})
}

// Balloon shows a notification through the notification centre; a click on it opens the settings window. macOS asks
// the user once whether the app may notify. It returns false when the program is not an app bundle (a bare build),
// which cannot notify.
func (t *Tray) Balloon(title, text string) bool {
	if t == nil {
		return false
	}
	ct, cx := C.CString(title), C.CString(text)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(cx))
	return C.macNotify(ct, cx) != 0
}
