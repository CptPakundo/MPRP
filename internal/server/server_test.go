package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CptPakundo/MPRP/internal/jsonx"
)

type valErr struct{}

func (valErr) Error() string      { return "nope" }
func (valErr) IsValidation() bool { return true }

func start(t *testing.T) (*Server, string) {
	s := New(Options{Token: "tok", Page: "<html>__TOKEN__</html>", CSS: "body{}", JS: "void 0;", Icon: []byte("ICO"), Version: "9.9.9", Handlers: map[string]Handler{
		"status": {Get: true, Fn: func(*jsonx.Obj) (any, error) { return map[string]int{"a": 1}, nil }},
		"echo":   {Fn: func(b *jsonx.Obj) (any, error) { return map[string]any{"got": b.M["x"]}, nil }},
		"nil":    {Fn: func(*jsonx.Obj) (any, error) { return nil, nil }},
		"bad":    {Fn: func(*jsonx.Obj) (any, error) { return nil, valErr{} }},
		"boom":   {Fn: func(*jsonx.Obj) (any, error) { return nil, errors.New("kaput") }},
		"panic":  {Fn: func(*jsonx.Obj) (any, error) { panic("oops") }},
	}})
	if _, err := s.Listen(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, "http://127.0.0.1:" + itoa(s.Port())
}

func itoa(n int) string { return strconv.Itoa(n) }

func do(t *testing.T, method, url, body string, hdr map[string]string, host string) (int, string, http.Header) {
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if host != "" {
		req.Host = host
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func TestServer(t *testing.T) {
	s, base := start(t)
	base = "http://127.0.0.1:" + strings.TrimPrefix(base, "http://127.0.0.1:")
	_ = s
	tok := map[string]string{"X-Token": "tok"}

	if c, b, h := do(t, "GET", base+"/api/ping", "", nil, ""); c != 200 || b != fmt.Sprintf(`{"app":"MPRP","pid":%d,"version":"9.9.9"}`, os.Getpid()) || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") == "" {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "GET", base+"/icon.ico", "", nil, ""); c != 200 || b != "ICO" {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "GET", base+"/?t=tok", "", nil, ""); c != 200 || b != "<html>tok</html>" {
		t.Fatal(c, b)
	}
	// without the token or a code the page comes without a token in it (its script then says how to open the window)
	for _, q := range []string{"/", "/?t=wrong", "/?c=wrong", "/?c="} {
		if c, b, _ := do(t, "GET", base+q, "", nil, ""); c != 200 || b != "<html></html>" {
			t.Fatal(q, c, b)
		}
	}
	// a one-time code hands the token out once
	code := s.NewCode()
	if c, b, _ := do(t, "GET", base+"/?c="+code, "", nil, ""); c != 200 || b != "<html>tok</html>" {
		t.Fatal("a fresh code:", c, b)
	}
	if c, b, _ := do(t, "GET", base+"/?c="+code, "", nil, ""); c != 200 || b != "<html></html>" {
		t.Fatal("a spent code:", c, b)
	}
	old := s.NewCode()
	s.mu.Lock()
	s.codes[old] = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if c, b, _ := do(t, "GET", base+"/?c="+old, "", nil, ""); c != 200 || b != "<html></html>" {
		t.Fatal("a code past its time:", c, b)
	}
	// only GET and POST reach an action
	for _, m := range []string{"PUT", "DELETE", "HEAD", "PATCH"} {
		if c, _, _ := do(t, m, base+"/api/state", "", tok, ""); c != 405 {
			t.Fatal(m, c)
		}
	}
	// the style sheet and the script are public (no token) but follow the page's other rules
	for _, f := range []struct{ path, body, ctype string }{
		{"/ui.css", "body{}", "text/css; charset=utf-8"},
		{"/ui.js", "void 0;", "text/javascript; charset=utf-8"},
	} {
		c, b, h := do(t, "GET", base+f.path, "", nil, "")
		if c != 200 || b != f.body || h.Get("Content-Type") != f.ctype || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") == "" {
			t.Fatal(f.path, c, b, h)
		}
		if c, _, _ := do(t, "GET", base+f.path, "", nil, "evil.example"); c != 403 {
			t.Fatal(f.path, "with a foreign Host:", c)
		}
		if c, _, _ := do(t, "POST", base+f.path, "", nil, ""); c != 404 {
			t.Fatal(f.path, "POST:", c)
		}
	}
	if c, _, _ := do(t, "GET", base+"/api/status", "", nil, ""); c != 401 {
		t.Fatal("the API still needs the token:", c)
	}
	if c, _, _ := do(t, "GET", base+"/nothing", "", nil, ""); c != 404 {
		t.Fatal(c)
	}
	// host check (DNS rebinding)
	if c, _, _ := do(t, "GET", base+"/api/ping", "", nil, "evil.example"); c != 403 {
		t.Fatal(c)
	}
	port := base[strings.LastIndex(base, ":")+1:]
	if c, _, _ := do(t, "GET", base+"/api/ping", "", nil, "localhost:"+port); c != 200 {
		t.Fatal(c)
	}
	// auth
	if c, _, _ := do(t, "GET", base+"/api/status", "", nil, ""); c != 401 {
		t.Fatal(c)
	}
	if c, _, _ := do(t, "GET", base+"/api/status", "", map[string]string{"X-Token": "wrong"}, ""); c != 401 {
		t.Fatal(c)
	}
	if c, b, _ := do(t, "GET", base+"/api/status", "", tok, ""); c != 200 || b != `{"a":1}` {
		t.Fatal(c, b)
	}
	// method must match
	if c, _, _ := do(t, "POST", base+"/api/status", "{}", tok, ""); c != 404 {
		t.Fatal(c)
	}
	if c, _, _ := do(t, "GET", base+"/api/echo", "", tok, ""); c != 404 {
		t.Fatal(c)
	}
	if c, _, _ := do(t, "POST", base+"/api/unknown", "{}", tok, ""); c != 404 {
		t.Fatal(c)
	}
	if c, b, _ := do(t, "POST", base+"/api/echo", `{"x":[1,"a"]}`, tok, ""); c != 200 || b != `{"got":[1,"a"]}` {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "POST", base+"/api/nil", "", tok, ""); c != 200 || b != `{"ok":true}` {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "POST", base+"/api/echo", `{bad`, tok, ""); c != 400 || b != `{"error":"Bad JSON"}` {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "POST", base+"/api/bad", `{}`, tok, ""); c != 400 || b != `{"error":"nope"}` {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "POST", base+"/api/boom", `{}`, tok, ""); c != 500 || b != `{"error":"kaput"}` {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "POST", base+"/api/panic", `{}`, tok, ""); c != 500 || !strings.Contains(b, "oops") {
		t.Fatal(c, b)
	}
	if c, b, _ := do(t, "POST", base+"/api/echo", strings.Repeat("a", 70000), tok, ""); c != 413 || b != `{"error":"Request too large"}` {
		t.Fatal(c, b)
	}
}

func TestAliveEndsWhenServerCloses(t *testing.T) {
	s, base := start(t)
	req, _ := http.NewRequest("GET", base+"/api/alive", nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 401 {
		t.Fatalf("no token: %v %v", res, err)
	}
	req.Header.Set("X-Token", "tok")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("alive: %v %v", res, err)
	}
	defer res.Body.Close()
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, res.Body); close(done) }() // blocks while the program runs
	select {
	case <-done:
		t.Fatal("stream ended before the server closed")
	case <-time.After(300 * time.Millisecond):
	}
	s.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not end when the server closed")
	}
}

// OnWindow hears of each window that holds /api/alive, and of it closing.
func TestOnWindow(t *testing.T) {
	var mu sync.Mutex
	open := 0
	s := New(Options{Token: "tok", Page: "<html></html>", OnWindow: func(o bool) {
		mu.Lock()
		defer mu.Unlock()
		if o {
			open++
		} else {
			open--
		}
	}})
	if _, err := s.Listen(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	count := func() int { mu.Lock(); defer mu.Unlock(); return open }
	wait := func(n int) {
		t.Helper()
		for i := 0; i < 200 && count() != n; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if count() != n {
			t.Fatalf("%d windows open, want %d", count(), n)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+itoa(s.Port())+"/api/alive", nil)
	req.Header.Set("X-Token", "tok")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	wait(1)
	cancel() // the window closes
	res.Body.Close()
	wait(0)
	req, _ = http.NewRequest("GET", "http://127.0.0.1:"+itoa(s.Port())+"/api/alive", nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 401 {
		t.Fatalf("no token: %v %v", res, err)
	}
	if count() != 0 {
		t.Fatal("a refused request counts as a window")
	}
}

// on showing an older logo), and /icon.png serves the large logo.
func TestPageIconAddresses(t *testing.T) {
	s := New(Options{Token: "tok", Page: `<link href="/icon.png?v=__VERSION__"><link href="/icon.ico?v=__VERSION__">`,
		Icon: []byte("ICO"), IconPNG: []byte("PNG"), Version: "9.9.9"})
	if _, err := s.Listen(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	base := "http://127.0.0.1:" + strconv.Itoa(s.Port())
	if code, body, _ := do(t, "GET", base+"/?t=tok", "", nil, ""); code != 200 || strings.Count(body, "?v=9.9.9") != 2 || strings.Contains(body, "__VERSION__") {
		t.Errorf("page: %d %s", code, body)
	}
	if code, body, hdr := do(t, "GET", base+"/icon.png?v=9.9.9", "", nil, ""); code != 200 || body != "PNG" || hdr.Get("Content-Type") != "image/png" {
		t.Errorf("icon.png: %d %q %s", code, body, hdr.Get("Content-Type"))
	}
	if code, body, _ := do(t, "GET", base+"/icon.ico?v=9.9.9", "", nil, ""); code != 200 || body != "ICO" {
		t.Errorf("icon.ico: %d %q", code, body)
	}
}

// TestHostCheck: only the server's own address and port are served; a page on another site that reaches the port
// through its own name (DNS rebinding) is refused whatever the name looks like.
func TestHostCheck(t *testing.T) {
	s, base := start(t)
	port := itoa(s.Port())
	other := itoa(s.Port() + 1)
	for _, host := range []string{"127.0.0.1:" + port, "localhost:" + port, "LOCALHOST:" + port} {
		if c, _, _ := do(t, "GET", base+"/api/ping", "", nil, host); c != 200 {
			t.Errorf("Host %q: %d, want 200", host, c)
		}
	}
	for _, host := range []string{
		"127.0.0.1:" + other,               // the wrong port
		"localhost:" + other,               // localhost on the wrong port
		"127.0.0.1",                        // no port
		"localhost",                        // no port
		"127.0.0.1:",                       // an empty port
		":" + port,                         // no host
		port,                               // only the port
		"127.0.0.1.evil.example:" + port,   // the address as a prefix of another name
		"evil.example.127.0.0.1:" + port,   // as a suffix
		"evil127.0.0.1:" + port,            // glued to a name
		"localhost.evil.example:" + port,   // localhost as a prefix
		"notlocalhost:" + port,             // localhost as a suffix
		"127.0.0.1:" + port + ".evil.test", // a port followed by more
		"127.0.0.1:" + port + "0",          // a longer port
		"[::1]:" + port,                    // the other loopback name is not offered
		"evil.example",                     // another site
		"127.0.0.1:" + port + ",evil.test", // a list
		" 127.0.0.1:" + port,               // spaces
	} {
		if c, _, _ := do(t, "GET", base+"/api/ping", "", nil, host); c != 403 {
			t.Errorf("Host %q: %d, want 403", host, c)
		}
	}
	if s.hostOK(&http.Request{}) {
		t.Error("an empty Host is refused")
	}
}
