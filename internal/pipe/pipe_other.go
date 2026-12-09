//go:build !windows

package pipe

import (
	"io"
	"net"
	"os"
	"time"
)

// dialTimeout is how long connecting to the socket may take.
const dialTimeout = 2 * time.Second

// Dial connects to a Unix socket.
func Dial(path string) (io.ReadWriteCloser, error) {
	return net.DialTimeout("unix", path, dialTimeout)
}

// Exists reports whether a socket is there, without connecting to it.
func Exists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode()&os.ModeSocket != 0
}
