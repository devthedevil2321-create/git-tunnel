package session

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTieredBufferPool(t *testing.T) {
	pool := NewTieredBufferPool()

	// Test 4KB pool
	b4 := pool.Get(2048)
	if cap(*b4) != 4096 {
		t.Errorf("Expected 4096 capacity for size 2048, got %d", cap(*b4))
	}
	pool.Put(b4)

	// Test 16KB pool
	b16 := pool.Get(8000)
	if cap(*b16) != 16384 {
		t.Errorf("Expected 16384 capacity for size 8000, got %d", cap(*b16))
	}
	pool.Put(b16)

	// Test 64KB pool
	b64 := pool.Get(32000)
	if cap(*b64) != 65536 {
		t.Errorf("Expected 65536 capacity for size 32000, got %d", cap(*b64))
	}
	pool.Put(b64)
}

func TestGenerateFingerprint(t *testing.T) {
	cert := []byte("military-grade-cryptographic-test-certificate-data")
	fingerprint1 := GenerateFingerprint(cert)
	fingerprint2 := GenerateFingerprint(cert)

	if fingerprint1 != fingerprint2 {
		t.Errorf("Fingerprints are not deterministic. Got '%s' and '%s'", fingerprint1, fingerprint2)
	}

	words := strings.Split(fingerprint1, " ")
	if len(words) != 4 {
		t.Errorf("Expected exactly 4 words, got %d in: %s", len(words), fingerprint1)
	}

	for _, w := range words {
		found := false
		for _, wl := range WordList {
			if wl == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Word '%s' not found in WordList", w)
		}
	}
}

func TestMultiLayerSandbox(t *testing.T) {
	tmp, err := os.MkdirTemp("", "git-tunnel-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	// Create test files
	safeFile := filepath.Join(tmp, "main.go")
	_ = os.WriteFile(safeFile, []byte("package main"), 0644)

	unsafeFile := filepath.Join(tmp, ".env")
	_ = os.WriteFile(unsafeFile, []byte("SECRET_KEY=12345"), 0644)

	sandbox, err := NewMultiLayerSandbox(tmp)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Safe file verification
	if !sandbox.IsSafe("main.go") {
		t.Error("Expected main.go to be safe")
	}

	// 2. Denylisted file verification
	if sandbox.IsSafe(".env") {
		t.Error("Expected .env to be unsafe due to secret denylist")
	}

	// 3. Traversal attack verification
	if sandbox.IsSafe("../outside.txt") {
		t.Error("Expected directory traversal relative path to be unsafe")
	}

	// 4. Test OpenSecureFile
	f, err := sandbox.OpenSecureFile("main.go")
	if err != nil {
		t.Errorf("Expected to open main.go safely: %v", err)
	} else {
		f.Close()
	}

	_, err = sandbox.OpenSecureFile(".env")
	if err == nil {
		t.Error("Expected error when opening denylisted file")
	}
}

func TestCoordinatorPeerApproval(t *testing.T) {
	in := bytes.NewBufferString("y\n")
	out := &bytes.Buffer{}

	coord, err := NewCoordinator("host-1", "Aura Alpha Beryl Blast", ".", in, out)
	if err != nil {
		t.Fatal(err)
	}

	peer := coord.RegisterPeer("peer-123", "Chrome Drift Eclipse Fossil")
	if peer.ID != "peer-123" {
		t.Errorf("Expected peer-123, got %s", peer.ID)
	}

	approved := coord.PromptPeerApproval(peer)
	if !approved {
		t.Error("Expected peer approval to succeed when user inputs 'y'")
	}

	peerList := coord.GetPeers()
	if len(peerList) != 1 {
		t.Errorf("Expected exactly 1 registered peer, got %d", len(peerList))
	}
}

func TestCoordinatorPeerRejection(t *testing.T) {
	in := bytes.NewBufferString("n\n")
	out := &bytes.Buffer{}

	coord, err := NewCoordinator("host-1", "Aura Alpha Beryl Blast", ".", in, out)
	if err != nil {
		t.Fatal(err)
	}

	peer := coord.RegisterPeer("peer-123", "Chrome Drift Eclipse Fossil")
	approved := coord.PromptPeerApproval(peer)
	if approved {
		t.Error("Expected peer approval to be denied when user inputs 'n'")
	}
}
