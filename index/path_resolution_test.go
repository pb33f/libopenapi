package index

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pb33f/libopenapi/utils"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestResolveRelativeFilePath_PrefersBasePath(t *testing.T) {
	baseDir := t.TempDir()
	mapFS := fstest.MapFS{
		"resources/schemas/Item.yaml": {Data: []byte("type: object")},
	}

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS:         mapFS,
	})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(baseDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = baseDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	defRoot := filepath.Join(baseDir, "resources", "paths")
	ref := "resources/schemas/Item.yaml"
	got := idx.ResolveRelativeFilePath(defRoot, ref)
	want := filepath.Join(baseDir, "resources", "schemas", "Item.yaml")
	assert.Equal(t, want, got)
}

func TestResolveRelativeFilePath_FindsInOtherLocalFS(t *testing.T) {
	baseA := t.TempDir()
	baseB := t.TempDir()
	mapFS := fstest.MapFS{
		"resources/schemas/Item.yaml": {Data: []byte("type: object")},
	}

	localA, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseA,
		DirFS:         mapFS,
	})
	require.NoError(t, err)

	localB, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseB,
		DirFS:         fstest.MapFS{},
	})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(baseA, localA)
	rolo.AddLocalFS(baseB, localB)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = baseB
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	defRoot := filepath.Join(baseB, "resources", "paths")
	ref := "resources/schemas/Item.yaml"
	got := idx.ResolveRelativeFilePath(defRoot, ref)
	want := filepath.Join(baseA, "resources", "schemas", "Item.yaml")
	assert.Equal(t, want, got)
}

func TestResolveRelativeFilePath_Fallback_NoIndex(t *testing.T) {
	var idx *SpecIndex
	got := idx.ResolveRelativeFilePath("/base", "file.yaml")
	want, _ := filepath.Abs(utils.CheckPathOverlap("/base", "file.yaml", string(os.PathSeparator)))
	assert.Equal(t, want, got)
}

func TestResolveRelativeFilePath_Fallback_BaseURL(t *testing.T) {
	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	u := &url.URL{Scheme: "https", Host: "example.com"}
	cfg := CreateOpenAPIIndexConfig()
	cfg.BaseURL = u
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}
	got := idx.ResolveRelativeFilePath("/base", "file.yaml")
	want, _ := filepath.Abs(utils.CheckPathOverlap("/base", "file.yaml", string(os.PathSeparator)))
	assert.Equal(t, want, got)
}

func TestPathExistsInFS_LocalFS_DirFS(t *testing.T) {
	baseDir := t.TempDir()
	mapFS := fstest.MapFS{
		"resources/x.yaml": {Data: []byte("test")},
	}
	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS:         mapFS,
	})
	require.NoError(t, err)

	absPath := filepath.Join(baseDir, "resources", "x.yaml")
	assert.True(t, pathExistsInFS(baseDir, localFS, absPath))

	absPath = filepath.Join(filepath.Dir(baseDir), "resources", "x.yaml")
	assert.False(t, pathExistsInFS(baseDir, localFS, absPath))
}

func TestPathExistsInFS_LocalFS_RelativeAbsPath(t *testing.T) {
	baseDir := t.TempDir()
	mapFS := fstest.MapFS{
		"resources/x.yaml": {Data: []byte("test")},
	}
	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS:         mapFS,
	})
	require.NoError(t, err)

	assert.True(t, pathExistsInFS(baseDir, localFS, "resources/x.yaml"))
}

func TestPathExistsInFS_LocalFS_DirFS_RelError(t *testing.T) {
	baseDir := t.TempDir()
	mapFS := fstest.MapFS{
		"resources/x.yaml": {Data: []byte("test")},
	}
	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS:         mapFS,
	})
	require.NoError(t, err)

	absPath := filepath.Join(baseDir, "resources", "x.yaml")
	assert.False(t, pathExistsInFS(differentVolumeBaseDir(absPath), localFS, absPath))
}

func TestPathExistsInFS_LocalFS_OS(t *testing.T) {
	baseDir := t.TempDir()
	absPath := filepath.Join(baseDir, "file.yaml")
	require.NoError(t, os.WriteFile(absPath, []byte("test"), 0o600))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
	})
	require.NoError(t, err)

	assert.True(t, pathExistsInFS(baseDir, localFS, absPath))
}

func TestPathExistsInFS_LocalFS_OS_InvalidRel(t *testing.T) {
	baseDir := t.TempDir()
	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
	})
	require.NoError(t, err)

	assert.False(t, pathExistsInFS(baseDir, localFS, baseDir))
}

func TestPathExistsInFS_NonLocalFS(t *testing.T) {
	baseDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(baseDir, "resources"), 0o755))
	absPath := filepath.Join(baseDir, "resources", "x.yaml")
	require.NoError(t, os.WriteFile(absPath, []byte("test"), 0o600))

	fsys := os.DirFS(baseDir)
	assert.True(t, pathExistsInFS(baseDir, fsys, absPath))
}

func TestPathExistsInFS_NonLocalFS_RelError(t *testing.T) {
	baseDir := t.TempDir()
	fsys := fstest.MapFS{
		"resources/x.yaml": {Data: []byte("test")},
	}
	absPath := filepath.Join(baseDir, "resources", "x.yaml")
	assert.False(t, pathExistsInFS(differentVolumeBaseDir(absPath), fsys, absPath))
}

func TestPathExistsInFS_NonLocalFS_InvalidRel(t *testing.T) {
	baseDir := filepath.FromSlash("/base")
	fsys := fstest.MapFS{
		"resources/x.yaml": {Data: []byte("test")},
	}
	assert.False(t, pathExistsInFS(baseDir, fsys, baseDir))
}

func differentVolumeBaseDir(absPath string) string {
	if runtime.GOOS != "windows" {
		return "relative"
	}
	vol := filepath.VolumeName(absPath)
	if strings.EqualFold(vol, "Z:") {
		return "Y:\\"
	}
	return "Z:\\"
}

func TestResolverResolveLocalRefPath(t *testing.T) {
	baseDir := t.TempDir()
	mapFS := fstest.MapFS{
		"resources/x.yaml": {Data: []byte("test")},
	}
	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS:         mapFS,
	})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(baseDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = baseDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}
	resolver := NewResolver(idx)

	got := resolver.resolveLocalRefPath("", filepath.Join(baseDir, "resources"), "resources/x.yaml")
	want := idx.ResolveRelativeFilePath(filepath.Join(baseDir, "resources"), "resources/x.yaml")
	assert.Equal(t, want, got)

	var nilResolver *Resolver
	gotFallback := nilResolver.resolveLocalRefPath("", "/base", "file.yaml")
	wantFallback, _ := filepath.Abs(utils.CheckPathOverlap("/base", "file.yaml", string(os.PathSeparator)))
	assert.Equal(t, wantFallback, gotFallback)
}

func TestResolveRelativeFilePath_SiblingOutsideRoots(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "api")
	other := filepath.Join(dir, "other")
	for _, d := range []string{base, other} {
		require.NoError(t, os.MkdirAll(d, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(d, "openapi.yaml"), []byte("type: object"), 0o600))
	}

	resolve := func(fsConfig *LocalFSConfig, defRoot string) string {
		localFS, err := NewLocalFSWithConfig(fsConfig)
		require.NoError(t, err)

		rolo := NewRolodex(CreateOpenAPIIndexConfig())
		rolo.AddLocalFS(base, localFS)

		cfg := CreateOpenAPIIndexConfig()
		cfg.BasePath = base
		idx := &SpecIndex{config: cfg, rolodex: rolo}
		return idx.ResolveRelativeFilePath(defRoot, "openapi.yaml")
	}

	// the OS file system can read the sibling, so it wins over BasePath.
	got := resolve(&LocalFSConfig{BaseDirectory: base}, other)
	assert.Equal(t, filepath.Join(other, "openapi.yaml"), got)

	// a virtual file system can't, so BasePath is still preferred.
	virtual := fstest.MapFS{"openapi.yaml": {Data: []byte("type: object")}}
	got = resolve(&LocalFSConfig{BaseDirectory: base, DirFS: virtual}, other)
	assert.Equal(t, filepath.Join(base, "openapi.yaml"), got)

	// a relative defRoot says nothing about the current file, so the working directory doesn't win.
	t.Chdir(other)
	got = resolve(&LocalFSConfig{BaseDirectory: base}, ".")
	assert.Equal(t, filepath.Join(base, "openapi.yaml"), got)
}

func TestResolveRelativeFilePath_RootDocumentDir(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "schemas")
	require.NoError(t, os.MkdirAll(base, 0o755))
	for _, d := range []string{dir, base} {
		require.NoError(t, os.WriteFile(filepath.Join(d, "common.yaml"), []byte("type: object"), 0o600))
	}

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: base})
	require.NoError(t, err)

	rootConfig := CreateOpenAPIIndexConfig()
	rootConfig.SpecAbsolutePath = filepath.Join(dir, "spec.yaml")
	rolo := NewRolodex(rootConfig)
	rolo.AddLocalFS(base, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = base
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	// the root document's directory keeps preferring BasePath.
	assert.Equal(t, filepath.Join(base, "common.yaml"), idx.ResolveRelativeFilePath(dir, "common.yaml"))

	rootFile := filepath.Join(dir, "spec.yaml")
	neighbor := filepath.Join(dir, "events.yaml")
	// the root specification itself still prefers BasePath, including with a fragment.
	assert.Equal(t, filepath.Join(base, "common.yaml"), idx.resolveRelativeFrom(rootFile, dir, "common.yaml"))
	assert.Equal(t, filepath.Join(base, "common.yaml"), idx.resolveRelativeFrom(rootFile+"#/components/schemas/Pet", dir, "common.yaml"))
	// a different file in that directory uses its sibling.
	assert.Equal(t, filepath.Join(dir, "common.yaml"), idx.resolveRelativeFrom(neighbor, dir, "common.yaml"))

	rootConfig.SpecAbsolutePath = ""
	assert.Equal(t, filepath.Join(dir, "common.yaml"), idx.resolveRelativeFrom(neighbor, dir, "common.yaml"))
	rolo.indexConfig = nil
	assert.Equal(t, filepath.Join(dir, "common.yaml"), idx.resolveRelativeFrom(neighbor, dir, "common.yaml"))

	remote := &SpecIndex{specAbsolutePath: "https://example.com/spec.yaml"}
	assert.Equal(t, "", remote.specSourceFile())
	var none *SpecIndex
	assert.Equal(t, "", none.specSourceFile())
	assert.Equal(t, filepath.Join(base, "common.yaml"), idx.resolveLookupPath("https://example.com/spec.yaml", "common.yaml"))
	// indexConfig is nil above, so a file source is not the root and the sibling wins.
	assert.Equal(t, filepath.Join(dir, "common.yaml"), idx.ResolveRelativeFilePathFrom(neighbor+"#/components/schemas/Id", "common.yaml"))
	assert.Equal(t, filepath.Join(base, "common.yaml"), idx.ResolveRelativeFilePathFrom("https://example.com/events.yaml", "common.yaml"))
}
