// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/pbkdf2"
)

const (
	encryptedMagic       = "STBK1"
	encryptedFormatVer   = byte(1)
	pbkdf2Iterations     = 600_000
	saltSize             = 16
	gcmNonceSize         = 12
	aes256KeySize        = 32
	encryptedHeaderBytes = len(encryptedMagic) + 1 + saltSize + gcmNonceSize
)

var (
	ErrPassphraseRequired        = errors.New("backup is encrypted: passphrase is required")
	ErrEmptyPassphrase           = errors.New("passphrase must not be empty for encrypted export")
	ErrNotEncrypted              = errors.New("backup payload is not encrypted")
	ErrInvalidPassphraseOrCorrupt = errors.New("invalid passphrase or corrupted encrypted backup")
)

// IsEncrypted reports whether data begins with Syncthing's encrypted backup magic header.
func IsEncrypted(data []byte) bool {
	return len(data) >= len(encryptedMagic) && bytes.Equal(data[:len(encryptedMagic)], []byte(encryptedMagic))
}

// EncryptBundle encrypts a zip archive payload using PBKDF2-SHA256 key derivation and AES-256-GCM.
// Wire layout: [5B "STBK1"][1B version=1][16B salt][12B nonce][AES-GCM ciphertext+tag],
// with the 34-byte header authenticated as AAD.
func EncryptBundle(plaintext []byte, passphrase string) ([]byte, error) {
	if passphrase == "" {
		return nil, ErrEmptyPassphrase
	}

	header := make([]byte, encryptedHeaderBytes)
	copy(header[:len(encryptedMagic)], encryptedMagic)
	header[len(encryptedMagic)] = encryptedFormatVer

	salt := header[len(encryptedMagic)+1 : len(encryptedMagic)+1+saltSize]
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}

	nonce := header[len(encryptedMagic)+1+saltSize : encryptedHeaderBytes]
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}

	key := pbkdf2.Key([]byte(passphrase), salt, pbkdf2Iterations, aes256KeySize, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}

	out := make([]byte, len(header), len(header)+len(plaintext)+gcm.Overhead())
	copy(out, header)
	out = gcm.Seal(out, nonce, plaintext, header)
	return out, nil
}

// DecryptBundle authenticates and decrypts an encrypted backup bundle produced by EncryptBundle.
func DecryptBundle(data []byte, passphrase string) ([]byte, error) {
	if !IsEncrypted(data) {
		return nil, ErrNotEncrypted
	}
	if passphrase == "" {
		return nil, ErrPassphraseRequired
	}
	if len(data) < encryptedHeaderBytes+16 {
		return nil, ErrInvalidPassphraseOrCorrupt
	}
	if data[len(encryptedMagic)] != encryptedFormatVer {
		return nil, fmt.Errorf("%w: unsupported format version %d", ErrInvalidPassphraseOrCorrupt, data[len(encryptedMagic)])
	}

	header := data[:encryptedHeaderBytes]
	salt := header[len(encryptedMagic)+1 : len(encryptedMagic)+1+saltSize]
	nonce := header[len(encryptedMagic)+1+saltSize : encryptedHeaderBytes]
	ciphertext := data[encryptedHeaderBytes:]

	key := pbkdf2.Key([]byte(passphrase), salt, pbkdf2Iterations, aes256KeySize, sha256.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}

	plaintext, err := gcm.Open(nil, nonce, ciphertext, header)
	if err != nil {
		return nil, ErrInvalidPassphraseOrCorrupt
	}
	return plaintext, nil
}
