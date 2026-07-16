//go:build !windows

package webrtc

import (
	"context"
	"errors"
	"os"
	"os/exec"

	"github.com/creack/pty"
)

// UnixPTY implements the OSIndependentPTY using the Unix-specific PTY APIs.
type UnixPTY struct {
	ptyFile *os.File
	cmd     *exec.Cmd
}

func NewOSIndependentPTY() OSIndependentPTY {
	return &UnixPTY{}
}

func (u *UnixPTY) Start(ctx context.Context, cmdPath string, args []string) error {
	u.cmd = exec.CommandContext(ctx, cmdPath, args...)
	u.cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	f, err := pty.Start(u.cmd)
	if err != nil {
		return err
	}
	u.ptyFile = f
	return nil
}

func (u *UnixPTY) Resize(rows, cols uint16) error {
	if u.ptyFile == nil {
		return errors.New("pty file not initialized")
	}
	winsize := &pty.Winsize{
		Rows: rows,
		Cols: cols,
	}
	return pty.Setsize(u.ptyFile, winsize)
}

func (u *UnixPTY) Write(p []byte) (n int, err error) {
	if u.ptyFile == nil {
		return 0, errors.New("pty file not initialized")
	}
	return u.ptyFile.Write(p)
}

func (u *UnixPTY) Read(p []byte) (n int, err error) {
	if u.ptyFile == nil {
		return 0, errors.New("pty file not initialized")
	}
	return u.ptyFile.Read(p)
}

func (u *UnixPTY) Close() error {
	var err1, err2 error
	if u.ptyFile != nil {
		err1 = u.ptyFile.Close()
	}
	if u.cmd != nil && u.cmd.Process != nil {
		err2 = u.cmd.Process.Kill()
	}
	if err1 != nil {
		return err1
	}
	return err2
}
