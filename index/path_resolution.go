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
// back to defRoot if no match is found.
func (index *SpecIndex) resolveRelativeFilePath(defRoot, ref string) string {
	sep := string(os.PathSeparator)
	resolveAbs := func(base string) string {
		p := utils.CheckPathOverlap(base, ref, sep)
		abs, _ := filepath.Abs(p)
		return abs
	}
	// CheckPathOverlap removes a repeated directory segment, which can send a
	// ref beside the referrer to a same-named file higher up. Try the literal
	// relative path first when it exists in a registered filesystem.
	resolveLiteral := func(base string) string {
		if isRootedReference(ref) {
			return ""
		}
		abs, err := filepath.Abs(filepath.Join(base, ref))
		if err != nil || abs == resolveAbs(base) {
			return ""
		}
		return abs
	}

	fallback := resolveAbs(defRoot)
	literal := resolveLiteral(defRoot)

	if index == nil || index.config == nil || index.config.BaseURL != nil || index.rolodex == nil {
		return fallback
	}

	// The root specification keeps preferring the configured BasePath even when a
	// same-named file exists in its own directory outside that BasePath. Only
	// references authored in the root document qualify: an external document that
	// happens to live beside the root still owns its own relative references.
	if index.isRootDocument() && index.isRootDocumentDir(defRoot) && index.config.BasePath != "" {
		baseAbs, _ := filepath.Abs(index.config.BasePath)
		if fsys, ok := index.rolodex.localFS[baseAbs]; ok {
			cand := resolveAbs(baseAbs)
			if pathLoadableInFS(baseAbs, fsys, cand) {
				return cand
			}
		}
	}

	// Prefer the path relative to the current file if it exists.
	if len(index.rolodex.localFS) > 0 {
		bases := make([]string, 0, len(index.rolodex.localFS))
		for base := range index.rolodex.localFS {
			bases = append(bases, base)
		}
		sort.Strings(bases)
		for _, base := range bases {
			if literal != "" && pathLoadableInFS(base, index.rolodex.localFS[base], literal) {
				return literal
			}
			if pathLoadableInFS(base, index.rolodex.localFS[base], fallback) {
				return fallback
			}
		}
	}

	// A relative ref belongs to the file that holds it, even when that file sits
	// outside every local FS root. BasePath is a fallback, so use the file beside
	// the referrer before a BasePath candidate that may name a different document.
	// Only when a registered local filesystem can actually read this candidate from
	// disk, including its format: with a DirFS only preloaded files open, and a
	// LocalFS only extracts recognized suffixes.
	if index.canLoadFromDisk(ref) {
		if literal != "" {
			if info, err := os.Stat(literal); err == nil && !info.IsDir() {
				return literal
			}
		}
		if info, err := os.Stat(fallback); err == nil && !info.IsDir() {
			return fallback
		}
	}

	// Prefer the configured BasePath if present and it yields a loadable file.
	if index.config.BasePath != "" {
		baseAbs, _ := filepath.Abs(index.config.BasePath)
		if fsys, ok := index.rolodex.localFS[baseAbs]; ok {
			cand := resolveAbs(baseAbs)
			if pathLoadableInFS(baseAbs, fsys, cand) {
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
			if pathLoadableInFS(base, index.rolodex.localFS[base], cand) {
				return cand
			}
		}
	}

	return fallback
}

// canLoadFromDisk reports whether a registered local filesystem would open a file
// from the host disk. LocalFS.OpenWithContext reads the disk only when fsConfig is set
// with DirFS unset and file lookup is allowed; with a DirFS it opens preloaded files
// only, and with no config at all it opens none. When a candidate is supplied, its
// format must also be one LocalFS.extractFile can load.
func (index *SpecIndex) canLoadFromDisk(candidate ...string) bool {
	if index == nil || index.rolodex == nil {
		return false
	}
	if len(candidate) > 0 && ExtractFileType(candidate[0]) == UNSUPPORTED {
		return false
	}
	for _, fsys := range index.rolodex.localFS {
		lfs, ok := fsys.(*LocalFS)
		if !ok {
			continue
		}
		if lfs.fsConfig == nil || lfs.fsConfig.DirFS != nil {
			continue
		}
		if lfs.indexConfig != nil && !lfs.indexConfig.AllowFileLookup {
			continue
		}
		return true
	}
	return false
}

// pathLoadableInFS reports whether a path exists in fsys and its registered loader
// can load that candidate's format. Standard fs.FS values can be adapted directly;
// LocalFS only extracts recognized file suffixes.
func pathLoadableInFS(baseDir string, fsys fs.FS, absPath string) bool {
	if lfs, ok := fsys.(*LocalFS); ok {
		if ExtractFileType(absPath) == UNSUPPORTED {
			return false
		}
		// LocalFS.OpenWithContext refuses every lookup when file lookup is disabled,
		// even for a cached file.
		if lfs.indexConfig != nil && !lfs.indexConfig.AllowFileLookup {
			return false
		}
		rel, err := filepath.Rel(baseDir, absPath)
		within := err == nil && rel != "." && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
		if within {
			if _, loaded := lfs.Files.Load(absPath); loaded {
				return true
			}
		}
		// A host file can be opened on demand only with a configured LocalFS that
		// has no DirFS; a nil-config LocalFS opens preloaded files only.
		if lfs.fsConfig == nil || lfs.fsConfig.DirFS != nil {
			return false
		}
		return pathExistsInFS(baseDir, lfs, absPath)
	}
	return pathExistsInFS(baseDir, fsys, absPath)
}

// isRootedReference reports whether a reference is absolute or rooted without a
// volume. Windows treats "/types.yaml" as rooted while filepath.IsAbs returns
// false for it, so leading separators must also be excluded from literal joins.
func isRootedReference(ref string) bool {
	if filepath.IsAbs(ref) || filepath.VolumeName(ref) != "" ||
		strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "\\") {
		return true
	}
	return len(ref) >= 2 &&
		((ref[0] >= 'A' && ref[0] <= 'Z') || (ref[0] >= 'a' && ref[0] <= 'z')) &&
		ref[1] == ':'
}

// ResolveRelativeFilePath is a public wrapper for resolving local file references.
func (index *SpecIndex) ResolveRelativeFilePath(defRoot, ref string) string {
	return index.resolveRelativeFilePath(defRoot, ref)
}

func pathExistsInFS(baseDir string, fsys fs.FS, absPath string) bool {
	if !filepath.IsAbs(absPath) {
		absPath, _ = filepath.Abs(utils.CheckPathOverlap(baseDir, absPath, string(os.PathSeparator)))
	}

	if lfs, ok := fsys.(*LocalFS); ok {
		if lfs.fsConfig != nil && lfs.fsConfig.DirFS != nil {
			// A DirFS opens only the files preloaded into Files; OpenWithContext
			// looks up the normalized absolute key and never probes the DirFS.
			rel, err := filepath.Rel(baseDir, absPath)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
				return false
			}
			_, loaded := lfs.Files.Load(absPath)
			return loaded
		}

		rel, err := filepath.Rel(baseDir, absPath)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return false
		}
		info, err := os.Stat(absPath)
		return err == nil && !info.IsDir()
	}

	rel, err := filepath.Rel(baseDir, absPath)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !fs.ValidPath(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	info, err := fs.Stat(fsys, rel)
	return err == nil && !info.IsDir()
}

// rootSpecPath returns the absolute path of the configured root specification,
// or "" when the configuration does not name a local root.
func (index *SpecIndex) rootSpecPath() string {
	if index == nil {
		return ""
	}
	var specPath, basePath string
	if index.rolodex != nil && index.rolodex.indexConfig != nil {
		rc := index.rolodex.indexConfig
		specPath = rc.SpecAbsolutePath
		if specPath == "" {
			specPath = rc.SpecFilePath
		}
		basePath = rc.BasePath
	}
	if specPath == "" && index.config != nil {
		specPath = index.config.SpecAbsolutePath
		if specPath == "" {
			specPath = index.config.SpecFilePath
		}
		if basePath == "" {
			basePath = index.config.BasePath
		}
	}
	if specPath == "" || strings.HasPrefix(specPath, "http://") || strings.HasPrefix(specPath, "https://") {
		return ""
	}
	if i := strings.IndexByte(specPath, '#'); i >= 0 {
		specPath = specPath[:i]
	}
	if !filepath.IsAbs(specPath) {
		normalized := filepath.FromSlash(specPath)
		normalizedBase := filepath.FromSlash(basePath)
		var resolved string
		switch {
		case basePath != "" && strings.HasPrefix(normalized, normalizedBase+string(os.PathSeparator)):
			resolved, _ = filepath.Abs(normalized)
		case strings.HasPrefix(normalized, ".."):
			resolved, _ = filepath.Abs(normalized)
		case basePath != "":
			resolved, _ = filepath.Abs(filepath.Join(basePath, normalized))
		default:
			resolved, _ = filepath.Abs(normalized)
		}
		specPath = resolved
	}
	abs, _ := filepath.Abs(specPath)
	return abs
}

// rootSpecDirectory returns the absolute directory of the configured root
// specification, or "" when the configuration does not name a local root.
func (index *SpecIndex) rootSpecDirectory() string {
	specPath := index.rootSpecPath()
	if specPath == "" {
		return ""
	}
	return filepath.Dir(specPath)
}

// isRootDocument reports whether this index is the root document itself. External
// documents get their own index and copied configuration, so compare the index
// identity and the document path instead of inferring the root from a directory.
func (index *SpecIndex) isRootDocument() bool {
	if index == nil {
		return false
	}
	if index.rolodex != nil {
		if root := index.rolodex.GetRootIndex(); root != nil {
			return root == index
		}
		if index.config != nil && index.config == index.rolodex.indexConfig {
			return true
		}
	}
	rootSpec := index.rootSpecPath()
	if index.specAbsolutePath == "" || rootSpec == "" {
		return false
	}
	currentAbs, err := filepath.Abs(index.specAbsolutePath)
	if err != nil {
		return false
	}
	return filepath.Clean(currentAbs) == filepath.Clean(rootSpec)
}

// isRootDocumentDir reports whether dir is the directory of the root specification.
func (index *SpecIndex) isRootDocumentDir(dir string) bool {
	rootDir := index.rootSpecDirectory()
	if rootDir == "" || dir == "" {
		return false
	}
	absDir, _ := filepath.Abs(dir)
	return filepath.Clean(rootDir) == filepath.Clean(absDir)
}
