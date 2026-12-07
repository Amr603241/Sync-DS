// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/syncthing/syncthing/lib/installer"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/signature"
	"github.com/syncthing/syncthing/lib/upgrade"
)

var (
	user32DLL             = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL           = windows.NewLazySystemDLL("kernel32.dll")
	procMessageBoxW       = user32DLL.NewProc("MessageBoxW")
	procGetUserDefaultUI  = kernel32DLL.NewProc("GetUserDefaultUILanguage")
)

const (
	mbOK              = 0x00000000
	mbOKCancel        = 0x00000001
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconWarning     = 0x00000030
	mbIconInformation = 0x00000040
	mbRTLReading      = 0x00100000
	mbRight           = 0x00080000

	idOK  = 1
	idYes = 6
)

func isArabicUI(langOverride string) bool {
	switch strings.ToLower(strings.TrimSpace(langOverride)) {
	case "ar":
		return true
	case "en":
		return false
	}
	r, _, _ := procGetUserDefaultUI.Call()
	return (uint16(r) & 0x3FF) == 0x01 // LANG_ARABIC primary language ID
}

func messageBox(title, text string, flags uint32, arabic bool) int {
	if arabic {
		flags |= mbRTLReading | mbRight
	}
	tPtr, _ := windows.UTF16PtrFromString(title)
	mPtr, _ := windows.UTF16PtrFromString(text)
	ret, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), uintptr(flags))
	return int(ret)
}

func showErrorDialog(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, msg)
	messageBox(title, msg, mbOK|mbIconError, isArabicUI(""))
}

func verifyExternalPayloadSignature(zipPath string) bool {
	info, err := os.Stat(zipPath)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > 128<<20 {
		return false
	}
	bs, err := os.ReadFile(zipPath)
	if err != nil {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(bs), int64(len(bs)))
	if err != nil {
		return false
	}
	var binFile, sigFile *zip.File
	for _, f := range zr.File {
		base := strings.ToLower(filepath.Base(f.Name))
		switch base {
		case "sync-ds.exe":
			binFile = f
		case "release.sig":
			sigFile = f
		}
	}
	if binFile == nil || sigFile == nil {
		return false
	}
	sigRC, err := sigFile.Open()
	if err != nil {
		return false
	}
	sigBytes, err := io.ReadAll(io.LimitReader(sigRC, 32<<10))
	_ = sigRC.Close()
	if err != nil {
		return false
	}
	binRC, err := binFile.Open()
	if err != nil {
		return false
	}
	defer binRC.Close()
	mr := io.MultiReader(strings.NewReader(filepath.Base(zipPath)+"\n"), io.LimitReader(binRC, 64<<20))
	return signature.Verify(upgrade.SigningKey, sigBytes, mr) == nil
}

func resolveExternalPayload(explicitPath string) string {
	if strings.TrimSpace(explicitPath) != "" {
		return explicitPath
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(self), "sync-ds-windows-*.zip"))
	for _, match := range matches {
		if verifyExternalPayloadSignature(match) {
			return match
		}
	}
	return ""
}

func runInteractiveOrElevated(cfg setupConfig) error {
	ar := isArabicUI(cfg.Lang)
	cfg.PayloadPath = resolveExternalPayload(cfg.PayloadPath)

	// Ask user before performing interactive install or uninstall (skip when silent/already forwarded after UAC).
	if !cfg.Silent && !cfg.Confirmed {
		if cfg.Uninstall {
			title := "Uninstall Sync DS"
			body := fmt.Sprintf("Remove Sync DS Windows Service and application files from:\n%s\n\nYour synced folders and configuration data will be preserved.", cfg.InstallDir)
			if ar {
				title = "إزالة تثبيت Sync DS"
				body = fmt.Sprintf("هل تريد إزالة خدمة ويندوز وملفات Sync DS من:\n%s\n\nسيتم الاحتفاظ بمجلداتك وبيانات المزامنة.", cfg.InstallDir)
			}
			if messageBox(title, body, mbYesNo|mbIconWarning, ar) != idYes {
				return nil
			}
		} else {
			title := "Sync DS Setup — " + setupVersion
			modeDesc := `Shared System Service (C:\ProgramData\SyncDS)`
			if cfg.DataMode == installer.DataModePortable {
				modeDesc = "Portable (" + cfg.InstallDir + ")"
			}
			body := fmt.Sprintf("Install or upgrade Sync DS (%s)?\n\nInstall folder: %s\nData mode: %s\nIncludes: Windows Background Service, System Tray icon, Firewall rules, and Start Menu shortcuts.", setupVersion, cfg.InstallDir, modeDesc)
			if ar {
				title = "تثبيت Sync DS — " + setupVersion
				if cfg.DataMode == installer.DataModePortable {
					modeDesc = "الوضع المحمول (" + cfg.InstallDir + ")"
				} else {
					modeDesc = `خدمة نظام مشتركة (C:\ProgramData\SyncDS)`
				}
				body = fmt.Sprintf("هل تريد تثبيت أو ترقية Sync DS (%s)؟\n\nمجلد التثبيت: %s\nوضع البيانات: %s\nيشمل: خدمة ويندوز في الخلفية، أيقونة شريط المهام، قواعد جدار الحماية، واختصارات قائمة ابدأ.", setupVersion, cfg.InstallDir, modeDesc)
			}
			if messageBox(title, body, mbOKCancel|mbIconInformation, ar) != idOK {
				return nil
			}
		}
		cfg.Confirmed = true
	}

	if !osutil.IsElevated() {
		self, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve setup executable: %w", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		forward := buildForwardArgs(cfg)
		if res, err := osutil.RunElevatedWithResult(ctx, self, forward); err != nil {
			if errors.Is(err, osutil.ErrElevationCancelled) {
				return nil
			}
			if res.Output != "" {
				return fmt.Errorf("%w (%s)", err, res.Output)
			}
			return err
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	opts := installer.InstallOptions{
		InstallDir:               cfg.InstallDir,
		DataMode:                 cfg.DataMode,
		PayloadZip:               embeddedPayloadZip,
		ExternalPayloadPath:      cfg.PayloadPath,
		Version:                  setupVersion,
		StartService:             cfg.StartService,
		LaunchTray:               cfg.LaunchTray,
		CreateDesktopShortcut:    true,
		CreateStartMenuShortcuts: true,
		LogFn: func(msg string) {
			fmt.Println(msg)
		},
	}

	if cfg.Uninstall {
		if err := installer.Uninstall(ctx, opts); err != nil {
			if !cfg.VerySilent {
				title := "Sync DS Uninstall Failed"
				if ar {
					title = "فشل إزالة تثبيت Sync DS"
				}
				showErrorDialog(title, err.Error())
			}
			return err
		}
		if !cfg.Silent {
			title := "Sync DS Uninstalled"
			msg := "Sync DS Windows Service and shortcuts have been removed."
			if ar {
				title = "تمت إزالة Sync DS"
				msg = "تمت إزالة خدمة Sync DS واختصاراته بنجاح."
			}
			messageBox(title, msg, mbOK|mbIconInformation, ar)
		}
		return nil
	}

	if err := installer.Install(ctx, opts); err != nil {
		if !cfg.VerySilent {
			title := "Sync DS Setup Failed"
			if ar {
				title = "فشل تثبيت Sync DS"
			}
			showErrorDialog(title, err.Error())
		}
		return err
	}

	if !cfg.Silent {
		title := "Sync DS Ready"
		msg := fmt.Sprintf("Sync DS %s has been installed and started in the background.\nLook for the Sync DS icon in your system tray.", setupVersion)
		if ar {
			title = "Sync DS جاهز للعمل"
			msg = fmt.Sprintf("تم تثبيت وتشغيل Sync DS %s بنجاح كخدمة في الخلفية.\nستظهر أيقونة Sync DS في شريط المهام.", setupVersion)
		}
		messageBox(title, msg, mbOK|mbIconInformation, ar)
	}
	return nil
}
