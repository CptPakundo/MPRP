package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/CptPakundo/MPRP/internal/capture"
	"github.com/CptPakundo/MPRP/internal/core"
	"github.com/CptPakundo/MPRP/internal/dbus"
	"github.com/CptPakundo/MPRP/internal/dbus/dbustest"
	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/notify"
	"github.com/CptPakundo/MPRP/internal/store"
	"github.com/CptPakundo/MPRP/internal/updater"
)

// With no tray icon (Linux), a version found in the background that will not install itself is announced once
// through the desktop's notification service: here a fake one on a fake session bus.
func TestUpdateNoticeOverTheBus(t *testing.T) {
	defer func(old bool) { notifyOverBus = old }(notifyOverBus)
	notifyOverBus = true
	defer func(old string) { updater.APIBase = old }(updater.APIBase)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v99.0.0","body":"notes","html_url":"x","assets":[]}`)
	}))
	defer gh.Close()
	updater.APIBase = gh.URL

	bus := dbustest.New(t)
	var mu sync.Mutex
	var shown [][]any
	bus.Own("org.freedesktop.Notifications", func(m *dbus.Message) dbustest.Reply {
		mu.Lock()
		defer mu.Unlock()
		shown = append(shown, m.Body)
		return dbustest.Reply{Sig: "u", Body: []any{uint32(len(shown))}}
	})
	a, logs := autoApp(t)
	setApp(t, a.st, `{"checkUpdates":true,"autoUpdate":false}`)
	a.notifier = &notify.Notifier{Address: bus.Address, AppName: "MPRP", Log: a.log}
	defer a.notifier.Close()

	if _, err := a.checkUpdates(false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.checkUpdates(false); err != nil { // the same version again: no second notice
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(shown) != 1 {
		t.Fatalf("%d notices, want 1; log:\n%s", len(shown), logs())
	}
	if title, text := shown[0][3], shown[0][4]; title != "MPRP 99.0.0 is available" ||
		text != "You have "+version+". Click here to see what's new and install it." {
		t.Errorf("notice %q / %q", title, text)
	}
	if !strings.Contains(logs(), "Showed an update notice.") {
		t.Errorf("log:\n%s", logs())
	}
}

// Without a tray icon and away from Linux (macOS built without Cocoa), nothing is shown and nothing is asked.
func TestNoNoticeWithoutTrayOrBus(t *testing.T) {
	defer func(old bool) { notifyOverBus = old }(notifyOverBus)
	notifyOverBus = false
	a, _ := autoApp(t)
	if a.notify("title", "text") {
		t.Error("shown with neither a tray icon nor a notification service")
	}
	if a.getNotifier() != nil {
		t.Error("a notifier was made")
	}
}

// "Hide what I'm watching" from the tray or the menu bar is saved like the switch in the window and reaches the engine.
func TestHideTitleFromTheMenu(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	lg := func(l slog.Level, m string) { logs = append(logs, l.String()+" "+m) }
	eng := engine.New(st.Config(), engine.Options{Log: lg})
	setHideTitle(st, eng, lg, true)
	if !st.Config().HideTitle || !eng.Config().HideTitle || st.Values()["hideTitle"] != true {
		t.Fatalf("on: saved %v, engine %v", st.Config().HideTitle, eng.Config().HideTitle)
	}
	setHideTitle(st, eng, lg, false)
	if st.Config().HideTitle || eng.Config().HideTitle {
		t.Fatal("off again")
	}
	if !strings.Contains(strings.Join(logs, "\n"), "Hide what I'm watching turned on from the menu.") {
		t.Fatal(logs)
	}
	if after := st.Config(); after.PauseClearMinutes != 30 || after.LinkButton != true {
		t.Fatalf("nothing else changes: %+v", after)
	}
}

// "Show the title on my streams" from the tray or the menu bar is saved and reaches the engine, and the window's
// status carries it (with the hide switch), so an open window follows the menu.
func TestStreamTitleFromTheMenuReachesTheWindow(t *testing.T) {
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lg := func(slog.Level, string) {}
	eng := engine.New(st.Config(), engine.Options{Log: lg})
	a := &app{st: st, eng: eng, log: lg}
	if s := a.statusNow(); s.StreamTitle != core.StreamAuto || s.HideTitle {
		t.Fatalf("by default: %+v", s)
	}
	setStreamTitle(st, eng, lg, true)
	want := core.StreamAuto // where the program can tell when Discord shares the screen; otherwise all the time
	if !capture.Supported() {
		want = core.StreamAlways
	}
	if s := a.statusNow(); s.StreamTitle != want || st.Values()["streamTitle"] != string(want) {
		t.Errorf("on: status %q, saved %v, want %q", s.StreamTitle, st.Values()["streamTitle"], want)
	}
	setStreamTitle(st, eng, lg, false)
	want = core.StreamAuto // where the program cannot tell, never is "auto"
	if capture.Supported() {
		want = core.StreamOff
	}
	if s := a.statusNow(); s.StreamTitle != want {
		t.Errorf("off: status %q, want %q", s.StreamTitle, want)
	}
	b, err := json.Marshal(a.statusNow())
	if err != nil || !strings.Contains(string(b), `"streamTitle":"`+string(want)+`"`) {
		t.Errorf("the window reads %s (%v)", b, err)
	}
}
