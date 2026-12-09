package proc

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

// helperTimeout is how long a helper command may run before it is given up.
const helperTimeout = 15 * time.Second

// Result is what a helper command did: whether it ran and ended without an error, what it wrote to its output, and
// the cause when it did not.
type Result struct {
	OK     bool
	Stdout string
	Err    error // why it did not run or ended with an error (nil when OK)
}

// Run executes a helper command without a console window, giving up after 15 seconds.
func Run(file string, args ...string) Result {
	ctx, cancel := context.WithTimeout(context.Background(), helperTimeout)
	defer cancel()
	c := Hide(exec.CommandContext(ctx, file, args...))
	var out bytes.Buffer
	c.Stdout = &out
	err := c.Run()
	return Result{OK: err == nil, Stdout: out.String(), Err: err}
}
