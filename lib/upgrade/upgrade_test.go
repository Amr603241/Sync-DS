// Copyright (C) 2014 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !noupgrade

package upgrade

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/build"
	"github.com/syncthing/syncthing/lib/signature"
)

var versions = []struct {
	a, b string
	r    Relation
}{
	{"0.1.2", "0.1.2", Equal},
	{"0.1.3", "0.1.2", Newer},
	{"0.1.1", "0.1.2", Older},
	{"0.3.0", "0.1.2", Newer},
	{"0.0.9", "0.1.2", Older},
	{"1.3.0", "1.1.2", Newer},
	{"1.0.9", "1.1.2", Older},
	{"2.3.0", "1.1.2", MajorNewer},
	{"1.0.9", "2.1.2", MajorOlder},
	{"1.1.2", "0.1.2", Newer},
	{"0.1.2", "1.1.2", Older},
	{"2.1.2", "0.1.2", MajorNewer},
	{"0.1.2", "2.1.2", MajorOlder},
	{"0.1.10", "0.1.9", Newer},
	{"0.10.0", "0.2.0", Newer},
	{"30.10.0", "4.9.0", MajorNewer},
	{"0.9.0-beta7", "0.9.0-beta6", Newer},
	{"0.9.0-beta7", "1.0.0-alpha", Older},
	{"1.0.0-alpha", "1.0.0-alpha.1", Older},
	{"1.0.0-alpha.1", "1.0.0-alpha.beta", Older},
	{"1.0.0-alpha.beta", "1.0.0-beta", Older},
	{"1.0.0-beta", "1.0.0-beta.2", Older},
	{"1.0.0-beta.2", "1.0.0-beta.11", Older},
	{"1.0.0-beta.11", "1.0.0-rc.1", Older},
	{"1.0.0-rc.1", "1.0.0", Older},
	{"1.0.0+45", "1.0.0+23-dev-foo", Equal},
	{"1.0.0-beta.23+45", "1.0.0-beta.23+23-dev-foo", Equal},
	{"1.0.0-beta.3+99", "1.0.0-beta.24+0", Older},

	{"v1.1.2", "1.1.2", Equal},
	{"v1.1.2", "V1.1.2", Equal},
	{"1.1.2", "V1.1.2", Equal},
}

func TestCompareVersions(t *testing.T) {
	for _, v := range versions {
		if r := CompareVersions(v.a, v.b); r != v.r {
			t.Errorf("compareVersions(%q, %q): %d != %d", v.a, v.b, r, v.r)
		}
	}
}

func TestErrorRelease(t *testing.T) {
	_, err := SelectLatestRelease(nil, "v0.11.0-beta", false)
	if err == nil {
		t.Error("Should return an error when no release were available")
	}
}

func TestSelectedRelease(t *testing.T) {
	testcases := []struct {
		current      string
		upgradeToPre bool
		candidates   []string
		selected     string
	}{
		// Within the same "major" (minor, in this case) select the newest
		{"v0.12.24", false, []string{"v0.12.23", "v0.12.24", "v0.12.25", "v0.12.26"}, "v0.12.26"},
		{"v0.12.24", false, []string{"v0.12.23", "v0.12.24", "v0.12.25", "v0.13.0"}, "v0.13.0"},
		{"v0.12.24", false, []string{"v0.12.23", "v0.12.24", "v0.12.25", "v1.0.0"}, "v1.0.0"},
		// Do no select beta versions when we are not allowed to
		{"v0.12.24", false, []string{"v0.12.26", "v0.12.27-beta.42"}, "v0.12.26"},
		{"v0.12.24-beta.0", false, []string{"v0.12.26", "v0.12.27-beta.42"}, "v0.12.26"},
		// Do select beta versions when we can
		{"v0.12.24", true, []string{"v0.12.26", "v0.12.27-beta.42"}, "v0.12.27-beta.42"},
		{"v0.12.24-beta.0", true, []string{"v0.12.26", "v0.12.27-beta.42"}, "v0.12.27-beta.42"},
		// Select the best within the current major when there is a minor upgrade available
		{"v0.12.24", false, []string{"v1.12.23", "v1.12.24", "v1.14.2", "v2.0.0"}, "v1.14.2"},
		{"v1.12.24", false, []string{"v1.12.23", "v1.12.24", "v1.14.2", "v2.0.0"}, "v1.14.2"},
		// Select the next major when we are at the best minor
		{"v0.12.25", true, []string{"v0.12.23", "v0.12.24", "v0.12.25", "v0.13.0"}, "v0.13.0"},
		{"v1.14.2", true, []string{"v0.12.23", "v0.12.24", "v1.14.2", "v2.0.0"}, "v2.0.0"},
	}

	for i, tc := range testcases {
		// Prepare a list of candidate releases
		var rels []Release
		for _, c := range tc.candidates {
			rels = append(rels, Release{
				Tag:        c,
				Prerelease: strings.Contains(c, "-"),
				Assets: []Asset{
					// There must be a matching asset or it will not get selected
					{Name: releaseNames(c)[0]},
				},
			})
		}

		// Check the selection
		sel, err := SelectLatestRelease(rels, tc.current, tc.upgradeToPre)
		if err != nil {
			t.Fatal("Unexpected error:", err)
		}
		if sel.Tag != tc.selected {
			t.Errorf("Test case %d: expected %s to be selected, but got %s", i, tc.selected, sel.Tag)
		}
	}
}

func TestSelectedReleaseMacOS(t *testing.T) {
	if !build.IsDarwin {
		t.Skip("macOS only")
	}

	// The alternatives that we expect should work
	assetNames := []string{
		fmt.Sprintf("sync-ds-macos-%s-v0.14.47.tar.gz", runtime.GOARCH),
		fmt.Sprintf("sync-ds-macosx-%s-v0.14.47.tar.gz", runtime.GOARCH),
		fmt.Sprintf("sync-ds-darwin-%s-v0.14.47.tar.gz", runtime.GOARCH),
	}

	for _, assetName := range assetNames {
		// Provide one release with the given asset name
		rels := []Release{
			{
				Tag:        "v0.14.47",
				Prerelease: false,
				Assets: []Asset{
					{Name: assetName},
				},
			},
		}

		// Check that it is selected and the asset is as expected
		sel, err := SelectLatestRelease(rels, "v0.14.46", false)
		if err != nil {
			t.Fatal("Unexpected error:", err)
		}
		if sel.Tag != "v0.14.47" {
			t.Error("wrong tag selected:", sel.Tag)
		}
		if sel.Assets[0].Name != assetName {
			t.Error("wrong asset selected:", sel.Assets[0].Name)
		}
	}
}

func TestReleaseNamesSyncDS(t *testing.T) {
	names := releaseNames("v2.1.8")
	if len(names) == 0 {
		t.Fatal("expected at least one release name prefix")
	}
	if !strings.HasPrefix(names[0], "sync-ds-") {
		t.Fatalf("expected sync-ds- prefix, got %q", names[0])
	}
}

func TestUpgradeVerificationModes(t *testing.T) {
	defer SetAllowInsecureUpgradeURLsForTest(true)()
	privKey, pubKey, err := signature.GenerateKeys()
	if err != nil {
		t.Fatal(err)
	}
	prevKey := SigningKey
	SigningKey = pubKey
	t.Cleanup(func() { SigningKey = prevKey })

	tag := "v2.9.0"
	assetName := releaseNames(tag)[0] + "zip"
	binName := "sync-ds"
	if runtime.GOOS == "windows" {
		binName = "sync-ds.exe"
	}
	newBinary := []byte("new-sync-ds-binary-payload")

	buildTestZip := func(withSig bool, tamperSig bool) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("bundle/" + binName)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(newBinary)
		if withSig {
			sig, err := signature.Sign(privKey, bytes.NewReader(append([]byte(assetName+"\n"), newBinary...)))
			if err != nil {
				t.Fatal(err)
			}
			if tamperSig {
				sig = bytes.Replace(sig, []byte("A"), []byte("B"), 1)
			}
			sw, err := zw.Create("bundle/release.sig")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = sw.Write(sig)
		}
		_ = zw.Close()
		return buf.Bytes()
	}

	makeHash := func(b []byte) string {
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}

	cases := []struct {
		name     string
		withSig  bool
		tamper   bool
		withSums bool
		badSums  bool
		wantErr  bool
	}{
		{name: "signed_and_checksummed", withSig: true, withSums: true, wantErr: false},
		{name: "checksum_only_when_unsigned_rejected", withSig: false, withSums: true, wantErr: true},
		{name: "unsigned_without_checksums_rejected", withSig: false, withSums: false, wantErr: true},
		{name: "tampered_signature_rejected", withSig: true, tamper: true, withSums: true, wantErr: true},
		{name: "mismatched_checksum_rejected", withSig: true, withSums: true, badSums: true, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zipBytes := buildTestZip(tc.withSig, tc.tamper)
			sumHex := makeHash(zipBytes)
			if tc.badSums {
				sumHex = strings.Repeat("0", 64)
			}

			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/releases":
					assets := []Asset{{Name: assetName, URL: srv.URL + "/asset.zip"}}
					if tc.withSums {
						assets = append(assets, Asset{Name: "SHA256SUMS", URL: srv.URL + "/SHA256SUMS"})
					}
					_ = json.NewEncoder(w).Encode([]Release{{Tag: tag, Assets: assets}})
				case "/asset.zip":
					_, _ = w.Write(zipBytes)
				case "/SHA256SUMS":
					fmt.Fprintf(w, "%s  %s\n", sumHex, assetName)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			rel, err := LatestRelease(srv.URL+"/releases", "v2.0.0", false)
			if err != nil {
				t.Fatalf("LatestRelease: %v", err)
			}

			targetDir := t.TempDir()
			binPath := filepath.Join(targetDir, binName)
			if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
				t.Fatal(err)
			}

			err = upgradeTo(binPath, rel)
			if (err != nil) != tc.wantErr {
				t.Fatalf("upgradeTo error = %v, wantErr = %v", err, tc.wantErr)
			}
			if !tc.wantErr {
				got, err := os.ReadFile(binPath)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, newBinary) {
					t.Fatalf("binary content mismatch: got %q, want %q", got, newBinary)
				}
			}
		})
	}
}

func TestRetryFileOp(t *testing.T) {
	t.Parallel()
	attempts := 0
	err := retryFileOp(3, 1, func() error {
		attempts++
		if attempts < 3 {
			return os.ErrPermission
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected eventual success, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}

	failAttempts := 0
	err = retryFileOp(2, 1, func() error {
		failAttempts++
		return os.ErrExist
	})
	if err == nil || failAttempts != 2 {
		t.Fatalf("expected bounded failure after 2 attempts, got attempts=%d err=%v", failAttempts, err)
	}
}

func TestGitHubWebRepoBase(t *testing.T) {
	origin, repoBase, ok := githubWebRepoBase("https://api.github.com/repos/Amr603241/Sync-DS/releases")
	if !ok || origin != "https://github.com" || repoBase != "https://github.com/Amr603241/Sync-DS" {
		t.Fatalf("unexpected parse result: origin=%q repoBase=%q ok=%v", origin, repoBase, ok)
	}
	if _, _, ok := githubWebRepoBase("https://upgrades.example.com/releases"); ok {
		t.Fatal("expected non-GitHub URL to be ignored")
	}
}

func TestGitHubWebFallbackOnRateLimit(t *testing.T) {
	defer SetAllowInsecureUpgradeURLsForTest(true)()
	tag := "v3.0.1-ds.1"
	assetName := releaseNames(tag)[0]
	if runtime.GOOS == "windows" {
		assetName += ".zip"
	} else {
		assetName += ".tar.gz"
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Amr603241/Sync-DS/releases":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		case "/Amr603241/Sync-DS/releases/latest":
			http.Redirect(w, r, "/Amr603241/Sync-DS/releases/tag/"+tag, http.StatusFound)
		case "/Amr603241/Sync-DS/releases/tag/" + tag:
			w.WriteHeader(http.StatusOK)
		case "/Amr603241/Sync-DS/releases.atom":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><link rel="alternate" type="text/html" href="%s/Amr603241/Sync-DS/releases/tag/%s"/></entry>
  <entry><link rel="alternate" type="text/html" href="%s/Amr603241/Sync-DS/releases/tag/v3.0.0-ds.1"/></entry>
</feed>`, srv.URL, tag, srv.URL)
		case "/Amr603241/Sync-DS/releases/expanded_assets/" + tag:
			_, _ = fmt.Fprintf(w, `<ul>
  <li><a href="/Amr603241/Sync-DS/releases/download/%s/SHA256SUMS">SHA256SUMS</a></li>
  <li><a href="/Amr603241/Sync-DS/releases/download/%s/%s">%s</a></li>
</ul>`, tag, tag, assetName, assetName)
		case "/Amr603241/Sync-DS/releases/expanded_assets/v3.0.0-ds.1":
			_, _ = fmt.Fprintf(w, `<ul><li><a href="/Amr603241/Sync-DS/releases/download/v3.0.0-ds.1/sync-ds-linux-amd64-v3.0.0-ds.1.tar.gz">bin</a></li></ul>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origHost := githubAPIHost
	origOrigin := githubWebOrigin
	githubAPIHost = srv.Listener.Addr().String()
	githubWebOrigin = srv.URL
	defer func() {
		githubAPIHost = origHost
		githubWebOrigin = origOrigin
	}()

	rel, err := LatestRelease(srv.URL+"/repos/Amr603241/Sync-DS/releases", "v3.0.0-ds.1", false)
	if err != nil {
		t.Fatalf("LatestRelease with GitHub web fallback failed: %v", err)
	}
	if rel.Tag != tag {
		t.Fatalf("expected tag %q, got %q", tag, rel.Tag)
	}
	if rel.Prerelease {
		t.Fatal("expected latest fallback release not to be flagged as prerelease")
	}
	if sums := findAssetByName(rel.Assets, "SHA256SUMS"); sums == nil || sums.URL != srv.URL+"/Amr603241/Sync-DS/releases/download/"+tag+"/SHA256SUMS" {
		t.Fatalf("unexpected SHA256SUMS asset: %+v", sums)
	}
	if pkg := findAssetByName(rel.Assets, assetName); pkg == nil || pkg.URL != srv.URL+"/Amr603241/Sync-DS/releases/download/"+tag+"/"+assetName {
		t.Fatalf("unexpected binary asset %q: %+v", assetName, pkg)
	}
}

func TestUpgradeWithLockedOldBackup(t *testing.T) {
	defer SetAllowInsecureUpgradeURLsForTest(true)()
	privKey, pubKey, err := signature.GenerateKeys()
	if err != nil {
		t.Fatal(err)
	}
	prevKey := SigningKey
	SigningKey = pubKey
	t.Cleanup(func() { SigningKey = prevKey })

	tag := "v4.1.1-ds.1"
	assetName := releaseNames(tag)[0] + "zip"
	binName := "sync-ds"
	if runtime.GOOS == "windows" {
		binName = "sync-ds.exe"
	}
	newBinary := []byte("upgraded-sync-ds-binary-payload")

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("bundle/" + binName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(newBinary)
	sig, err := signature.Sign(privKey, bytes.NewReader(append([]byte(assetName+"\n"), newBinary...)))
	if err != nil {
		t.Fatal(err)
	}
	sw, err := zw.Create("bundle/release.sig")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sw.Write(sig)
	_ = zw.Close()

	zipBytes := buf.Bytes()
	sum := sha256.Sum256(zipBytes)
	sumHex := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_ = json.NewEncoder(w).Encode([]Release{{
				Tag: tag,
				Assets: []Asset{
					{Name: assetName, URL: srv.URL + "/asset.zip"},
					{Name: "SHA256SUMS", URL: srv.URL + "/SHA256SUMS"},
				},
			}})
		case "/asset.zip":
			_, _ = w.Write(zipBytes)
		case "/SHA256SUMS":
			fmt.Fprintf(w, "%s  %s\n", sumHex, assetName)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rel, err := LatestRelease(srv.URL+"/releases", "v4.1.0-ds.1", false)
	if err != nil {
		t.Fatalf("LatestRelease: %v", err)
	}

	targetDir := t.TempDir()
	binPath := filepath.Join(targetDir, binName)
	if err := os.WriteFile(binPath, []byte("current-running-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Simulate an older .old backup locked by an already-running child/tray process.
	lockedOld := binPath + ".old"
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(lockedOld, []byte("locked-old-image"), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(lockedOld)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
	} else {
		// On POSIX an open file can be unlinked/renamed over; simulate non-removable .old via a non-empty directory.
		if err := os.MkdirAll(filepath.Join(lockedOld, "lock"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := upgradeTo(binPath, rel); err != nil {
		t.Fatalf("upgradeTo failed while .old was locked: %v", err)
	}

	got, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, newBinary) {
		t.Fatalf("binary content mismatch: got %q, want %q", got, newBinary)
	}

	backups, err := filepath.Glob(binPath + ".old.*")
	if err != nil || len(backups) == 0 {
		t.Fatalf("expected fallback timestamped backup file %s.old.*, got %v (err=%v)", binPath, backups, err)
	}
}

func TestValidateUpgradeURLPolicy(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"http://api.github.com/repos/Amr603241/Sync-DS/releases",
		"https://127.0.0.1/releases",
		"https://169.254.169.254/latest/meta-data",
		"https://evil.example.com/releases",
	} {
		if err := validateUpgradeURL(bad, false); err == nil {
			t.Fatalf("expected validateUpgradeURL(%q) to fail", bad)
		}
	}
	for _, good := range []string{
		"https://api.github.com/repos/Amr603241/Sync-DS/releases",
		"https://github.com/Amr603241/Sync-DS/releases/download/v4.1.1-ds.1/sync-ds-windows-amd64-v4.1.1-ds.1.zip",
		"https://objects.githubusercontent.com/github-production-release-asset/123",
	} {
		if err := validateUpgradeURL(good, false); err != nil {
			t.Fatalf("expected validateUpgradeURL(%q) to succeed, got %v", good, err)
		}
	}
}

func TestVerifyUpgradeCases(t *testing.T) {
	privKey, pubKey, err := signature.GenerateKeys()
	if err != nil {
		t.Fatal(err)
	}
	prevKey := SigningKey
	SigningKey = pubKey
	t.Cleanup(func() { SigningKey = prevKey })

	archiveName := "sync-ds-windows-amd64-v6.0.0-ds.1.zip"
	binBytes := []byte("sync-ds-binary-payload-v6")
	sig, err := signature.Sign(privKey, io.MultiReader(strings.NewReader(archiveName+"\n"), bytes.NewReader(binBytes)))
	if err != nil {
		t.Fatal(err)
	}

	writeTemp := func(t *testing.T) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "sync-ds-bin")
		if err := os.WriteFile(p, binBytes, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. Valid signature passes even if shaVerified is false
	if err := verifyUpgrade(archiveName, writeTemp(t), sig, false); err != nil {
		t.Fatalf("expected valid signature to pass, got %v", err)
	}

	// 2. Forged signature MUST fail even if shaVerified is true
	forgedSig := bytes.Replace(sig, []byte("A"), []byte("B"), 1)
	if bytes.Equal(forgedSig, sig) {
		forgedSig = append(bytes.Clone(sig), 'X')
	}
	if err := verifyUpgrade(archiveName, writeTemp(t), forgedSig, true); err == nil {
		t.Fatalf("expected forged signature to fail even with shaVerified=true")
	}

	// 3. Missing signature (nil) + shaVerified=true MUST fail by default
	t.Setenv("STRELEASE_ALLOW_UNSIGNED", "")
	if err := verifyUpgrade(archiveName, writeTemp(t), nil, true); err == nil {
		t.Fatalf("expected nil sig + shaVerified=true to fail without STRELEASE_ALLOW_UNSIGNED=1")
	}

	// 4. Missing signature (nil) + shaVerified=true passes only with STRELEASE_ALLOW_UNSIGNED=1
	t.Setenv("STRELEASE_ALLOW_UNSIGNED", "1")
	if err := verifyUpgrade(archiveName, writeTemp(t), nil, true); err != nil {
		t.Fatalf("expected nil sig + shaVerified=true to pass with STRELEASE_ALLOW_UNSIGNED=1, got %v", err)
	}

	// 5. Missing signature (nil) + shaVerified=false MUST fail even with STRELEASE_ALLOW_UNSIGNED=1
	if err := verifyUpgrade(archiveName, writeTemp(t), nil, false); err == nil {
		t.Fatalf("expected nil sig + shaVerified=false to fail")
	}
}

func TestFetchSHA256SumsSSRFAllowlist(t *testing.T) {
	t.Parallel()
	for _, badURL := range []string{
		"http://github.com/Amr603241/Sync-DS/releases/download/v1.0.0/SHA256SUMS",
		"https://evil.example.com/SHA256SUMS",
		"http://169.254.169.254/latest/meta-data/",
	} {
		if _, err := fetchSHA256Sums(badURL); err == nil {
			t.Fatalf("expected SSRF/allowlist rejection for %s", badURL)
		}
	}
}
