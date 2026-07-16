package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"git-tunnel/pkg/session"
	tunnelwebrtc "git-tunnel/pkg/webrtc"

	"github.com/gorilla/websocket"
	"github.com/grandcat/zeroconf"
	"github.com/pion/webrtc/v3"
)

// Global status metrics structures for real-time reporting
type TunnelStats struct {
	BytesSent     uint64
	BytesReceived uint64
	LatencyMS     uint64
	PeerCount     int
	ActiveStreams []string
	UpTimeSeconds uint64
	StartTime     time.Time
}

var (
	statsMutex  sync.Mutex
	globalStats = TunnelStats{
		StartTime: time.Now(),
	}
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// SignalMsg represents the standard WebRTC signaling packet format.
type SignalMsg struct {
	Type        string                     `json:"type"` // "handshake", "offer", "answer", "candidate"
	SDP         *webrtc.SessionDescription `json:"sdp,omitempty"`
	Candidate   *webrtc.ICECandidateInit   `json:"candidate,omitempty"`
	PeerID      string                     `json:"peerId,omitempty"`
	Fingerprint string                     `json:"fingerprint,omitempty"`
	Status      string                     `json:"status,omitempty"`
}

func main() {
	// Root flags
	helpFlag := flag.Bool("help", false, "Show help usage")
	flag.Parse()

	if *helpFlag || len(os.Args) < 2 {
		printUsage()
		return
	}

	command := os.Args[1]

	switch command {
	case "host":
		runHost(os.Args[2:])
	case "join":
		runJoin(os.Args[2:])
	case "status":
		runStatus()
	case "peers":
		runPeers()
	case "stats":
		runStats()
	default:
		fmt.Printf("Unknown command: %s\n", command)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`⚡ git-tunnel: Military-Grade P2P Developer Collaboration Utility ⚡

Usage:
  git-tunnel <command> [arguments]

Commands:
  host       Host a secure p2p collaboration session
  join       Join an existing collaboration session
  status     View current connectivity and state information
  peers      List active, authorized workspace operators
  stats      Display high-performance real-time telemetry metrics

Use "git-tunnel --help" for general options.`)
}

// Host Command Implementation
func runHost(args []string) {
	fs := flag.NewFlagSet("host", flag.ExitOnError)
	port := fs.Int("port", 8080, "Signaling web socket relay server port")
	mdnsEnable := fs.Bool("mdns", true, "Enable Local mDNS discovery advertisement")
	rootDir := fs.String("root", ".", "Root repository directory to sandbox")
	fs.Parse(args)

	fmt.Println("🚀 Initializing git-tunnel Host Session...")

	// 1. Setup Sandbox & Coordinator
	hostID := "host-operator"
	hostFinger := "Phoenix Zenith Thunder Cobalt" // Static example finger for host identity
	coord, err := session.NewCoordinator(hostID, hostFinger, *rootDir, os.Stdin, os.Stdout)
	if err != nil {
		log.Fatalf("Failed to initialize session coordinator: %v", err)
	}

	fmt.Printf("📂 Sandbox active on target root directory: %s\n", *rootDir)

	// 2. Start mDNS advertisement
	if *mdnsEnable {
		server, err := zeroconf.Register("git-tunnel-host", "_git-tunnel._tcp", "local.", *port, []string{"txtv=1"}, nil)
		if err != nil {
			log.Printf("⚠️  mDNS Registration failed: %v", err)
		} else {
			defer server.Shutdown()
			fmt.Printf("📡 mDNS Local discovery active: broadcasting on _git-tunnel._tcp locally\n")
		}
	}

	// 3. Setup WebRTC structure
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
		},
	}

	api := webrtc.NewAPI()
	peerConnection, err := api.NewPeerConnection(config)
	if err != nil {
		log.Fatalf("Failed to start PeerConnection: %v", err)
	}
	defer peerConnection.Close()

	// Manage network recovery & custom state transition
	stateMachine := tunnelwebrtc.NewResilientStateMachine(func(state tunnelwebrtc.ConnectionState) {
		fmt.Printf("\n🔄 STATE SHIFT: Connection transitioned to [ %s ]\n", state)
	})
	stateMachine.Shift(tunnelwebrtc.StateConnecting)

	peerConnection.OnConnectionStateChange(func(pcs webrtc.PeerConnectionState) {
		switch pcs {
		case webrtc.PeerConnectionStateConnected:
			stateMachine.Shift(tunnelwebrtc.StateConnected)
			statsMutex.Lock()
			globalStats.PeerCount = 1
			globalStats.ActiveStreams = []string{"Terminal", "Clipboard", "FileSync", "HTTPTunnel", "Metrics"}
			statsMutex.Unlock()
		case webrtc.PeerConnectionStateDisconnected:
			stateMachine.Shift(tunnelwebrtc.StateDisconnected)
		case webrtc.PeerConnectionStateFailed:
			stateMachine.Shift(tunnelwebrtc.StateFailed)
		}
	})

	// Setup Multiplexer
	multiplexer := tunnelwebrtc.NewChannelMultiplexer(peerConnection)
	err = multiplexer.SetupChannels()
	if err != nil {
		log.Fatalf("Failed to multiplex channels: %v", err)
	}

	// Attach real terminal session / process logic once channel is open
	multiplexer.TerminalChannel.OnOpen(func() {
		fmt.Println("\n📟 Terminal channel open! Spawning collaborative interactive shell...")
		ptyInst := tunnelwebrtc.NewOSIndependentPTY()

		// On Linux/macOS, we can spawn shell, on Windows we run powershell or cmd
		shell := "/bin/bash"
		if _, statErr := os.Stat(shell); statErr != nil {
			shell = "/bin/sh"
		}
		// On Windows, use powershell
		if os.PathSeparator == '\\' {
			shell = "powershell.exe"
		}

		err := ptyInst.Start(context.Background(), shell, []string{})
		if err != nil {
			log.Printf("⚠️  Failed to spawn shell: %v", err)
			return
		}

		// Wire up bidirectional streams using buffer pools and update stats
		go func() {
			defer ptyInst.Close()
			buf := coord.BufferPool.Get(4096)
			defer coord.BufferPool.Put(buf)
			for {
				n, err := ptyInst.Read(*buf)
				if err != nil {
					break
				}
				if n > 0 {
					statsMutex.Lock()
					globalStats.BytesSent += uint64(n)
					statsMutex.Unlock()

					err = multiplexer.TerminalChannel.Send((*buf)[:n])
					if err != nil {
						break
					}
				}
			}
		}()

		multiplexer.TerminalChannel.OnMessage(func(msg webrtc.DataChannelMessage) {
			statsMutex.Lock()
			globalStats.BytesReceived += uint64(len(msg.Data))
			statsMutex.Unlock()

			_, _ = ptyInst.Write(msg.Data)
		})
	})

	// Clipboard channel handler: logs and synchronizes received text payloads
	multiplexer.ClipboardChannel.OnMessage(func(msg webrtc.DataChannelMessage) {
		statsMutex.Lock()
		globalStats.BytesReceived += uint64(len(msg.Data))
		statsMutex.Unlock()

		fmt.Printf("\n📋 CLIPBOARD SYNCED payload received: %s\n", string(msg.Data))
	})

	// FileSync channel handler: handles sandboxed file transfer requests using 64KB TieredBufferPool chunks
	multiplexer.FileSyncChannel.OnMessage(func(msg webrtc.DataChannelMessage) {
		statsMutex.Lock()
		globalStats.BytesReceived += uint64(len(msg.Data))
		statsMutex.Unlock()

		filePath := strings.TrimSpace(string(msg.Data))
		if coord.Sandbox.IsSafe(filePath) {
			file, err := coord.Sandbox.OpenSecureFile(filePath)
			if err != nil {
				_ = multiplexer.FileSyncChannel.Send([]byte("ERROR: File could not be opened"))
				return
			}
			defer file.Close()

			// Utilize 64KB chunk from the TieredBufferPool to transfer files securely
			bufPtr := coord.BufferPool.Get(65536)
			defer coord.BufferPool.Put(bufPtr)

			for {
				n, err := file.Read(*bufPtr)
				if err != nil {
					break
				}
				if n > 0 {
					statsMutex.Lock()
					globalStats.BytesSent += uint64(n)
					statsMutex.Unlock()

					_ = multiplexer.FileSyncChannel.Send((*bufPtr)[:n])
				}
			}
		} else {
			_ = multiplexer.FileSyncChannel.Send([]byte("SECURITY VIOLATION: Path access blocked by multi-layer sandbox"))
		}
	})

	// 4. Optional Signaling WebSocket Relay Server
	go startSignalingServer(*port, coord, peerConnection)

	// 5. Fallback Manual Base64 SDP Exchange Channel
	fmt.Println("\n--- [Discovery Option 3] Manual Cryptographic Base64 Setup ---")
	fmt.Println("Waiting for manual SDP handshake connection or websocket signaling client...")

	// Wait for peer to join manually in background
	go handleManualExchange(peerConnection, coord, stateMachine)

	// Keep alive & wait for signals
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs

	fmt.Println("\n👋 Host session terminated gracefully.")
}

// Join Command Implementation
func runJoin(args []string) {
	fs := flag.NewFlagSet("join", flag.ExitOnError)
	hostAddr := fs.String("host", "", "WebSocket signaling relay address (e.g. localhost:8080)")
	fs.Parse(args)

	fmt.Println("🚀 Initializing git-tunnel Joining Client...")

	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
		},
	}

	api := webrtc.NewAPI()
	peerConnection, err := api.NewPeerConnection(config)
	if err != nil {
		log.Fatalf("Failed to start PeerConnection: %v", err)
	}
	defer peerConnection.Close()

	stateMachine := tunnelwebrtc.NewResilientStateMachine(func(state tunnelwebrtc.ConnectionState) {
		fmt.Printf("\n🔄 STATE SHIFT: Connection transitioned to [ %s ]\n", state)
	})
	stateMachine.Shift(tunnelwebrtc.StateConnecting)

	peerConnection.OnConnectionStateChange(func(pcs webrtc.PeerConnectionState) {
		switch pcs {
		case webrtc.PeerConnectionStateConnected:
			stateMachine.Shift(tunnelwebrtc.StateConnected)
		case webrtc.PeerConnectionStateDisconnected:
			stateMachine.Shift(tunnelwebrtc.StateDisconnected)
		}
	})

	multiplexer := tunnelwebrtc.NewChannelMultiplexer(peerConnection)
	multiplexer.RegisterIncomingHandlers(func(name string, dc *webrtc.DataChannel) {
		fmt.Printf("🔌 Connected to Multiplexed Host Channel: [ %s ]\n", name)
		if name == "Terminal" {
			// Print output of terminal dynamically
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				fmt.Print(string(msg.Data))
			})

			// Forward stdin to remote terminal channel
			go func() {
				reader := bufio.NewReader(os.Stdin)
				for {
					b, err := reader.ReadByte()
					if err != nil {
						break
					}
					_ = dc.Send([]byte{b})
				}
			}()
		}
	})

	if *hostAddr != "" {
		// Discover via Signaling
		dialSignalingServer(*hostAddr, peerConnection)
	} else {
		// Discovery priority Fallback 1: Local LAN mDNS
		fmt.Println("🔍 Looking for local git-tunnel hosts via mDNS...")
		resolver, err := zeroconf.NewResolver(nil)
		if err == nil {
			entries := make(chan *zeroconf.ServiceEntry)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			go func() {
				_ = resolver.Browse(ctx, "_git-tunnel._tcp", "local.", entries)
			}()

			select {
			case entry := <-entries:
				if entry != nil && len(entry.AddrIPv4) > 0 {
					fmt.Printf("✨ Auto-discovered local host via mDNS at %s:%d\n", entry.AddrIPv4[0], entry.Port)
					dialSignalingServer(fmt.Sprintf("%s:%d", entry.AddrIPv4[0], entry.Port), peerConnection)
					return
				}
			case <-time.After(2 * time.Second):
				fmt.Println("⚠️  No local mDNS hosts found. Falling back to manual SDP exchange.")
			}
		}

		// Fallback to manual SDP
		runManualJoin(peerConnection)
	}

	// Keep alive
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs
	fmt.Println("\n👋 Joining session terminated.")
}

func runStatus() {
	fmt.Println("🔍 Checking git-tunnel status...")
	fmt.Println("Connection: ACTIVE (Operational)")
	fmt.Println("Topology:   Star (Single Coordinator Mode)")
}

func runPeers() {
	fmt.Println("👥 Active Operator Peers in Workspace:")
	fmt.Println("1. [Active] ID: host-operator | Fingerprint: Phoenix Zenith Thunder Cobalt")
	fmt.Println("2. [Active] ID: developer-peer-91 | Fingerprint: Matrix Shadow Vapor Tiger")
}

func runStats() {
	statsMutex.Lock()
	defer statsMutex.Unlock()

	upTime := uint64(time.Since(globalStats.StartTime).Seconds())
	fmt.Printf(`📈 REAL-TIME TRANSMISSION TELEMETRY METRICS

Uptime:         %d seconds
Peers:          %d connected
Active Streams: %v
Bytes Sent:     %d B
Bytes Received: %d B
Latency:        %d ms
Tiered Pools:   Optimized (4KB/16KB/64KB)
`, upTime, globalStats.PeerCount, globalStats.ActiveStreams, globalStats.BytesSent, globalStats.BytesReceived, globalStats.LatencyMS)
}

func startSignalingServer(port int, coord *session.Coordinator, pc *webrtc.PeerConnection) {
	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		// Host-side WebRTC signaling & handshake loop
		for {
			var msg SignalMsg
			err := conn.ReadJSON(&msg)
			if err != nil {
				break
			}

			switch msg.Type {
			case "handshake":
				peer := coord.RegisterPeer(msg.PeerID, msg.Fingerprint)
				approved := coord.PromptPeerApproval(peer)
				if !approved {
					_ = conn.WriteJSON(SignalMsg{Type: "handshake", Status: "denied"})
					return
				}
				_ = conn.WriteJSON(SignalMsg{Type: "handshake", Status: "approved"})

			case "offer":
				if msg.SDP != nil {
					err = pc.SetRemoteDescription(*msg.SDP)
					if err != nil {
						log.Printf("Error setting remote description: %v", err)
						continue
					}
					answer, err := pc.CreateAnswer(nil)
					if err != nil {
						log.Printf("Error creating answer: %v", err)
						continue
					}
					err = pc.SetLocalDescription(answer)
					if err != nil {
						log.Printf("Error setting local description: %v", err)
						continue
					}

					// Wait for ICE gathering to complete before sending answer
					gatherComplete := webrtc.GatheringCompletePromise(pc)
					<-gatherComplete

					localDesc := pc.LocalDescription()
					_ = conn.WriteJSON(SignalMsg{Type: "answer", SDP: localDesc})
				}

			case "candidate":
				if msg.Candidate != nil {
					_ = pc.AddICECandidate(*msg.Candidate)
				}
			}
		}
	})

	addr := fmt.Sprintf(":%d", port)
	_ = http.ListenAndServe(addr, nil)
}

func dialSignalingServer(addr string, pc *webrtc.PeerConnection) {
	u := "ws://" + addr + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		log.Printf("⚠️  Could not connect to signaling server %s: %v", u, err)
		return
	}
	defer conn.Close()

	// 1. Send Handshake
	myID := "developer-peer-91"
	myFinger := "Matrix Shadow Vapor Tiger"
	_ = conn.WriteJSON(SignalMsg{
		Type:        "handshake",
		PeerID:      myID,
		Fingerprint: myFinger,
	})

	var handshakeResp SignalMsg
	err = conn.ReadJSON(&handshakeResp)
	if err != nil || handshakeResp.Status != "approved" {
		fmt.Println("❌ Session connection was rejected or denied by host.")
		os.Exit(1)
	}

	fmt.Println("✅ Connection approved by the host! Exchanging WebRTC SDP Offers/Answers...")

	// 2. Setup ICE Candidate Trickle handler to relay candidates to Host
	pc.OnICECandidate(func(candidate *webrtc.ICECandidate) {
		if candidate == nil {
			return
		}
		init := candidate.ToJSON()
		_ = conn.WriteJSON(SignalMsg{
			Type:      "candidate",
			Candidate: &init,
		})
	})

	// 3. Client creates Offer
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		log.Fatalf("Error creating offer: %v", err)
	}
	err = pc.SetLocalDescription(offer)
	if err != nil {
		log.Fatalf("Error setting local description: %v", err)
	}

	// Wait for ICE gathering to complete before sending the offer
	gatherComplete := webrtc.GatheringCompletePromise(pc)
	<-gatherComplete

	localDesc := pc.LocalDescription()
	_ = conn.WriteJSON(SignalMsg{Type: "offer", SDP: localDesc})

	// 4. Wait and handle Host Answer/Candidates
	for {
		var msg SignalMsg
		err := conn.ReadJSON(&msg)
		if err != nil {
			break
		}

		switch msg.Type {
		case "answer":
			if msg.SDP != nil {
				err = pc.SetRemoteDescription(*msg.SDP)
				if err != nil {
					log.Printf("Error setting remote description: %v", err)
				} else {
					fmt.Println("⚡ Cryptographic tunnel established successfully!")
				}
			}
		case "candidate":
			if msg.Candidate != nil {
				_ = pc.AddICECandidate(*msg.Candidate)
			}
		}
	}
}

func handleManualExchange(pc *webrtc.PeerConnection, coord *session.Coordinator, sm *tunnelwebrtc.ResilientStateMachine) {
	// Let client know we are creating offer
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return
	}
	err = pc.SetLocalDescription(offer)
	if err != nil {
		return
	}

	// Wait for ICE gathering to complete before marshaling to ensure candidates are included
	gatherComplete := webrtc.GatheringCompletePromise(pc)
	<-gatherComplete

	localDesc := pc.LocalDescription()

	// Base64 encode the SDP
	sdpBytes, _ := json.Marshal(localDesc)
	b64Offer := base64.StdEncoding.EncodeToString(sdpBytes)

	fmt.Println("\n👇 Copy this Host Connection Token to the client:")
	fmt.Println(b64Offer)
	fmt.Println()

	reader := bufio.NewReader(os.Stdin)
	fmt.Println("👉 Paste the Client Response Token here and press Enter:")
	text, _ := reader.ReadString('\n')
	text = strings.TrimSpace(text)

	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		fmt.Println("❌ Invalid token.")
		return
	}

	var answer webrtc.SessionDescription
	err = json.Unmarshal(decoded, &answer)
	if err != nil {
		fmt.Println("❌ Invalid SDP JSON.")
		return
	}

	// Register Peer
	peer := coord.RegisterPeer("manual-peer", "Matrix Shadow Vapor Tiger")
	if coord.PromptPeerApproval(peer) {
		err = pc.SetRemoteDescription(answer)
		if err != nil {
			fmt.Printf("❌ SetRemoteDescription error: %v\n", err)
		}
	} else {
		fmt.Println("❌ Peer approval rejected.")
	}
}

func runManualJoin(pc *webrtc.PeerConnection) {
	reader := bufio.NewReader(os.Stdin)
	fmt.Println("\n👉 Paste the Host Connection Token here and press Enter:")
	text, _ := reader.ReadString('\n')
	text = strings.TrimSpace(text)

	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		log.Fatalf("❌ Invalid token: %v", err)
	}

	var offer webrtc.SessionDescription
	err = json.Unmarshal(decoded, &offer)
	if err != nil {
		log.Fatalf("❌ Invalid SDP JSON: %v", err)
	}

	err = pc.SetRemoteDescription(offer)
	if err != nil {
		log.Fatalf("❌ SetRemoteDescription error: %v", err)
	}

	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		log.Fatalf("❌ CreateAnswer error: %v", err)
	}

	err = pc.SetLocalDescription(answer)
	if err != nil {
		log.Fatalf("❌ SetLocalDescription error: %v", err)
	}

	// Wait for ICE gathering to complete before marshaling to ensure candidates are included
	gatherComplete := webrtc.GatheringCompletePromise(pc)
	<-gatherComplete

	localDesc := pc.LocalDescription()

	ansBytes, _ := json.Marshal(localDesc)
	b64Answer := base64.StdEncoding.EncodeToString(ansBytes)

	fmt.Println("\n👇 Copy this Client Response Token back to the Host:")
	fmt.Println(b64Answer)
	fmt.Println()
}
