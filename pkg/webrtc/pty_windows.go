//go:build windows

package webrtc

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
)

// WindowsPTY wrapper for running commands on Windows without unix-specific creack/pty.
type WindowsPTY struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func NewOSIndependentPTY() OSIndependentPTY {
	return &WindowsPTY{}
}

func (w *WindowsPTY) Start(ctx context.Context, cmdPath string, args []string) error {
	w.cmd = exec.CommandContext(ctx, cmdPath, args...)

	in, err := w.cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := w.cmd.StdoutPipe()
	if err != nil {
		return err
	}

	w.stdin = in
	w.stdout = out

	if err := w.cmd.Start(); err != nil {
		return err
	}
	return nil
}

func (w *WindowsPTY) Resize(rows, cols uint16) error {
	// Console resizing on Windows is a no-op/handled differently via APIs
	return nil
}

func (w *WindowsPTY) Write(p []byte) (n int, err error) {
	if w.stdin == nil {
		return 0, errors.New("stdin not initialized")
	}
	return w.stdin.Write(p)
}

func (w *WindowsPTY) Read(p []byte) (n int, err error) {
	if w.stdout == nil {
		return 0, errors.New("stdout not initialized")
	}
	return w.stdout.Read(p)
}

func (w *WindowsPTY) Close() error {
	var err1, err2, err3 error
	if w.stdin != nil {
		err1 = w.stdin.Close()
	}
	if w.stdout != nil {
		err2 = w.stdout.Close()
	}
	if w.cmd != nil && w.cmd.Process != nil {
		err3 = w.cmd.Process.Kill()
	}
	if err1 != nil {
		return err1
	}
	if err2 != nil {
		return err2
	}
	return err3
}
