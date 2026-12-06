// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	RosterFormatVersion = 1
	RosterType          = "syncds-device-roster"
	maxRosterSize       = 4 << 20 // 4 MiB
)

var ErrInvalidRoster = errors.New("invalid Sync DS device roster")

// RosterDevice captures portable remote device pairing settings without local identity secrets.
type RosterDevice struct {
	DeviceID          string   `json:"deviceID"`
	Name              string   `json:"name"`
	Addresses         []string `json:"addresses,omitempty"`
	Compression       string   `json:"compression,omitempty"`
	Introducer        bool     `json:"introducer,omitempty"`
	AutoAcceptFolders bool     `json:"autoAcceptFolders,omitempty"`
	Untrusted         bool     `json:"untrusted,omitempty"`
	AllowedNetworks   []string `json:"allowedNetworks,omitempty"`
	MaxSendKbps       int      `json:"maxSendKbps,omitempty"`
	MaxRecvKbps       int      `json:"maxRecvKbps,omitempty"`
}

// DeviceRoster represents an exportable fleet of paired remote devices (.syncds-devices.json).
type DeviceRoster struct {
	FormatVersion  int            `json:"formatVersion"`
	Type           string         `json:"type"`
	SourceDeviceID string         `json:"sourceDeviceID"`
	SourceName     string         `json:"sourceName,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	Devices        []RosterDevice `json:"devices"`
}

// RosterDevicePreview summarizes one device entry during dry-run inspection.
type RosterDevicePreview struct {
	DeviceID      string   `json:"deviceID"`
	Name          string   `json:"name"`
	Addresses     []string `json:"addresses"`
	AlreadyExists bool     `json:"alreadyExists"`
}

// RosterPreview summarizes a validated device roster before applying changes to configuration.
type RosterPreview struct {
	Valid          bool                  `json:"valid"`
	SourceDeviceID string                `json:"sourceDeviceID"`
	SourceName     string                `json:"sourceName,omitempty"`
	CreatedAt      time.Time             `json:"createdAt"`
	TotalDevices   int                   `json:"totalDevices"`
	NewCount       int                   `json:"newCount"`
	ExistingCount  int                   `json:"existingCount"`
	SelfSkipped    bool                  `json:"selfSkipped"`
	Devices        []RosterDevicePreview `json:"devices"`
}

// RosterImportResult describes the outcome of importing a DeviceRoster into config.Wrapper.
type RosterImportResult struct {
	Added            int      `json:"added"`
	Updated          int      `json:"updated"`
	Skipped          int      `json:"skipped"`
	Mode             string   `json:"mode"`
	PreImportBackup  string   `json:"preImportBackup,omitempty"`
	AddedDeviceIDs   []string `json:"addedDeviceIDs,omitempty"`
	UpdatedDeviceIDs []string `json:"updatedDeviceIDs,omitempty"`
}

// ExportDeviceRoster serializes all remote paired devices from cfg without local private keys.
func ExportDeviceRoster(cfg config.Configuration, myID protocol.DeviceID) ([]byte, string, DeviceRoster, error) {
	now := time.Now().UTC()
	sourceName := ""
	devices := make([]RosterDevice, 0, len(cfg.Devices))

	for _, d := range cfg.Devices {
		if d.DeviceID == myID {
			sourceName = d.Name
			continue
		}
		comp := "metadata"
		switch d.Compression {
		case config.CompressionAlways:
			comp = "always"
		case config.CompressionNever:
			comp = "never"
		}
		devices = append(devices, RosterDevice{
			DeviceID:          d.DeviceID.String(),
			Name:              d.Name,
			Addresses:         append([]string(nil), d.Addresses...),
			Compression:       comp,
			Introducer:        d.Introducer,
			AutoAcceptFolders: d.AutoAcceptFolders,
			Untrusted:         d.Untrusted,
			AllowedNetworks:   append([]string(nil), d.AllowedNetworks...),
			MaxSendKbps:       d.MaxSendKbps,
			MaxRecvKbps:       d.MaxRecvKbps,
		})
	}

	roster := DeviceRoster{
		FormatVersion:  RosterFormatVersion,
		Type:           RosterType,
		SourceDeviceID: myID.String(),
		SourceName:     sourceName,
		CreatedAt:      now,
		Devices:        devices,
	}

	raw, err := json.MarshalIndent(roster, "", "  ")
	if err != nil {
		return nil, "", DeviceRoster{}, err
	}
	filename := fmt.Sprintf("sync-ds-devices-%s-%s.syncds-devices.json", myID.Short().String(), now.Format("20060102-150405"))
	return raw, filename, roster, nil
}

func parseAndValidateRoster(data []byte) (DeviceRoster, []protocol.DeviceID, error) {
	if len(data) == 0 {
		return DeviceRoster{}, nil, fmt.Errorf("%w: empty payload", ErrInvalidRoster)
	}
	if len(data) > maxRosterSize {
		return DeviceRoster{}, nil, fmt.Errorf("%w: exceeds max size (%d bytes)", ErrInvalidRoster, maxRosterSize)
	}

	var roster DeviceRoster
	if err := json.Unmarshal(data, &roster); err != nil {
		return DeviceRoster{}, nil, fmt.Errorf("%w: parse JSON: %v", ErrInvalidRoster, err)
	}
	if roster.FormatVersion != RosterFormatVersion {
		return DeviceRoster{}, nil, fmt.Errorf("%w: unsupported format version %d", ErrInvalidRoster, roster.FormatVersion)
	}
	if roster.Type != "" && roster.Type != RosterType {
		return DeviceRoster{}, nil, fmt.Errorf("%w: unexpected roster type %q", ErrInvalidRoster, roster.Type)
	}

	parsedIDs := make([]protocol.DeviceID, len(roster.Devices))
	seen := make(map[protocol.DeviceID]bool, len(roster.Devices))
	for i, d := range roster.Devices {
		id, err := protocol.DeviceIDFromString(d.DeviceID)
		if err != nil {
			return DeviceRoster{}, nil, fmt.Errorf("%w: device[%d] invalid ID %q: %v", ErrInvalidRoster, i, d.DeviceID, err)
		}
		if seen[id] {
			return DeviceRoster{}, nil, fmt.Errorf("%w: duplicate device ID %s", ErrInvalidRoster, id)
		}
		seen[id] = true
		parsedIDs[i] = id
		roster.Devices[i].DeviceID = id.String()
	}

	return roster, parsedIDs, nil
}

// InspectDeviceRoster validates raw roster JSON and compares its entries against existingCfg.
func InspectDeviceRoster(data []byte, existingCfg config.Configuration, myID protocol.DeviceID) (RosterPreview, error) {
	roster, parsedIDs, err := parseAndValidateRoster(data)
	if err != nil {
		return RosterPreview{}, err
	}

	existing := make(map[protocol.DeviceID]bool, len(existingCfg.Devices))
	for _, d := range existingCfg.Devices {
		existing[d.DeviceID] = true
	}

	preview := RosterPreview{
		Valid:          true,
		SourceDeviceID: roster.SourceDeviceID,
		SourceName:     roster.SourceName,
		CreatedAt:      roster.CreatedAt,
		Devices:        make([]RosterDevicePreview, 0, len(roster.Devices)),
	}

	for i, d := range roster.Devices {
		id := parsedIDs[i]
		if id == myID {
			preview.SelfSkipped = true
			continue
		}
		exists := existing[id]
		if exists {
			preview.ExistingCount++
		} else {
			preview.NewCount++
		}
		preview.Devices = append(preview.Devices, RosterDevicePreview{
			DeviceID:      d.DeviceID,
			Name:          d.Name,
			Addresses:     append([]string(nil), d.Addresses...),
			AlreadyExists: exists,
		})
	}
	preview.TotalDevices = len(preview.Devices)
	return preview, nil
}

// ImportDeviceRoster validates and merges/updates remote devices into w without altering local identity.
func ImportDeviceRoster(data []byte, w config.Wrapper, mode string, paths ConfigPaths, snapMgr *SnapshotManager) (RosterImportResult, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "merge"
	}
	if mode != "merge" && mode != "update" {
		return RosterImportResult{}, fmt.Errorf("%w: unsupported import mode %q (expected merge or update)", ErrInvalidRoster, mode)
	}

	roster, parsedIDs, err := parseAndValidateRoster(data)
	if err != nil {
		return RosterImportResult{}, err
	}

	var preSnap string
	if snapMgr != nil && paths.coreFilesExist() {
		snap, err := snapMgr.CreateSnapshot(paths, "pre-roster-import", true, "")
		if err != nil {
			return RosterImportResult{}, fmt.Errorf("create pre-import safety snapshot: %w", err)
		}
		preSnap = snap.Name
	}

	res := RosterImportResult{
		Mode:            mode,
		PreImportBackup: preSnap,
	}

	myID := w.MyID()
	waiter, err := w.Modify(func(cfg *config.Configuration) {
		idxByID := make(map[protocol.DeviceID]int, len(cfg.Devices))
		for i, dev := range cfg.Devices {
			idxByID[dev.DeviceID] = i
		}

		for i, rd := range roster.Devices {
			id := parsedIDs[i]
			if id == myID {
				res.Skipped++
				continue
			}

			if existingIdx, exists := idxByID[id]; exists {
				if mode != "update" {
					res.Skipped++
					continue
				}
				applyRosterFields(&cfg.Devices[existingIdx], rd)
				res.Updated++
				res.UpdatedDeviceIDs = append(res.UpdatedDeviceIDs, id.String())
				continue
			}

			newDev := cfg.Defaults.Device.Copy()
			newDev.DeviceID = id
			applyRosterFields(&newDev, rd)
			cfg.Devices = append(cfg.Devices, newDev)
			idxByID[id] = len(cfg.Devices) - 1
			res.Added++
			res.AddedDeviceIDs = append(res.AddedDeviceIDs, id.String())
		}
	})
	if err != nil {
		return RosterImportResult{}, err
	}
	waiter.Wait()
	if err := w.Save(); err != nil {
		return RosterImportResult{}, fmt.Errorf("save config after roster import: %w", err)
	}
	return res, nil
}

func applyRosterFields(dst *config.DeviceConfiguration, src RosterDevice) {
	if src.Name != "" {
		dst.Name = src.Name
	}
	if len(src.Addresses) > 0 {
		dst.Addresses = append([]string(nil), src.Addresses...)
	} else if len(dst.Addresses) == 0 {
		dst.Addresses = []string{"dynamic"}
	}
	switch src.Compression {
	case "always":
		dst.Compression = config.CompressionAlways
	case "never":
		dst.Compression = config.CompressionNever
	case "metadata":
		dst.Compression = config.CompressionMetadata
	}
	dst.Introducer = src.Introducer
	dst.AutoAcceptFolders = src.AutoAcceptFolders
	dst.Untrusted = src.Untrusted
	if src.AllowedNetworks != nil {
		dst.AllowedNetworks = append([]string(nil), src.AllowedNetworks...)
	}
	dst.MaxSendKbps = src.MaxSendKbps
	dst.MaxRecvKbps = src.MaxRecvKbps
}
