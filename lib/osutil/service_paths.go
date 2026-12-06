// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// ServiceHomePortable directs the Windows service to store config and data beside the executable.
	ServiceHomePortable = "portable"
	// ServiceHomeShared directs the Windows service to store config and data in the machine-wide ProgramData\SyncDS folder.
	ServiceHomeShared = "shared"

	portableMarkerFile = ".syncds-portable"
	serviceErrorLog    = "service-last-error.log"
)

// ServiceDirOptions controls how the Windows service resolves its config and data directories.
type ServiceDirOptions struct {
	OverrideHome string
	ExePath      string
	ConfDir      string
	DataDir      string
	ProgramData  string
}

// ResolveServiceDirArgs returns CLI directory flags (`--home=...` or `--config`/`--data`)
// for installing or running the Sync DS Windows service consistently across machines.
func ResolveServiceDirArgs(opts ServiceDirOptions) []string {
	override := strings.TrimSpace(opts.OverrideHome)
	switch strings.ToLower(override) {
	case ServiceHomePortable:
		if exeDir := cleanExeDir(opts.ExePath); exeDir != "" {
			return []string{"--home=" + exeDir}
		}
	case ServiceHomeShared:
		if sharedDir := ResolveSharedServiceHome(opts.ProgramData); sharedDir != "" {
			return []string{"--home=" + sharedDir}
		}
	default:
		if override != "" {
			return []string{"--home=" + cleanAbsPath(override)}
		}
	}

	if exeDir := cleanExeDir(opts.ExePath); exeDir != "" {
		if fileExists(filepath.Join(exeDir, "config.xml")) || fileExists(filepath.Join(exeDir, portableMarkerFile)) {
			return []string{"--home=" + exeDir}
		}
	}

	cleanConf := strings.TrimSpace(opts.ConfDir)
	cleanData := strings.TrimSpace(opts.DataDir)
	if cleanConf != "" {
		cleanConf = filepath.Clean(cleanConf)
	}
	if cleanData != "" {
		cleanData = filepath.Clean(cleanData)
	}
	if cleanConf != "" && cleanConf == cleanData && cleanConf != "." {
		return []string{"--home=" + cleanConf}
	}
	var args []string
	if cleanConf != "" && cleanConf != "." {
		args = append(args, "--config="+cleanConf)
	}
	if cleanData != "" && cleanData != "." {
		args = append(args, "--data="+cleanData)
	}
	if len(args) > 0 {
		return args
	}
	if sharedDir := ResolveSharedServiceHome(opts.ProgramData); sharedDir != "" {
		return []string{"--home=" + sharedDir}
	}
	return nil
}

// ResolveSharedServiceHome resolves the machine-wide Sync DS data folder (%ProgramData%\SyncDS).
func ResolveSharedServiceHome(programDataOverride string) string {
	base := strings.TrimSpace(programDataOverride)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("ProgramData"))
	}
	if base == "" {
		return ""
	}
	return filepath.Join(filepath.Clean(base), "SyncDS")
}

// ExtractServiceHomeDir extracts the effective directory from directory CLI args.
func ExtractServiceHomeDir(args []string) string {
	var dataFallback, cfgFallback string
	for _, raw := range args {
		arg := strings.Trim(strings.TrimSpace(raw), `"`)
		switch {
		case strings.HasPrefix(arg, "--home="):
			return strings.Trim(strings.TrimPrefix(arg, "--home="), `"`)
		case strings.HasPrefix(arg, "--data="):
			dataFallback = strings.Trim(strings.TrimPrefix(arg, "--data="), `"`)
		case strings.HasPrefix(arg, "--config="):
			cfgFallback = strings.Trim(strings.TrimPrefix(arg, "--config="), `"`)
		}
	}
	if dataFallback != "" {
		return dataFallback
	}
	return cfgFallback
}

// ExtractServiceHomeDirFromBinaryPath parses `--home=...`, `--data=...`, or `--config=...`
// from a Windows service BinaryPathName string.
func ExtractServiceHomeDirFromBinaryPath(binaryPath string) string {
	tokens := splitWindowsCmdLine(binaryPath)
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "--home" && i+1 < len(tokens) {
			return tokens[i+1]
		}
		if strings.HasPrefix(tok, "--home=") || strings.HasPrefix(tok, "--data=") || strings.HasPrefix(tok, "--config=") {
			return ExtractServiceHomeDir([]string{tok})
		}
	}
	return ""
}

// WriteServiceLastError persists the last fatal service startup or stop reason in the data dir.
func WriteServiceLastError(dataDir, msg string) {
	if strings.TrimSpace(dataDir) == "" || strings.TrimSpace(msg) == "" {
		return
	}
	_ = os.MkdirAll(dataDir, 0o700)
	_ = os.WriteFile(filepath.Join(dataDir, serviceErrorLog), []byte(strings.TrimSpace(msg)), 0o600)
}

// ReadServiceLastError reads the last persisted service error from the data dir.
func ReadServiceLastError(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	bs, err := os.ReadFile(filepath.Join(dataDir, serviceErrorLog))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(bs))
}

// ClearServiceLastError removes any stale persisted service error after a clean startup.
func ClearServiceLastError(dataDir string) {
	if strings.TrimSpace(dataDir) == "" {
		return
	}
	_ = os.Remove(filepath.Join(dataDir, serviceErrorLog))
}

func cleanExeDir(exePath string) string {
	if strings.TrimSpace(exePath) == "" {
		return ""
	}
	dir := filepath.Clean(filepath.Dir(exePath))
	if dir == "" || dir == "." {
		return ""
	}
	return dir
}

func cleanAbsPath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		return abs
	}
	return clean
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func splitWindowsCmdLine(cmdLine string) []string {
	var tokens []string
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(cmdLine); i++ {
		ch := cmdLine[i]
		switch {
		case ch == '"':
			inQuotes = !inQuotes
		case (ch == ' ' || ch == '\t') && !inQuotes:
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}
