//go:build !windows

package pipetest

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Path is a fresh endpoint for one test: a Unix socket in the test's own folder. macOS allows only 104 bytes for a
// socket path and its temporary folder is long, so there the folder is made under /tmp.
func Path(t *testing.T) string {
	dir := t.TempDir()
	if runtime.GOOS == "darwin" {
		var err error
		if dir, err = os.MkdirTemp("/tmp", "mr"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
	}
	return filepath.Join(dir, "discord-ipc-0")
}

type unixListener struct{ ln net.Listener }

func (u unixListener) Accept() (io.ReadWriteCloser, error) { return u.ln.Accept() }
func (u unixListener) Close() error                        { return u.ln.Close() }

// Listen starts the fake's listener at path.
func Listen(path string) (Listener, error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return unixListener{ln}, nil
}
