package engines

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// The folder in the OS user config dir (/opt/erp/.config on the server,
// %AppData% on Windows) holding the keys the server makes for itself when no
// env var supplies them: the sign-in secret, the gift-card and connector
// sealing keys, the audit-archive key, and the print signing key and
// certificate every till trusts.
//
// It was named custom_erp until the product's name reached the code (480.2).
// Each start, any file the new folder lacks is copied over from the old one
// before anything reads a key, so no key is ever made afresh: no one is signed
// out, sealed data stays readable and no till has to trust a new certificate.
// The old folder is only read, never written or removed, so a build from
// before the rename still finds every key after a rollback.
const (
	keyFolderName    = "wholeops_erp"
	oldKeyFolderName = "custom_erp"
)

var (
	keyDirOnce sync.Once
	keyDirPath string
	keyDirErr  error
)

// appKeyDir returns the key folder, carrying the old folder's keys into it
// on the first call of the process.
func appKeyDir() (string, error) {
	keyDirOnce.Do(func() {
		configDir, err := os.UserConfigDir()
		if err != nil {
			keyDirErr = err
			return
		}
		keyDirPath = resolveKeyDir(configDir)
	})
	return keyDirPath, keyDirErr
}

// resolveKeyDir carries the old folder forward and returns the folder to use.
// When the copy fails, it returns the old folder itself: a key read from
// there is better than a new key made because a copy was missing.
func resolveKeyDir(configDir string) string {
	newDir := filepath.Join(configDir, keyFolderName)
	oldDir := filepath.Join(configDir, oldKeyFolderName)
	n, err := carryKeysForward(oldDir, newDir)
	if err != nil {
		log.Printf("key folder: could not carry %s into %s (%v); reading keys from %s", oldDir, newDir, err, oldDir)
		return oldDir
	}
	if n > 0 {
		log.Printf("key folder: carried %d file(s) from %s into %s; the old folder is left as it was", n, oldDir, newDir)
	}
	return newDir
}

// carryKeysForward copies each file of oldDir that newDir lacks, keeping its
// bytes and permissions. A file already in newDir is never replaced. Each
// copy is written to a temporary name and renamed into place, so a crash
// part-way never leaves a short key that a reader would take as missing and
// replace. No oldDir (a host set up after the rename) is not an error.
func carryKeysForward(oldDir, newDir string) (int, error) {
	entries, err := os.ReadDir(oldDir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return 0, err
	}
	copied := 0
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		dst := filepath.Join(newDir, e.Name())
		if _, err := os.Lstat(dst); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return copied, err
		}
		info, err := e.Info()
		if err != nil {
			return copied, err
		}
		data, err := os.ReadFile(filepath.Join(oldDir, e.Name()))
		if err != nil {
			return copied, err
		}
		tmp := dst + ".carry-" + strconv.Itoa(os.Getpid())
		if err := os.WriteFile(tmp, data, info.Mode().Perm()); err != nil {
			os.Remove(tmp)
			return copied, err
		}
		if err := os.Rename(tmp, dst); err != nil {
			os.Remove(tmp)
			return copied, fmt.Errorf("%s: %w", e.Name(), err)
		}
		copied++
	}
	return copied, nil
}
