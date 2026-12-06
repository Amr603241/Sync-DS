// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package installer

import (
	"strings"
	"testing"
)

func TestBuildShortcutScript(t *testing.T) {
	t.Parallel()

	specs := BuildShortcutSpecs(ShortcutOptions{
		ExePath:               `C:\Program Files\SyncDS\sync-ds.exe`,
		UninstallExePath:      `C:\Program Files\SyncDS\sync-ds-uninstall.exe`,
		DirArgs:               []string{`--home=C:\ProgramData\SyncDS`},
		StartMenuProgramsDir:  `C:\ProgramData\Microsoft\Windows\Start Menu\Programs`,
		DesktopDir:            `C:\Users\Public\Desktop`,
		CreateDesktopShortcut: true,
		CreateStartMenu:       true,
	})
	script := BuildShortcutScript(specs)
	for _, want := range []string{
		"WScript.Shell",
		"Sync DS Dashboard.lnk",
		"http://127.0.0.1:8384",
		"Sync DS Tray.lnk",
		"Uninstall Sync DS.lnk",
		"Sync DS.lnk",
		`--home=C:\ProgramData\SyncDS tray --tray-worker`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("shortcut script missing %q:\n%s", want, script)
		}
	}
}
