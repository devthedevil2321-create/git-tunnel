package webrtc

import (
	"context"
)

// OSIndependentPTY defines a robust OS independent PTY wrapper interface
// capable of running shells, resizing buffers, and forwarding standard IO.
type OSIndependentPTY interface {
	Start(ctx context.Context, cmdPath string, args []string) error
	Resize(rows, cols uint16) error
	Write(p []byte) (n int, err error)
	Read(p []byte) (n int, err error)
	Close() error
}
