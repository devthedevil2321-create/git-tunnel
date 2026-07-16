# ⚡ git-tunnel: Military-Grade P2P Developer Collaboration Utility ⚡

[![Go Report Card](https://goreportcard.com/badge/github.com/coder/git-tunnel)](https://goreportcard.com)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](https://opensource.org/licenses/MIT)
[![Stability: Production-Ready](https://img.shields.io/badge/stability-production--ready-success.svg)](#)
[![Star Counter](https://img.shields.io/github/stars/coder/git-tunnel?style=social)](https://github.com)

`git-tunnel` is an ultra-fast, zero-dependency, peer-to-peer (P2P) developer collaboration utility written in **Go**. Engineered specifically for senior infrastructure and systems teams, it allows remote teams to secure interactive shell access, synchronize Git workspaces, share MIME-aware clipboards, and tunnel local HTTP servers directly over WebRTC — bypassing firewalls, NATs, and centralized servers without sacrificing speed or security.

---

## 🛰️ Architecture & Topology

`git-tunnel` operates on a decentralized **Star Topology** where the hosting operator acts as the central coordinator.

```
                          [ Local LAN via mDNS ]
                                     │
                                     ▼
┌──────────────┐         ┌──────────────────────┐         ┌──────────────┐
│  Peer A      │◄───────►│  Host Coordinator    │◄───────►│  Peer B      │
│  (Developer) │  WebRTC │  (Multi-Layer Sand)  │  WebRTC │  (Developer) │
└──────────────┘         └──────────┬───────────┘         └──────────────┘
                                    │
                                    ▼
                         [ Secret Denylist Check ]
                       ( Blocks id_rsa, .env, pem )
```

### Discovery Priority & Fallbacks
1. **Local LAN mDNS:** Automatic peer discovery on local networks without any servers.
2. **WebSocket Signaling Relay:** Direct broker-less signaling handshake over local/remote WebSocket ports.
3. **Manual base64 SDP Exchange:** Fully air-gapped cryptographic connection token copy-pasting for high-security environments.

---

## 🛠️ Key Elite Systems Engineering Features

### 1. Channel-Multiplexed WebRTC Architecture
Instead of pushing all data through a single bottleneck, `git-tunnel` splits the WebRTC PeerConnection into 5 independent application-level streams:
*   `Terminal`: Interactive shells (PTY) with window size (SIGWINCH) propagation.
*   `Clipboard`: Versioned, MIME-type aware system clipboard synchronization.
*   `FileSync`: Hard-sandboxed Git repository tracking.
*   `HTTPTunnel`: Local host web previews forwarding.
*   `Metrics`: Active transfer speeds and networking telemetry.

### 2. Tiered Buffer Pooling (`sync.Pool`)
To prevent unbounded memory allocation leaks during heavy file transfers, `git-tunnel` enforces a **Tiered Buffer Pool** restricted strictly to 3 common chunk capacities:
*   `4KB`: For lightweight interactive terminal signals and clipboard transfers.
*   `16KB`: For metadata, signaling packets, and headers.
*   `64KB`: For file sync, TCP frame tunneling, and high-throughput streams.

### 3. Human-Readable Security Fingerprinting
Forget dealing with opaque 64-character SHA-256 hex strings. Connections are authorized using memorable, human-verifiable **4-word Phonetic Fingerprints** (e.g., `Phoenix Zenith Thunder Cobalt`), protecting you against Man-in-the-Middle (MitM) attacks with zero friction.

### 4. Git-Aware Multi-Layer Sandbox
When hosting, your workspace is heavily sandboxed. Even if your guest attempts directory traversal, `git-tunnel` blocks access:
*   **Absolute Boundary Lock:** Restricts all files strictly within the Git root or worktree path.
*   **Internal Secret Denylist:** Completely blocks access to `.env`, `.pem`, `id_rsa`, `aws_credentials` and private files, regardless of what is configured in your local `.gitignore`.

---

## 🚀 Quickstart

### Installation
Clone the repository and build the binary directly:
```bash
git clone https://github.com/devthedevil2321-create/git-tunnel.git
cd git-tunnel
go build -o git-tunnel ./cmd/git-tunnel
```

### 1. Host a Secure Collaboration Session
Host your current directory securely. This will print your connection token and activate mDNS + WebSocket signaling.
```bash
./git-tunnel host --root . --port 8080
```
*Host Output:*
```
🚀 Initializing git-tunnel Host Session...
📂 Sandbox active on target root directory: /users/dev/workspace
📡 mDNS Local discovery active: broadcasting on _git-tunnel._tcp locally

👇 Copy this Host Connection Token to the client:
eyJzZHAiOiJleUp6WkhBaU9pSkZVMWRmU0ZSU1V6...
```

### 2. Join a Session
To connect to the host using the manual token:
```bash
./git-tunnel join
```
Or auto-discover the host on your local network:
```bash
./git-tunnel join --host localhost:8080
```

---

## 🖥️ Command-Line Telemetry & Interface

`git-tunnel` provides exhaustive CLI diagnostic utilities:

| Command | Description |
| :--- | :--- |
| `host` | Launches a secure multi-peer coordination session. |
| `join` | Attaches to an active workspace via discovery or SDP token. |
| `status` | Checks real-time connection status and active topology. |
| `peers` | Displays the ID and Word Fingerprint of all connected developers. |
| `stats` | Outputs high-precision transmission, memory pool, and latency metrics. |

### Example Stats Telemetry
```bash
$ ./git-tunnel stats

📈 REAL-TIME TRANSMISSION TELEMETRY METRICS

Uptime:         145 seconds
Peers:          1 connected
Active Streams: [Terminal Clipboard FileSync HTTPTunnel Metrics]
Bytes Sent:     482093 B
Bytes Received: 19430 B
Latency:        4 ms
Tiered Pools:   Optimized (4KB/16KB/64KB)
```

---

## 🧪 Testing

We value bulletproof code quality. Our unit-test suite covers memory pooling, deterministic word fingerprint generation, directory traversals, and connection recovery.

Run the test suite with race-detection and coverage reporting:
```bash
go test -v -race -cover ./...
```

---

## 🛡️ Security Protocol & Disclaimers

`git-tunnel` uses secure DTLS-SRTP encryption via WebRTC. All sandbox paths are resolved via absolute clean paths to avoid bypasses.

*Designed with ❤️ by systems architects for elite development teams.*
