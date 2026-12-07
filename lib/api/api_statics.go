// Copyright (C) 2014 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package api

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/syncthing/syncthing/lib/api/auto"
	"github.com/syncthing/syncthing/lib/assets"
	"github.com/syncthing/syncthing/lib/config"
)

const themePrefix = "theme-assets/"

var validThemeNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func isSafeAssetRelPath(file string) bool {
	if file == "" || strings.ContainsRune(file, '\\') || strings.IndexByte(file, 0) != -1 {
		return false
	}
	if strings.HasPrefix(file, "/") {
		return false
	}
	return !slices.Contains(strings.Split(file, "/"), "..")
}

type staticsServer struct {
	assetDir        string
	assets          map[string]assets.Asset
	availableThemes []string

	mut             sync.RWMutex
	theme           string
	lastThemeChange time.Time
}

func newStaticsServer(theme, assetDir string) *staticsServer {
	s := &staticsServer{
		assetDir:        assetDir,
		assets:          auto.Assets(),
		theme:           theme,
		lastThemeChange: time.Now().UTC(),
	}

	seen := make(map[string]struct{})
	// Load themes from compiled in assets.
	for file := range auto.Assets() {
		theme := strings.Split(file, "/")[0]
		if _, ok := seen[theme]; !ok {
			seen[theme] = struct{}{}
			s.availableThemes = append(s.availableThemes, theme)
		}
	}
	if assetDir != "" {
		// Load any extra themes from the asset override dir.
		for _, dir := range dirNames(assetDir) {
			if _, ok := seen[dir]; !ok {
				seen[dir] = struct{}{}
				s.availableThemes = append(s.availableThemes, dir)
			}
		}
	}

	return s
}

func (s *staticsServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/themes.json":
		s.serveThemes(w)
	default:
		s.serveAsset(w, r)
	}
}

func (s *staticsServer) serveAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache, must-revalidate")

	file := strings.TrimPrefix(r.URL.Path, "/")

	if file == "" {
		file = "index.html"
	}

	s.mut.RLock()
	theme := s.theme
	modificationTime := s.lastThemeChange
	s.mut.RUnlock()
	if theme == "" {
		theme = config.DefaultTheme
	}

	// If path starts with special prefix, get theme and file from path
	if strings.HasPrefix(file, themePrefix) {
		rest := file[len(themePrefix):]
		i := strings.IndexRune(rest, '/')

		if i == -1 {
			http.NotFound(w, r)
			return
		}

		theme = rest[:i]
		file = rest[i+1:]
	}

	if !validThemeNameRe.MatchString(theme) || !isSafeAssetRelPath(file) {
		http.NotFound(w, r)
		return
	}

	// Check for an override for the current theme.
	if s.serveFromAssetDir(file, theme, w, r) {
		return
	}

	// Check for a compiled in asset for the current theme.
	if s.serveFromAssets(file, theme, modificationTime, w, r) {
		return
	}

	// Check for an overridden default asset.
	if s.serveFromAssetDir(file, config.DefaultTheme, w, r) {
		return
	}

	// Check for a compiled in default asset.
	if s.serveFromAssets(file, config.DefaultTheme, modificationTime, w, r) {
		return
	}

	http.NotFound(w, r)
}

func (s *staticsServer) serveFromAssetDir(file, theme string, w http.ResponseWriter, r *http.Request) bool {
	if s.assetDir == "" || !validThemeNameRe.MatchString(theme) || !isSafeAssetRelPath(file) {
		return false
	}
	relFile := strings.TrimPrefix(path.Clean("/"+file), "/")
	if relFile == "" || relFile == "." {
		return false
	}
	root, err := os.OpenRoot(filepath.Join(s.assetDir, theme))
	if err != nil {
		return false
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(relFile))
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return false
	}
	mtype := assets.MimeTypeForFile(file)
	if mtype != "" {
		w.Header().Set("Content-Type", mtype)
	}
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
	return true
}

func (s *staticsServer) serveFromAssets(file, theme string, modificationTime time.Time, w http.ResponseWriter, r *http.Request) bool {
	as, ok := s.assets[theme+"/"+file]
	if !ok {
		return false
	}
	as.Modified = modificationTime
	assets.Serve(w, r, as)
	return true
}

func (s *staticsServer) serveThemes(w http.ResponseWriter) {
	sendJSON(w, map[string][]string{
		"themes": s.availableThemes,
	})
}

func (s *staticsServer) setTheme(theme string) {
	s.mut.Lock()
	s.theme = theme
	s.lastThemeChange = time.Now().UTC()
	s.mut.Unlock()
}

func (s *staticsServer) String() string {
	return fmt.Sprintf("staticsServer@%p", s)
}
