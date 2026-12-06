// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"net/http"
	"strconv"

	"github.com/syncthing/syncthing/lib/stats"
)

type analyticsFolderRankResponse struct {
	FolderID    string `json:"folderID"`
	Label       string `json:"label"`
	FilesSynced int64  `json:"filesSynced"`
}

type analyticsResponse struct {
	Days       int                           `json:"days"`
	TotalIn    int64                         `json:"totalIn"`
	TotalOut   int64                         `json:"totalOut"`
	TotalFiles int64                         `json:"totalFiles"`
	Daily      []stats.DailyTransferStat     `json:"daily"`
	TopFolders []analyticsFolderRankResponse `json:"topFolders"`
}

func (s *service) SetTransferHistory(th *stats.TransferHistory) {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	s.transferHistory = th
}

func (s *service) getTransferHistory() *stats.TransferHistory {
	s.snapshotMgrMu.Lock()
	defer s.snapshotMgrMu.Unlock()
	if s.transferHistory == nil {
		s.transferHistory = stats.NewTransferHistory(s.miscDB, s.evLogger)
	}
	return s.transferHistory
}

func (s *service) getSystemAnalytics(w http.ResponseWriter, r *http.Request) {
	days := 14
	if rawDays := r.URL.Query().Get("days"); rawDays != "" {
		if parsed, err := strconv.Atoi(rawDays); err == nil && parsed > 0 {
			days = parsed
		}
	}

	summary := s.getTransferHistory().Summary(days)
	topFolders := make([]analyticsFolderRankResponse, 0, len(summary.TopFolders))
	for _, rank := range summary.TopFolders {
		label := rank.FolderID
		if s.cfg != nil {
			if folderCfg, ok := s.cfg.Folder(rank.FolderID); ok && folderCfg.Label != "" {
				label = folderCfg.Label
			}
		}
		topFolders = append(topFolders, analyticsFolderRankResponse{
			FolderID:    rank.FolderID,
			Label:       label,
			FilesSynced: rank.FilesSynced,
		})
	}

	sendJSON(w, analyticsResponse{
		Days:       summary.Days,
		TotalIn:    summary.TotalIn,
		TotalOut:   summary.TotalOut,
		TotalFiles: summary.TotalFiles,
		Daily:      summary.Daily,
		TopFolders: topFolders,
	})
}
