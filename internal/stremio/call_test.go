package stremio

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// fakeAnswer is a Client whose requests never leave the test: each is recorded and answered with status and body.
func fakeAnswer(status int, body string, seen *[]*http.Request, bodies *[]string) *Client {
	return &Client{HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		b := ""
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			b = string(raw)
		}
		*seen, *bodies = append(*seen, r), append(*bodies, b)
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}}
}

// Every request asks for JSON; one with a body sends it as JSON with its Content-Type, one without has neither.
func TestCallHeaders(t *testing.T) {
	var seen []*http.Request
	var bodies []string
	c := fakeAnswer(200, `{"result":{"ok":true}}`, &seen, &bodies)
	var v struct{ OK bool }
	if err := c.call(context.Background(), "GET", "https://api.example.invalid/a", nil, &v); err != nil || !v.OK {
		t.Fatalf("GET: %v, %+v", err, v)
	}
	if err := c.call(context.Background(), "POST", "https://api.example.invalid/b", map[string]string{"k": "v"}, nil); err != nil {
		t.Fatalf("POST: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("%d requests", len(seen))
	}
	get, post := seen[0], seen[1]
	if get.Header.Get("Accept") != "application/json" || get.Header.Get("Content-Type") != "" || bodies[0] != "" {
		t.Errorf("GET: Accept %q, Content-Type %q, body %q", get.Header.Get("Accept"), get.Header.Get("Content-Type"), bodies[0])
	}
	if post.Header.Get("Accept") != "application/json" || post.Header.Get("Content-Type") != "application/json" || bodies[1] != `{"k":"v"}` {
		t.Errorf("POST: Accept %q, Content-Type %q, body %q", post.Header.Get("Accept"), post.Header.Get("Content-Type"), bodies[1])
	}
}

// How an answer is read: a refused session first, then Stremio's own error, then the status, then the result.
func TestCallAnswers(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string // the error text; "" for none
		key    bool   // the error is ErrKey
	}{
		{"a result", 200, `{"result":{"ok":true}}`, "", false},
		{"401", 401, `{"result":{"ok":true}}`, "", true},
		{"403", 403, `not json`, "", true},
		{"an error status with a result", 500, `{"result":{"ok":true}}`, "HTTP 500", false},
		{"an error status without JSON", 502, `<html>`, "HTTP 502", false},
		{"no JSON on success", 200, `<html>`, "unexpected answer: invalid character '<' looking for beginning of value", false},
		{"Stremio's error before the status", 500, `{"error":{"message":"Something broke","code":1}}`, "Stremio: Something broke", false},
		{"a refused session in Stremio's error", 200, `{"error":{"message":"Session does not exist","code":1}}`, "", true},
	}
	for _, tc := range cases {
		var seen []*http.Request
		var bodies []string
		c := fakeAnswer(tc.status, tc.body, &seen, &bodies)
		var v struct{ OK bool }
		err := c.call(context.Background(), "GET", "https://api.example.invalid/a", nil, &v)
		switch {
		case tc.key:
			if !errors.Is(err, ErrKey) {
				t.Errorf("%s: %v, want ErrKey", tc.name, err)
			}
		case tc.want == "":
			if err != nil || !v.OK {
				t.Errorf("%s: %v, %+v", tc.name, err, v)
			}
		default:
			if err == nil || err.Error() != tc.want {
				t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
			}
		}
	}
}
