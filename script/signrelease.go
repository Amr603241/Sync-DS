// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build tools
// +build tools

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/syncthing/syncthing/lib/signature"
)

func main() {
	log.SetFlags(0)
	flag.Parse()
	if flag.NArg() < 2 {
		log.Fatalf("Usage: signrelease <archive.(zip|tar.gz)> <privkey.pem>")
	}
	archivePath := flag.Arg(0)
	keyPath := flag.Arg(1)

	privKeyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		log.Fatalf("read private key: %v", err)
	}

	if strings.HasSuffix(archivePath, ".zip") {
		if err := signZip(archivePath, privKeyPEM); err != nil {
			log.Fatalf("sign zip %s: %v", archivePath, err)
		}
		return
	}
	if strings.HasSuffix(archivePath, ".tar.gz") || strings.HasSuffix(archivePath, ".tgz") {
		if err := signTarGz(archivePath, privKeyPEM); err != nil {
			log.Fatalf("sign tar.gz %s: %v", archivePath, err)
		}
		return
	}
	if strings.HasSuffix(strings.ToLower(archivePath), ".exe") || filepath.Base(archivePath) == "SHA256SUMS" {
		if err := signDetached(archivePath, privKeyPEM); err != nil {
			log.Fatalf("sign %s: %v", archivePath, err)
		}
		return
	}
	log.Fatalf("unsupported archive format: %s", archivePath)
}

func isTargetBinary(name string) bool {
	base := path.Base(name)
	dir := path.Dir(name)
	if len(strings.Split(dir, "/")) > 1 {
		return false
	}
	return base == "sync-ds" || base == "sync-ds.exe" || base == "syncthing" || base == "syncthing.exe"
}

func signZip(archivePath string, privKeyPEM []byte) error {
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}

	var binBytes []byte
	var sigDir string
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && isTargetBinary(f.Name) {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			binBytes, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return err
			}
			sigDir = path.Dir(f.Name)
			break
		}
	}
	if binBytes == nil {
		return fmt.Errorf("sync-ds binary not found in %s", archivePath)
	}

	archiveBase := filepath.Base(archivePath)
	sig, err := signature.Sign(privKeyPEM, io.MultiReader(strings.NewReader(archiveBase+"\n"), bytes.NewReader(binBytes)))
	if err != nil {
		return err
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		if path.Base(f.Name) == "release.sig" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		hdr := f.FileHeader
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			_ = rc.Close()
			return err
		}
		if _, err := io.Copy(w, rc); err != nil {
			_ = rc.Close()
			return err
		}
		_ = rc.Close()
	}

	sigName := "release.sig"
	if sigDir != "" && sigDir != "." {
		sigName = path.Join(sigDir, "release.sig")
	}
	sigHdr := &zip.FileHeader{Name: sigName, Method: zip.Deflate, Modified: time.Now().UTC()}
	w, err := zw.CreateHeader(sigHdr)
	if err != nil {
		return err
	}
	if _, err := w.Write(sig); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(archivePath, out.Bytes(), 0o644)
}

func signTarGz(archivePath string, privKeyPEM []byte) error {
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		return err
	}
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gr)

	type tarItem struct {
		hdr  tar.Header
		data []byte
	}
	var items []tarItem
	var binBytes []byte
	var sigDir string

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		var data []byte
		if hdr.Size > 0 {
			data, err = io.ReadAll(tr)
			if err != nil {
				return err
			}
		}
		if path.Base(hdr.Name) == "release.sig" {
			continue
		}
		if !hdr.FileInfo().IsDir() && isTargetBinary(hdr.Name) {
			binBytes = data
			sigDir = path.Dir(hdr.Name)
		}
		items = append(items, tarItem{hdr: *hdr, data: data})
	}
	_ = gr.Close()

	if binBytes == nil {
		return fmt.Errorf("sync-ds binary not found in %s", archivePath)
	}

	archiveBase := filepath.Base(archivePath)
	sig, err := signature.Sign(privKeyPEM, io.MultiReader(strings.NewReader(archiveBase+"\n"), bytes.NewReader(binBytes)))
	if err != nil {
		return err
	}

	sigName := "release.sig"
	if sigDir != "" && sigDir != "." {
		sigName = path.Join(sigDir, "release.sig")
	}

	var out bytes.Buffer
	gw := gzip.NewWriter(&out)
	tw := tar.NewWriter(gw)
	for _, it := range items {
		hdr := it.hdr
		hdr.Size = int64(len(it.data))
		if err := tw.WriteHeader(&hdr); err != nil {
			return err
		}
		if len(it.data) > 0 {
			if _, err := tw.Write(it.data); err != nil {
				return err
			}
		}
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:    sigName,
		Mode:    0o644,
		Size:    int64(len(sig)),
		ModTime: time.Now().UTC(),
	}); err != nil {
		return err
	}
	if _, err := tw.Write(sig); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gw.Close(); err != nil {
		return err
	}
	return os.WriteFile(archivePath, out.Bytes(), 0o644)
}

func signDetached(filePath string, privKeyPEM []byte) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	base := filepath.Base(filePath)
	sig, err := signature.Sign(privKeyPEM, io.MultiReader(strings.NewReader(base+"\n"), bytes.NewReader(raw)))
	if err != nil {
		return err
	}
	return os.WriteFile(filePath+".asc", sig, 0o644)
}
