package webrtc

import (
	"context"
	"testing"

	"github.com/pion/webrtc/v3"
)

func TestConnectionStateMachine(t *testing.T) {
	var lastState ConnectionState
	called := 0

	sm := NewResilientStateMachine(func(state ConnectionState) {
		lastState = state
		called++
	})

	if sm.State() != StateDisconnected {
		t.Errorf("Expected initial state Disconnected, got %s", sm.State())
	}

	sm.Shift(StateConnecting)
	if sm.State() != StateConnecting {
		t.Errorf("Expected state Connecting, got %s", sm.State())
	}
	if lastState != StateConnecting || called != 1 {
		t.Errorf("Expected callback with Connecting state. LastState: %s, Called: %d", lastState, called)
	}

	// Double shifting to same state should be idempotent
	sm.Shift(StateConnecting)
	if called != 1 {
		t.Errorf("Expected state transition to be idempotent, callback called %d times", called)
	}
}

func TestChannelMultiplexer(t *testing.T) {
	api := webrtc.NewAPI()
	config := webrtc.Configuration{}
	pc, err := api.NewPeerConnection(config)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	cm := NewChannelMultiplexer(pc)
	err = cm.SetupChannels()
	if err != nil {
		t.Fatalf("SetupChannels failed: %v", err)
	}

	if cm.TerminalChannel == nil {
		t.Error("Expected Terminal channel to be initialized")
	}
	if cm.ClipboardChannel == nil {
		t.Error("Expected Clipboard channel to be initialized")
	}
	if cm.FileSyncChannel == nil {
		t.Error("Expected FileSync channel to be initialized")
	}
}

// MockPTY implements the OSIndependentPTY interface for unit tests without operating system spawning constraints.
type MockPTY struct {
	InBuf  []byte
	OutBuf []byte
}

func (m *MockPTY) Start(ctx context.Context, cmdPath string, args []string) error {
	return nil
}

func (m *MockPTY) Resize(rows, cols uint16) error {
	return nil
}

func (m *MockPTY) Write(p []byte) (n int, err error) {
	m.InBuf = append(m.InBuf, p...)
	return len(p), nil
}

func (m *MockPTY) Read(p []byte) (n int, err error) {
	if len(m.OutBuf) == 0 {
		return 0, nil
	}
	copy(p, m.OutBuf)
	n = len(m.OutBuf)
	m.OutBuf = nil
	return n, nil
}

func (m *MockPTY) Close() error {
	return nil
}

func TestOSIndependentPTYMock(t *testing.T) {
	var pty OSIndependentPTY = &MockPTY{OutBuf: []byte("test input")}

	buf := make([]byte, 100)
	n, err := pty.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "test input" {
		t.Errorf("Expected 'test input', got '%s'", string(buf[:n]))
	}

	_, err = pty.Write([]byte("command"))
	if err != nil {
		t.Fatal(err)
	}
}

func TestConnectionRecoveryManagerRecreate(t *testing.T) {
	api := webrtc.NewAPI()
	config := webrtc.Configuration{}
	pc, err := api.NewPeerConnection(config)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	sm := NewResilientStateMachine(nil)
	recreatedCalled := false

	rm := NewConnectionRecoveryManager(config, sm, pc, func(newPC *webrtc.PeerConnection) {
		recreatedCalled = true
		newPC.Close()
	})

	err = rm.TriggerRecovery()
	if err != nil {
		t.Fatalf("TriggerRecovery failed: %v", err)
	}

	if sm.State() != StateConnecting {
		t.Errorf("Expected final state Connecting after recreating PeerConnection, got %s", sm.State())
	}

	if !recreatedCalled {
		t.Error("Expected recreated callback to be triggered")
	}
}
