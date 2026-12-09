// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const syncDSFileMagic = "SYNCDS_E2EE_V1"

// deriveSyncDSKey derives a 32-byte key from a passphrase and salt using Argon2id.
func deriveSyncDSKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 1, 16*1024, 2, chacha20poly1305.KeySize)
}

// sealSyncDSPayload encrypts plaintext with XChaCha20-Poly1305 and prepends the 24-byte random nonce.
func sealSyncDSPayload(key, plaintext []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plaintext, nil), nil
}

// openSyncDSPayload decrypts a nonce-prefixed XChaCha20-Poly1305 payload.
func openSyncDSPayload(key, sealed []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(sealed) < ns+aead.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	return aead.Open(nil, sealed[:ns], sealed[ns:], nil)
}

// sealSTINV2 performs an ephemeral X25519 key exchange with the client's public key,
// derives an encryption key via HKDF-SHA256, and seals the JSON invite bundle with XChaCha20-Poly1305.
func sealSTINV2(clientPubKeyB64 string, plaintext []byte) (string, error) {
	rawPub, err := decodeFlexBase64(clientPubKeyB64)
	if err != nil {
		return "", errors.New("invalid clientPubKey encoding")
	}
	curve := ecdh.X25519()
	peerPub, err := curve.NewPublicKey(rawPub)
	if err != nil {
		return "", errors.New("invalid X25519 public key")
	}
	ephemPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	shared, err := ephemPriv.ECDH(peerPub)
	if err != nil {
		return "", err
	}
	kdf := hkdf.New(sha256.New, shared, []byte("syncds-stinv2-salt"), []byte("syncds-stinv2-key"))
	symKey := make([]byte, chacha20poly1305.KeySize)
	if _, err := io.ReadFull(kdf, symKey); err != nil {
		return "", err
	}
	sealed, err := sealSyncDSPayload(symKey, plaintext)
	if err != nil {
		return "", err
	}
	srvPub := ephemPriv.PublicKey().Bytes()
	out := make([]byte, 0, len(srvPub)+len(sealed))
	out = append(out, srvPub...)
	out = append(out, sealed...)
	return "STINV2:" + base64.RawURLEncoding.EncodeToString(out), nil
}

func decodeFlexBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

type folderEncryptionDeviceStatus struct {
	DeviceID              string `json:"deviceID"`
	DeviceName            string `json:"deviceName"`
	Untrusted             bool   `json:"untrusted"`
	HasEncryptionPassword bool   `json:"hasEncryptionPassword"`
	PasswordTokenHex      string `json:"passwordToken,omitempty"`
}

type folderEncryptionStatus struct {
	FolderID       string                         `json:"folderID"`
	Label          string                         `json:"label"`
	Type           string                         `json:"type"`
	SensitiveVault bool                           `json:"sensitiveVault"`
	IsEncrypted    bool                           `json:"isEncrypted"`
	Devices        []folderEncryptionDeviceStatus `json:"devices"`
}

func (s *service) getSyncDSFoldersEncryption(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	rawCfg := s.cfg.RawCopy()
	devMap := make(map[protocol.DeviceID]config.DeviceConfiguration, len(rawCfg.Devices))
	for _, d := range rawCfg.Devices {
		devMap[d.DeviceID] = d
	}

	kg := protocol.NewKeyGenerator()
	out := make([]folderEncryptionStatus, 0, len(rawCfg.Folders))
	for _, f := range rawCfg.Folders {
		label := f.Label
		if label == "" {
			label = f.ID
		}
		st := folderEncryptionStatus{
			FolderID:       f.ID,
			Label:          label,
			Type:           f.Type.String(),
			SensitiveVault: f.SensitiveVault,
			IsEncrypted:    f.Type == config.FolderTypeReceiveEncrypted || f.SensitiveVault,
		}
		for _, fd := range f.Devices {
			if fd.DeviceID == s.id {
				continue
			}
			dCfg := devMap[fd.DeviceID]
			hasPass := strings.TrimSpace(fd.EncryptionPassword) != ""
			if hasPass || dCfg.Untrusted {
				st.IsEncrypted = true
			}
			tokHex := ""
			if hasPass {
				tok := protocol.PasswordToken(kg, f.ID, fd.EncryptionPassword)
				tokHex = strings.ToUpper(hex.EncodeToString(tok))
			}
			st.Devices = append(st.Devices, folderEncryptionDeviceStatus{
				DeviceID:              fd.DeviceID.String(),
				DeviceName:            dCfg.Name,
				Untrusted:             dCfg.Untrusted,
				HasEncryptionPassword: hasPass,
				PasswordTokenHex:      tokHex,
			})
		}
		out = append(out, st)
	}
	sendJSON(w, map[string]any{"folders": out})
}

func (s *service) postSyncDSFoldersEncryption(w http.ResponseWriter, r *http.Request) {
	if isViewerContext(r.Context()) {
		writeJSONError(w, http.StatusForbidden, errors.New("admin privileges required"))
		return
	}
	defer r.Body.Close()

	var req struct {
		FolderID       string `json:"folderID"`
		DeviceID       string `json:"deviceID,omitempty"`
		Password       string `json:"password,omitempty"`
		Untrusted      *bool  `json:"untrusted,omitempty"`
		SensitiveVault *bool  `json:"sensitiveVault,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	req.FolderID = strings.TrimSpace(req.FolderID)
	if req.FolderID == "" {
		writeJSONError(w, http.StatusBadRequest, errors.New("folderID is required"))
		return
	}
	if !s.requireVaultUnlock(w, r, req.FolderID) {
		return
	}
	if req.Password != "" && len(req.Password) < 12 {
		writeJSONError(w, http.StatusBadRequest, errors.New("encryption password must be at least 12 characters"))
		return
	}

	var targetDev protocol.DeviceID
	if strings.TrimSpace(req.DeviceID) != "" {
		var err error
		targetDev, err = protocol.DeviceIDFromString(strings.TrimSpace(req.DeviceID))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, errors.New("invalid deviceID"))
			return
		}
	}

	var updatedToken string
	_, err := s.cfg.Modify(func(cfg *config.Configuration) {
		for i := range cfg.Folders {
			if cfg.Folders[i].ID != req.FolderID {
				continue
			}
			if req.SensitiveVault != nil {
				cfg.Folders[i].SensitiveVault = *req.SensitiveVault
			}
			if targetDev != protocol.EmptyDeviceID {
				for j := range cfg.Folders[i].Devices {
					if cfg.Folders[i].Devices[j].DeviceID == targetDev && req.Password != "" {
						cfg.Folders[i].Devices[j].EncryptionPassword = req.Password
						tok := protocol.PasswordToken(protocol.NewKeyGenerator(), req.FolderID, req.Password)
						updatedToken = strings.ToUpper(hex.EncodeToString(tok))
					}
				}
			}
			break
		}
		if targetDev != protocol.EmptyDeviceID && req.Untrusted != nil {
			for i := range cfg.Devices {
				if cfg.Devices[i].DeviceID == targetDev {
					cfg.Devices[i].Untrusted = *req.Untrusted
					if *req.Untrusted {
						cfg.Devices[i].Introducer = false
						cfg.Devices[i].AutoAcceptFolders = false
					}
					break
				}
			}
		}
	})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	s.recordAudit("admin", roleAdmin, "folder_encryption", req.FolderID, r.Method, "ok", "updated E2EE folder settings")
	sendJSON(w, map[string]any{
		"ok":            true,
		"folderID":      req.FolderID,
		"passwordToken": updatedToken,
	})
}
