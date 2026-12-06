// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package tray

import "strings"

// Strings holds localized UI labels for the tray tooltip, popup menu, and alerts.
type Strings struct {
	IsRTL              bool
	OpenDashboard      string
	StatusHeaderFmt    string
	StateSynced        string
	StateSyncing       string
	StatePaused        string
	StateStopped       string
	StateConflicts     string
	StateUpdate        string
	ServiceStart       string
	ServiceStop        string
	ServiceRestart     string
	ServiceRepair      string
	ServiceInstall     string
	PauseAll           string
	ResumeAll          string
	CopyInvite         string
	CheckUpdates       string
	ExitTray           string
	NotifSyncDoneTitle string
	NotifSyncDoneBody  string
	NotifConflictTitle string
	NotifConflictBody  string
	NotifUpdateTitle   string
	NotifUpdateBody    string
	NotifInviteTitle   string
	NotifInviteCopied  string
	NotifNoUpdates     string
	NotifErrorTitle    string
}

// GetStrings returns localized labels matching lang ("ar" or "en").
func GetStrings(lang string) Strings {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "ar") {
		return Strings{
			IsRTL:              true,
			OpenDashboard:      "فتح لوحة تحكم Sync DS",
			StatusHeaderFmt:    "الحالة: %s • أجهزة %d/%d • ↓%s ↑%s",
			StateSynced:        "متزامن",
			StateSyncing:       "جاري المزامنة",
			StatePaused:        "موقوف مؤقتاً",
			StateStopped:       "متوقف",
			StateConflicts:     "تعارضات/أخطاء",
			StateUpdate:        "تحديث متوفر",
			ServiceStart:       "تشغيل خدمة SyncDS",
			ServiceStop:        "إيقاف خدمة SyncDS",
			ServiceRestart:     "إعادة تشغيل خدمة SyncDS",
			ServiceRepair:      "إصلاح وتشغيل خدمة SyncDS",
			ServiceInstall:     "تثبيت وتشغيل خدمة SyncDS",
			PauseAll:           "إيقاف المزامنة مؤقتاً (Pause All)",
			ResumeAll:          "استئناف المزامنة (Resume All)",
			CopyInvite:         "نسخ رمز الدعوة السريع (STINV1)",
			CheckUpdates:       "التحقق من التحديثات",
			ExitTray:           "إغلاق أيقونة شريط المهام",
			NotifSyncDoneTitle: "Sync DS — اكتملت المزامنة",
			NotifSyncDoneBody:  "أصبحت جميع المجلدات محدثة ومتزامنة.",
			NotifConflictTitle: "Sync DS — تنبيه تعارض",
			NotifConflictBody:  "تم اكتشاف %d تعارض/أخطاء تحتاج للمراجعة في مدير التعارضات.",
			NotifUpdateTitle:   "Sync DS — يتوفر تحديث جديد",
			NotifUpdateBody:    "الإصدار %s جاهز للتنزيل والتثبيت.",
			NotifInviteTitle:   "Sync DS — تم النسخ",
			NotifInviteCopied:  "تم نسخ رمز الدعوة STINV1 إلى الحافظة.",
			NotifNoUpdates:     "تستخدم أحدث إصدار متوفر حالياً.",
			NotifErrorTitle:    "Sync DS — خطأ في الإجراء",
		}
	}
	return Strings{
		IsRTL:              false,
		OpenDashboard:      "Open Sync DS Dashboard",
		StatusHeaderFmt:    "Status: %s • Devices %d/%d • ↓%s ↑%s",
		StateSynced:        "Up to Date",
		StateSyncing:       "Syncing",
		StatePaused:        "Paused",
		StateStopped:       "Stopped",
		StateConflicts:     "Conflicts/Errors",
		StateUpdate:        "Update Available",
		ServiceStart:       "Start SyncDS Service",
		ServiceStop:        "Stop SyncDS Service",
		ServiceRestart:     "Restart SyncDS Service",
		ServiceRepair:      "Repair & Start SyncDS Service",
		ServiceInstall:     "Install & Start SyncDS Service",
		PauseAll:           "Pause All Sync",
		ResumeAll:          "Resume All Sync",
		CopyInvite:         "Copy Quick Invite Token (STINV1)",
		CheckUpdates:       "Check for Updates",
		ExitTray:           "Exit System Tray",
		NotifSyncDoneTitle: "Sync DS — Sync Complete",
		NotifSyncDoneBody:  "All folders are now up to date.",
		NotifConflictTitle: "Sync DS — Conflict Detected",
		NotifConflictBody:  "Detected %d file conflicts/errors requiring review.",
		NotifUpdateTitle:   "Sync DS — Update Available",
		NotifUpdateBody:    "Version %s is ready to install.",
		NotifInviteTitle:   "Sync DS — Copied",
		NotifInviteCopied:  "Quick invite token STINV1 copied to clipboard.",
		NotifNoUpdates:     "You are running the latest version.",
		NotifErrorTitle:    "Sync DS — Action Failed",
	}
}
