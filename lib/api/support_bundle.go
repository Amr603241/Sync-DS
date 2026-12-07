// Copyright (C) 2018 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"archive/zip"
	"io"

	"github.com/syncthing/syncthing/lib/config"
)

// getRedactedConfig redacting some parts of config
func getRedactedConfig(s *service) config.Configuration {
	return redactConfiguration(s.cfg.RawCopy())
}

func redactConfiguration(rawConf config.Configuration) config.Configuration {
	rawConf.GUI = redactGUIConfig(rawConf.GUI)
	rawConf.Options = redactOptionsConfig(rawConf.Options)
	for i := range rawConf.Folders {
		rawConf.Folders[i] = redactFolderConfig(rawConf.Folders[i])
	}
	return rawConf
}

func redactGUIConfig(guiCfg config.GUIConfiguration) config.GUIConfiguration {
	guiCfg.APIKey = "REDACTED"
	if guiCfg.Password != "" {
		guiCfg.Password = "REDACTED"
	}
	if guiCfg.User != "" {
		guiCfg.User = "REDACTED"
	}
	if guiCfg.QuickLockPINHash != "" {
		guiCfg.QuickLockPINHash = "REDACTED"
	}
	if guiCfg.ViewerLockPINHash != "" {
		guiCfg.ViewerLockPINHash = "REDACTED"
	}
	return guiCfg
}

func redactOptionsConfig(opts config.OptionsConfiguration) config.OptionsConfiguration {
	if opts.ScheduledBackupPassphrase != "" {
		opts.ScheduledBackupPassphrase = "REDACTED"
	}
	return opts
}

func redactFolderConfig(folderCfg config.FolderConfiguration) config.FolderConfiguration {
	for deviceIdx, deviceCfg := range folderCfg.Devices {
		if deviceCfg.EncryptionPassword != "" {
			folderCfg.Devices[deviceIdx].EncryptionPassword = "REDACTED"
		}
	}
	return folderCfg
}

// writeZip writes a zip file containing the given entries
func writeZip(writer io.Writer, files []fileEntry) error {
	zipWriter := zip.NewWriter(writer)
	defer zipWriter.Close()

	for _, file := range files {
		zipFile, err := zipWriter.Create(file.name)
		if err != nil {
			return err
		}

		_, err = zipFile.Write(file.data)
		if err != nil {
			return err
		}
	}

	return zipWriter.Close()
}
