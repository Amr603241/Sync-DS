// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/fs"
)

type VirtualFolderPolicy struct {
	FolderID           string `json:"folderID"`
	Enabled            bool   `json:"enabled"`
	DehydrateAfterDays int    `json:"dehydrateAfterDays"`
	DehydratedCount    int    `json:"dehydratedCount"`
	SavedBytes         int64  `json:"savedBytes"`
}

type VirtualSyncManager struct {
	mu       sync.Mutex
	policies map[string]VirtualFolderPolicy
}

func NewVirtualSyncManager() *VirtualSyncManager {
	return &VirtualSyncManager{
		policies: make(map[string]VirtualFolderPolicy),
	}
}

func (vm *VirtualSyncManager) SetPolicy(folderID string, enabled bool, dehydrateAfterDays int) VirtualFolderPolicy {
	if dehydrateAfterDays < 0 {
		dehydrateAfterDays = 0
	}
	vm.mu.Lock()
	defer vm.mu.Unlock()
	p := vm.policies[folderID]
	p.FolderID = folderID
	p.Enabled = enabled
	p.DehydrateAfterDays = dehydrateAfterDays
	vm.policies[folderID] = p
	return p
}

func (vm *VirtualSyncManager) Policy(folderID string) VirtualFolderPolicy {
	vm.mu.Lock()
	defer vm.mu.Unlock()
	p := vm.policies[folderID]
	p.FolderID = folderID
	return p
}

func (vm *VirtualSyncManager) Dehydrate(folderID, folderRoot, relPath string) (fs.VirtualStub, error) {
	stub, err := fs.DehydrateVirtualFile(folderRoot, relPath)
	if err != nil {
		return fs.VirtualStub{}, err
	}
	vm.mu.Lock()
	p := vm.policies[folderID]
	p.FolderID = folderID
	p.DehydratedCount++
	p.SavedBytes += stub.OriginalSize
	vm.policies[folderID] = p
	vm.mu.Unlock()
	return stub, nil
}

func (vm *VirtualSyncManager) Hydrate(folderID, folderRoot, relPath string) error {
	if err := fs.HydrateVirtualFile(folderRoot, relPath, nil); err != nil {
		return err
	}
	vm.mu.Lock()
	p := vm.policies[folderID]
	if p.DehydratedCount > 0 {
		p.DehydratedCount--
	}
	vm.policies[folderID] = p
	vm.mu.Unlock()
	return nil
}

func (vm *VirtualSyncManager) SweepIdleFiles(folderID, folderRoot string, maxAge time.Duration, now time.Time) (int, error) {
	if maxAge <= 0 {
		return 0, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	count := 0
	err := filepath.WalkDir(folderRoot, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			if d != nil && d.IsDir() && (d.Name() == ".stfolder" || d.Name() == ".stversions") {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 {
			return nil
		}
		if now.Sub(info.ModTime()) >= maxAge {
			rel, err := filepath.Rel(folderRoot, p)
			if err == nil {
				if _, derr := vm.Dehydrate(folderID, folderRoot, rel); derr == nil {
					count++
				}
			}
		}
		return nil
	})
	return count, err
}
