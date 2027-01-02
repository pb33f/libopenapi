// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pb33f/libopenapi/utils"
)

// resolveRelativeFilePath resolves a relative file reference against a base directory.
// It prefers paths that actually exist in the configured local file systems, falling
// back to defRoot if no match is found. The source file is unknown, so the root
// document's BasePath preference covers that document's whole directory.
func (index *SpecIndex) resolveRelativeFilePath(defRoot, ref string) string {
	return index.resolveRelativeFrom("", defRoot, ref)
}

// resolveRelativeFrom resolves ref against defRoot. sourceFile is the file that
// authored the reference, when the caller has it. Only that file, not every file
// in its directory, keeps the root specification's BasePath preference.
func (index *SpecIndex) resolveRelativeFrom(sourceFile, defRoot, ref string) string {
	sep := string(os.PathSeparator)
	resolveAbs := func(base string) string {
		p := utils.CheckPathOverlap(base, ref, sep)
		abs, _ := filepath.Abs(p)
		return abs
	}

	fallback := resolveAbs(defRoot)

	if index == nil || index.config == nil || index.config.BaseURL != nil || index.rolodex == nil {
		return fallback
	}

	// Prefer the path relative to the current file if it exists.
	if len(index.rolodex.localFS) > 0 {
		bases := make([]string, 0, len(index.rolodex.localFS))
		for base := range index.rolodex.localFS {
			bases = append(bases, base)
		}
		sort.Strings(bases)
		for _, base := range bases {
			if pathExistsInFS(base, index.rolodex.localFS[base], fallback) {
				return fallback
			}
		}
	}

	// A referenced file may live outside every configured root. A file that exists next to it still
	// wins over a file with the same relative name under BasePath or another root. References
	// authored in the root specification keep preferring BasePath.
	if filepath.IsAbs(defRoot) && index.canReadOutsideRoots(fallback) && !index.keepsRootBasePath(sourceFile, defRoot) {
		if info, err := os.Stat(fallback); err == nil && !info.IsDir() {
			return fallback
		}
	}

	// Prefer the configured BasePath if present and it yields an existing file.
	if index.config.BasePath != "" {
		baseAbs, _ := filepath.Abs(index.config.BasePath)
		if fsys, ok := index.rolodex.localFS[baseAbs]; ok {
			cand := resolveAbs(baseAbs)
			if pathExistsInFS(baseAbs, fsys, cand) {
				return cand
			}
		}
	}

	// Otherwise, try each registered local filesystem base directory.
	if len(index.rolodex.localFS) > 0 {
		bases := make([]string, 0, len(index.rolodex.localFS))
		for base := range index.rolodex.localFS {
			bases = append(bases, base)
		}
		sort.Strings(bases)
		for _, base := range bases {
			cand := resolveAbs(base)
			if pathExistsInFS(base, index.rolodex.localFS[base], cand) {
				return cand
			}
		}
	}

	return fallback
}

// canReadOutsideRoots reports whether absPath lies outside every local file system that reads
// straight from the operating system, while at least one such file system exists to open it.
// Paths inside one of those roots have already been checked by pathExistsInFS.
func (index *SpecIndex) canReadOutsideRoots(absPath string) bool {
	found := false
	for base, fsys := range index.rolodex.localFS {
		if lfs, ok := fsys.(*LocalFS); ok && lfs.fsConfig != nil && lfs.fsConfig.DirFS == nil {
			rel, err := filepath.Rel(base, absPath)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return false
			}
			found = true
		}
	}
	return found
}

// keepsRootBasePath reports whether this reference should keep the root specification's
// BasePath preference. A known source file is compared to that specification. Without one,
// the whole root directory keeps the preference, which is all ResolveRelativeFilePath can see.
func (index *SpecIndex) keepsRootBasePath(sourceFile, defRoot string) bool {
	if sourceFile != "" {
		return index.isRootSpecFile(sourceFile)
	}
	return index.isRootDocumentDir(defRoot)
}

// isRootSpecFile reports whether path is the root specification.
func (index *SpecIndex) isRootSpecFile(path string) bool {
	cfg := index.rolodex.indexConfig
	if cfg == nil || cfg.SpecAbsolutePath == "" {
		return false
	}
	root, _ := filepath.Abs(stripRefFragment(cfg.SpecAbsolutePath))
	file, _ := filepath.Abs(stripRefFragment(path))
	return filepath.Clean(file) == filepath.Clean(root)
}

func stripRefFragment(path string) string {
	if i := strings.IndexByte(path, '#'); i >= 0 {
		return path[:i]
	}
	return path
}

// isRootDocumentDir reports whether dir is the directory of the root specification.
func (index *SpecIndex) isRootDocumentDir(dir string) bool {
	cfg := index.rolodex.indexConfig
	if cfg == nil || cfg.SpecAbsolutePath == "" {
		return false
	}
	root, _ := filepath.Abs(cfg.SpecAbsolutePath)
	return filepath.Dir(root) == filepath.Clean(dir)
}

// resolveLookupPath resolves ref against absPath, which may be a file or a directory.
// A local file is passed through as the reference's author so only the root
// specification keeps the BasePath preference.
func (index *SpecIndex) resolveLookupPath(absPath, ref string) string {
	sourceFile := ""
	if filepath.Ext(absPath) != "" {
		if !strings.HasPrefix(absPath, "http") {
			sourceFile = absPath
		}
		absPath = filepath.Dir(absPath)
	}
	return index.resolveRelativeFrom(sourceFile, absPath, ref)
}

// specSourceFile is the local file this index represents. Remote indexes have no
// local source, so callers fall back to the directory-level root check.
func (index *SpecIndex) specSourceFile() string {
	if index == nil || strings.HasPrefix(index.specAbsolutePath, "http") {
		return ""
	}
	return index.specAbsolutePath
}

// ResolveRelativeFilePath is a public wrapper for resolving local file references.
func (index *SpecIndex) ResolveRelativeFilePath(defRoot, ref string) string {
	return index.resolveRelativeFilePath(defRoot, ref)
}

// ResolveRelativeFilePathFrom resolves ref as authored in sourceFile.
// References in the root specification keep the BasePath preference. References
// in any other file, including one beside that specification, prefer a sibling
// that exists outside the configured roots.
func (index *SpecIndex) ResolveRelativeFilePathFrom(sourceFile, ref string) string {
	sourceFile = stripRefFragment(sourceFile)
	base := sourceFile
	if sourceFile != "" && !strings.HasPrefix(sourceFile, "http") {
		base = filepath.Dir(sourceFile)
	}
	if strings.HasPrefix(sourceFile, "http") {
		sourceFile = ""
	}
	return index.resolveRelativeFrom(sourceFile, base, ref)
}

func pathExistsInFS(baseDir string, fsys fs.FS, absPath string) bool {
	if !filepath.IsAbs(absPath) {
		absPath, _ = filepath.Abs(utils.CheckPathOverlap(baseDir, absPath, string(os.PathSeparator)))
	}

	if lfs, ok := fsys.(*LocalFS); ok {
		if lfs.fsConfig != nil && lfs.fsConfig.DirFS != nil {
			rel, err := filepath.Rel(baseDir, absPath)
			if err != nil {
				return false
			}
			rel = filepath.ToSlash(rel)
			if !fs.ValidPath(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return false
			}
			_, err = fs.Stat(lfs.fsConfig.DirFS, rel)
			return err == nil
		}

		rel, err := filepath.Rel(baseDir, absPath)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return false
		}
		_, err = os.Stat(absPath)
		return err == nil
	}

	rel, err := filepath.Rel(baseDir, absPath)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !fs.ValidPath(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	_, err = fs.Stat(fsys, rel)
	return err == nil
}
