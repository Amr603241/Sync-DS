// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

// Package backup implements secure export, validation, atomic restoration,
// and local snapshot retention for Syncthing configuration and device identity.
package backup

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/locations"
	"github.com/syncthing/syncthing/lib/osutil"
	"github.com/syncthing/syncthing/lib/protocol"
)

const (
	// MaxBundleSize limits uploaded or read backup archives to 16 MiB.
	MaxBundleSize = 16 << 20
	// MaxEntrySize limits individual extracted files inside a backup archive to 8 MiB.
	MaxEntrySize = 8 << 20

	ManifestFilename = "manifest.json"
	FormatVersion    = 1
)

const (
	fileConfigXML = "config.xml"
	fileCertPEM   = "cert.pem"
	fileKeyPEM    = "key.pem"
	fileHTTPSCert = "https-cert.pem"
	fileHTTPSKey  = "https-key.pem"
)

var allowedBundleFiles = map[string]bool{
	ManifestFilename: true,
	fileConfigXML:    true,
	fileCertPEM:      true,
	fileKeyPEM:       true,
	fileHTTPSCert:    true,
	fileHTTPSKey:     true,
}

var (
	ErrBundleTooLarge      = errors.New("backup bundle exceeds maximum allowed size")
	ErrInvalidBundle       = errors.New("invalid backup bundle")
	ErrChecksumMismatch    = errors.New("backup file checksum verification failed")
	ErrInvalidIdentityPair = errors.New("certificate and private key do not match or are invalid")
)

// ConfigPaths locates the configuration and identity files managed by backup operations.
type ConfigPaths struct {
	ConfigFile    string
	CertFile      string
	KeyFile       string
	HTTPSCertFile string
	HTTPSKeyFile  string
}

// DefaultConfigPaths resolves paths from Syncthing's active locations registry.
func DefaultConfigPaths() ConfigPaths {
	return ConfigPaths{
		ConfigFile:    locations.Get(locations.ConfigFile),
		CertFile:      locations.Get(locations.CertFile),
		KeyFile:       locations.Get(locations.KeyFile),
		HTTPSCertFile: locations.Get(locations.HTTPSCertFile),
		HTTPSKeyFile:  locations.Get(locations.HTTPSKeyFile),
	}
}

// ConfigPathsFromDir returns standard Syncthing configuration and key paths inside dir.
func ConfigPathsFromDir(dir string) ConfigPaths {
	return ConfigPaths{
		ConfigFile:    filepath.Join(dir, fileConfigXML),
		CertFile:      filepath.Join(dir, fileCertPEM),
		KeyFile:       filepath.Join(dir, fileKeyPEM),
		HTTPSCertFile: filepath.Join(dir, fileHTTPSCert),
		HTTPSKeyFile:  filepath.Join(dir, fileHTTPSKey),
	}
}

func (p ConfigPaths) coreFilesExist() bool {
	for _, path := range []string{p.ConfigFile, p.CertFile, p.KeyFile} {
		if path == "" {
			return false
		}
		if _, err := os.Stat(path); err != nil {
			return false
		}
	}
	return true
}

// FileChecksum stores integrity metadata for a single file in a backup archive.
type FileChecksum struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest describes the contents and identity metadata of a backup archive.
type Manifest struct {
	FormatVersion    int                     `json:"formatVersion"`
	CreatedAt        time.Time               `json:"createdAt"`
	SyncthingVersion string                  `json:"syncthingVersion,omitempty"`
	DeviceID         string                  `json:"deviceID"`
	Reason           string                  `json:"reason,omitempty"`
	IncludesHTTPS    bool                    `json:"includesHttps"`
	Files            map[string]FileChecksum `json:"files"`
}

// ExportOptions configures backup archive generation.
type ExportOptions struct {
	IncludeHTTPS     bool
	Passphrase       string
	SyncthingVersion string
	Reason           string
}

// InspectedBundle contains validated files and metadata parsed from a backup archive.
type InspectedBundle struct {
	Manifest      Manifest
	DeviceID      protocol.DeviceID
	IncludesHTTPS bool
	Encrypted     bool
	Files         map[string][]byte
}

// RestoreResult summarizes what was validated and written to disk during a restore.
type RestoreResult struct {
	DeviceID          string   `json:"deviceID"`
	RestoredFiles     []string `json:"restoredFiles"`
	IncludesHTTPS     bool     `json:"includesHttps"`
	PreRestoreBackup  string   `json:"preRestoreBackup,omitempty"`
	Encrypted         bool     `json:"encrypted"`
	RestartRequired   bool     `json:"restartRequired"`
	SyncthingVersion  string   `json:"syncthingVersion,omitempty"`
}

// SnapshotInfo describes a locally stored automatic or manual backup snapshot.
type SnapshotInfo struct {
	Name          string    `json:"name"`
	CreatedAt     time.Time `json:"createdAt"`
	SizeBytes     int64     `json:"sizeBytes"`
	DeviceID      string    `json:"deviceID,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	IncludesHTTPS bool      `json:"includesHttps"`
}

// ExportBundle reads Syncthing's configuration and identity files, verifies keypair integrity,
// packages them with a SHA-256 manifest, and optionally encrypts the archive with a passphrase.
func ExportBundle(paths ConfigPaths, opts ExportOptions) ([]byte, string, Manifest, error) {
	if paths.ConfigFile == "" || paths.CertFile == "" || paths.KeyFile == "" {
		return nil, "", Manifest{}, fmt.Errorf("%w: configuration and key paths must be specified", ErrInvalidBundle)
	}

	configBytes, err := readBoundedFile(paths.ConfigFile, MaxEntrySize)
	if err != nil {
		return nil, "", Manifest{}, fmt.Errorf("read config.xml: %w", err)
	}
	certBytes, err := readBoundedFile(paths.CertFile, MaxEntrySize)
	if err != nil {
		return nil, "", Manifest{}, fmt.Errorf("read cert.pem: %w", err)
	}
	keyBytes, err := readBoundedFile(paths.KeyFile, MaxEntrySize)
	if err != nil {
		return nil, "", Manifest{}, fmt.Errorf("read key.pem: %w", err)
	}

	cert, err := tls.X509KeyPair(certBytes, keyBytes)
	if err != nil || len(cert.Certificate) == 0 {
		return nil, "", Manifest{}, fmt.Errorf("%w: %v", ErrInvalidIdentityPair, err)
	}
	deviceID := protocol.NewDeviceID(cert.Certificate[0])

	if _, _, err := config.ReadXML(bytes.NewReader(configBytes), deviceID); err != nil {
		return nil, "", Manifest{}, fmt.Errorf("validate config.xml: %w", err)
	}

	fileData := map[string][]byte{
		fileConfigXML: configBytes,
		fileCertPEM:   certBytes,
		fileKeyPEM:    keyBytes,
	}

	includesHTTPS := false
	if opts.IncludeHTTPS && paths.HTTPSCertFile != "" && paths.HTTPSKeyFile != "" {
		httpsCert, errC := readBoundedFile(paths.HTTPSCertFile, MaxEntrySize)
		httpsKey, errK := readBoundedFile(paths.HTTPSKeyFile, MaxEntrySize)
		if errC == nil && errK == nil {
			if _, err := tls.X509KeyPair(httpsCert, httpsKey); err != nil {
				return nil, "", Manifest{}, fmt.Errorf("invalid HTTPS certificate pair: %w", err)
			}
			fileData[fileHTTPSCert] = httpsCert
			fileData[fileHTTPSKey] = httpsKey
			includesHTTPS = true
		} else if !errors.Is(errC, os.ErrNotExist) && errC != nil {
			return nil, "", Manifest{}, fmt.Errorf("read https-cert.pem: %w", errC)
		} else if !errors.Is(errK, os.ErrNotExist) && errK != nil {
			return nil, "", Manifest{}, fmt.Errorf("read https-key.pem: %w", errK)
		}
	}

	now := time.Now().UTC()
	manifest := Manifest{
		FormatVersion:    FormatVersion,
		CreatedAt:        now,
		SyncthingVersion: opts.SyncthingVersion,
		DeviceID:         deviceID.String(),
		Reason:           opts.Reason,
		IncludesHTTPS:    includesHTTPS,
		Files:            make(map[string]FileChecksum, len(fileData)),
	}

	names := make([]string, 0, len(fileData))
	for name, content := range fileData {
		names = append(names, name)
		manifest.Files[name] = FileChecksum{
			SHA256: sha256Hex(content),
			Size:   int64(len(content)),
		}
	}
	sort.Strings(names)

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, "", Manifest{}, fmt.Errorf("marshal manifest: %w", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := writeZipEntry(zw, ManifestFilename, manifestBytes, now); err != nil {
		_ = zw.Close()
		return nil, "", Manifest{}, err
	}
	for _, name := range names {
		if err := writeZipEntry(zw, name, fileData[name], now); err != nil {
			_ = zw.Close()
			return nil, "", Manifest{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", Manifest{}, fmt.Errorf("finalize backup zip: %w", err)
	}

	payload := buf.Bytes()
	ext := ".zip"
	if opts.Passphrase != "" {
		payload, err = EncryptBundle(payload, opts.Passphrase)
		if err != nil {
			return nil, "", Manifest{}, err
		}
		ext = ".stbackup"
	}

	shortID := deviceID.Short().String()
	filename := fmt.Sprintf("syncthing-backup-%s-%s%s", shortID, now.Format("20060102-150405"), ext)
	return payload, filename, manifest, nil
}

// InspectBundle decrypts (if encrypted), extracts in memory, verifies allowlisted filenames,
// checks manifest SHA-256 digests, validates the X.509 identity keypair, and validates config.xml.
// It never writes anything to disk.
func InspectBundle(data []byte, passphrase string) (*InspectedBundle, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: empty backup payload", ErrInvalidBundle)
	}
	if len(data) > MaxBundleSize {
		return nil, fmt.Errorf("%w: %d bytes (max %d)", ErrBundleTooLarge, len(data), MaxBundleSize)
	}

	encrypted := IsEncrypted(data)
	zipData := data
	if encrypted {
		var err error
		zipData, err = DecryptBundle(data, passphrase)
		if err != nil {
			return nil, err
		}
		if len(zipData) > MaxBundleSize {
			return nil, fmt.Errorf("%w: decrypted archive exceeds %d bytes", ErrBundleTooLarge, MaxBundleSize)
		}
	}

	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, fmt.Errorf("%w: open zip: %v", ErrInvalidBundle, err)
	}

	extracted := make(map[string][]byte, len(allowedBundleFiles))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			return nil, fmt.Errorf("%w: directories are not permitted (%s)", ErrInvalidBundle, f.Name)
		}
		if !isSafeAllowlistedName(f.Name) {
			return nil, fmt.Errorf("%w: disallowed archive entry %q", ErrInvalidBundle, f.Name)
		}
		if _, dup := extracted[f.Name]; dup {
			return nil, fmt.Errorf("%w: duplicate archive entry %q", ErrInvalidBundle, f.Name)
		}
		if f.UncompressedSize64 > MaxEntrySize {
			return nil, fmt.Errorf("%w: entry %q exceeds maximum file size", ErrBundleTooLarge, f.Name)
		}

		content, err := readZipEntry(f)
		if err != nil {
			return nil, err
		}
		extracted[f.Name] = content
	}

	manifestRaw, ok := extracted[ManifestFilename]
	if !ok {
		return nil, fmt.Errorf("%w: missing %s", ErrInvalidBundle, ManifestFilename)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return nil, fmt.Errorf("%w: parse %s: %v", ErrInvalidBundle, ManifestFilename, err)
	}
	if manifest.FormatVersion != FormatVersion {
		return nil, fmt.Errorf("%w: unsupported manifest version %d", ErrInvalidBundle, manifest.FormatVersion)
	}

	for _, req := range []string{fileConfigXML, fileCertPEM, fileKeyPEM} {
		if _, exists := extracted[req]; !exists {
			return nil, fmt.Errorf("%w: missing required file %s", ErrInvalidBundle, req)
		}
		if _, listed := manifest.Files[req]; !listed {
			return nil, fmt.Errorf("%w: manifest missing entry for %s", ErrInvalidBundle, req)
		}
	}

	for name, expected := range manifest.Files {
		if !allowedBundleFiles[name] || name == ManifestFilename {
			return nil, fmt.Errorf("%w: manifest contains disallowed file %q", ErrInvalidBundle, name)
		}
		actualBytes, exists := extracted[name]
		if !exists {
			return nil, fmt.Errorf("%w: manifest lists %s which is absent from archive", ErrInvalidBundle, name)
		}
		if int64(len(actualBytes)) != expected.Size || !strings.EqualFold(sha256Hex(actualBytes), expected.SHA256) {
			return nil, fmt.Errorf("%w: %s", ErrChecksumMismatch, name)
		}
	}

	for name := range extracted {
		if name == ManifestFilename {
			continue
		}
		if _, listed := manifest.Files[name]; !listed {
			return nil, fmt.Errorf("%w: archive contains unlisted file %s", ErrInvalidBundle, name)
		}
	}

	_, hasHTTPSCert := extracted[fileHTTPSCert]
	_, hasHTTPSKey := extracted[fileHTTPSKey]
	if hasHTTPSCert != hasHTTPSKey {
		return nil, fmt.Errorf("%w: %s and %s must be bundled together", ErrInvalidBundle, fileHTTPSCert, fileHTTPSKey)
	}
	if hasHTTPSCert {
		if _, err := tls.X509KeyPair(extracted[fileHTTPSCert], extracted[fileHTTPSKey]); err != nil {
			return nil, fmt.Errorf("%w: invalid HTTPS certificate pair: %v", ErrInvalidBundle, err)
		}
	}

	cert, err := tls.X509KeyPair(extracted[fileCertPEM], extracted[fileKeyPEM])
	if err != nil || len(cert.Certificate) == 0 {
		return nil, fmt.Errorf("%w: %v", ErrInvalidIdentityPair, err)
	}
	deviceID := protocol.NewDeviceID(cert.Certificate[0])
	if manifest.DeviceID != "" && manifest.DeviceID != deviceID.String() {
		return nil, fmt.Errorf("%w: manifest device ID %s does not match certificate %s", ErrInvalidIdentityPair, manifest.DeviceID, deviceID.String())
	}

	if _, _, err := config.ReadXML(bytes.NewReader(extracted[fileConfigXML]), deviceID); err != nil {
		return nil, fmt.Errorf("%w: invalid config.xml: %v", ErrInvalidBundle, err)
	}

	return &InspectedBundle{
		Manifest:      manifest,
		DeviceID:      deviceID,
		IncludesHTTPS: hasHTTPSCert && hasHTTPSKey,
		Encrypted:     encrypted,
		Files:         extracted,
	}, nil
}

// RestoreBundle validates the backup bundle completely in memory, creates a pre-restore safety
// snapshot if valid files currently exist at paths (when snapMgr is provided), and atomically
// writes the restored files with restrictive permissions.
func RestoreBundle(data []byte, passphrase string, paths ConfigPaths, snapMgr *SnapshotManager) (RestoreResult, error) {
	if paths.ConfigFile == "" || paths.CertFile == "" || paths.KeyFile == "" {
		return RestoreResult{}, fmt.Errorf("%w: target configuration paths must be specified", ErrInvalidBundle)
	}

	inspected, err := InspectBundle(data, passphrase)
	if err != nil {
		return RestoreResult{}, err
	}

	var preRestoreName string
	if snapMgr != nil && paths.coreFilesExist() {
		snapInfo, err := snapMgr.CreateSnapshot(paths, "pre-restore", true, inspected.Manifest.SyncthingVersion)
		if err != nil {
			return RestoreResult{}, fmt.Errorf("create pre-restore safety snapshot: %w", err)
		}
		preRestoreName = snapInfo.Name
	}

	type writeTarget struct {
		name string
		path string
		data []byte
	}
	targets := []writeTarget{
		{name: fileCertPEM, path: paths.CertFile, data: inspected.Files[fileCertPEM]},
		{name: fileKeyPEM, path: paths.KeyFile, data: inspected.Files[fileKeyPEM]},
		{name: fileConfigXML, path: paths.ConfigFile, data: inspected.Files[fileConfigXML]},
	}
	if inspected.IncludesHTTPS && paths.HTTPSCertFile != "" && paths.HTTPSKeyFile != "" {
		targets = append(targets,
			writeTarget{name: fileHTTPSCert, path: paths.HTTPSCertFile, data: inspected.Files[fileHTTPSCert]},
			writeTarget{name: fileHTTPSKey, path: paths.HTTPSKeyFile, data: inspected.Files[fileHTTPSKey]},
		)
	}

	restored := make([]string, 0, len(targets))
	for _, target := range targets {
		if err := os.MkdirAll(filepath.Dir(target.path), 0o700); err != nil {
			return RestoreResult{}, fmt.Errorf("ensure parent directory for %s: %w", target.name, err)
		}
		if err := writeAtomicFile(target.path, target.data); err != nil {
			return RestoreResult{}, fmt.Errorf("restore %s: %w", target.name, err)
		}
		restored = append(restored, target.name)
	}

	return RestoreResult{
		DeviceID:         inspected.DeviceID.String(),
		RestoredFiles:    restored,
		IncludesHTTPS:    inspected.IncludesHTTPS,
		PreRestoreBackup: preRestoreName,
		Encrypted:        inspected.Encrypted,
		RestartRequired:  true,
		SyncthingVersion: inspected.Manifest.SyncthingVersion,
	}, nil
}

// SnapshotManager manages local unencrypted recovery snapshots in a directory with retention pruning.
type SnapshotManager struct {
	dir       string
	retention int

	mu           sync.Mutex
	lastAutoSnap time.Time
}

// NewSnapshotManager creates a SnapshotManager storing snapshots in dir and keeping up to retention files.
func NewSnapshotManager(dir string, retention int) *SnapshotManager {
	if retention < 0 {
		retention = 0
	}
	return &SnapshotManager{
		dir:       dir,
		retention: retention,
	}
}

// DefaultSnapshotManager returns a SnapshotManager rooted in DataBaseDir/backups.
func DefaultSnapshotManager(retention int) *SnapshotManager {
	dir := filepath.Join(locations.GetBaseDir(locations.DataBaseDir), "backups")
	return NewSnapshotManager(dir, retention)
}

// Dir returns the directory where snapshots are stored.
func (m *SnapshotManager) Dir() string {
	return m.dir
}

// SetRetention updates the maximum number of snapshots retained during pruning.
func (m *SnapshotManager) SetRetention(retention int) {
	if retention < 0 {
		retention = 0
	}
	m.mu.Lock()
	m.retention = retention
	m.mu.Unlock()
}

// CreateSnapshot saves a validated snapshot of paths into the snapshot directory and enforces retention.
func (m *SnapshotManager) CreateSnapshot(paths ConfigPaths, reason string, includeHTTPS bool, version string) (SnapshotInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createSnapshotLocked(paths, reason, includeHTTPS, version)
}

// CreateSnapshotWithCooldown creates a snapshot only if at least cooldown has elapsed since the
// previous cooldown-gated snapshot. Returns (info, true, nil) when created, or (zero, false, nil) if skipped.
func (m *SnapshotManager) CreateSnapshotWithCooldown(paths ConfigPaths, reason string, includeHTTPS bool, version string, cooldown time.Duration) (SnapshotInfo, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if cooldown > 0 && !m.lastAutoSnap.IsZero() && time.Since(m.lastAutoSnap) < cooldown {
		return SnapshotInfo{}, false, nil
	}
	info, err := m.createSnapshotLocked(paths, reason, includeHTTPS, version)
	if err != nil {
		return SnapshotInfo{}, false, err
	}
	m.lastAutoSnap = time.Now()
	return info, true, nil
}

func (m *SnapshotManager) createSnapshotLocked(paths ConfigPaths, reason string, includeHTTPS bool, version string) (SnapshotInfo, error) {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return SnapshotInfo{}, fmt.Errorf("create snapshot dir: %w", err)
	}

	cleanReason := sanitizeReason(reason)
	payload, _, manifest, err := ExportBundle(paths, ExportOptions{
		IncludeHTTPS:     includeHTTPS,
		SyncthingVersion: version,
		Reason:           cleanReason,
	})
	if err != nil {
		return SnapshotInfo{}, err
	}

	name := fmt.Sprintf("snapshot-%s-%s.zip", manifest.CreatedAt.UTC().Format("20060102T150405.000000000Z"), cleanReason)
	target := filepath.Join(m.dir, name)
	if err := writeAtomicFile(target, payload); err != nil {
		return SnapshotInfo{}, fmt.Errorf("write snapshot %s: %w", name, err)
	}

	if m.retention > 0 {
		_ = m.pruneLocked()
	}

	return SnapshotInfo{
		Name:          name,
		CreatedAt:     manifest.CreatedAt,
		SizeBytes:     int64(len(payload)),
		DeviceID:      manifest.DeviceID,
		Reason:        cleanReason,
		IncludesHTTPS: manifest.IncludesHTTPS,
	}, nil
}

// ListSnapshots lists stored snapshots ordered newest first.
func (m *SnapshotManager) ListSnapshots() ([]SnapshotInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listSnapshotsLocked()
}

func (m *SnapshotManager) listSnapshotsLocked() ([]SnapshotInfo, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SnapshotInfo{}, nil
		}
		return nil, err
	}

	infos := make([]SnapshotInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !isSnapshotFilename(entry.Name()) {
			continue
		}
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		info := SnapshotInfo{
			Name:      entry.Name(),
			CreatedAt: fi.ModTime().UTC(),
			SizeBytes: fi.Size(),
		}
		if manifest, err := readManifestFromSnapshotFile(filepath.Join(m.dir, entry.Name())); err == nil {
			if !manifest.CreatedAt.IsZero() {
				info.CreatedAt = manifest.CreatedAt
			}
			info.DeviceID = manifest.DeviceID
			info.Reason = manifest.Reason
			info.IncludesHTTPS = manifest.IncludesHTTPS
		}
		infos = append(infos, info)
	}

	sort.Slice(infos, func(i, j int) bool {
		if !infos[i].CreatedAt.Equal(infos[j].CreatedAt) {
			return infos[i].CreatedAt.After(infos[j].CreatedAt)
		}
		return infos[i].Name > infos[j].Name
	})
	return infos, nil
}

// GetSnapshotBytes reads the raw bytes of a validated local snapshot by filename.
func (m *SnapshotManager) GetSnapshotBytes(name string) ([]byte, error) {
	if !isSnapshotFilename(name) {
		return nil, fmt.Errorf("%w: invalid snapshot name %q", ErrInvalidBundle, name)
	}
	return readBoundedFile(filepath.Join(m.dir, name), MaxBundleSize)
}

// DeleteSnapshot deletes a local snapshot by filename.
func (m *SnapshotManager) DeleteSnapshot(name string) error {
	if !isSnapshotFilename(name) {
		return fmt.Errorf("%w: invalid snapshot name %q", ErrInvalidBundle, name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return os.Remove(filepath.Join(m.dir, name))
}

// RestoreSnapshot restores a local snapshot after creating a pre-restore safety snapshot.
func (m *SnapshotManager) RestoreSnapshot(name string, paths ConfigPaths) (RestoreResult, error) {
	data, err := m.GetSnapshotBytes(name)
	if err != nil {
		return RestoreResult{}, err
	}
	return RestoreBundle(data, "", paths, m)
}

func (m *SnapshotManager) pruneLocked() error {
	if m.retention <= 0 {
		return nil
	}
	snaps, err := m.listSnapshotsLocked()
	if err != nil {
		return err
	}
	if len(snaps) <= m.retention {
		return nil
	}
	var firstErr error
	for _, old := range snaps[m.retention:] {
		if err := os.Remove(filepath.Join(m.dir, old.Name)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func readManifestFromSnapshotFile(path string) (Manifest, error) {
	data, err := readBoundedFile(path, MaxBundleSize)
	if err != nil {
		return Manifest{}, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Manifest{}, err
	}
	for _, f := range zr.File {
		if f.Name == ManifestFilename {
			raw, err := readZipEntry(f)
			if err != nil {
				return Manifest{}, err
			}
			var m Manifest
			if err := json.Unmarshal(raw, &m); err != nil {
				return Manifest{}, err
			}
			return m, nil
		}
	}
	return Manifest{}, errors.New("manifest missing")
}

func isSafeAllowlistedName(name string) bool {
	if name == "" || !filepath.IsLocal(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || name != filepath.Base(name) {
		return false
	}
	return allowedBundleFiles[name]
}

func isSnapshotFilename(name string) bool {
	if name == "" || !filepath.IsLocal(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || name != filepath.Base(name) {
		return false
	}
	return strings.HasPrefix(name, "snapshot-") && strings.HasSuffix(name, ".zip")
}

func sanitizeReason(reason string) string {
	reason = strings.ToLower(strings.TrimSpace(reason))
	if reason == "" {
		return "manual"
	}
	var b strings.Builder
	for _, r := range reason {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
		if b.Len() >= 32 {
			break
		}
	}
	if b.Len() == 0 {
		return "manual"
	}
	return b.String()
}

func readBoundedFile(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrBundleTooLarge, filepath.Base(path), maxBytes)
	}
	return data, nil
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: open entry %s: %v", ErrInvalidBundle, f.Name, err)
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, MaxEntrySize+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read entry %s: %v", ErrInvalidBundle, f.Name, err)
	}
	if len(data) > MaxEntrySize {
		return nil, fmt.Errorf("%w: entry %s exceeds max size", ErrBundleTooLarge, f.Name)
	}
	return data, nil
}

func writeZipEntry(zw *zip.Writer, name string, content []byte, modTime time.Time) error {
	hdr := &zip.FileHeader{
		Name:     name,
		Method:   zip.Deflate,
		Modified: modTime,
	}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("create zip entry %s: %w", name, err)
	}
	if _, err := w.Write(content); err != nil {
		return fmt.Errorf("write zip entry %s: %w", name, err)
	}
	return nil
}

func writeAtomicFile(path string, data []byte) error {
	aw, err := osutil.CreateAtomic(path)
	if err != nil {
		return err
	}
	if _, err := aw.Write(data); err != nil {
		_ = aw.Close()
		return err
	}
	return aw.Close()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
