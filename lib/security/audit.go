// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package security

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// AuditFileName stores the tamper-evident append-only audit trail JSONL file.
	AuditFileName = "audit-syncds.jsonl"
	// GenesisHash is the PrevHash used for the first entry in a fresh audit chain.
	GenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"
)

var (
	secretKVPattern       = regexp.MustCompile(`(?i)\b(pin|viewerpin|currentpin|newpin|passphrase|password|token|secret|apikey|bottoken|hmacsecret)["']?\s*([=:])\s*["']?([^\s&,}"']+)["']?`)
	telegramTokenPattern  = regexp.MustCompile(`/bot[^/\s"']+`)
)

// AuditEntry represents a single tamper-evident record in audit-syncds.jsonl.
type AuditEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Actor     string    `json:"actor"`
	Role      string    `json:"role"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	Method    string    `json:"method,omitempty"`
	Outcome   string    `json:"outcome"`
	Detail    string    `json:"detail,omitempty"`
	PrevHash  string    `json:"prevHash"`
	EntryHash string    `json:"entryHash"`
}

// VerifyResult reports the cryptographic integrity status of an audit trail file.
type VerifyResult struct {
	Valid         bool   `json:"valid"`
	VerifiedCount int    `json:"verifiedCount"`
	BrokenAtLine  int    `json:"brokenAtLine,omitempty"`
	BrokenReason  string `json:"brokenReason,omitempty"`
}

// AuditListResponse is returned by the audit trail REST query endpoint.
type AuditListResponse struct {
	Entries       []AuditEntry `json:"entries"`
	ChainValid    bool         `json:"chainValid"`
	VerifiedCount int          `json:"verifiedCount"`
	BrokenAtLine  int          `json:"brokenAtLine,omitempty"`
	BrokenReason  string       `json:"brokenReason,omitempty"`
}

// AuditLog manages an append-only, SHA-256 hash-chained audit trail on disk.
type AuditLog struct {
	mu       sync.Mutex
	path     string
	lastHash string
}

// NewAuditLog initializes an AuditLog in dataDir, resuming from the existing tail hash if present.
func NewAuditLog(dataDir string) (*AuditLog, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("audit log directory is required")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create audit directory: %w", err)
	}
	path := filepath.Join(dataDir, AuditFileName)
	lastHash, err := readLastEntryHash(path)
	if err != nil {
		return nil, err
	}
	return &AuditLog{
		path:     path,
		lastHash: lastHash,
	}, nil
}

// MaskSecrets replaces sensitive values (tokens, passwords, PINs) in audit text with ***.
func MaskSecrets(raw string) string {
	if raw == "" {
		return ""
	}
	masked := secretKVPattern.ReplaceAllString(raw, "$1$2***")
	return telegramTokenPattern.ReplaceAllString(masked, "/bot***")
}

func computeEntryHash(e AuditEntry) string {
	payload := strings.Join([]string{
		e.PrevHash,
		e.Timestamp.UTC().Format(time.RFC3339Nano),
		e.Actor,
		e.Role,
		e.Action,
		e.Target,
		e.Method,
		e.Outcome,
		e.Detail,
	}, "|")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// Record appends entry to the audit chain after masking secrets and linking PrevHash -> EntryHash.
func (l *AuditLog) Record(entry AuditEntry) (AuditEntry, error) {
	if l == nil {
		return entry, nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	} else {
		entry.Timestamp = entry.Timestamp.UTC()
	}
	if entry.Actor == "" {
		entry.Actor = "local-gui"
	}
	if entry.Role == "" {
		entry.Role = "admin"
	}
	if entry.Outcome == "" {
		entry.Outcome = "ok"
	}
	entry.Detail = MaskSecrets(entry.Detail)
	entry.Target = MaskSecrets(entry.Target)
	entry.PrevHash = l.lastHash
	if entry.PrevHash == "" {
		entry.PrevHash = GenesisHash
	}
	entry.EntryHash = computeEntryHash(entry)

	line, err := json.Marshal(entry)
	if err != nil {
		return AuditEntry{}, fmt.Errorf("marshal audit entry: %w", err)
	}

	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return AuditEntry{}, fmt.Errorf("open audit log: %w", err)
	}
	_, writeErr := f.Write(append(line, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return AuditEntry{}, fmt.Errorf("append audit entry: %w", writeErr)
	}
	if closeErr != nil {
		return AuditEntry{}, fmt.Errorf("close audit log: %w", closeErr)
	}

	l.lastHash = entry.EntryHash
	return entry, nil
}

// AuditQueryOptions filters audit records by action, role, substring query, and date bounds.
type AuditQueryOptions struct {
	Limit  int
	Action string
	Role   string
	Query  string
	From   time.Time
	To     time.Time
}

// List returns recent audit entries (newest first) together with full hash-chain verification results.
func (l *AuditLog) List(limit int, actionFilter string) (AuditListResponse, error) {
	return l.ListFiltered(AuditQueryOptions{
		Limit:  limit,
		Action: actionFilter,
	})
}

// ListFiltered returns filtered audit entries (newest first, capped at 1000) with hash-chain verification.
func (l *AuditLog) ListFiltered(opts AuditQueryOptions) (AuditListResponse, error) {
	if l == nil {
		return AuditListResponse{ChainValid: true}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	entries, ver, err := readAndVerifyFile(l.path)
	if err != nil {
		return AuditListResponse{}, err
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 100
	} else if limit > 1000 {
		limit = 1000
	}
	actionF := strings.ToLower(strings.TrimSpace(opts.Action))
	roleF := strings.ToLower(strings.TrimSpace(opts.Role))
	queryF := strings.ToLower(strings.TrimSpace(opts.Query))

	filtered := make([]AuditEntry, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if actionF != "" && !strings.Contains(strings.ToLower(e.Action), actionF) && !strings.Contains(strings.ToLower(e.Outcome), actionF) {
			continue
		}
		if roleF != "" && strings.ToLower(strings.TrimSpace(e.Role)) != roleF {
			continue
		}
		if !opts.From.IsZero() && e.Timestamp.Before(opts.From) {
			continue
		}
		if !opts.To.IsZero() && e.Timestamp.After(opts.To) {
			continue
		}
		if queryF != "" {
			hay := strings.ToLower(e.Action + " " + e.Target + " " + e.Detail + " " + e.Actor + " " + e.Outcome + " " + e.Role)
			if !strings.Contains(hay, queryF) {
				continue
			}
		}
		filtered = append(filtered, e)
		if len(filtered) >= limit {
			break
		}
	}

	return AuditListResponse{
		Entries:       filtered,
		ChainValid:    ver.Valid,
		VerifiedCount: ver.VerifiedCount,
		BrokenAtLine:  ver.BrokenAtLine,
		BrokenReason:  ver.BrokenReason,
	}, nil
}

// ExportCSV renders filtered audit entries as formula-injection-safe CSV.
func (l *AuditLog) ExportCSV(opts AuditQueryOptions) ([]byte, error) {
	if opts.Limit <= 0 {
		opts.Limit = 1000
	}
	res, err := l.ListFiltered(opts)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"timestamp", "actor", "role", "action", "method", "target", "outcome", "detail", "entryHash"})
	for _, e := range res.Entries {
		_ = w.Write([]string{
			sanitizeCSVCell(e.Timestamp.UTC().Format(time.RFC3339)),
			sanitizeCSVCell(e.Actor),
			sanitizeCSVCell(e.Role),
			sanitizeCSVCell(e.Action),
			sanitizeCSVCell(e.Method),
			sanitizeCSVCell(e.Target),
			sanitizeCSVCell(e.Outcome),
			sanitizeCSVCell(e.Detail),
			sanitizeCSVCell(e.EntryHash),
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sanitizeCSVCell(v string) string {
	trimmed := strings.TrimLeft(v, " ")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + v
		}
	}
	return v
}

// ExportJSONL reads the raw audit-syncds.jsonl file for download.
func (l *AuditLog) ExportJSONL() ([]byte, error) {
	if l == nil {
		return nil, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	bs, err := os.ReadFile(l.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []byte{}, nil
		}
		return nil, err
	}
	return bs, nil
}

// VerifyChain validates every SHA-256 link in an audit JSONL file on disk.
func VerifyChain(path string) (VerifyResult, error) {
	_, res, err := readAndVerifyFile(path)
	return res, err
}

func readLastEntryHash(path string) (string, error) {
	entries, _, err := readAndVerifyFile(path)
	if err != nil {
		return GenesisHash, err
	}
	if len(entries) == 0 {
		return GenesisHash, nil
	}
	return entries[len(entries)-1].EntryHash, nil
}

func readAndVerifyFile(path string) ([]AuditEntry, VerifyResult, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, VerifyResult{Valid: true, VerifiedCount: 0}, nil
		}
		return nil, VerifyResult{}, fmt.Errorf("open audit file: %w", err)
	}
	defer f.Close()

	var entries []AuditEntry
	expectedPrev := GenesisHash
	res := VerifyResult{Valid: true}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64<<10), 2<<20)
	lineNum := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		lineNum++
		var e AuditEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			res.Valid = false
			if res.BrokenAtLine == 0 {
				res.BrokenAtLine = lineNum
				res.BrokenReason = fmt.Sprintf("invalid JSON: %v", err)
			}
			continue
		}
		entries = append(entries, e)

		if res.Valid {
			if e.PrevHash != expectedPrev {
				res.Valid = false
				res.BrokenAtLine = lineNum
				res.BrokenReason = "previous hash mismatch (chain broken)"
			} else if expectedHash := computeEntryHash(e); e.EntryHash != expectedHash {
				res.Valid = false
				res.BrokenAtLine = lineNum
				res.BrokenReason = "entry SHA-256 digest mismatch (tampered record)"
			} else {
				res.VerifiedCount++
			}
		}
		expectedPrev = e.EntryHash
	}
	if err := scanner.Err(); err != nil {
		return entries, res, fmt.Errorf("scan audit file: %w", err)
	}
	return entries, res, nil
}
