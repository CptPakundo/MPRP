// Package pipetest is the server end of a fake Discord for tests: an endpoint the program's own dialing code
// reaches (a named pipe on Windows, a Unix socket elsewhere), and the connections it accepts. Tests only; it imports
// nothing of the program.
package pipetest

import "io"

// Listener accepts the connections a client makes to the fake endpoint.
type Listener interface {
	Accept() (io.ReadWriteCloser, error)
	Close() error
}
