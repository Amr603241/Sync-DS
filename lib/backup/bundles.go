// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"errors"
	"strings"
	"unicode"

	"github.com/syncthing/syncthing/lib/config"
)

// NormalizeFolderBundle validates a smart folder bundle, filtering to known
// folder IDs and assigning a clean deterministic slug ID when omitted.
func NormalizeFolderBundle(in config.FolderBundleConfig, knownFolders map[string]config.FolderConfiguration) (config.FolderBundleConfig, error) {
	name := strings.TrimSpace(in.Name)
	id := slugifyBundleID(in.ID)
	if id == "" {
		id = slugifyBundleID(name)
	}
	if name == "" {
		name = id
	}
	if id == "" || name == "" {
		return config.FolderBundleConfig{}, errors.New("bundle name or id is required")
	}

	seen := make(map[string]bool, len(in.FolderIDs))
	validIDs := make([]string, 0, len(in.FolderIDs))
	for _, rawFID := range in.FolderIDs {
		fid := strings.TrimSpace(rawFID)
		if fid == "" || seen[fid] {
			continue
		}
		if len(knownFolders) > 0 {
			if _, exists := knownFolders[fid]; !exists {
				continue
			}
		}
		seen[fid] = true
		validIDs = append(validIDs, fid)
	}
	if len(validIDs) == 0 {
		return config.FolderBundleConfig{}, errors.New("bundle must contain at least one valid configured folder")
	}

	comp := strings.ToLower(strings.TrimSpace(in.Compression))
	switch comp {
	case "auto", "metadata", "always", "never":
	default:
		comp = "auto"
	}

	return config.FolderBundleConfig{
		ID:             id,
		Name:           name,
		FolderIDs:      validIDs,
		Compression:    comp,
		AutoTunePuller: in.AutoTunePuller,
	}, nil
}

// UpsertFolderBundle inserts or replaces a bundle by ID cleanly.
func UpsertFolderBundle(existing []config.FolderBundleConfig, b config.FolderBundleConfig) []config.FolderBundleConfig {
	out := make([]config.FolderBundleConfig, 0, len(existing)+1)
	replaced := false
	for _, cur := range existing {
		if cur.ID == b.ID {
			out = append(out, b)
			replaced = true
		} else {
			out = append(out, cur)
		}
	}
	if !replaced {
		out = append(out, b)
	}
	return out
}

// DeleteFolderBundle removes a bundle by ID, returning the updated slice and whether it matched.
func DeleteFolderBundle(existing []config.FolderBundleConfig, id string) ([]config.FolderBundleConfig, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return existing, false
	}
	out := make([]config.FolderBundleConfig, 0, len(existing))
	removed := false
	for _, cur := range existing {
		if cur.ID == target {
			removed = true
			continue
		}
		out = append(out, cur)
	}
	return out, removed
}

// ResolveBundleFolderIDs expands requested bundle IDs into the set of member folder IDs.
func ResolveBundleFolderIDs(bundles []config.FolderBundleConfig, bundleIDs []string) map[string]bool {
	out := make(map[string]bool)
	if len(bundles) == 0 || len(bundleIDs) == 0 {
		return out
	}
	wanted := make(map[string]bool, len(bundleIDs))
	for _, id := range bundleIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			wanted[id] = true
		}
	}
	for _, b := range bundles {
		if wanted[b.ID] || wanted[b.Name] {
			for _, fid := range b.FolderIDs {
				if fid != "" {
					out[fid] = true
				}
			}
		}
	}
	return out
}

func slugifyBundleID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
