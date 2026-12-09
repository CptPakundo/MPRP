package engine_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The engine tests' fake players, servers and catalogs live on an in-memory network instead of loopback TCP: a
// full-parallel run of the scenario tests opened thousands of connections, and Windows ran out of ports while the
// closed ones waited out TIME_WAIT. The fakes are still real HTTP servers (httptest.Server on a listener of this
// network) and the engine still talks HTTP through an http.Transport, so streaming, cancellation and a closed server
// behave as over TCP; only the wire is a net.Pipe. An address nothing listens on is refused, never dialled for real.

// memNet is the in-memory network: listeners by address ("127.0.0.1:<port>"). A test in a synctest bubble has a
// network of its own (bubble_test.go): netFor gives a test its network.
var memNet = newMemNetwork()

func newMemNetwork() *memNetwork {
	return &memNetwork{listeners: map[string]*memListener{}, next: memFirstPort - 1}
}

// The fake ports: each listener gets the next one, so a port is not handed out twice while the tests run (a parallel
// test's old port never reaches a new fake).
const (
	memFirstPort = 40000
	memLastPort  = 65535
)

type memNetwork struct {
	mu        sync.Mutex
	listeners map[string]*memListener
	next      int
}

// memClient is the HTTP client of every engine test outside a bubble (clientFor): the engine's Options.HTTPClient.
var memClient = &http.Client{Transport: memTransport}

// memTransport reaches the fakes of memNet; tests with a RoundTripper of their own hand the fakes' requests to the
// test's transport (transportFor).
var memTransport = &http.Transport{
	DialContext:     memNet.dial,
	MaxIdleConns:    100,
	IdleConnTimeout: 90 * time.Second,
}

// listen opens a listener on the next free fake port.
func (n *memNetwork) listen() *memListener {
	n.mu.Lock()
	defer n.mu.Unlock()
	for {
		n.next++
		if n.next > memLastPort {
			n.next = memFirstPort
		}
		addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: n.next}
		if _, taken := n.listeners[addr.String()]; taken {
			continue
		}
		return n.add(addr.String(), addr)
	}
}

// listenPath opens a listener under a pipe path instead of a port (the fake Discord in a bubble); dialPath reaches it.
func (n *memNetwork) listenPath(path string) *memListener {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.add(path, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
}

// add makes a listener under key; the caller holds n.mu.
func (n *memNetwork) add(key string, addr *net.TCPAddr) *memListener {
	l := &memListener{net: n, key: key, addr: addr, conns: make(chan net.Conn), done: make(chan struct{})}
	n.listeners[key] = l
	return l
}

// dialPath connects to the listener at a pipe path, as discord.Client.Dial: refused when nothing listens there.
func (n *memNetwork) dialPath(path string) (io.ReadWriteCloser, error) {
	return n.dial(context.Background(), "pipe", path)
}

// dial connects to a listener of memNet. An address without one is refused, as a closed port is.
func (n *memNetwork) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	refused := &net.OpError{Op: "dial", Net: network, Addr: memAddr(addr), Err: syscall.ECONNREFUSED}
	n.mu.Lock()
	l := n.listeners[addr]
	n.mu.Unlock()
	if l == nil {
		return nil, refused
	}
	client, server := net.Pipe()
	select {
	case l.conns <- &memConn{Conn: server, local: l.addr, remote: memClientAddr}:
		return &memConn{Conn: client, local: memClientAddr, remote: l.addr}, nil
	case <-l.done:
		client.Close()
		server.Close()
		return nil, refused
	case <-ctx.Done():
		client.Close()
		server.Close()
		return nil, &net.OpError{Op: "dial", Net: network, Addr: memAddr(addr), Err: ctx.Err()}
	}
}

// memClientAddr is where the engine's connections come from.
var memClientAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}

// memAddr is an address as the dialler was given it.
func memAddr(addr string) net.Addr {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return &net.TCPAddr{}
	}
	p, _ := strconv.Atoi(port)
	return &net.TCPAddr{IP: net.ParseIP(host), Port: p}
}

// memListener is a net.Listener on memNet.
type memListener struct {
	net   *memNetwork
	key   string // the address or path it listens under
	addr  *net.TCPAddr
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, &net.OpError{Op: "accept", Net: "tcp", Addr: l.addr, Err: net.ErrClosed}
	}
}

// Close stops listening: from now on the address is refused.
func (l *memListener) Close() error {
	l.once.Do(func() {
		l.net.mu.Lock()
		if l.net.listeners[l.key] == l {
			delete(l.net.listeners, l.key)
		}
		l.net.mu.Unlock()
		close(l.done)
	})
	return nil
}

func (l *memListener) Addr() net.Addr { return l.addr }

// memConn is one end of a connection on memNet, with TCP addresses (net.Pipe's own are "pipe").
type memConn struct {
	net.Conn
	local, remote net.Addr
}

func (c *memConn) LocalAddr() net.Addr  { return c.local }
func (c *memConn) RemoteAddr() net.Addr { return c.remote }

// newMemServer starts an HTTP server on the test's network, as httptest.NewServer does on loopback TCP; its URL is
// http://127.0.0.1:<fake port>, and Close shuts it down as usual.
func newMemServer(t *testing.T, h http.Handler) *httptest.Server {
	s := &httptest.Server{Listener: netFor(t).listen(), Config: &http.Server{Handler: h}}
	s.Start()
	return s
}
