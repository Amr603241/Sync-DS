// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	// PairPINTTL is the lifetime of a 6-digit quick pairing PIN (5 minutes).
	PairPINTTL = 5 * time.Minute
	// MaxPairAttempts locks and revokes a PIN after 5 wrong proofs to neutralize brute force.
	MaxPairAttempts = 5
)

var (
	ErrNoActivePairPIN  = errors.New("no active 6-digit pairing PIN")
	ErrPairPINExpired   = errors.New("pairing PIN has expired")
	ErrPairPINRevoked   = errors.New("pairing PIN locked after too many failed attempts")
	ErrPairNonceMismatch = errors.New("pairing nonce mismatch")
	ErrPairInvalidProof = errors.New("invalid 6-digit pairing PIN")
)

// PairingStatus describes the active local 6-digit PIN session (admin-only view).
type PairingStatus struct {
	Active            bool      `json:"active"`
	PIN               string    `json:"pin,omitempty"`
	Nonce             string    `json:"nonce,omitempty"`
	DeviceID          string    `json:"deviceID,omitempty"`
	DeviceName        string    `json:"deviceName,omitempty"`
	BundleIDs         []string  `json:"bundleIds,omitempty"`
	CreatedAt         time.Time `json:"createdAt,omitempty"`
	ExpiresAt         time.Time `json:"expiresAt,omitempty"`
	TTLSeconds        int       `json:"ttlSeconds"`
	FailedAttempts    int       `json:"failedAttempts"`
	RemainingAttempts int       `json:"remainingAttempts"`
}

// PairBeaconPayload contains only the salted PIN hash and metadata broadcast on LAN.
// The raw 6-digit PIN is never serialized into beacons.
type PairBeaconPayload struct {
	Version     int      `json:"v"`
	DeviceID    string   `json:"id"`
	DeviceName  string   `json:"n,omitempty"`
	PINHash     string   `json:"h"`
	Nonce       string   `json:"no"`
	BundleIDs   []string `json:"b,omitempty"`
	ExpiresUnix int64    `json:"exp"`
}

// VerifyOutcome returns validated metadata once a peer proves knowledge of the 6-digit PIN.
type VerifyOutcome struct {
	DeviceID   string
	DeviceName string
	BundleIDs  []string
}

type pairingSession struct {
	pin            string
	nonce          string
	pinHash        string
	deviceID       string
	deviceName     string
	bundleIDs      []string
	createdAt      time.Time
	expiresAt      time.Time
	failedAttempts int
	revoked        bool
}

// PairingManager coordinates ephemeral single-use 6-digit quick pairing sessions.
type PairingManager struct {
	mu      sync.Mutex
	session *pairingSession
}

// NewPairingManager constructs a clean PairingManager.
func NewPairingManager() *PairingManager {
	return &PairingManager{}
}

// GeneratePIN mints a cryptographically random 6-digit PIN valid for PairPINTTL.
func (m *PairingManager) GeneratePIN(deviceID protocol.DeviceID, deviceName string, bundleIDs []string, now time.Time) (PairingStatus, error) {
	if deviceID == protocol.EmptyDeviceID {
		return PairingStatus{}, errors.New("local device ID is empty")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	pinNum, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return PairingStatus{}, fmt.Errorf("generate random PIN: %w", err)
	}
	pin := fmt.Sprintf("%06d", pinNum.Int64())

	var nonceBytes [16]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		return PairingStatus{}, fmt.Errorf("generate nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	pinHash := ComputePairPINHash(pin, nonce)

	cleanedBundles := cleanNonEmptyUnique(bundleIDs)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.session = &pairingSession{
		pin:        pin,
		nonce:      nonce,
		pinHash:    pinHash,
		deviceID:   deviceID.String(),
		deviceName: strings.TrimSpace(deviceName),
		bundleIDs:  cleanedBundles,
		createdAt:  now,
		expiresAt:  now.Add(PairPINTTL),
	}

	return m.statusLocked(now), nil
}

// ActiveBeacon returns the public salted LAN beacon payload if a valid PIN is active.
func (m *PairingManager) ActiveBeacon(now time.Time) (PairBeaconPayload, bool) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.session == nil || m.session.revoked || m.session.failedAttempts >= MaxPairAttempts || !now.Before(m.session.expiresAt) {
		return PairBeaconPayload{}, false
	}

	return PairBeaconPayload{
		Version:     1,
		DeviceID:    m.session.deviceID,
		DeviceName:  m.session.deviceName,
		PINHash:     m.session.pinHash,
		Nonce:       m.session.nonce,
		BundleIDs:   slices.Clone(m.session.bundleIDs),
		ExpiresUnix: m.session.expiresAt.Unix(),
	}, true
}

// VerifyProof validates a peer's HMAC challenge response against the active 6-digit PIN.
// On success, the single-use PIN session is immediately consumed.
func (m *PairingManager) VerifyProof(nonce, proofHex, peerDeviceID string, now time.Time) (VerifyOutcome, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.session == nil {
		return VerifyOutcome{}, ErrNoActivePairPIN
	}
	if m.session.revoked || m.session.failedAttempts >= MaxPairAttempts {
		m.session.revoked = true
		return VerifyOutcome{}, ErrPairPINRevoked
	}
	if !now.Before(m.session.expiresAt) {
		m.session = nil
		return VerifyOutcome{}, ErrPairPINExpired
	}
	if strings.TrimSpace(nonce) == "" || !hmac.Equal([]byte(nonce), []byte(m.session.nonce)) {
		m.session.failedAttempts++
		if m.session.failedAttempts >= MaxPairAttempts {
			m.session.revoked = true
		}
		return VerifyOutcome{}, ErrPairNonceMismatch
	}

	expectedHex := ComputePairChallengeProof(m.session.pin, m.session.nonce, m.session.deviceID, peerDeviceID)
	providedBytes, err1 := hex.DecodeString(strings.TrimSpace(proofHex))
	expectedBytes, err2 := hex.DecodeString(expectedHex)
	if err1 != nil || err2 != nil || !hmac.Equal(providedBytes, expectedBytes) {
		m.session.failedAttempts++
		if m.session.failedAttempts >= MaxPairAttempts {
			m.session.revoked = true
			return VerifyOutcome{}, ErrPairPINRevoked
		}
		return VerifyOutcome{}, ErrPairInvalidProof
	}

	out := VerifyOutcome{
		DeviceID:   m.session.deviceID,
		DeviceName: m.session.deviceName,
		BundleIDs:  slices.Clone(m.session.bundleIDs),
	}
	// Single-use: consume session immediately after successful pairing.
	m.session = nil
	return out, nil
}

// Revoke clears any active pairing session.
func (m *PairingManager) Revoke() {
	m.mu.Lock()
	m.session = nil
	m.mu.Unlock()
}

// Status returns the current admin-facing pairing session state.
func (m *PairingManager) Status(now time.Time) PairingStatus {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked(now)
}

func (m *PairingManager) statusLocked(now time.Time) PairingStatus {
	if m.session == nil || m.session.revoked || m.session.failedAttempts >= MaxPairAttempts || !now.Before(m.session.expiresAt) {
		return PairingStatus{Active: false}
	}
	ttl := int(m.session.expiresAt.Sub(now).Seconds())
	if ttl < 0 {
		ttl = 0
	}
	remaining := MaxPairAttempts - m.session.failedAttempts
	if remaining < 0 {
		remaining = 0
	}
	return PairingStatus{
		Active:            true,
		PIN:               m.session.pin,
		Nonce:             m.session.nonce,
		DeviceID:          m.session.deviceID,
		DeviceName:        m.session.deviceName,
		BundleIDs:         slices.Clone(m.session.bundleIDs),
		CreatedAt:         m.session.createdAt,
		ExpiresAt:         m.session.expiresAt,
		TTLSeconds:        ttl,
		FailedAttempts:    m.session.failedAttempts,
		RemainingAttempts: remaining,
	}
}

// ComputePairPINHash returns hex(SHA256("syncds-pair:" + pin + ":" + nonce)).
func ComputePairPINHash(pin, nonce string) string {
	sum := sha256.Sum256([]byte("syncds-pair:" + strings.TrimSpace(pin) + ":" + strings.TrimSpace(nonce)))
	return hex.EncodeToString(sum[:])
}

// MatchesPairPINHash checks a candidate 6-digit PIN against an advertised beacon hash/nonce in constant time.
func MatchesPairPINHash(pin, nonce, expectedHash string) bool {
	if len(strings.TrimSpace(pin)) != 6 || strings.TrimSpace(nonce) == "" || strings.TrimSpace(expectedHash) == "" {
		return false
	}
	got, err1 := hex.DecodeString(ComputePairPINHash(pin, nonce))
	want, err2 := hex.DecodeString(strings.TrimSpace(expectedHash))
	return err1 == nil && err2 == nil && hmac.Equal(got, want)
}

// ComputePairChallengeProof computes the HMAC-SHA256 challenge proof binding PIN, nonce, host ID, and joiner ID.
func ComputePairChallengeProof(pin, nonce, hostDeviceID, peerDeviceID string) string {
	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(pin)))
	mac.Write([]byte(strings.TrimSpace(nonce) + "|" + strings.TrimSpace(hostDeviceID) + "|" + strings.TrimSpace(peerDeviceID)))
	return hex.EncodeToString(mac.Sum(nil))
}

func cleanNonEmptyUnique(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" || seen[it] {
			continue
		}
		seen[it] = true
		out = append(out, it)
	}
	return out
}
