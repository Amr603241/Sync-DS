// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	// InvitePrefix identifies Sync DS one-click pairing invite tokens.
	InvitePrefix   = "STINV1-"
	maxInviteBytes = 8 << 10
)

var ErrInvalidInviteToken = errors.New("invalid Sync DS invite token")

// InviteToken carries the public identity and reachable endpoints needed for 1-click pairing.
type InviteToken struct {
	Version   int      `json:"v"`
	DeviceID  string   `json:"id"`
	Name      string   `json:"n,omitempty"`
	Addresses []string `json:"a,omitempty"`
	CreatedAt int64    `json:"t,omitempty"`
	Code      string   `json:"c,omitempty"`
}

// EncodeInviteToken packs public device identity and endpoints into a copy-friendly STINV1-... token.
func EncodeInviteToken(deviceID protocol.DeviceID, name string, addresses []string) (string, InviteToken, error) {
	if deviceID == protocol.EmptyDeviceID {
		return "", InviteToken{}, fmt.Errorf("%w: empty device ID", ErrInvalidInviteToken)
	}

	cleanedAddrs := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	for _, a := range addresses {
		a = strings.TrimSpace(a)
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		cleanedAddrs = append(cleanedAddrs, a)
		if len(cleanedAddrs) >= 8 {
			break
		}
	}

	now := time.Now().UTC().Unix()
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", deviceID.String(), now)))
	welcomeCode := strings.ToUpper(fmt.Sprintf("%x", sum[:2]))

	tok := InviteToken{
		Version:   1,
		DeviceID:  deviceID.String(),
		Name:      strings.TrimSpace(name),
		Addresses: cleanedAddrs,
		CreatedAt: now,
		Code:      welcomeCode,
	}

	raw, err := json.Marshal(tok)
	if err != nil {
		return "", InviteToken{}, err
	}
	encoded := InvitePrefix + base64.RawURLEncoding.EncodeToString(raw)
	return encoded, tok, nil
}

// ParseInviteToken decodes and validates an STINV1-... invite token without mutating any state.
func ParseInviteToken(raw string) (InviteToken, error) {
	clean := strings.TrimSpace(raw)
	clean = strings.ReplaceAll(clean, "\r", "")
	clean = strings.ReplaceAll(clean, "\n", "")
	clean = strings.ReplaceAll(clean, " ", "")

	if len(clean) > maxInviteBytes {
		return InviteToken{}, fmt.Errorf("%w: token exceeds max length", ErrInvalidInviteToken)
	}
	if !strings.HasPrefix(clean, InvitePrefix) {
		return InviteToken{}, fmt.Errorf("%w: missing %s prefix", ErrInvalidInviteToken, InvitePrefix)
	}

	payloadStr := strings.TrimPrefix(clean, InvitePrefix)
	decoded, err := base64.RawURLEncoding.DecodeString(payloadStr)
	if err != nil {
		decoded, err = base64.URLEncoding.DecodeString(payloadStr)
		if err != nil {
			return InviteToken{}, fmt.Errorf("%w: malformed base64 payload", ErrInvalidInviteToken)
		}
	}

	var tok InviteToken
	if err := json.Unmarshal(decoded, &tok); err != nil {
		return InviteToken{}, fmt.Errorf("%w: malformed JSON payload", ErrInvalidInviteToken)
	}
	if tok.Version != 1 {
		return InviteToken{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidInviteToken, tok.Version)
	}
	devID, err := protocol.DeviceIDFromString(tok.DeviceID)
	if err != nil {
		return InviteToken{}, fmt.Errorf("%w: invalid device ID: %v", ErrInvalidInviteToken, err)
	}
	tok.DeviceID = devID.String()
	return tok, nil
}
