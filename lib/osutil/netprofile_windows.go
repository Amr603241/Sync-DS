// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package osutil

import (
	"context"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	winDefaultMediaCostKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\NetworkList\DefaultMediaCost`
	winNetworkProfilesKey  = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\NetworkList\Profiles`
	winNLMCostFixed        = 2 // NLM_CONNECTION_COST_FIXED
	winNLMCategoryDomain   = 2 // NLM_NETWORK_CATEGORY_DOMAIN_AUTHENTICATED
)

func detectPlatformNetworkSnapshot(_ context.Context) NetworkSnapshot {
	ifaceName, privateLAN, meteredHint := inspectActiveInterfaces()

	metered := meteredHint
	domainJoined := false
	profileName := ""

	if costKey, err := registry.OpenKey(registry.LOCAL_MACHINE, winDefaultMediaCostKey, registry.QUERY_VALUE); err == nil {
		lowerIface := strings.ToLower(ifaceName)
		if strings.Contains(lowerIface, "wi-fi") || strings.Contains(lowerIface, "wifi") || strings.Contains(lowerIface, "wlan") {
			if v, _, err := costKey.GetIntegerValue("WiFi"); err == nil && v == winNLMCostFixed {
				metered = true
			}
		} else if lowerIface != "" {
			if v, _, err := costKey.GetIntegerValue("Ethernet"); err == nil && v == winNLMCostFixed {
				metered = true
			}
		}
		_ = costKey.Close()
	}

	if profilesKey, err := registry.OpenKey(registry.LOCAL_MACHINE, winNetworkProfilesKey, registry.ENUMERATE_SUB_KEYS); err == nil {
		if subKeys, err := profilesKey.ReadSubKeyNames(64); err == nil {
			for _, sk := range subKeys {
				pKey, pErr := registry.OpenKey(profilesKey, sk, registry.QUERY_VALUE)
				if pErr != nil {
					continue
				}
				cat, _, cErr := pKey.GetIntegerValue("Category")
				name, _, _ := pKey.GetStringValue("ProfileName")
				_ = pKey.Close()
				if cErr == nil && cat == winNLMCategoryDomain {
					domainJoined = true
					if profileName == "" {
						profileName = name
					}
					break
				}
			}
		}
		_ = profilesKey.Close()
	}

	return classifyNetworkHints(ifaceName, metered, domainJoined, privateLAN, profileName)
}
