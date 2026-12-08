// Copyright (C) 2014 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build !noupgrade && !ios

package upgrade

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/host"
	"github.com/syncthing/syncthing/internal/slogutil"
	"github.com/syncthing/syncthing/lib/build"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/signature"
	"github.com/syncthing/syncthing/lib/tlsutil"
)

const DisabledByCompilation = false

const (
	// Current binary size hovers around 10 MB. We give it some room to grow
	// and say that we never expect the binary to be larger than 64 MB.
	maxBinarySize = 64 << 20 // 64 MiB

	// The max expected size of the signature file.
	maxSignatureSize = 10 << 10 // 10 KiB

	// We set the same limit on the archive. The binary will compress and we
	// include some other stuff - currently the release archive size is
	// around 6 MB.
	maxArchiveSize = maxBinarySize

	// When looking through the archive for the binary and signature, stop
	// looking once we've searched this many files.
	maxArchiveMembers = 100

	// Archive reads, or metadata checks, that take longer than this will be
	// rejected.
	readTimeout = 30 * time.Minute

	// The limit on the size of metadata that we accept.
	maxMetadataSize = 10 << 20 // 10 MiB
)

var (
	osVersion       string
	githubAPIHost   = "api.github.com"
	githubWebOrigin = "https://github.com"

	testUpgradeURLMu            sync.RWMutex
	allowInsecureUpgradeURLTest bool
)

var allowedUpgradeHosts = map[string]struct{}{
	"api.github.com":                      {},
	"github.com":                          {},
	"objects.githubusercontent.com":       {},
	"release-assets.githubusercontent.com": {},
	"github-releases.githubusercontent.com": {},
}

// SetAllowInsecureUpgradeURLsForTest enables mock HTTP/localhost URLs strictly inside go test binaries.
func SetAllowInsecureUpgradeURLsForTest(allow bool) func() {
	base := strings.ToLower(filepath.Base(os.Args[0]))
	if !strings.HasSuffix(base, ".test") && !strings.HasSuffix(base, ".test.exe") {
		return func() {}
	}
	testUpgradeURLMu.Lock()
	prev := allowInsecureUpgradeURLTest
	allowInsecureUpgradeURLTest = allow
	testUpgradeURLMu.Unlock()
	return func() {
		testUpgradeURLMu.Lock()
		allowInsecureUpgradeURLTest = prev
		testUpgradeURLMu.Unlock()
	}
}

func isInsecureUpgradeAllowedForTest() bool {
	testUpgradeURLMu.RLock()
	defer testUpgradeURLMu.RUnlock()
	return allowInsecureUpgradeURLTest
}

func validateUpgradeURL(rawURL string, allowInsecure bool) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return err
	}
	if u.User != nil {
		return errors.New("upgrade URL must not contain userinfo")
	}
	if allowInsecure {
		if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
			return errors.New("upgrade URL must use http or https")
		}
		return nil
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("upgrade URL must use HTTPS")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || net.ParseIP(host) != nil {
		return fmt.Errorf("upgrade URL host %q is not an allowed release domain", host)
	}
	if _, ok := allowedUpgradeHosts[host]; !ok {
		return fmt.Errorf("upgrade URL host %q is not in the trusted release allowlist", host)
	}
	return nil
}

var ssrfSafeUpgradeClient = osutil.NewSSRFProtectedClient(readTimeout, func(u *url.URL) error {
	return validateUpgradeURL(u.String(), isInsecureUpgradeAllowedForTest())
})

var githubDownloadHrefRe = regexp.MustCompile(`href="([^"]*/releases/download/[^"]+)"`)

func init() {
	osVersion, _ = host.KernelVersion()
	osVersion = strings.TrimSpace(osVersion)
}

func upgradeClientGet(rawURL string) (*http.Response, context.CancelFunc, error) {
	allowInsecure := isInsecureUpgradeAllowedForTest()
	if err := validateUpgradeURL(rawURL, allowInsecure); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}

	req.Header.Set("User-Agent", build.UserAgent())
	if strings.Contains(rawURL, "api.github.com/") {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	if osVersion != "" {
		req.Header.Set("Syncthing-Os-Version", osVersion)
	}
	client := ssrfSafeUpgradeClient
	if allowInsecure {
		client = tlsutil.ShortLivedHTTPClient
	}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, cancel, nil
}

// FetchLatestReleases returns the latest releases. The "current" parameter
// is used for setting the User-Agent only.
func FetchLatestReleases(releasesURL, current string) []Release {
	resp, cancel, err := upgradeClientGet(releasesURL)
	if err != nil {
		slog.Warn("Failed to fetch latest release information", slogutil.Error(err))
		return nil
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if rels := fetchGitHubWebReleases(releasesURL); len(rels) > 0 {
			slog.Info("Fetched release metadata via GitHub web fallback after API rate limit", "status", resp.Status, "count", len(rels))
			return rels
		}
	}
	if resp.StatusCode > 299 {
		slog.Warn("Failed to fetch latest release information", slogutil.Error(resp.Status))
		return nil
	}

	var rels []Release
	err = json.NewDecoder(io.LimitReader(resp.Body, maxMetadataSize)).Decode(&rels)
	if err != nil {
		slog.Warn("Failed to decode latest release information", slogutil.Error(err))
	}

	return rels
}

func githubWebRepoBase(releasesURL string) (origin, repoBase string, ok bool) {
	u, err := url.Parse(releasesURL)
	if err != nil || !strings.EqualFold(u.Host, githubAPIHost) {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 4 || parts[0] != "repos" || parts[3] != "releases" || parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	origin = strings.TrimRight(githubWebOrigin, "/")
	return origin, origin + "/" + parts[1] + "/" + parts[2], true
}

func fetchGitHubWebReleases(releasesURL string) []Release {
	origin, repoBase, ok := githubWebRepoBase(releasesURL)
	if !ok {
		return nil
	}

	const maxFallbackReleases = 3
	latestTag := fetchGitHubLatestTag(repoBase)
	tags := fetchGitHubAtomTags(repoBase, maxFallbackReleases)
	if latestTag != "" {
		combined := make([]string, 0, len(tags)+1)
		seen := map[string]bool{latestTag: true}
		combined = append(combined, latestTag)
		for _, tag := range tags {
			if !seen[tag] {
				seen[tag] = true
				combined = append(combined, tag)
			}
		}
		if len(combined) > maxFallbackReleases {
			combined = combined[:maxFallbackReleases]
		}
		tags = combined
	}

	rels := make([]Release, 0, len(tags))
	for _, tag := range tags {
		assets := fetchGitHubExpandedAssets(origin, repoBase, tag)
		if len(assets) == 0 {
			continue
		}
		prerelease := isLikelyPrereleaseTag(tag)
		if latestTag != "" && tag == latestTag {
			prerelease = false
		}
		rels = append(rels, Release{
			Tag:        tag,
			Prerelease: prerelease,
			Assets:     assets,
		})
	}
	return rels
}

func fetchGitHubLatestTag(repoBase string) string {
	resp, cancel, err := upgradeClientGet(repoBase + "/releases/latest")
	if err != nil {
		return ""
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode > 299 || resp.Request == nil || resp.Request.URL == nil {
		return ""
	}
	const marker = "/releases/tag/"
	idx := strings.LastIndex(resp.Request.URL.Path, marker)
	if idx < 0 {
		return ""
	}
	return strings.Trim(resp.Request.URL.Path[idx+len(marker):], "/")
}

func fetchGitHubAtomTags(repoBase string, limit int) []string {
	resp, cancel, err := upgradeClientGet(repoBase + "/releases.atom")
	if err != nil {
		return nil
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode > 299 {
		return nil
	}

	var feed struct {
		Entries []struct {
			Links []struct {
				Rel  string `xml:"rel,attr"`
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, maxMetadataSize)).Decode(&feed); err != nil {
		return nil
	}

	const marker = "/releases/tag/"
	tags := make([]string, 0, min(len(feed.Entries), limit))
	seen := make(map[string]bool, limit)
	for _, entry := range feed.Entries {
		for _, link := range entry.Links {
			if link.Rel != "" && link.Rel != "alternate" {
				continue
			}
			idx := strings.LastIndex(link.Href, marker)
			if idx < 0 {
				continue
			}
			tag := strings.Trim(link.Href[idx+len(marker):], "/")
			if tag != "" && !seen[tag] {
				seen[tag] = true
				tags = append(tags, tag)
				if len(tags) >= limit {
					return tags
				}
			}
		}
	}
	return tags
}

func fetchGitHubExpandedAssets(origin, repoBase, tag string) []Asset {
	resp, cancel, err := upgradeClientGet(repoBase + "/releases/expanded_assets/" + url.PathEscape(tag))
	if err != nil {
		return nil
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode > 299 {
		return nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataSize))
	if err != nil {
		return nil
	}

	matches := githubDownloadHrefRe.FindAllSubmatch(body, -1)
	if len(matches) == 0 {
		return nil
	}

	tagSeg := "/releases/download/" + tag + "/"
	escapedSeg := "/releases/download/" + url.PathEscape(tag) + "/"
	assets := make([]Asset, 0, len(matches))
	seen := make(map[string]bool, len(matches))
	for _, m := range matches {
		href := html.UnescapeString(string(m[1]))
		if !strings.Contains(href, tagSeg) && !strings.Contains(href, escapedSeg) {
			continue
		}
		assetURL := href
		if strings.HasPrefix(href, "/") {
			assetURL = origin + href
		}
		name := path.Base(href)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		assets = append(assets, Asset{
			Name: name,
			URL:  assetURL,
		})
	}
	return assets
}

func isLikelyPrereleaseTag(tag string) bool {
	lower := strings.ToLower(tag)
	for _, marker := range []string{"-alpha", "-beta", "-rc", "-dev", "-pre", "-snapshot"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

type SortByRelease []Release

func (s SortByRelease) Len() int {
	return len(s)
}

func (s SortByRelease) Swap(i, j int) {
	s[i], s[j] = s[j], s[i]
}

func (s SortByRelease) Less(i, j int) bool {
	return CompareVersions(s[i].Tag, s[j].Tag) > 0
}

func LatestRelease(releasesURL, current string, upgradeToPreReleases bool) (Release, error) {
	rels := FetchLatestReleases(releasesURL, current)
	return SelectLatestRelease(rels, current, upgradeToPreReleases)
}

func SelectLatestRelease(rels []Release, current string, upgradeToPreReleases bool) (Release, error) {
	if len(rels) == 0 {
		return Release{}, ErrNoVersionToSelect
	}

	// Sort the releases, lowest version number first
	sort.Sort(sort.Reverse(SortByRelease(rels)))

	var selected Release
	for _, rel := range rels {
		if CompareVersions(rel.Tag, current) == MajorNewer {
			// We've found a new major version. That's fine, but if we've
			// already found a minor upgrade that is acceptable we should go
			// with that one first and then revisit in the future.
			if selected.Tag != "" && CompareVersions(selected.Tag, current) == Newer {
				return selected, nil
			}
		}

		if rel.Prerelease && !upgradeToPreReleases {
			l.Debugln("skipping pre-release", rel.Tag)
			continue
		}

		expectedReleases := releaseNames(rel.Tag)
	nextAsset:
		for _, asset := range rel.Assets {
			assetName := path.Base(asset.Name)
			// Check for the architecture
			for _, expRel := range expectedReleases {
				if strings.HasPrefix(assetName, expRel) {
					l.Debugln("selected", rel.Tag)
					selected = rel
					break nextAsset
				}
			}
		}
	}

	if selected.Tag == "" {
		return Release{}, ErrNoReleaseDownload
	}

	return selected, nil
}

// Upgrade to the given release, saving the previous binary with a ".old" extension.
func upgradeTo(binary string, rel Release) error {
	expectedReleases := releaseNames(rel.Tag)
	sumsAsset := findAssetByName(rel.Assets, "SHA256SUMS")

	for _, asset := range rel.Assets {
		assetName := path.Base(asset.Name)
		l.Debugln("considering release", assetName)
		if !isSupportedArchive(assetName) {
			continue
		}

		for _, expRel := range expectedReleases {
			if strings.HasPrefix(assetName, expRel) {
				var expectedSHA256 string
				if sumsAsset != nil {
					shaMap, err := fetchSHA256Sums(sumsAsset.URL)
					if err != nil {
						slog.Warn("Failed to fetch SHA256SUMS for release", slogutil.Error(err))
					} else {
						expectedSHA256 = shaMap[assetName]
					}
				}
				return upgradeToURLWithSHA(assetName, binary, asset.URL, expectedSHA256)
			}
		}
	}

	return ErrNoReleaseDownload
}

func isSupportedArchive(name string) bool {
	return strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz")
}

func findAssetByName(assets []Asset, name string) *Asset {
	for i := range assets {
		if path.Base(assets[i].Name) == name {
			return &assets[i]
		}
	}
	return nil
}

func upgradeHTTPGet(rawURL, accept string) (*http.Response, context.CancelFunc, error) {
	allowInsecure := isInsecureUpgradeAllowedForTest()
	if err := validateUpgradeURL(rawURL, allowInsecure); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if accept != "" {
		req.Header.Add("Accept", accept)
	}
	req.Header.Set("User-Agent", build.UserAgent())
	client := ssrfSafeUpgradeClient
	if allowInsecure {
		client = tlsutil.ShortLivedHTTPClient
	}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, cancel, nil
}

func fetchSHA256Sums(url string) (map[string]string, error) {
	resp, cancel, err := upgradeHTTPGet(url, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode > 299 {
		return nil, fmt.Errorf("HTTP %s fetching SHA256SUMS", resp.Status)
	}

	sums := make(map[string]string)
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxMetadataSize))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		file := path.Base(strings.TrimPrefix(fields[1], "*"))
		if len(hash) == 64 {
			sums[file] = hash
		}
	}
	return sums, scanner.Err()
}

// Upgrade to the given release, saving the previous binary with a ".old" extension.
func upgradeToURL(archiveName, binary string, url string) error {
	return upgradeToURLWithSHA(archiveName, binary, url, "")
}

func upgradeToURLWithSHA(archiveName, binary, url, expectedSHA256 string) error {
	fname, err := readRelease(archiveName, filepath.Dir(binary), url, expectedSHA256)
	if err != nil {
		return err
	}
	defer os.Remove(fname)

	backupPath, err := moveBinaryToBackup(binary)
	if err != nil {
		return err
	}
	if err := retryFileOp(4, 250*time.Millisecond, func() error {
		return os.Rename(fname, binary)
	}); err != nil {
		_ = retryFileOp(3, 150*time.Millisecond, func() error {
			return os.Rename(backupPath, binary)
		})
		return err
	}
	return nil
}

// cleanupStaleBackups removes unlocked prior upgrade backups so disk usage does not grow.
func cleanupStaleBackups(binary string) {
	matches, err := filepath.Glob(binary + ".old*")
	if err != nil {
		return
	}
	for _, m := range matches {
		if m == binary {
			continue
		}
		_ = os.Remove(m)
	}
}

// moveBinaryToBackup moves the running binary out of the way, falling back to a unique
// timestamped backup name when binary+".old" is still locked by another process (common on Windows).
func moveBinaryToBackup(binary string) (string, error) {
	cleanupStaleBackups(binary)

	old := binary + ".old"
	removeErr := retryFileOp(2, 100*time.Millisecond, func() error {
		err := os.Remove(old)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	})
	if removeErr == nil {
		if err := retryFileOp(4, 250*time.Millisecond, func() error {
			return os.Rename(binary, old)
		}); err == nil {
			return old, nil
		}
	}

	// binary+".old" could not be cleared (e.g. mapped by a lingering tray/child process)
	// or a rename collision occurred; move to a unique fallback backup path instead.
	var lastErr error
	ts := time.Now().UnixNano()
	for attempt := range 4 {
		fallback := fmt.Sprintf("%s.old.%d", binary, ts+int64(attempt))
		if _, statErr := os.Lstat(fallback); !os.IsNotExist(statErr) {
			continue
		}
		err := retryFileOp(4, 250*time.Millisecond, func() error {
			return os.Rename(binary, fallback)
		})
		if err == nil {
			return fallback, nil
		}
		lastErr = err
	}
	return "", lastErr
}

func retryFileOp(attempts int, delay time.Duration, op func() error) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := range attempts {
		lastErr = op()
		if lastErr == nil {
			return nil
		}
		if i < attempts-1 && delay > 0 {
			time.Sleep(delay)
		}
	}
	return lastErr
}

func readRelease(archiveName, dir, url, expectedSHA256 string) (string, error) {
	l.Debugf("loading %q", url)

	resp, cancel, err := upgradeHTTPGet(url, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode > 299 {
		return "", fmt.Errorf("HTTP %s downloading release archive", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxArchiveSize+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxArchiveSize {
		return "", fmt.Errorf("release archive exceeds maximum size of %d bytes", maxArchiveSize)
	}

	shaVerified := false
	if expectedSHA256 != "" {
		sum := sha256.Sum256(body)
		actual := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(actual), []byte(strings.ToLower(expectedSHA256))) != 1 {
			return "", fmt.Errorf("SHA256SUMS verification failed for %s", archiveName)
		}
		shaVerified = true
	}

	switch path.Ext(archiveName) {
	case ".zip":
		return readZipData(archiveName, dir, body, shaVerified)
	default:
		return readTarGzData(archiveName, dir, bytes.NewReader(body), shaVerified)
	}
}

func readTarGzData(archiveName, dir string, r io.Reader, shaVerified bool) (string, error) {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return "", err
	}

	tr := tar.NewReader(gr)

	var tempName string
	var sig []byte

	// Iterate through the files in the archive.
	for range maxArchiveMembers {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			// end of tar archive
			break
		}
		if err != nil {
			return "", err
		}
		if hdr.Size > maxBinarySize {
			// We don't even want to try processing or skipping over files
			// that are too large.
			break
		}

		err = archiveFileVisitor(dir, &tempName, &sig, hdr.Name, tr)
		if err != nil {
			return "", err
		}

		if tempName != "" && sig != nil {
			break
		}
	}

	if err := verifyUpgrade(archiveName, tempName, sig, shaVerified); err != nil {
		return "", err
	}

	return tempName, nil
}

func readZipData(archiveName, dir string, body []byte, shaVerified bool) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return "", err
	}

	var tempName string
	var sig []byte

	// Iterate through the files in the archive.
	i := 0
	for _, file := range archive.File {
		if i >= maxArchiveMembers {
			break
		}
		i++

		if file.UncompressedSize64 > maxBinarySize {
			// We don't even want to try processing or skipping over files
			// that are too large.
			break
		}

		inFile, err := file.Open()
		if err != nil {
			return "", err
		}

		err = archiveFileVisitor(dir, &tempName, &sig, file.Name, inFile)
		inFile.Close()
		if err != nil {
			return "", err
		}

		if tempName != "" && sig != nil {
			break
		}
	}

	if err := verifyUpgrade(archiveName, tempName, sig, shaVerified); err != nil {
		return "", err
	}

	return tempName, nil
}

// archiveFileVisitor is called for each file in an archive. It may set
// tempFile and signature.
func archiveFileVisitor(dir string, tempFile *string, signature *[]byte, archivePath string, filedata io.Reader) error {
	var err error
	filename := path.Base(archivePath)
	archiveDir := path.Dir(archivePath)
	l.Debugf("considering file %s", archivePath)
	switch filename {
	case "sync-ds", "sync-ds.exe", "syncthing", "syncthing.exe":
		archiveDirs := strings.Split(archiveDir, "/")
		if len(archiveDirs) > 1 {
			// Don't consider binaries found too deeply, as they may be
			// other things.
			return nil
		}
		// Prefer sync-ds binaries if an archive ever contains both.
		if *tempFile != "" && (filename == "syncthing" || filename == "syncthing.exe") {
			return nil
		}
		if *tempFile != "" {
			_ = os.Remove(*tempFile)
			*tempFile = ""
		}
		l.Debugf("found upgrade binary %s", archivePath)
		*tempFile, err = writeBinary(dir, io.LimitReader(filedata, maxBinarySize))
		if err != nil {
			return err
		}

	case "release.sig":
		l.Debugf("found signature %s", archivePath)
		*signature, err = io.ReadAll(io.LimitReader(filedata, maxSignatureSize))
		if err != nil {
			return err
		}
	}

	return nil
}

func verifyUpgrade(archiveName, tempName string, sig []byte, shaVerified bool) error {
	if tempName == "" {
		return errors.New("no upgrade found")
	}
	if sig == nil {
		if shaVerified && os.Getenv("STRELEASE_ALLOW_UNSIGNED") == "1" {
			l.Debugf("verified %s via SHA256SUMS (STRELEASE_ALLOW_UNSIGNED=1)", archiveName)
			return nil
		}
		_ = os.Remove(tempName)
		return errors.New("missing cryptographic release signature (release.sig)")
	}

	l.Debugf("checking signature\n%s", sig)

	fd, err := os.Open(tempName)
	if err != nil {
		return err
	}

	// Create a new reader that will serve reads from, in order:
	//
	// - the archive name ("sync-ds-windows-amd64-v1.0.0.zip")
	//   followed by a newline
	//
	// - the temp file contents
	//
	// We then verify the release signature against the contents of this
	// multireader. This ensures that it is not only a bonafide sync-ds
	// binary, but it is also of exactly the platform and version we expect.

	mr := io.MultiReader(strings.NewReader(archiveName+"\n"), fd)
	err = signature.Verify(SigningKey, sig, mr)
	fd.Close()

	if err != nil {
		os.Remove(tempName)
		return err
	}

	return nil
}

func writeBinary(dir string, inFile io.Reader) (filename string, err error) {
	// Write the binary to a temporary file.

	outFile, err := os.CreateTemp(dir, "sync-ds")
	if err != nil {
		return "", err
	}

	_, err = io.Copy(outFile, inFile)
	if err != nil {
		os.Remove(outFile.Name())
		return "", err
	}

	err = outFile.Close()
	if err != nil {
		os.Remove(outFile.Name())
		return "", err
	}

	err = os.Chmod(outFile.Name(), os.FileMode(0o755))
	if err != nil {
		os.Remove(outFile.Name())
		return "", err
	}

	return outFile.Name(), nil
}
