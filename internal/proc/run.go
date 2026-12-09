package proc

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

// helperTimeout is how long a helper command may run before it is given up.
const helperTimeout = 15 * time.Second

// Result is what a helper command did: whether it ran and ended without an error, and what it wrote to its output.
type Result struct {
	OK     bool
	Stdout string
}

// Run executes a helper command without a console window, giving up after 15 seconds.
func Run(file string, args ...string) Result {
	ctx, cancel := context.WithTimeout(context.Background(), helperTimeout)
	defer cancel()
	c := Hide(exec.CommandContext(ctx, file, args...))
	var out bytes.Buffer
	c.Stdout = &out
	err := c.Run()
	return Result{OK: err == nil, Stdout: out.String()}
}
