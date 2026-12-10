package main

import (
	"io"

	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/CptPakundo/MPRP/internal/jsonx"
)

// catalogStub answers every catalog request: IMDb's suggestions list one show, the others nothing.
type catalogStub struct {
	mu    sync.Mutex // the lookups ask several catalogs at once
	hosts []string
}

// asked is a copy of the hosts asked so far.
func (c *catalogStub) asked() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.hosts...)
}

func (c *catalogStub) RoundTrip(req *http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.hosts = append(c.hosts, req.URL.Host)
	c.mu.Unlock()
	body := `{}`
	if strings.Contains(req.URL.Path, "/suggestion/") {
		body = `{"d":[{"id":"tt0000003","l":"Sample Show","y":2019,"qid":"tvSeries"}]}`
	}
	return &http.Response{StatusCode: 200, Status: "200 OK", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func parseObj(t *testing.T, s string) *jsonx.Obj {
	t.Helper()
	v, err := jsonx.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Obj)
}
