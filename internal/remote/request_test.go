package remote

import (
	"io"
	"testing"
	"time"
)

// A request without a body has none at all: no reader, no length, no Content-Type, no other header.
func TestNewJSONRequestWithoutBody(t *testing.T) {
	req, err := NewJSONRequest("GET", "https://example.invalid/a?b=c", nil)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" || req.URL.String() != "https://example.invalid/a?b=c" {
		t.Errorf("request is %s %s", req.Method, req.URL)
	}
	if req.Body != nil || req.GetBody != nil || req.ContentLength != 0 {
		t.Errorf("body %v, GetBody set %v, length %d; want none", req.Body, req.GetBody != nil, req.ContentLength)
	}
	if len(req.Header) != 0 {
		t.Errorf("headers %v, want none", req.Header)
	}
}

// A value is sent as its JSON, with its length and a Content-Type, and can be sent again (GetBody, for a redirect).
func TestNewJSONRequestWithBody(t *testing.T) {
	req, err := NewJSONRequest("POST", "https://example.invalid/x", map[string]int{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"a":1}`
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type %q", got)
	}
	if len(req.Header) != 1 {
		t.Errorf("headers %v, want only Content-Type", req.Header)
	}
	if req.ContentLength != int64(len(want)) {
		t.Errorf("length %d, want %d", req.ContentLength, len(want))
	}
	b, err := io.ReadAll(req.Body)
	if err != nil || string(b) != want {
		t.Errorf("body %q (%v), want %q", b, err, want)
	}
	if req.GetBody == nil {
		t.Fatal("no GetBody")
	}
	again, _ := req.GetBody()
	if b, _ := io.ReadAll(again); string(b) != want {
		t.Errorf("body again %q, want %q", b, want)
	}
}

// A typed nil is a value: it is sent as null, with a Content-Type (as the readers did before the helper existed).
func TestNewJSONRequestTypedNil(t *testing.T) {
	req, err := NewJSONRequest("POST", "https://example.invalid/x", (*struct{})(nil))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(req.Body)
	if string(b) != "null" || req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("body %q, Content-Type %q", b, req.Header.Get("Content-Type"))
	}
}

// A value JSON cannot hold, and an address Go cannot read, are errors without a request.
func TestNewJSONRequestErrors(t *testing.T) {
	if req, err := NewJSONRequest("POST", "https://example.invalid/x", make(chan int)); err == nil || req != nil {
		t.Errorf("a channel: request %v, error %v; want an error", req, err)
	}
	for _, v := range []any{nil, 1} {
		if req, err := NewJSONRequest("GET", "://no-scheme", v); err == nil || req != nil {
			t.Errorf("a bad address with %v: request %v, error %v; want an error", v, req, err)
		}
	}
}

// OK is exactly 200 to 299.
func TestOKBounds(t *testing.T) {
	for status, want := range map[int]bool{0: false, 100: false, 199: false, 200: true, 204: true, 299: true, 300: false, 401: false, 498: false, 500: false} {
		if got := OK(status); got != want {
			t.Errorf("OK(%d) = %v, want %v", status, got, want)
		}
	}
}

// Position adds the whole milliseconds elapsed and stops at the duration when it is known.
func TestPosition(t *testing.T) {
	cases := []struct {
		name      string
		offset    int
		elapsed   time.Duration
		dur, want int
	}{
		{"no time passed", 1000, 0, 5000, 1000},
		{"time passed", 1000, 2 * time.Second, 5000, 3000},
		{"reaches the duration", 1000, 4 * time.Second, 5000, 5000},
		{"would pass the duration", 1000, 9 * time.Second, 5000, 5000},
		{"one ms past the duration", 1000, 4001 * time.Millisecond, 5000, 5000},
		{"already past the duration", 7000, 0, 5000, 5000},
		{"duration not known", 1000, 9 * time.Second, 0, 10000},
		{"duration not known, no time passed", 7000, 0, 0, 7000},
		{"part of a millisecond is dropped", 1000, 1500 * time.Microsecond, 5000, 1001},
		{"a clock set back counts back", 1000, -1500 * time.Microsecond, 5000, 999},
	}
	for _, c := range cases {
		if got := Position(c.offset, c.elapsed, c.dur); got != c.want {
			t.Errorf("%s: Position(%d, %v, %d) = %d, want %d", c.name, c.offset, c.elapsed, c.dur, got, c.want)
		}
	}
}
