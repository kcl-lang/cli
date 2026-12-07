// Copyright The KCL Authors. All rights reserved.

package plugin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ListPlugins returns the paths of the plugin executables in the directories
// of the PATH environment variable, i.e. the files whose names start with one
// of the valid prefixes followed by a dash, e.g. kcl-language-server.
//
// The plugins are returned in the order that Lookup searches them, and each
// directory is searched once, even when PATH names it several times or
// through a symbolic link. Directories that do not exist are skipped, and the
// ones that cannot be read are skipped and returned as errors.
func (h *DefaultPluginHandler) ListPlugins() ([]string, []error) {
	var plugins []string
	var errs []error
	var searchedDirs []fs.FileInfo
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			// exec.LookPath, which Lookup uses, takes an empty entry for the
			// current directory on Unix and skips it on Windows.
			if runtime.GOOS == "windows" {
				continue
			}
			dir = "."
		}
		dirInfo, err := os.Stat(dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Errorf("unable to read directory %q from your PATH: %v", dir, err))
			}
			continue
		}
		if containsSameFile(searchedDirs, dirInfo) {
			continue
		}
		searchedDirs = append(searchedDirs, dirInfo)

		entries, err := os.ReadDir(dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("unable to read directory %q from your PATH: %v", dir, err))
			continue
		}
		for _, entry := range entries {
			if _, ok := h.trimValidPrefix(entry.Name()); !ok {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			// Follow symbolic links, so that a link to a directory is
			// skipped too. A broken link is kept for VerifyPlugin to report.
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				continue
			}
			plugins = append(plugins, path)
		}
	}
	return plugins, errs
}

// PluginName returns the name that Lookup finds the plugin at path by, i.e.
// its file name without the prefix and, on Windows, without the executable
// extension. For example, the name of kcl-language-server is
// "language-server", and 'kcl language server' runs it.
func (h *DefaultPluginHandler) PluginName(path string) string {
	name, _ := h.trimValidPrefix(filepath.Base(path))
	if runtime.GOOS == "windows" {
		ext := filepath.Ext(name)
		if hasExecutableExt(ext) {
			name = strings.TrimSuffix(name, ext)
		}
	}
	return name
}

// VerifyPlugin returns an error when the plugin at path is never run because
// it is not executable, or because Lookup finds another plugin with the same
// name first, e.g. one in a directory that comes earlier in PATH.
func (h *DefaultPluginHandler) VerifyPlugin(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		// The error repeats the path, e.g. for a broken symbolic link.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return fmt.Errorf("unable to identify %s as an executable file: %v", path, err)
	}
	found, ok := h.Lookup(h.PluginName(path))
	if ok {
		if foundInfo, err := os.Stat(found); err == nil && os.SameFile(info, foundInfo) {
			return nil
		}
	}
	// Lookup skips the files that are not executable, so it may find
	// nothing or a plugin with the same name that comes later in PATH.
	if !ok || !isExecutable(path, info) {
		return fmt.Errorf("%s identified as a plugin, but it is not executable", path)
	}
	return fmt.Errorf("%s is overshadowed by a similarly named plugin: %s", path, found)
}

// trimValidPrefix returns the file name without the valid prefix and the
// dash that follows it, and reports whether the name starts with them.
func (h *DefaultPluginHandler) trimValidPrefix(name string) (string, bool) {
	for _, prefix := range h.ValidPrefixes {
		if rest, ok := strings.CutPrefix(name, prefix+"-"); ok {
			return rest, true
		}
	}
	return name, false
}

// isExecutable reports whether the file is executable: on Windows by its
// extension, the same as exec.LookPath, and elsewhere by its permission bits.
func isExecutable(path string, info fs.FileInfo) bool {
	if info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return hasExecutableExt(filepath.Ext(path))
	}
	return info.Mode().Perm()&0111 != 0
}

// hasExecutableExt reports whether ext is one of the extensions of the
// PATHEXT environment variable, which exec.LookPath appends to the file name
// on Windows.
func hasExecutableExt(ext string) bool {
	if ext == "" {
		return false
	}
	exts := []string{".com", ".exe", ".bat", ".cmd"}
	if pathExt := os.Getenv("PATHEXT"); pathExt != "" {
		exts = strings.Split(pathExt, ";")
	}
	for _, e := range exts {
		if e != "" && strings.EqualFold(strings.TrimPrefix(e, "."), strings.TrimPrefix(ext, ".")) {
			return true
		}
	}
	return false
}

// containsSameFile reports whether infos describes the same file as info.
func containsSameFile(infos []fs.FileInfo, info fs.FileInfo) bool {
	for _, i := range infos {
		if os.SameFile(i, info) {
			return true
		}
	}
	return false
}
