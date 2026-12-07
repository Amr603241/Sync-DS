// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/events"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/protocol"
)

type resetAuthCmd struct {
	ClearPassword bool   `help:"Remove GUI user name and password authentication"`
	ClearPIN      bool   `help:"Remove Quick Lock Admin/Viewer PINs and auto-lock timer"`
	All           bool   `help:"Clear both GUI password authentication and Quick Lock PINs"`
	User          string `placeholder:"STRING" help:"Set a new GUI user name"`
	Password      string `placeholder:"STRING" help:"Set a new GUI password (use - to read from standard input)"`
}

func (c *resetAuthCmd) Run() error {
	if !c.All && !c.ClearPassword && !c.ClearPIN && c.Password == "" {
		return errors.New("specify at least one action: --clear-password, --clear-pin, --all, or --password")
	}

	newPassword := c.Password
	if newPassword == "-" {
		reader := bufio.NewReader(os.Stdin)
		line, err := reader.ReadString('\n')
		if err != nil && len(line) == 0 {
			return fmt.Errorf("failed reading GUI password from stdin: %w", err)
		}
		newPassword = strings.TrimRight(line, "\r\n")
		if newPassword == "" {
			return errors.New("password read from stdin is empty; use --clear-password to remove authentication")
		}
	}

	cfgFile := locations.Get(locations.ConfigFile)
	if _, err := os.Stat(cfgFile); err != nil {
		if os.IsNotExist(err) && runtime.GOOS == "windows" {
			const serviceCfg = `C:\SyncDS\Data\config.xml`
			if cfgFile != serviceCfg {
				if _, svcErr := os.Stat(serviceCfg); svcErr == nil {
					return fmt.Errorf("config file not found at %s (found Windows Service config at %s; re-run with --home=\"C:\\SyncDS\\Data\")", cfgFile, serviceCfg)
				}
			}
		}
		return fmt.Errorf("cannot read config file %s: %w", cfgFile, err)
	}

	certFile, keyFile := locations.Get(locations.CertFile), locations.Get(locations.KeyFile)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("cannot load device certificate %s: %w", certFile, err)
	}
	myID := protocol.NewDeviceID(cert.Certificate[0])

	cfg, _, err := config.Load(cfgFile, myID, events.NoopLogger)
	if err != nil {
		return fmt.Errorf("load config %s: %w", cfgFile, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go cfg.Serve(ctx)
	defer cancel()

	var modifyErr error
	waiter, err := cfg.Modify(func(cMut *config.Configuration) {
		if c.All || c.ClearPassword {
			cMut.GUI.User = ""
			cMut.GUI.Password = ""
			if cMut.GUI.AuthMode == config.AuthModeLDAP {
				cMut.GUI.AuthMode = config.AuthModeStatic
			}
		}
		if c.User != "" {
			cMut.GUI.User = c.User
		}
		if newPassword != "" {
			if err := cMut.GUI.SetPassword(newPassword); err != nil {
				modifyErr = fmt.Errorf("set GUI password: %w", err)
				return
			}
		}
		if c.All || c.ClearPIN {
			_ = cMut.GUI.SetQuickLockPIN("")
			_ = cMut.GUI.SetViewerLockPIN("")
			cMut.GUI.AutoLockMinutes = 0
		}
	})
	if err != nil {
		return fmt.Errorf("modify config: %w", err)
	}
	waiter.Wait()
	if modifyErr != nil {
		return modifyErr
	}
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("save config %s: %w", cfgFile, err)
	}

	fmt.Printf("Updated authentication settings in %s\n", cfgFile)
	if isSyncDSGUIReachable(cfg.GUI()) {
		if runtime.GOOS == "windows" {
			fmt.Println("Note: Sync DS appears to be running. Restart Sync DS (or run: sync-ds service stop ; sync-ds service start) for changes to take effect.")
		} else {
			fmt.Println("Note: Sync DS appears to be running. Restart Sync DS for changes to take effect.")
		}
	}
	return nil
}

func isSyncDSGUIReachable(gui config.GUIConfiguration) bool {
	if !gui.Enabled || gui.Network() != "tcp" || gui.Address() == "" {
		return false
	}
	scheme := "http"
	if gui.UseTLS() {
		scheme = "https"
	}
	client := &http.Client{
		Timeout: 400 * time.Millisecond,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // local health probe only
		},
	}
	resp, err := client.Get(fmt.Sprintf("%s://%s/rest/noauth/health", scheme, gui.Address()))
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
