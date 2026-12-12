package quota

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

var (
	ErrTimeout        = errors.New("btrfs command timed out")
	ErrOutputTooLarge = errors.New("btrfs output exceeded the size limit")
	ErrCommand        = errors.New("btrfs command failed")
)

// DefaultMaxOutputBytes bounds stdout and stderr of a single btrfs call.
const DefaultMaxOutputBytes = 64 * 1024

// Runner executes DSM's btrfs binary with a fixed argument list and no shell.
type Runner struct {
	Binary         string
	MaxOutputBytes int
}

// QgroupShow returns the qgroup state of one share. Errors never contain
// the share path or command output.
func (r Runner) QgroupShow(ctx context.Context, path string) (Usage, error) {
	limit := r.MaxOutputBytes
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	stdout := &limitedBuffer{max: limit}
	stderr := &limitedBuffer{max: limit}

	cmd := exec.CommandContext(ctx, r.Binary, "qgroup", "show", "-reF", "--raw", path)
	cmd.Env = []string{"LC_ALL=C"}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second

	err := cmd.Run()
	if ctx.Err() != nil {
		return Usage{}, ErrTimeout
	}
	if stdout.exceeded || stderr.exceeded {
		return Usage{}, ErrOutputTooLarge
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return Usage{}, fmt.Errorf("%w: exit code %d%s", ErrCommand, exitErr.ExitCode(), hint(stderr.Bytes()))
		}
		return Usage{}, fmt.Errorf("%w: cannot start btrfs", ErrCommand)
	}
	return ParseQgroupShow(stdout.Bytes(), stderr.Bytes())
}

// hint classifies well-known btrfs errors without echoing their text, which
// can contain the share path.
func hint(stderr []byte) string {
	msg := strings.ToLower(string(stderr))
	for _, known := range []string{
		"quotas not enabled",
		"operation not permitted",
		"permission denied",
		"no such file or directory",
		"inappropriate ioctl",
	} {
		if strings.Contains(msg, known) {
			return " (" + known + ")"
		}
	}
	return ""
}

// limitedBuffer must not embed bytes.Buffer: its ReadFrom method would let
// io.Copy bypass the limit enforced by Write.
type limitedBuffer struct {
	buf      bytes.Buffer
	max      int
	exceeded bool
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

// Write discards data beyond the limit but reports success, so the child
// process is not killed by a broken pipe before its exit status is known.
func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); len(p) > room {
		b.exceeded = true
		if room > 0 {
			b.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return b.buf.Write(p)
}
