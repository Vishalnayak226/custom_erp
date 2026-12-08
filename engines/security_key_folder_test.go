package engines

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// 480.2: the key folder's rename carries every key over unchanged, never
// replaces one already there, leaves the old folder as it was, and falls back
// to the old folder rather than let a failed copy lead to a new key.
func TestKeyFolderCarriesKeysForward(t *testing.T) {
	cfg := t.TempDir()
	oldDir := filepath.Join(cfg, oldKeyFolderName)
	newDir := filepath.Join(cfg, keyFolderName)
	if got := resolveKeyDir(cfg); got != newDir {
		t.Fatalf("fresh host: folder %q, want %q", got, newDir)
	}
	if _, err := os.Stat(newDir); !os.IsNotExist(err) {
		t.Fatalf("fresh host: the new folder is made by the first key written, not by the lookup (%v)", err)
	}

	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := bytes.Repeat([]byte{7}, 32)
	cert := []byte("-----BEGIN CERTIFICATE-----\nold\n-----END CERTIFICATE-----\n")
	for name, data := range map[string][]byte{"jwt_secret.local": secret, "print_agent_certificate.pem": cert} {
		if err := os.WriteFile(filepath.Join(oldDir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(oldDir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := resolveKeyDir(cfg); got != newDir {
		t.Fatalf("folder %q, want %q", got, newDir)
	}
	for name, want := range map[string][]byte{"jwt_secret.local": secret, "print_agent_certificate.pem": cert} {
		got, err := os.ReadFile(filepath.Join(newDir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s not carried unchanged: %q, %v", name, got, err)
		}
		if old, err := os.ReadFile(filepath.Join(oldDir, name)); err != nil || !bytes.Equal(old, want) {
			t.Fatalf("old %s changed or removed: %q, %v", name, old, err)
		}
	}
	left, _ := filepath.Glob(filepath.Join(newDir, "*.carry-*"))
	if len(left) != 0 {
		t.Fatalf("temporary copies left behind: %v", left)
	}

	// A key the new folder already has (made or rotated after the rename) is
	// never replaced by the old folder's.
	newer := bytes.Repeat([]byte{9}, 32)
	if err := os.WriteFile(filepath.Join(newDir, "jwt_secret.local"), newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := carryKeysForward(oldDir, newDir); n != 0 || err != nil {
		t.Fatalf("second carry copied %d (%v), want 0", n, err)
	}
	if got, _ := os.ReadFile(filepath.Join(newDir, "jwt_secret.local")); !bytes.Equal(got, newer) {
		t.Fatal("a key already in the new folder was replaced")
	}

	// The new folder cannot be made (a file holds its name): keep reading the
	// old folder instead of making new keys.
	cfg2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfg2, oldKeyFolderName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg2, oldKeyFolderName, "jwt_secret.local"), secret, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg2, keyFolderName), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveKeyDir(cfg2); got != filepath.Join(cfg2, oldKeyFolderName) {
		t.Fatalf("failed carry: folder %q, want the old folder", got)
	}
}
