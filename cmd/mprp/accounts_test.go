package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/engine"
	"github.com/CptPakundo/MPRP/internal/store"
)

// servicesCheckEvery is how often the sign-ins against fakeServices ask whether they were approved.
const servicesCheckEvery = 10 * time.Millisecond

// fakeServices stands in for plex.tv, Stremio and a Jellyfin server at one address. Its Plex code and Quick Connect
// code are approved only once approve is set; it records every sign-out it is told about, and whether a sign-in still
// waited for approval at that moment (as waiting reports it).
type fakeServices struct {
	*httptest.Server
	mu        sync.Mutex
	approve   bool
	waiting   func() bool // set by the test
	signouts  []string    // "<service> <token>", in the order they came
	waitedFor []bool      // per sign-out: whether a sign-in still waited when it came
}

func newFakeServices(t *testing.T) *fakeServices {
	f := &fakeServices{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/users/signout": // plex.tv
			f.signedOut("plex " + r.Header.Get("X-Plex-Token"))
			w.WriteHeader(http.StatusNoContent)
			return
		case "/api/logout": // Stremio
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.signedOut("stremio " + body["authKey"])
			fmt.Fprint(w, `{"result":{"success":true}}`)
			return
		case "/Sessions/Logout": // Jellyfin
			f.signedOut("jellyfin " + r.Header.Get("X-Emby-Token"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.mu.Lock()
		approve := f.approve
		f.mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/pins":
			fmt.Fprint(w, `{"id":77,"code":"samplecode","expiresIn":1800,"authToken":null}`)
		case "/api/v2/pins/77":
			if approve {
				fmt.Fprint(w, `{"id":77,"code":"samplecode","authToken":"plex-new"}`)
			} else {
				fmt.Fprint(w, `{"id":77,"code":"samplecode","authToken":null}`)
			}
		case "/api/v2/user":
			fmt.Fprint(w, `{"id":12345,"username":"SampleUser","title":"Sample User"}`)
		case "/api/v2/resources":
			fmt.Fprint(w, `[{"name":"Sample server","provides":"server","owned":true,"clientIdentifier":"srv-a","accessToken":"t1","connections":[]}]`)
		case "/System/Info/Public":
			fmt.Fprint(w, `{"ServerName":"Sample Server","Version":"12.2.0","ProductName":"Jellyfin Server","Id":"j1"}`)
		case "/QuickConnect/Initiate":
			fmt.Fprint(w, `{"Authenticated":false,"Secret":"qc","Code":"654321"}`)
		case "/QuickConnect/Connect":
			fmt.Fprintf(w, `{"Authenticated":%t}`, approve)
		case "/Users/AuthenticateWithQuickConnect":
			fmt.Fprint(w, `{"User":{"Name":"sample","Id":"u1"},"AccessToken":"jellyfin-new"}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(f.Server.Close)
	return f
}

// signedOut records a sign-out, and whether a sign-in still waited for approval when it came.
func (f *fakeServices) signedOut(call string) {
	f.mu.Lock()
	waiting := f.waiting
	f.mu.Unlock()
	still := waiting != nil && waiting() // outside the lock: it reads the accounts' state
	f.mu.Lock()
	f.signouts = append(f.signouts, call)
	f.waitedFor = append(f.waitedFor, still)
	f.mu.Unlock()
}

// Restore defaults' accounts half: every waiting sign-in is stopped before any service is told, every service is
// told, and a sign-in that waited saves nothing when it is approved afterwards.
func TestSignOutAllTellsEveryService(t *testing.T) {
	f := newFakeServices(t)
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var logs []string
	lg := func(l slog.Level, m string) { mu.Lock(); logs = append(logs, l.String()+" "+m); mu.Unlock() }
	eng := engine.New(st.Config(), engine.Options{Log: lg})
	a := &app{st: st, eng: eng, log: lg,
		plex: &plexAccount{st: st, eng: eng, log: lg, tv: f.URL, every: servicesCheckEvery,
			openURL: func(string) bool { return true }}, // no browser opens
		stremio:  &stremioAccount{st: st, eng: eng, log: lg, api: f.URL, every: servicesCheckEvery},
		jellyfin: &jellyfinAccount{st: st, eng: eng, log: lg, every: servicesCheckEvery},
	}
	t.Cleanup(func() {
		for _, acc := range a.accounts() {
			acc.stopWaiting()
		}
	})
	f.mu.Lock()
	f.waiting = func() bool { return a.plex.state()["waiting"] == true || a.jellyfin.state()["waiting"] == true }
	f.mu.Unlock()

	// signed in to all three
	if err := st.SetHidden([]string{"plexToken", "plexClient", "stremioKey", "jellyfinAddress", "jellyfinToken", "jellyfinProduct", "jellyfinDevice"},
		map[string]any{"plexToken": "plex-old", "plexClient": "sample-client", "stremioKey": "stremio-old", "jellyfinAddress": f.URL,
			"jellyfinToken": "jellyfin-old", "jellyfinProduct": "Jellyfin", "jellyfinDevice": "sample-device"}); err != nil {
		t.Fatal(err)
	}
	// and a new Plex sign-in and a Quick Connect code wait for approval
	if s, err := a.plex.signIn(); err != nil || s["waiting"] != true {
		t.Fatalf("Plex sign-in: %v %v", s, err)
	}
	if s, err := a.jellyfin.signIn(f.URL); err != nil || s["waiting"] != true {
		t.Fatalf("Quick Connect sign-in: %v %v", s, err)
	}

	a.signOutAll()
	f.mu.Lock()
	got, waited := append([]string(nil), f.signouts...), append([]bool(nil), f.waitedFor...)
	f.approve = true
	f.mu.Unlock()
	if want := []string{"plex plex-old", "stremio stremio-old", "jellyfin jellyfin-old"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sign-outs %q, want %q", got, want)
	}
	for i, w := range waited {
		if w {
			t.Errorf("%q came while a sign-in still waited for approval", got[i])
		}
	}

	time.Sleep(10 * servicesCheckEvery) // a sign-in still checking would be approved and save by now
	if c := st.Config(); c.PlexToken != "plex-old" || c.JellyfinToken != "jellyfin-old" {
		t.Errorf("a stopped sign-in saved its token: Plex %q, Jellyfin %q", c.PlexToken, c.JellyfinToken)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, l := range logs {
		if strings.Contains(l, "Signed in to") {
			t.Errorf("log line %q", l)
		}
	}
}
