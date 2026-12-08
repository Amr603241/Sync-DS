// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package fs

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type VirtualStub struct {
	RelPath      string    `json:"relPath"`
	OriginalSize int64     `json:"originalSize"`
	ModTime      time.Time `json:"modTime"`
	DehydratedAt time.Time `json:"dehydratedAt"`
}

func stubMetadataPath(root, relPath string) string {
	safe := strings.ReplaceAll(filepath.ToSlash(relPath), "/", "__")
	return filepath.Join(root, ".stfolder", "virtual-stubs", safe+".json")
}

func resolveVirtualTarget(root, relPath string) (string, error) {
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", errors.New("invalid relative path")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absRoot, cleaned)
	rel, err := filepath.Rel(absRoot, target)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("path traversal blocked")
	}
	return target, nil
}

// DehydrateVirtualFile frees local disk blocks by truncating the local file
// while recording a virtual placeholder stub under .stfolder/virtual-stubs.
func DehydrateVirtualFile(root, relPath string) (VirtualStub, error) {
	target, err := resolveVirtualTarget(root, relPath)
	if err != nil {
		return VirtualStub{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return VirtualStub{}, err
	}
	if info.IsDir() {
		return VirtualStub{}, errors.New("cannot dehydrate a directory")
	}

	stub := VirtualStub{
		RelPath:      filepath.ToSlash(relPath),
		OriginalSize: info.Size(),
		ModTime:      info.ModTime().UTC(),
		DehydratedAt: time.Now().UTC(),
	}
	metaPath := stubMetadataPath(root, relPath)
	if err := os.MkdirAll(filepath.Dir(metaPath), 0o755); err != nil {
		return VirtualStub{}, err
	}
	raw, err := json.Marshal(stub)
	if err != nil {
		return VirtualStub{}, err
	}
	if err := os.WriteFile(metaPath, raw, 0o600); err != nil {
		return VirtualStub{}, err
	}
	if err := os.Truncate(target, 0); err != nil {
		return VirtualStub{}, err
	}
	_ = setVirtualOfflineAttribute(target, true)
	return stub, nil
}

// HydrateVirtualFile marks a file locally available and removes its virtual stub.
func HydrateVirtualFile(root, relPath string, data []byte) error {
	target, err := resolveVirtualTarget(root, relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if data != nil {
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	_ = setVirtualOfflineAttribute(target, false)
	_ = os.Remove(stubMetadataPath(root, relPath))
	return nil
}

func IsVirtualDehydrated(root, relPath string) bool {
	_, err := os.Stat(stubMetadataPath(root, relPath))
	return err == nil
}
