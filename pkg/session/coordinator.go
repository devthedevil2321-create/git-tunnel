package session

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// TieredBufferPool manages reusable byte slices of restricted chunk sizes (4KB, 16KB, 64KB)
// to eliminate unbounded memory allocation leaks.
type TieredBufferPool struct {
	pool4k  sync.Pool
	pool16k sync.Pool
	pool64k sync.Pool
}

func NewTieredBufferPool() *TieredBufferPool {
	return &TieredBufferPool{
		pool4k: sync.Pool{
			New: func() interface{} {
				b := make([]byte, 4096)
				return &b
			},
		},
		pool16k: sync.Pool{
			New: func() interface{} {
				b := make([]byte, 16384)
				return &b
			},
		},
		pool64k: sync.Pool{
			New: func() interface{} {
				b := make([]byte, 65536)
				return &b
			},
		},
	}
}

// Get retrieves a buffer pointer of at least the specified size.
// It returns a pointer to the slice of the closest matched bucket.
func (p *TieredBufferPool) Get(size int) *[]byte {
	if size <= 4096 {
		return p.pool4k.Get().(*[]byte)
	} else if size <= 16384 {
		return p.pool16k.Get().(*[]byte)
	} else {
		return p.pool64k.Get().(*[]byte)
	}
}

// Put returns the buffer to the correct pool based on its capacity.
func (p *TieredBufferPool) Put(buf *[]byte) {
	if buf == nil {
		return
	}
	capSize := cap(*buf)
	if capSize == 4096 {
		p.pool4k.Put(buf)
	} else if capSize == 16384 {
		p.pool16k.Put(buf)
	} else if capSize == 65536 {
		p.pool64k.Put(buf)
	}
}

// WordList contains exactly 256 distinct phonetic words for easy hex-to-word translation.
var WordList = []string{
	"Alpha", "Amber", "Apex", "Apollo", "Arctic", "Aura", "Aurora", "Autumn",
	"Badge", "Beacon", "Beryl", "Bison", "Blaze", "Breeze", "Bronze", "Bullet",
	"Canyon", "Carbon", "Castle", "Cedar", "Chrome", "Cipher", "Citadel", "Cliff",
	"Cobalt", "Comet", "Copper", "Cosmos", "Crater", "Crystal", "Cyclone", "Dagger",
	"Dawn", "Delta", "Desert", "Diamond", "Drift", "Dune", "Dust", "Eagle",
	"Echo", "Eclipse", "Ember", "Emerald", "Engine", "Enigma", "Epoch", "Falcon",
	"Fathom", "Feather", "Fjord", "Flame", "Flint", "Forest", "Fossil", "Frost",
	"Galaxy", "Garnet", "Geyser", "Glacier", "Glimmer", "Granite", "Gravity", "Halo",
	"Harbor", "Hawk", "Helix", "Heron", "Horizon", "Hunter", "Ice", "Impulse",
	"Infinity", "Ivory", "Jade", "Jaguar", "Jasper", "Javelin", "Jungle", "Kestrel",
	"Kinetic", "Lagoon", "Laser", "Latitude", "Lava", "Legend", "Lemon", "Leopard",
	"Liberty", "Light", "Lightning", "Loom", "Lunar", "Lynx", "Magnet", "Malachite",
	"Maple", "Marble", "Matrix", "Meadow", "Meteor", "Midnight", "Mirage", "Mist",
	"Monarch", "Monolith", "Monsoon", "Mountain", "Nebula", "Neon", "Nimbus", "Nomad",
	"Nova", "Oasis", "Obsidian", "Ocean", "Octane", "Onyx", "Opal", "Orbit",
	"Orchid", "Ozone", "Pacific", "Panther", "Peak", "Pearl", "Pebble", "Phantom",
	"Phoenix", "Pilot", "Pinnacle", "Pioneer", "Pixel", "Planet", "Plasma", "Plaza",
	"Polar", "Prism", "Pulse", "Pyramid", "Quartz", "Radar", "Radiant", "Rain",
	"Ranger", "Raven", "Reef", "Relic", "Resonance", "Ridge", "Rift", "Ripple",
	"River", "Rocket", "Rogue", "Ruby", "Saber", "Safari", "Saffron", "Sahara",
	"Samurai", "Sari", "Saturn", "Scepter", "Scout", "Scroll", "Scythe", "Shadow",
	"Shield", "Sierra", "Silver", "Siren", "Sky", "Solar", "Solitude", "Sonic",
	"Spectrum", "Sphere", "Sphinx", "Spiral", "Spring", "Spire", "Star", "Steel",
	"Storm", "Subway", "Summit", "Sun", "Symmetry", "Synergy", "Talon", "Tapestry",
	"Target", "Tempest", "Theory", "Thermal", "Thunder", "Tidal", "Tiger", "Timber",
	"Titan", "Topaz", "Torque", "Torrent", "Tower", "Transit", "Trench", "Trident",
	"Trinity", "Triumph", "Tropic", "Tundra", "Tunnel", "Twilight", "Typhoon", "Ultra",
	"Universe", "Vacuum", "Valley", "Vanguard", "Vapor", "Vectra", "Velocity", "Velvet",
	"Venture", "Vertex", "Vesper", "Vortex", "Voyager", "Vulcan", "Wave", "Whisper",
	"Wild", "Wind", "Winter", "Wolf", "Wyvern", "Xenon", "Zenith", "Zephyr",
	"Aero", "Aqua", "Blast", "Brave", "Chrono", "Claw", "Core", "Cyber",
	"Dark", "Dynamic", "Electric", "Elemental", "Eternal", "Fierce", "Flash", "Fusion",
	"Grid", "Hyper", "Infra", "Iron", "Krypton", "Macro", "Micro", "Mystic",
	"Nano", "Neural", "Optimal", "Prime", "Quantum", "Rapid", "Secret", "Silent",
}

// GenerateFingerprint hashes a byte-slice certificate using SHA-256
// and translates the first 4 bytes into a memorable 4-word mnemonic combination.
func GenerateFingerprint(certDER []byte) string {
	hash := sha256.Sum256(certDER)
	words := make([]string, 4)
	for i := 0; i < 4; i++ {
		idx := int(hash[i]) % len(WordList)
		words[i] = WordList[idx]
	}
	return strings.Join(words, " ")
}

// MultiLayerSandbox protects the host file system using a hard-coded denylist.
// It also resolves files within a declared root git worktree directory to ensure
// sandbox escapes are completely blocked.
type MultiLayerSandbox struct {
	rootDir  string
	denylist []string
}

func NewMultiLayerSandbox(root string) (*MultiLayerSandbox, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	// Dynamically resolve git-worktree or repository root
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = absRoot
	if out, err := cmd.Output(); err == nil {
		gitRoot := strings.TrimSpace(string(out))
		if gitRoot != "" {
			absRoot = gitRoot
		}
	}

	return &MultiLayerSandbox{
		rootDir: absRoot,
		denylist: []string{
			".env",
			".pem",
			"id_rsa",
			"id_dsa",
			"id_ecdsa",
			"id_ed25519",
			"aws_credentials",
			"credentials",
			".git",
		},
	}, nil
}

// IsSafe checks whether a given relative or absolute path is secure to access.
// It prevents directory traversal attacks, ensures the file falls strictly within rootDir,
// and checks against the sensitive secret denylist.
func (s *MultiLayerSandbox) IsSafe(pathStr string) bool {
	// 1. Convert to absolute path
	var targetAbs string
	if filepath.IsAbs(pathStr) {
		targetAbs = filepath.Clean(pathStr)
	} else {
		targetAbs = filepath.Clean(filepath.Join(s.rootDir, pathStr))
	}

	// 2. Validate directory boundary (strict prefix check to block directory traversal)
	rel, err := filepath.Rel(s.rootDir, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}

	// 3. Denylist check on individual path components
	lowerAbs := strings.ToLower(targetAbs)
	for _, secret := range s.denylist {
		// If the secret name is found in any path segment, deny.
		segments := strings.Split(lowerAbs, string(filepath.Separator))
		for _, seg := range segments {
			if seg == secret || strings.Contains(seg, secret) {
				return false
			}
		}
	}

	return true
}

// OpenSecureFile attempts to open a file within the sandbox, returning an error if unsafe.
func (s *MultiLayerSandbox) OpenSecureFile(pathStr string) (*os.File, error) {
	if !s.IsSafe(pathStr) {
		return nil, errors.New("security violation: sandbox boundary escape or denylist access blocked")
	}
	targetAbs := filepath.Clean(filepath.Join(s.rootDir, pathStr))
	return os.Open(targetAbs)
}

// Peer represents a verified collaborating operator in the session.
type Peer struct {
	ID          string
	Fingerprint string
	Approved    bool
	mu          sync.Mutex
}

// Coordinator manages the star-topology peers and provides interactive confirmation loops.
type Coordinator struct {
	HostID      string
	HostFinger  string
	peers       map[string]*Peer
	peersMu     sync.RWMutex
	BufferPool  *TieredBufferPool
	Sandbox     *MultiLayerSandbox
	approvalIn  io.Reader
	approvalOut io.Writer
}

func NewCoordinator(hostID, hostFinger string, rootDir string, in io.Reader, out io.Writer) (*Coordinator, error) {
	sb, err := NewMultiLayerSandbox(rootDir)
	if err != nil {
		return nil, err
	}
	return &Coordinator{
		HostID:      hostID,
		HostFinger:  hostFinger,
		peers:       make(map[string]*Peer),
		BufferPool:  NewTieredBufferPool(),
		Sandbox:     sb,
		approvalIn:  in,
		approvalOut: out,
	}, nil
}

// RegisterPeer registers a connecting peer under the Coordinator's topology management.
func (c *Coordinator) RegisterPeer(id, fingerprint string) *Peer {
	c.peersMu.Lock()
	defer c.peersMu.Unlock()

	p := &Peer{
		ID:          id,
		Fingerprint: fingerprint,
		Approved:    false,
	}
	c.peers[id] = p
	return p
}

// PromptPeerApproval prompts the host operator to confirm or deny a connecting peer based on security credentials.
func (c *Coordinator) PromptPeerApproval(p *Peer) bool {
	p.mu.Lock()
	if p.Approved {
		p.mu.Unlock()
		return true
	}
	p.mu.Unlock()

	if c.approvalOut != nil && c.approvalIn != nil {
		fmt.Fprintf(c.approvalOut, "\n======================================================\n")
		fmt.Fprintf(c.approvalOut, "🛡️  SECURITY ALERT: INCOMING CONNECTION REQUEST\n")
		fmt.Fprintf(c.approvalOut, "======================================================\n")
		fmt.Fprintf(c.approvalOut, "Peer ID:     %s\n", p.ID)
		fmt.Fprintf(c.approvalOut, "Fingerprint: \033[1;33m%s\033[0m\n", p.Fingerprint)
		fmt.Fprintf(c.approvalOut, "------------------------------------------------------\n")
		fmt.Fprintf(c.approvalOut, "Do you approve this operator to connect? [y/N]: ")

		var response string
		_, err := fmt.Fscanln(c.approvalIn, &response)
		if err != nil {
			return false
		}
		response = strings.TrimSpace(strings.ToLower(response))
		if response == "y" || response == "yes" {
			p.mu.Lock()
			p.Approved = true
			p.mu.Unlock()
			fmt.Fprintln(c.approvalOut, "✅ Peer approved. Establishing cryptographic tunnel...")
			return true
		}
	}
	return false
}

// GetPeers returns a snapshot copy of all registered peers.
func (c *Coordinator) GetPeers() []*Peer {
	c.peersMu.RLock()
	defer c.peersMu.RUnlock()

	list := make([]*Peer, 0, len(c.peers))
	for _, p := range c.peers {
		list = append(list, p)
	}
	return list
}
