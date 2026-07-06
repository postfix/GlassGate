package persistence

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"

	_ "modernc.org/sqlite" // pure-Go driver, for direct blob inspection in tests

	"github.com/postfix/GlassGate/internal/browserstate"
)

// testTokenHash mirrors the unexported tokenHash(token) = hex(sha256(token)) used
// as the states PK (M1, Phase 19). Tests that do direct SQL must key on the hash,
// not the raw token — the raw token is never persisted.
func testTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// randKey returns a fresh 32-byte AES-256 key.
func randKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatalf("rand key: %v", err)
	}
	return k
}

// sampleState builds a representative credential-bearing BrowserState: multiple
// cookies with the security-relevant flags set, and per-origin localStorage.
func sampleState() *browserstate.BrowserState {
	return &browserstate.BrowserState{
		Cookies: []*proto.NetworkCookieParam{
			{
				Name:     "session",
				Value:    "abc123",
				Domain:   "example.com",
				Path:     "/",
				Secure:   true,
				HTTPOnly: true,
				SameSite: proto.NetworkCookieSameSiteLax,
			},
			{
				Name:     "csrf",
				Value:    "tok-xyz",
				Domain:   "app.example.com",
				Path:     "/api",
				Secure:   false,
				HTTPOnly: false,
				SameSite: proto.NetworkCookieSameSiteStrict,
			},
		},
		LocalStorage: map[string]map[string]string{
			"https://example.com":     {"theme": "dark", "token": "ls-secret-1"},
			"https://app.example.com": {"lang": "en"},
		},
	}
}

// tmpDB returns a fresh DB path inside the test's temp dir.
func tmpDB(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "persist.db")
}

// withRaw opens a second, driver-level connection to the same DB file, runs fn,
// and closes it promptly (so any write is committed and visible to a store that
// reopens the file). Used to inspect/manipulate the encrypted blob column
// directly — exactly what an attacker with DB-file access, but no key, sees.
func withRaw(t *testing.T, path string, fn func(db *sql.DB)) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer db.Close()
	fn(db)
}

// rawBlob reads the raw (encrypted) blob column for token, bypassing the store.
func rawBlob(t *testing.T, path, token string) []byte {
	t.Helper()
	var blob []byte
	withRaw(t, path, func(db *sql.DB) {
		if err := db.QueryRow(`SELECT blob FROM states WHERE token_hash=?`, testTokenHash(token)).Scan(&blob); err != nil {
			t.Fatalf("read blob %q: %v", token, err)
		}
	})
	return blob
}

// readAllDBFiles concatenates the main DB file plus its WAL/SHM sidecars, so a
// plaintext-leak scan covers wherever SQLite actually parked the bytes.
func readAllDBFiles(t *testing.T, path string) []byte {
	t.Helper()
	var all []byte
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if b, err := os.ReadFile(path + suffix); err == nil {
			all = append(all, b...)
		}
	}
	return all
}

// TestSQLiteStoreRoundTrip: Save then Load returns an equal BrowserState
// (cookies incl. Name/Value/Secure/SameSite/HTTPOnly; localStorage per origin).
func TestSQLiteStoreRoundTrip(t *testing.T) {
	s, err := NewSQLiteStore(tmpDB(t), randKey(t), 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer s.Close()

	orig := sampleState()
	if err := s.Save("rt_alpha", orig); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.Load("rt_alpha")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got == nil {
		t.Fatal("Load returned nil state for a saved token")
	}
	if !reflect.DeepEqual(orig, got) {
		t.Fatalf("round-trip mismatch:\n orig=%+v\n got =%+v", orig, got)
	}
	// Sharp checks on the security-relevant fields explicitly.
	c0 := got.Cookies[0]
	if !c0.Secure || !c0.HTTPOnly || c0.SameSite != proto.NetworkCookieSameSiteLax {
		t.Errorf("cookie[0] flags not preserved: %+v", c0)
	}
	if got.Cookies[1].SameSite != proto.NetworkCookieSameSiteStrict {
		t.Errorf("cookie[1] SameSite not preserved: %+v", got.Cookies[1])
	}
	if got.LocalStorage["https://example.com"]["token"] != "ls-secret-1" {
		t.Errorf("localStorage per-origin not preserved: %+v", got.LocalStorage)
	}
}

// TestSQLiteStoreUnknownToken: an absent token Loads as (nil, nil), not an error
// (STORE-02 — an unknown restore token yields a clean session).
func TestSQLiteStoreUnknownToken(t *testing.T) {
	s, err := NewSQLiteStore(tmpDB(t), randKey(t), 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer s.Close()

	got, err := s.Load("rt_missing")
	if err != nil {
		t.Fatalf("unknown token must not error, got %v", err)
	}
	if got != nil {
		t.Fatalf("unknown token must Load as nil, got %+v", got)
	}
}

// TestSQLiteStorePersistenceAcrossReopen: state survives a Close + reopen with
// the same key/path (a process 'restart').
func TestSQLiteStorePersistenceAcrossReopen(t *testing.T) {
	path, key := tmpDB(t), randKey(t)

	s1, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #1: %v", err)
	}
	orig := sampleState()
	if err := s1.Save("rt_persist", orig); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}

	s2, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #2: %v", err)
	}
	defer s2.Close()
	got, err := s2.Load("rt_persist")
	if err != nil {
		t.Fatalf("Load after reopen: %v", err)
	}
	if !reflect.DeepEqual(orig, got) {
		t.Fatalf("state did not survive reopen:\n orig=%+v\n got =%+v", orig, got)
	}
}

// TestSQLiteStoreWrongKey: a store opened with a DIFFERENT 32-byte key on the
// same DB Loads a decrypt error and nil state — never plaintext (PSEC-01).
func TestSQLiteStoreWrongKey(t *testing.T) {
	path, keyA := tmpDB(t), randKey(t)

	s1, err := NewSQLiteStore(path, keyA, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #1: %v", err)
	}
	if err := s1.Save("rt_wk", sampleState()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}

	keyB := append([]byte(nil), keyA...)
	keyB[0] ^= 0xFF // guaranteed distinct 32-byte key
	s2, err := NewSQLiteStore(path, keyB, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #2: %v", err)
	}
	defer s2.Close()

	got, err := s2.Load("rt_wk")
	if err == nil {
		t.Fatal("Load with the wrong key must return an error")
	}
	if got != nil {
		t.Fatalf("Load with the wrong key must NOT return state, got %+v", got)
	}
}

// TestSQLiteStoreTamperedBlob: flipping a byte in the stored blob makes Load
// fail with a decrypt error (AES-256-GCM integrity — PSEC-01).
func TestSQLiteStoreTamperedBlob(t *testing.T) {
	path, key := tmpDB(t), randKey(t)

	s1, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #1: %v", err)
	}
	if err := s1.Save("rt_tamper", sampleState()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}

	withRaw(t, path, func(db *sql.DB) {
		var blob []byte
		if err := db.QueryRow(`SELECT blob FROM states WHERE token_hash=?`, testTokenHash("rt_tamper")).Scan(&blob); err != nil {
			t.Fatalf("read blob: %v", err)
		}
		blob[len(blob)-1] ^= 0xFF // corrupt the GCM tag/ciphertext
		if _, err := db.Exec(`UPDATE states SET blob=? WHERE token_hash=?`, blob, testTokenHash("rt_tamper")); err != nil {
			t.Fatalf("tamper update: %v", err)
		}
	})

	s2, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #2: %v", err)
	}
	defer s2.Close()
	got, err := s2.Load("rt_tamper")
	if err == nil {
		t.Fatal("Load of a tampered blob must return a decrypt error")
	}
	if got != nil {
		t.Fatalf("Load of a tampered blob must NOT return state, got %+v", got)
	}
}

// TestSQLiteStoreAADBinding: the token is bound as GCM AAD, so a blob sealed
// under token A copied verbatim into token B's row fails to authenticate under
// B (PSEC-01 — ciphertext cannot be relocated across rows).
func TestSQLiteStoreAADBinding(t *testing.T) {
	path, key := tmpDB(t), randKey(t)

	s1, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #1: %v", err)
	}
	if err := s1.Save("rt_A", sampleState()); err != nil {
		t.Fatalf("Save A: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}

	// Copy A's exact ciphertext blob into a new row keyed by token B.
	withRaw(t, path, func(db *sql.DB) {
		var blob []byte
		if err := db.QueryRow(`SELECT blob FROM states WHERE token_hash=?`, testTokenHash("rt_A")).Scan(&blob); err != nil {
			t.Fatalf("read A blob: %v", err)
		}
		now := time.Now().Unix()
		if _, err := db.Exec(
			`INSERT INTO states (token_hash, blob, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			testTokenHash("rt_B"), blob, now, now,
		); err != nil {
			t.Fatalf("insert B: %v", err)
		}
	})

	s2, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #2: %v", err)
	}
	defer s2.Close()

	gotB, err := s2.Load("rt_B")
	if err == nil {
		t.Fatal("Load(B) of A's blob must fail: token is AAD, not interchangeable")
	}
	if gotB != nil {
		t.Fatalf("Load(B) must NOT return state, got %+v", gotB)
	}
	// Sanity: the legitimately-keyed row still decrypts.
	gotA, err := s2.Load("rt_A")
	if err != nil || gotA == nil {
		t.Fatalf("Load(A) should still succeed: st=%v err=%v", gotA, err)
	}
}

// TestSQLiteStoreFreshNoncePerSave: two Saves of the SAME state under the SAME
// token produce different blobs whose leading 12-byte nonces differ (fresh
// crypto/rand nonce per Save — no nonce reuse, PSEC-01).
func TestSQLiteStoreFreshNoncePerSave(t *testing.T) {
	path, key := tmpDB(t), randKey(t)
	state := sampleState()

	s1, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #1: %v", err)
	}
	if err := s1.Save("rt_nonce", state); err != nil {
		t.Fatalf("Save #1: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}
	b1 := rawBlob(t, path, "rt_nonce")

	s2, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #2: %v", err)
	}
	if err := s2.Save("rt_nonce", state); err != nil {
		t.Fatalf("Save #2: %v", err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("Close #2: %v", err)
	}
	b2 := rawBlob(t, path, "rt_nonce")

	const nonceLen = 12 // AES-GCM standard nonce size
	if len(b1) < nonceLen || len(b2) < nonceLen {
		t.Fatalf("blobs too short: len(b1)=%d len(b2)=%d", len(b1), len(b2))
	}
	if bytes.Equal(b1[:nonceLen], b2[:nonceLen]) {
		t.Fatalf("nonce reuse: identical leading %d bytes across Saves", nonceLen)
	}
	if bytes.Equal(b1, b2) {
		t.Fatal("identical blob across Saves of the same state (no fresh nonce)")
	}
}

// TestSQLiteStoreNoPlaintextInDB: a recognizable secret in the state does NOT
// appear anywhere in the raw DB file bytes (encrypted at rest, PSEC-01).
func TestSQLiteStoreNoPlaintextInDB(t *testing.T) {
	path, key := tmpDB(t), randKey(t)
	const (
		lsCanary     = "PLAINTEXT_CANARY_LS_7c9f2a1b"
		cookieCanary = "PLAINTEXT_CANARY_COOKIE_4b8e33"
	)
	state := &browserstate.BrowserState{
		Cookies: []*proto.NetworkCookieParam{
			{Name: "session", Value: cookieCanary, Domain: "example.com", Path: "/", Secure: true, HTTPOnly: true},
		},
		LocalStorage: map[string]map[string]string{
			"https://example.com": {"auth": lsCanary},
		},
	}

	s, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	if err := s.Save("rt_pt", state); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	data := readAllDBFiles(t, path)
	if len(data) == 0 {
		t.Fatal("read zero DB bytes — nothing was persisted")
	}
	if bytes.Contains(data, []byte(lsCanary)) {
		t.Fatal("localStorage plaintext leaked into the DB file")
	}
	if bytes.Contains(data, []byte(cookieCanary)) {
		t.Fatal("cookie value plaintext leaked into the DB file")
	}
}

// TestSQLiteStoreNon32ByteKey: any key length other than 32 is a config error.
func TestSQLiteStoreNon32ByteKey(t *testing.T) {
	for _, n := range []int{0, 1, 16, 24, 31, 33, 64} {
		if _, err := NewSQLiteStore(tmpDB(t), make([]byte, n), 0, 0); err == nil {
			t.Errorf("NewSQLiteStore accepted a %d-byte key, want error", n)
		}
	}
	if _, err := NewSQLiteStore(tmpDB(t), nil, 0, 0); err == nil {
		t.Error("NewSQLiteStore accepted a nil key, want error")
	}
}

// TestSQLiteStoreRetentionTTL: with a 1s TTL, a row older than the TTL window is
// purged by a later Save; the fresh row survives (STORE-03). Uses a >2s gap so
// the purge is deterministic despite the store's second-granularity updated_at.
func TestSQLiteStoreRetentionTTL(t *testing.T) {
	s, err := NewSQLiteStore(tmpDB(t), randKey(t), 1*time.Second, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer s.Close()

	if err := s.Save("rt_old", sampleState()); err != nil {
		t.Fatalf("Save old: %v", err)
	}
	time.Sleep(2100 * time.Millisecond) // cross >=2 whole-second boundaries
	if err := s.Save("rt_new", sampleState()); err != nil {
		t.Fatalf("Save new: %v", err)
	}

	old, err := s.Load("rt_old")
	if err != nil {
		t.Fatalf("Load old: %v", err)
	}
	if old != nil {
		t.Fatalf("TTL-expired row must be purged, got %+v", old)
	}
	fresh, err := s.Load("rt_new")
	if err != nil {
		t.Fatalf("Load new: %v", err)
	}
	if fresh == nil {
		t.Fatal("fresh row must survive the TTL purge")
	}
}

// TestSQLiteStoreRetentionCap: with maxStates=3, saving 5 tokens keeps exactly
// the newest 3 (STORE-03). Sleeps of >1s give each row a distinct
// (second-granularity) updated_at, making the eviction order deterministic.
func TestSQLiteStoreRetentionCap(t *testing.T) {
	s, err := NewSQLiteStore(tmpDB(t), randKey(t), 0, 3)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer s.Close()

	tokens := []string{"rt_1", "rt_2", "rt_3", "rt_4", "rt_5"}
	for i, tok := range tokens {
		if err := s.Save(tok, sampleState()); err != nil {
			t.Fatalf("Save %s: %v", tok, err)
		}
		if i < len(tokens)-1 {
			time.Sleep(1100 * time.Millisecond) // guarantee a distinct updated_at second
		}
	}

	for _, tok := range []string{"rt_1", "rt_2"} { // two oldest -> evicted
		got, err := s.Load(tok)
		if err != nil {
			t.Fatalf("Load %s: %v", tok, err)
		}
		if got != nil {
			t.Errorf("%s should be evicted by the cap, still present", tok)
		}
	}
	for _, tok := range []string{"rt_3", "rt_4", "rt_5"} { // three newest -> kept
		got, err := s.Load(tok)
		if err != nil {
			t.Fatalf("Load %s: %v", tok, err)
		}
		if got == nil {
			t.Errorf("%s should survive the cap, was evicted", tok)
		}
	}
}
