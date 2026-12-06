// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/protocol"
)

// ActivityItem represents a human-readable entry in the Sync DS activity feed.
type ActivityItem struct {
	ID          int       `json:"id"`
	Time        time.Time `json:"time"`
	Category    string    `json:"category"`
	Action      string    `json:"action"`
	FolderID    string    `json:"folderID,omitempty"`
	FolderLabel string    `json:"folderLabel,omitempty"`
	DeviceID    string    `json:"deviceID,omitempty"`
	DeviceName  string    `json:"deviceName,omitempty"`
	ItemPath    string    `json:"itemPath,omitempty"`
	ItemType    string    `json:"itemType,omitempty"`
	Detail      string    `json:"detail,omitempty"`
}

func (s *service) getSystemActivity(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = min(n, 200)
		}
	}

	var bufSub events.BufferedSubscription
	if s.eventSubs != nil {
		s.eventSubsMut.Lock()
		bufSub = s.eventSubs[DefaultEventMask]
		s.eventSubsMut.Unlock()
	}

	if bufSub == nil {
		sendJSON(w, map[string]any{"items": []ActivityItem{}})
		return
	}

	rawEvents := bufSub.Since(0, nil, 0)
	folderNames := make(map[string]string)
	for id, f := range s.cfg.Folders() {
		if f.Label != "" {
			folderNames[id] = f.Label
		} else {
			folderNames[id] = id
		}
	}
	deviceNames := make(map[string]string)
	for id, d := range s.cfg.Devices() {
		if d.Name != "" {
			deviceNames[id.String()] = d.Name
		} else {
			deviceNames[id.String()] = id.Short().String()
		}
	}

	items := make([]ActivityItem, 0, min(limit, len(rawEvents)))
	for i := len(rawEvents) - 1; i >= 0 && len(items) < limit; i-- {
		ev := rawEvents[i]
		if item, ok := formatActivityEvent(ev, folderNames, deviceNames); ok {
			items = append(items, item)
		}
	}

	sendJSON(w, map[string]any{
		"items": items,
	})
}

func formatActivityEvent(ev events.Event, folderNames, deviceNames map[string]string) (ActivityItem, bool) {
	item := ActivityItem{
		ID:   ev.SubscriptionID,
		Time: ev.Time,
	}

	switch data := ev.Data.(type) {
	case map[string]any:
		switch ev.Type {
		case events.ItemFinished:
			folderID, _ := data["folder"].(string)
			actionStr, _ := data["action"].(string)
			pathStr, _ := data["item"].(string)
			typeStr, _ := data["type"].(string)
			errStr, _ := data["error"].(string)

			item.Category = "file"
			item.FolderID = folderID
			item.FolderLabel = lookupOrFallback(folderNames, folderID)
			item.ItemPath = pathStr
			item.ItemType = typeStr
			item.Detail = errStr
			if errStr != "" {
				item.Action = "error"
			} else if actionStr == "delete" {
				item.Action = "deleted"
			} else {
				item.Action = "synced"
			}
			return item, true

		case events.FolderErrors:
			folderID, _ := data["folder"].(string)
			item.Category = "folder"
			item.Action = "error"
			item.FolderID = folderID
			item.FolderLabel = lookupOrFallback(folderNames, folderID)
			return item, true

		case events.FolderPaused, events.FolderResumed:
			folderID, _ := data["id"].(string)
			item.Category = "folder"
			if ev.Type == events.FolderPaused {
				item.Action = "paused"
			} else {
				item.Action = "resumed"
			}
			item.FolderID = folderID
			item.FolderLabel = lookupOrFallback(folderNames, folderID)
			return item, true

		case events.DevicePaused, events.DeviceResumed:
			devID, _ := data["device"].(string)
			item.Category = "device"
			if ev.Type == events.DevicePaused {
				item.Action = "paused"
			} else {
				item.Action = "resumed"
			}
			item.DeviceID = devID
			item.DeviceName = lookupDeviceName(deviceNames, devID)
			return item, true
		}

	case map[string]string:
		switch ev.Type {
		case events.DeviceConnected:
			devID := data["id"]
			item.Category = "device"
			item.Action = "connected"
			item.DeviceID = devID
			item.DeviceName = data["deviceName"]
			if item.DeviceName == "" {
				item.DeviceName = lookupDeviceName(deviceNames, devID)
			}
			item.Detail = data["type"]
			return item, true

		case events.DeviceDisconnected:
			devID := data["id"]
			item.Category = "device"
			item.Action = "disconnected"
			item.DeviceID = devID
			item.DeviceName = lookupDeviceName(deviceNames, devID)
			item.Detail = data["error"]
			return item, true
		}
	}

	if ev.Type == events.ConfigSaved {
		item.Category = "system"
		item.Action = "config_saved"
		return item, true
	}

	return ActivityItem{}, false
}

func lookupOrFallback(m map[string]string, key string) string {
	if v, ok := m[key]; ok && v != "" {
		return v
	}
	return key
}

func lookupDeviceName(m map[string]string, idStr string) string {
	if v, ok := m[idStr]; ok && v != "" {
		return v
	}
	if parsed, err := protocol.DeviceIDFromString(idStr); err == nil {
		return parsed.Short().String()
	}
	return idStr
}
