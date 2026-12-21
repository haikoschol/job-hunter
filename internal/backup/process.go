package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = childEnvironment()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

func execute(cmd *exec.Cmd, output io.Writer) error {
	cmd.Stdout = output
	// Tool diagnostics may contain connection details or restored personal data.
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("%s failed (exit %d); check its configuration and credentials", filepath.Base(cmd.Path), exit.ExitCode())
		}
		return errors.New("cannot run required backup tool; check installation and permissions")
	}
	return nil
}

type boundedBuffer struct {
	bytes.Buffer
	overflow bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 4*1024*1024 {
		b.overflow = true
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

func resticOutput(ctx context.Context, args ...string) ([]byte, error) {
	var output boundedBuffer
	cmd := command(ctx, "restic", append([]string{"--no-cache", "--quiet", "--json"}, args...)...)
	if err := execute(cmd, &output); err != nil {
		return nil, err
	}
	if output.overflow {
		return nil, errors.New("backup tool output exceeded the safety limit")
	}
	return output.Bytes(), nil
}
