// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package osutil

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var cgnatCIDR = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("100.64.0.0/10")
	return n
}()

// IsRestrictedIP returns true if ip belongs to loopback, RFC1918 private,
// CGNAT (100.64.0.0/10), link-local (including cloud metadata 169.254.169.254),
// multicast, or unspecified address ranges.
func IsRestrictedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if cgnatCIDR != nil && cgnatCIDR.Contains(ip) {
		return true
	}
	return false
}

// PublicOnlyDialerControl blocks outbound TCP/UDP connections to restricted IPs
// after DNS resolution, preventing SSRF and DNS rebinding attacks.
func PublicOnlyDialerControl(_ string, address string, _ syscall.RawConn) error {
	host := strings.TrimSpace(address)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if zoneIdx := strings.IndexByte(host, '%'); zoneIdx != -1 {
		host = host[:zoneIdx]
	}
	ip := net.ParseIP(host)
	if IsRestrictedIP(ip) {
		return fmt.Errorf("outbound connection to restricted address %q blocked", host)
	}
	return nil
}

// ValidatePublicHost resolves host when it is a literal IP (or localhost) and
// rejects restricted/private addresses before dialing.
func ValidatePublicHost(host string) error {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
		return fmt.Errorf("restricted hostname %q is not allowed", host)
	}
	if ip := net.ParseIP(h); ip != nil && IsRestrictedIP(ip) {
		return fmt.Errorf("restricted IP address %q is not allowed", host)
	}
	return nil
}

// NewSSRFProtectedClient returns an HTTP client whose transport blocks connections
// to loopback, private, and link-local/metadata IPs (including across redirects).
func NewSSRFProtectedClient(timeout time.Duration, checkRedirectURL func(*url.URL) error) *http.Client {
	baseTransport, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok {
		tr = baseTransport.Clone()
	} else {
		tr = &http.Transport{}
	}
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   PublicOnlyDialerControl,
	}
	tr.DialContext = dialer.DialContext

	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if checkRedirectURL != nil {
				if err := checkRedirectURL(req.URL); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
