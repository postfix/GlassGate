package persistence

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers "sqlite" (cgo-free)

	"github.com/postfix/GlassGate/internal/browserstate"
)

// SQLiteStore is the durable, encrypted persistence.Store (v3.0, Phase 18): a
// pure-Go SQLite DB whose per-token BrowserState is AES-256-GCM-encrypted at rest
// with a fresh 96-bit nonce per record and the token bound as AAD (see
// 18-01-CRYPTO-DESIGN). It is credential-bearing; the DB file alone, without the
// key, discloses no cookies or localStorage.
type SQLiteStore struct {
	db        *sql.DB
	gcm       cipher.AEAD
	ttl       time.Duration
	maxStates int
}

// NewSQLiteStore opens (creating if needed) the SQLite DB at path and prepares the
// AES-256-GCM cipher from a 32-byte key. A non-32-byte key is a config error (the
// caller resolves the key fail-closed; there is no silent weak-key fallback).
// ttl<=0 disables the TTL purge; maxStates<=0 disables the cap.
func NewSQLiteStore(path string, key []byte, ttl time.Duration, maxStates int) (*SQLiteStore, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("persistence key must be 32 bytes (AES-256), got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	// The DB is credential-bearing: create its parent dir owner-only (0700) so
	// others cannot even traverse to the file (M1 file-perms hardening).
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create persistence dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	// Serialize to a single connection: a low-write single-node store, and this
	// guarantees the per-connection PRAGMAs below apply to every query (a pooled
	// *sql.DB would otherwise leave other connections without them) (M2).
	db.SetMaxOpenConns(1)
	// Single-node pragmas: WAL journaling + a busy timeout so brief lock
	// contention retries rather than erroring.
	for _, pragma := range []string{"PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000"} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite %s: %w", pragma, err)
		}
	}
	// Schema migration (P19-S1): a pre-Phase-19 DB has a `token` (not `token_hash`)
	// PRIMARY KEY. CREATE TABLE IF NOT EXISTS is a no-op on an existing table, so a
	// stale Phase-18 DB would break every query (no such column: token_hash). The
	// stale rows are encrypted under an old key and fail-closed on Load anyway
	// (decrypt error -> clean session), so recreating the table loses nothing of
	// value. user_version 1 = the current (token_hash) schema.
	var uv int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&uv); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite user_version: %w", err)
	}
	if uv < 1 {
		// Detect the old schema (a `token` column) and drop the stale table; then
		// recreate under the current schema. A fresh DB has no table — no-op.
		var hasOldCol bool
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('states') WHERE name='token'`).Scan(&hasOldCol); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite schema probe: %w", err)
		}
		if hasOldCol {
			if _, err := db.Exec(`DROP TABLE states`); err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("sqlite drop stale schema: %w", err)
			}
		}
		if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS states (
			token_hash TEXT PRIMARY KEY,
			blob       BLOB NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite schema: %w", err)
		}
		if _, err := db.Exec(`PRAGMA user_version = 1`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite user_version set: %w", err)
		}
	}
	// Owner-only perms on the credential-bearing DB + its WAL/SHM sidecars (M1).
	_ = os.Chmod(path, 0o600)
	for _, sfx := range []string{"-wal", "-shm"} {
		_ = os.Chmod(path+sfx, 0o600)
	}
	return &SQLiteStore{db: db, gcm: gcm, ttl: ttl, maxStates: maxStates}, nil
}

// Save encrypts and upserts the state under token (fresh nonce, token as AAD),
// then enforces retention (TTL purge + cap).
func (s *SQLiteStore) Save(token string, state *browserstate.BrowserState) error {
	plaintext, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	nonce := make([]byte, s.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return fmt.Errorf("nonce: %w", err)
	}
	// blob = nonce || GCM(seal); the token is AAD, binding the ciphertext to its
	// row (a blob copied into another token's row fails to authenticate).
	blob := s.gcm.Seal(nonce, nonce, plaintext, []byte(token))
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`INSERT INTO states (token_hash, blob, created_at, updated_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(token_hash) DO UPDATE SET blob=excluded.blob, updated_at=excluded.updated_at`,
		tokenHash(token), blob, now, now,
	); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	s.enforceRetention(now)
	return nil
}

// Load decrypts the state for token, or (nil,nil) if none exists. A decrypt
// failure (wrong key, tampered blob, or a row encrypted under a rotated key)
// returns an error — NEVER partial or plaintext data; the caller treats an error
// like an unknown token (a clean session), never a plaintext read.
func (s *SQLiteStore) Load(token string) (*browserstate.BrowserState, error) {
	var blob []byte
	err := s.db.QueryRow(`SELECT blob FROM states WHERE token_hash = ?`, tokenHash(token)).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	ns := s.gcm.NonceSize()
	if len(blob) < ns {
		return nil, fmt.Errorf("stored blob too short (%d < %d)", len(blob), ns)
	}
	nonce, ciphertext := blob[:ns], blob[ns:]
	plaintext, err := s.gcm.Open(nil, nonce, ciphertext, []byte(token))
	if err != nil {
		return nil, fmt.Errorf("decrypt state: %w", err)
	}
	var state browserstate.BrowserState
	if err := json.Unmarshal(plaintext, &state); err != nil {
		return nil, fmt.Errorf("unmarshal state: %w", err)
	}
	return &state, nil
}

// enforceRetention purges TTL-expired rows and evicts the oldest beyond the cap
// (STORE-03). Best-effort: errors are ignored (retention is a bound, not a
// correctness gate — a failed purge just leaves the store slightly larger).
func (s *SQLiteStore) enforceRetention(now int64) {
	if s.ttl > 0 {
		cutoff := now - int64(s.ttl.Seconds())
		_, _ = s.db.Exec(`DELETE FROM states WHERE updated_at < ?`, cutoff)
	}
	if s.maxStates > 0 {
		// Keep the newest maxStates rows (by updated_at); delete the rest.
		_, _ = s.db.Exec(
			`DELETE FROM states WHERE token_hash IN (
				SELECT token_hash FROM states ORDER BY updated_at DESC, rowid DESC LIMIT -1 OFFSET ?
			)`, s.maxStates)
	}
}

// Close closes the underlying database.
func (s *SQLiteStore) Close() error { return s.db.Close() }

// tokenHash returns the hex SHA-256 of the raw restore token — the stored
// PRIMARY KEY (M1 hardening, Phase 19). A stolen DB file yields only hashes
// (unreplayable) + ciphertext (undecryptable without the key); the raw token
// (the client-held bearer) is never persisted. The raw token remains the GCM
// AAD, so a ciphertext is still cryptographically bound to its token.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
