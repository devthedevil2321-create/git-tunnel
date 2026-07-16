package webrtc

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/pion/webrtc/v3"
)

// ConnectionState represents our custom connection state machine.
type ConnectionState int

const (
	StateDisconnected ConnectionState = iota
	StateConnecting
	StateConnected
	StateICERestarting
	StateReconnecting
	StateFailed
)

func (s ConnectionState) String() string {
	switch s {
	case StateDisconnected:
		return "Disconnected"
	case StateConnecting:
		return "Connecting"
	case StateConnected:
		return "Connected"
	case StateICERestarting:
		return "ICE-Restarting"
	case StateReconnecting:
		return "Reconnecting"
	case StateFailed:
		return "Failed"
	default:
		return "Unknown"
	}
}

// ResilientStateMachine handles states, reconnection attempts, and notifies downstream of state changes.
type ResilientStateMachine struct {
	mu           sync.Mutex
	state        ConnectionState
	onStateShift func(ConnectionState)
}

func NewResilientStateMachine(onShift func(ConnectionState)) *ResilientStateMachine {
	return &ResilientStateMachine{
		state:        StateDisconnected,
		onStateShift: onShift,
	}
}

func (m *ResilientStateMachine) Shift(next ConnectionState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == next {
		return
	}
	m.state = next
	if m.onStateShift != nil {
		m.onStateShift(next)
	}
}

func (m *ResilientStateMachine) State() ConnectionState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}


// ChannelMultiplexer controls dedicated, independent WebRTC datachannels
type ChannelMultiplexer struct {
	peerConn *webrtc.PeerConnection
	channels map[string]*webrtc.DataChannel
	mu       sync.Mutex

	// Specialized multiplexed application channels
	TerminalChannel  *webrtc.DataChannel
	ClipboardChannel *webrtc.DataChannel
	FileSyncChannel  *webrtc.DataChannel
	HTTPTunnelChan   *webrtc.DataChannel
	MetricsChannel   *webrtc.DataChannel
}

func NewChannelMultiplexer(pc *webrtc.PeerConnection) *ChannelMultiplexer {
	return &ChannelMultiplexer{
		peerConn: pc,
		channels: make(map[string]*webrtc.DataChannel),
	}
}

// SetupChannels initializes the standard multiplexed datachannels on the peer connection.
func (cm *ChannelMultiplexer) SetupChannels() error {
	var err error
	cm.mu.Lock()
	defer cm.mu.Unlock()

	// 1. Terminal DataChannel
	cm.TerminalChannel, err = cm.peerConn.CreateDataChannel("Terminal", nil)
	if err != nil {
		return fmt.Errorf("failed to create terminal channel: %w", err)
	}
	cm.channels["Terminal"] = cm.TerminalChannel

	// 2. Clipboard DataChannel
	cm.ClipboardChannel, err = cm.peerConn.CreateDataChannel("Clipboard", nil)
	if err != nil {
		return fmt.Errorf("failed to create clipboard channel: %w", err)
	}
	cm.channels["Clipboard"] = cm.ClipboardChannel

	// 3. FileSync DataChannel
	cm.FileSyncChannel, err = cm.peerConn.CreateDataChannel("FileSync", nil)
	if err != nil {
		return fmt.Errorf("failed to create fileSync channel: %w", err)
	}
	cm.channels["FileSync"] = cm.FileSyncChannel

	// 4. HTTPTunnel DataChannel
	cm.HTTPTunnelChan, err = cm.peerConn.CreateDataChannel("HTTPTunnel", nil)
	if err != nil {
		return fmt.Errorf("failed to create httpTunnel channel: %w", err)
	}
	cm.channels["HTTPTunnel"] = cm.HTTPTunnelChan

	// 5. Metrics DataChannel
	cm.MetricsChannel, err = cm.peerConn.CreateDataChannel("Metrics", nil)
	if err != nil {
		return fmt.Errorf("failed to create metrics channel: %w", err)
	}
	cm.channels["Metrics"] = cm.MetricsChannel

	return nil
}

// RegisterIncomingHandlers hooks handlers into a remote peer connection's offered channels.
func (cm *ChannelMultiplexer) RegisterIncomingHandlers(onChannel func(name string, dc *webrtc.DataChannel)) {
	cm.peerConn.OnDataChannel(func(dc *webrtc.DataChannel) {
		name := dc.Label()
		cm.mu.Lock()
		cm.channels[name] = dc
		switch name {
		case "Terminal":
			cm.TerminalChannel = dc
		case "Clipboard":
			cm.ClipboardChannel = dc
		case "FileSync":
			cm.FileSyncChannel = dc
		case "HTTPTunnel":
			cm.HTTPTunnelChan = dc
		case "Metrics":
			cm.MetricsChannel = dc
		}
		cm.mu.Unlock()

		if onChannel != nil {
			onChannel(name, dc)
		}
	})
}

// ConnectionRecoveryManager manages the resilient transition loop
type ConnectionRecoveryManager struct {
	stateMachine   *ResilientStateMachine
	pc             *webrtc.PeerConnection
	reconnectMutex sync.Mutex
	config         webrtc.Configuration
	onRecreated    func(*webrtc.PeerConnection)
}

func NewConnectionRecoveryManager(config webrtc.Configuration, sm *ResilientStateMachine, pc *webrtc.PeerConnection, onRecreated func(*webrtc.PeerConnection)) *ConnectionRecoveryManager {
	return &ConnectionRecoveryManager{
		stateMachine: sm,
		pc:           pc,
		config:       config,
		onRecreated:  onRecreated,
	}
}

// TriggerRecovery attempts a smooth Connection recovery:
// ICE Restart -> Reconnect -> Recreate PeerConnection -> Restore Streams
func (rm *ConnectionRecoveryManager) TriggerRecovery() error {
	rm.reconnectMutex.Lock()
	defer rm.reconnectMutex.Unlock()

	if rm.stateMachine.State() == StateReconnecting {
		return nil
	}

	rm.stateMachine.Shift(StateICERestarting)

	// Attempt ICE Restart first
	if rm.pc != nil {
		offer, err := rm.pc.CreateOffer(&webrtc.OfferOptions{ICERestart: true})
		if err == nil {
			err = rm.pc.SetLocalDescription(offer)
			if err == nil {
				rm.stateMachine.Shift(StateReconnecting)
				// Wait to see if reconnection succeeds
				for i := 0; i < 10; i++ {
					time.Sleep(500 * time.Millisecond)
					if rm.pc.ConnectionState() == webrtc.PeerConnectionStateConnected {
						rm.stateMachine.Shift(StateConnected)
						return nil
					}
				}
			}
		}
	}

	// If ICE Restart failed or timed out, completely recreate PeerConnection
	rm.stateMachine.Shift(StateReconnecting)
	if rm.pc != nil {
		_ = rm.pc.Close()
	}

	api := webrtc.NewAPI()
	newPC, err := api.NewPeerConnection(rm.config)
	if err != nil {
		rm.stateMachine.Shift(StateFailed)
		return fmt.Errorf("failed to recreate peerconnection: %w", err)
	}

	rm.pc = newPC
	if rm.onRecreated != nil {
		rm.onRecreated(newPC)
	}

	rm.stateMachine.Shift(StateConnecting)
	return nil
}

// WriteToChannel utility to safely stream messages through active channel
func WriteToChannel(dc *webrtc.DataChannel, data []byte) error {
	if dc == nil {
		return errors.New("channel is nil")
	}
	return dc.Send(data)
}

// PipePTYToChannel links active OSIndependentPTY stream directly to WebRTC terminal channel.
func PipePTYToChannel(pty OSIndependentPTY, dc *webrtc.DataChannel) {
	// PTY output -> DataChannel
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := pty.Read(buf)
			if err != nil {
				if err != io.EOF {
					// handle error silently or close
				}
				break
			}
			if n > 0 {
				_ = dc.Send(buf[:n])
			}
		}
	}()

	// DataChannel -> PTY input
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		_, _ = pty.Write(msg.Data)
	})
}
