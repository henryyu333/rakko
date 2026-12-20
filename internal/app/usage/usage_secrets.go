package usage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"rakko/internal/aiusage"
	"rakko/internal/atomicfile"
)

const usageKeysFileName = "aiusage-keys.json"

// SecretBackend is the previous per-app keychain vault the key file migrates
// from lazily on first read.
type SecretBackend interface {
	Get(key string) ([]byte, error)
	Delete(key string) error
}

// KeyStore stores API keys as a mode-0600 JSON file inside Rakko's data
// directory instead of the OS keychain, so ad-hoc signed updates never re-prompt
// for keychain access. Existing keychain entries migrate lazily on first read.
type KeyStore struct {
	mu     sync.Mutex
	path   string
	legacy SecretBackend
	tried  map[aiusage.Tool]bool
}

// NewKeyStore is the file-only store, with no legacy keychain to migrate.
func NewKeyStore(dataDir string) *KeyStore {
	return NewKeyStoreWithLegacy(dataDir, nil)
}

// NewKeyStoreWithLegacy is the store that migrates existing keychain entries
// through legacy on first read.
func NewKeyStoreWithLegacy(dataDir string, legacy SecretBackend) *KeyStore {
	return &KeyStore{
		path:   filepath.Join(dataDir, usageKeysFileName),
		legacy: legacy,
		tried:  make(map[aiusage.Tool]bool),
	}
}

func (s *KeyStore) secretKey(tool aiusage.Tool) string {
	return "aiusage-" + string(tool)
}

func (s *KeyStore) loadFile() map[string]string {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return map[string]string{}
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		// Corrupted or wrong-type JSON reads back empty rather than crashing.
		return map[string]string{}
	}
	return m
}

func (s *KeyStore) saveFile(m map[string]string) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicfile.WriteFile(dir, filepath.Base(s.path), data, 0o600)
}

// Get returns the API key for tool. If absent from the key file, it checks the
// legacy keychain at most once per tool per session, saves any non-empty value
// atomically into the key file, and deletes the legacy keychain entry.
func (s *KeyStore) Get(tool aiusage.Tool) string {
	if tool == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	keys := s.loadFile()
	if v := strings.TrimSpace(keys[string(tool)]); v != "" {
		return v
	}
	if s.legacy == nil || s.tried[tool] {
		return ""
	}
	if s.tried == nil {
		s.tried = make(map[aiusage.Tool]bool)
	}
	s.tried[tool] = true
	raw, err := s.legacy.Get(s.secretKey(tool))
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(raw))
	if v == "" {
		return ""
	}
	keys[string(tool)] = v
	if err := s.saveFile(keys); err != nil {
		return v
	}
	_ = s.legacy.Delete(s.secretKey(tool))
	return v
}

// Set saves or clears the API key for tool atomically in the mode-0600 file.
func (s *KeyStore) Set(tool aiusage.Tool, key string) error {
	if tool == "" {
		return errors.New("usage key tool is empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.tried == nil {
		s.tried = make(map[aiusage.Tool]bool)
	}
	s.tried[tool] = true
	keys := s.loadFile()
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		delete(keys, string(tool))
		if err := s.saveFile(keys); err != nil {
			return err
		}
		if s.legacy != nil {
			_ = s.legacy.Delete(s.secretKey(tool))
		}
		return nil
	}
	keys[string(tool)] = trimmed
	return s.saveFile(keys)
}
