package index

import (
	"context"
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

func TestPathLoadableInFS_LocalFS_ChecksFileFormat(t *testing.T) {
	baseDir := t.TempDir()

	// A LocalFS only extracts recognized suffixes, even when the file exists in it.
	unsupportedFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS: fstest.MapFS{
			"resources/Pet.schema": {Data: []byte("kind: Pet\n")},
		},
	})
	require.NoError(t, err)
	assert.False(t, pathLoadableInFS(baseDir, unsupportedFS, filepath.Join(baseDir, "resources", "Pet.schema")))

	// A recognized suffix in the same LocalFS is loadable.
	supportedFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS: fstest.MapFS{
			"resources/Pet.yaml": {Data: []byte("type: object")},
		},
	})
	require.NoError(t, err)
	assert.True(t, pathLoadableInFS(baseDir, supportedFS, filepath.Join(baseDir, "resources", "Pet.yaml")))

	// A plain fs.FS can be adapted directly, so the suffix does not block it.
	plainFS := fstest.MapFS{
		"resources/Pet.schema": {Data: []byte("kind: Pet\n")},
	}
	assert.True(t, pathLoadableInFS(baseDir, plainFS, filepath.Join(baseDir, "resources", "Pet.schema")))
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

	got := resolver.resolveLocalRefPath(filepath.Join(baseDir, "resources"), "resources/x.yaml")
	want := idx.ResolveRelativeFilePath(filepath.Join(baseDir, "resources"), "resources/x.yaml")
	assert.Equal(t, want, got)

	var nilResolver *Resolver
	gotFallback := nilResolver.resolveLocalRefPath("/base", "file.yaml")
	wantFallback, _ := filepath.Abs(utils.CheckPathOverlap("/base", "file.yaml", string(os.PathSeparator)))
	assert.Equal(t, wantFallback, gotFallback)
}

func TestResolveRelativeFilePath_PrefersTheFileBesideAnOutsideReferrer(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	otherDir := filepath.Join(root, "other")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	require.NoError(t, os.MkdirAll(otherDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(apiDir, "openapi.yaml"), []byte("openapi: 3.0.3\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(otherDir, "openapi.yaml"), []byte("openapi: 3.0.3\n"), 0o644))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: apiDir})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	got := idx.ResolveRelativeFilePath(otherDir, "openapi.yaml")

	assert.Equal(t, filepath.Join(otherDir, "openapi.yaml"), got)
}

// A DirFS opens preloaded files only, so a host file beside the referrer cannot be
// read even though it exists. The BasePath candidate that the filesystem can read wins.
func TestResolveRelativeFilePath_IgnoresHostFileThatDirFSCannotOpen(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	otherDir := filepath.Join(root, "other")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	require.NoError(t, os.MkdirAll(otherDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(otherDir, "openapi.yaml"), []byte("openapi: 3.0.3\n"), 0o644))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: apiDir,
		DirFS:         fstest.MapFS{"openapi.yaml": {Data: []byte("openapi: 3.0.3\n")}},
	})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	got := idx.ResolveRelativeFilePath(otherDir, "openapi.yaml")

	assert.Equal(t, filepath.Join(apiDir, "openapi.yaml"), got)
}

// A LocalFS with no configuration reads no host file either: OpenWithContext opens an
// on-demand file only when fsConfig is set and DirFS is nil. Registered next to a DirFS
// filesystem it must not unlock the host-file branch, or a file beside the referrer wins
// over a BasePath candidate the DirFS can open.
func TestResolveRelativeFilePath_IgnoresHostFileWithoutAConfiguredLocalFS(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	otherDir := filepath.Join(root, "other")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	require.NoError(t, os.MkdirAll(otherDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(otherDir, "openapi.yaml"), []byte("openapi: 3.0.3\n"), 0o644))

	dirFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: apiDir,
		DirFS:         fstest.MapFS{"openapi.yaml": {Data: []byte("openapi: 3.0.3\n")}},
	})
	require.NoError(t, err)

	// No fsConfig, so nothing turns on the on-demand read.
	bare := &LocalFS{}

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, dirFS)
	rolo.AddLocalFS(filepath.Join(root, "bare"), bare)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	assert.False(t, idx.canLoadFromDisk())

	got := idx.ResolveRelativeFilePath(otherDir, "openapi.yaml")

	assert.Equal(t, filepath.Join(apiDir, "openapi.yaml"), got)
}

func TestResolveRelativeFilePath_IgnoresUnsupportedHostFileExtension(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	otherDir := filepath.Join(root, "other")
	localDir := filepath.Join(root, "local")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	require.NoError(t, os.MkdirAll(otherDir, 0o755))
	require.NoError(t, os.MkdirAll(localDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(otherDir, "Pet.schema"), []byte("kind: Pet\n"), 0o644))

	baseFS := fstest.MapFS{
		"Pet.schema": {Data: []byte("kind: Pet\n")},
	}
	onDemand, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: localDir})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, baseFS)
	rolo.AddLocalFS(localDir, onDemand)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	got := idx.ResolveRelativeFilePath(otherDir, "Pet.schema")

	assert.Equal(t, filepath.Join(apiDir, "Pet.schema"), got)
}

func TestResolveReferenceTarget_UsesBasePathWhenReferrerIsUnset(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	cwdDir := filepath.Join(root, "cwd")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	require.NoError(t, os.MkdirAll(cwdDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(apiDir, "openapi.yaml"), []byte("openapi: 3.0.3\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(cwdDir, "openapi.yaml"), []byte("openapi: 3.0.3\n"), 0o644))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: apiDir})
	require.NoError(t, err)
	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	t.Chdir(cwdDir)
	resolved, component := idx.resolveReferenceTarget("openapi.yaml#/components/schemas/Item")

	assert.Equal(t, filepath.Join(apiDir, "openapi.yaml")+"#/components/schemas/Item", resolved)
	assert.Equal(t, "#/components/schemas/Item", component)
}

func TestCanLoadFromDisk_RefusesFilesystemsThatCannotReadTheDisk(t *testing.T) {
	baseDir := t.TempDir()

	// A plain fs.FS is not a LocalFS: nothing behind it reads the host disk.
	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.localFS[baseDir] = fstest.MapFS{}
	idx := &SpecIndex{config: CreateOpenAPIIndexConfig(), rolodex: rolo}
	assert.False(t, idx.canLoadFromDisk())

	// A DirFS opens only the files it was given.
	dirFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: baseDir, DirFS: fstest.MapFS{}})
	require.NoError(t, err)
	rolo = NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(baseDir, dirFS)
	idx = &SpecIndex{config: CreateOpenAPIIndexConfig(), rolodex: rolo}
	assert.False(t, idx.canLoadFromDisk())

	// File lookup turned off.
	closed := CreateClosedAPIIndexConfig()
	closedFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: baseDir, IndexConfig: closed})
	require.NoError(t, err)
	rolo = NewRolodex(closed)
	rolo.AddLocalFS(baseDir, closedFS)
	idx = &SpecIndex{config: closed, rolodex: rolo}
	assert.False(t, idx.canLoadFromDisk())

	// No index at all.
	var none *SpecIndex
	assert.False(t, none.canLoadFromDisk())

	// A LocalFS with no fsConfig opens no on-demand file.
	bare := &LocalFS{}
	rolo = NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(baseDir, bare)
	idx = &SpecIndex{config: CreateOpenAPIIndexConfig(), rolodex: rolo}
	assert.False(t, idx.canLoadFromDisk())
}

func TestResolveReferenceTarget_NormalizesRelativeBasePath(t *testing.T) {
	root := t.TempDir()
	cwdDir := filepath.Join(root, "cwd")
	specsDir := filepath.Join(cwdDir, "http", "specs")
	require.NoError(t, os.MkdirAll(specsDir, 0o755))

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = filepath.Join("http", "specs")
	idx := &SpecIndex{config: cfg}

	t.Chdir(cwdDir)
	resolved, component := idx.resolveReferenceTarget("types.json#/components/schemas/Pet")

	assert.Equal(t, filepath.Join(specsDir, "types.json")+"#/components/schemas/Pet", resolved)
	assert.Equal(t, "#/components/schemas/Pet", component)
}

func TestResolveRelativeFilePath_PrefersLiteralPathOverRepeatedDirectory(t *testing.T) {
	root := t.TempDir()
	schemasDir := filepath.Join(root, "schemas")
	innerDir := filepath.Join(schemasDir, "schemas")
	require.NoError(t, os.MkdirAll(innerDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(schemasDir, "Pet.yaml"), []byte("kind: outer\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(innerDir, "Pet.yaml"), []byte("kind: inner\n"), 0o644))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: innerDir})
	require.NoError(t, err)

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(innerDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = innerDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	got := idx.ResolveRelativeFilePath(schemasDir, "schemas/Pet.yaml")

	assert.Equal(t, filepath.Join(innerDir, "Pet.yaml"), got)
}

func TestResolveRelativeFilePath_DirFSUsesPreloadedKeys(t *testing.T) {
	baseDir := filepath.Join(t.TempDir(), "specs", "schemas")
	mapFS := fstest.MapFS{
		"schemas/Pet.yaml": {Data: []byte("type: object")},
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

	got := idx.ResolveRelativeFilePath(baseDir, "schemas/Pet.yaml")

	// The DirFS preloads schemas/Pet.yaml under the overlap-normalized key
	// baseDir/Pet.yaml, and OpenWithContext only opens that preloaded key.
	assert.Equal(t, filepath.Join(baseDir, "Pet.yaml"), got)
	assert.True(t, pathExistsInFS(baseDir, localFS, got))
	assert.False(t, pathExistsInFS(baseDir, localFS, filepath.Join(baseDir, "schemas", "Pet.yaml")))
}

func TestIsRootedReference(t *testing.T) {
	for _, ref := range []string{"/types.yaml", "\\types.yaml", "C:\\types.yaml", "C:types.yaml"} {
		assert.True(t, isRootedReference(ref), ref)
	}
	for _, ref := range []string{"types.yaml", "schemas/Pet.yaml", "./types.yaml"} {
		assert.False(t, isRootedReference(ref), ref)
	}
}

func TestPathLoadableInFS_LocalFSRequiresReadableCapability(t *testing.T) {
	baseDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(baseDir, "schemas"), 0o755))
	hostFile := filepath.Join(baseDir, "schemas", "Pet.yaml")
	require.NoError(t, os.WriteFile(hostFile, []byte("type: object"), 0o644))

	// A nil-config LocalFS opens preloaded files only, never a host file.
	bare := &LocalFS{baseDirectory: baseDir}
	assert.False(t, pathLoadableInFS(baseDir, bare, hostFile))
	_, err := bare.OpenWithContext(context.Background(), hostFile)
	assert.Error(t, err)

	// A lookup-disabled LocalFS refuses everything, even a cached file.
	disabled, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		IndexConfig:   &SpecIndexConfig{AllowFileLookup: false},
	})
	require.NoError(t, err)
	assert.False(t, pathLoadableInFS(baseDir, disabled, hostFile))

	cachedDisabled := &LocalFS{
		baseDirectory: baseDir,
		indexConfig:   &SpecIndexConfig{AllowFileLookup: false},
	}
	cachedDisabled.Files.Store(hostFile, &LocalFile{})
	assert.False(t, pathLoadableInFS(baseDir, cachedDisabled, hostFile))

	cached := &LocalFS{baseDirectory: baseDir}
	cached.Files.Store(hostFile, &LocalFile{})
	assert.True(t, pathLoadableInFS(baseDir, cached, hostFile))

	// An on-demand LocalFS with fsConfig and no DirFS can open a host file.
	onDemand, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: baseDir})
	require.NoError(t, err)
	assert.True(t, pathLoadableInFS(baseDir, onDemand, hostFile))

	// A DirFS LocalFS cannot open a host file that was not preloaded.
	dirFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: baseDir,
		DirFS:         fstest.MapFS{"Other.yaml": {Data: []byte("type: object")}},
	})
	require.NoError(t, err)
	assert.False(t, pathLoadableInFS(baseDir, dirFS, hostFile))
}

func TestResolveRelativeFilePath_IgnoresHostFileForUnreadableLocalFS(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	inactiveDir := filepath.Join(root, "inactive")
	inactiveSchemas := filepath.Join(inactiveDir, "schemas")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	require.NoError(t, os.MkdirAll(inactiveSchemas, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(apiDir, "Pet.yaml"), []byte("type: object"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(inactiveSchemas, "Pet.yaml"), []byte("host only"), 0o644))

	// The BasePath filesystem can read its preloaded file only.
	apiFS, err := NewLocalFSWithConfig(&LocalFSConfig{
		BaseDirectory: apiDir,
		DirFS:         fstest.MapFS{"Pet.yaml": {Data: []byte("type: object")}},
	})
	require.NoError(t, err)

	// A nil-config LocalFS covers /inactive but cannot open host files.
	bare := &LocalFS{baseDirectory: inactiveDir}

	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, apiFS)
	rolo.AddLocalFS(inactiveDir, bare)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	got := idx.ResolveRelativeFilePath(inactiveSchemas, "Pet.yaml")

	assert.Equal(t, filepath.Join(apiDir, "Pet.yaml"), got)
}

func TestRelativeLookupUsesBasePathForFragmentOnlyParent(t *testing.T) {
	apiDir := t.TempDir()
	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	resolver := NewResolver(&SpecIndex{config: cfg})
	parent := &Reference{FullDefinition: "#/components/schemas/Event"}
	for _, tc := range []struct{ name, value, definition, full string }{
		{"with fragment", "types.yaml#/components/schemas/Item", "#/components/schemas/Item", filepath.Join(apiDir, "types.yaml") + "#/components/schemas/Item"},
		{"whole file", "types.yaml", "types.yaml", filepath.Join(apiDir, "types.yaml")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			definition, full := resolver.buildRelativeLookupDefinitions(parent, tc.value, "")
			require.Equal(t, tc.definition, definition)
			require.Equal(t, tc.full, full)
		})
	}
}

func TestResolveRelativeFilePath_RejectsDirectoryLiteralCandidate(t *testing.T) {
	root := t.TempDir()
	baseDir := filepath.Join(root, "specs", "schemas")
	require.NoError(t, os.MkdirAll(filepath.Join(baseDir, "schemas", "Pet.yaml"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(baseDir, "Pet.yaml"), []byte("type: object"), 0o644))

	fsys := os.DirFS(baseDir)
	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(baseDir, fsys)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = baseDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	got := idx.ResolveRelativeFilePath(baseDir, "schemas/Pet.yaml")
	assert.Equal(t, filepath.Join(baseDir, "Pet.yaml"), got)
}

func TestPathExistsInFS_RejectsDirectories(t *testing.T) {
	baseDir := t.TempDir()
	dirPath := filepath.Join(baseDir, "resources")
	require.NoError(t, os.MkdirAll(dirPath, 0o755))

	assert.False(t, pathExistsInFS(baseDir, os.DirFS(baseDir), dirPath))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: baseDir})
	require.NoError(t, err)
	assert.False(t, pathExistsInFS(baseDir, localFS, dirPath))
}

func TestResolveRelativeFilePath_RootSpecKeepsBasePathPreference(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "schemas")
	specDir := filepath.Join(root, "specs")
	otherDir := filepath.Join(root, "other")
	for _, d := range []string{apiDir, specDir, otherDir} {
		require.NoError(t, os.MkdirAll(d, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(d, "common.yaml"), []byte("type: object"), 0o644))
	}

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: apiDir})
	require.NoError(t, err)

	// Absolute SpecFilePath: the root spec lives outside BasePath.
	rootConfig := CreateOpenAPIIndexConfig()
	rootConfig.BasePath = apiDir
	rootConfig.SpecFilePath = filepath.Join(specDir, "spec.yaml")
	rolo := NewRolodex(rootConfig)
	rolo.AddLocalFS(apiDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo, specAbsolutePath: rootConfig.SpecAbsolutePath}
	rolo.SetRootIndex(idx)

	assert.Equal(t, filepath.Join(apiDir, "common.yaml"), idx.ResolveRelativeFilePath(specDir, "common.yaml"))
	assert.Equal(t, filepath.Join(otherDir, "common.yaml"), idx.ResolveRelativeFilePath(otherDir, "common.yaml"))

	// Relative SpecFilePath: the root spec lives under BasePath in a subdirectory.
	treeDir := filepath.Join(root, "tree")
	nestedDir := filepath.Join(treeDir, "specs")
	require.NoError(t, os.MkdirAll(nestedDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(treeDir, "common.yaml"), []byte("type: object"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(nestedDir, "common.yaml"), []byte("type: object"), 0o644))

	treeFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: treeDir})
	require.NoError(t, err)
	relRootConfig := CreateOpenAPIIndexConfig()
	relRootConfig.BasePath = treeDir
	relRootConfig.SpecFilePath = "specs/spec.yaml"
	relRolo := NewRolodex(relRootConfig)
	relRolo.AddLocalFS(treeDir, treeFS)

	relCfg := CreateOpenAPIIndexConfig()
	relCfg.BasePath = treeDir
	relCfg.Rolodex = relRolo
	relIdx := &SpecIndex{config: relCfg, rolodex: relRolo, specAbsolutePath: relRootConfig.SpecAbsolutePath}
	relRolo.SetRootIndex(relIdx)

	assert.Equal(t, filepath.Join(treeDir, "common.yaml"), relIdx.ResolveRelativeFilePath(nestedDir, "common.yaml"))
	assert.Equal(t, filepath.Join(otherDir, "common.yaml"), relIdx.ResolveRelativeFilePath(otherDir, "common.yaml"))
}

func TestResolveRelativeFilePath_BasePathPreferenceOnlyForRootDocument(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	nestedDir := filepath.Join(apiDir, "nested")
	require.NoError(t, os.MkdirAll(nestedDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(apiDir, "common.yaml"), []byte("type: object"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(nestedDir, "common.yaml"), []byte("type: object"), 0o644))
	rootSpec := filepath.Join(nestedDir, "openapi.yaml")
	require.NoError(t, os.WriteFile(rootSpec, []byte("openapi: 3.1.0"), 0o644))
	childSpec := filepath.Join(nestedDir, "child.yaml")
	require.NoError(t, os.WriteFile(childSpec, []byte("type: object"), 0o644))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: apiDir})
	require.NoError(t, err)
	rootConfig := CreateOpenAPIIndexConfig()
	rootConfig.BasePath = apiDir
	rootConfig.SpecAbsolutePath = rootSpec
	rolo := NewRolodex(rootConfig)
	rolo.AddLocalFS(apiDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	rootIdx := &SpecIndex{config: rootConfig, rolodex: rolo, specAbsolutePath: rootSpec}
	rolo.SetRootIndex(rootIdx)
	assert.Equal(t, filepath.Join(apiDir, "common.yaml"), rootIdx.ResolveRelativeFilePath(nestedDir, "common.yaml"))

	// An external document in the root's directory resolves relative to itself.
	childCfg := *rootConfig
	childCfg.SpecAbsolutePath = childSpec
	childIdx := &SpecIndex{config: &childCfg, rolodex: rolo, specAbsolutePath: childSpec}
	assert.Equal(t, filepath.Join(nestedDir, "common.yaml"), childIdx.ResolveRelativeFilePath(nestedDir, "common.yaml"))

	// A preloaded external index with no document path yet must not inherit the
	// root document's BasePath preference through the shared root configuration.
	preloadCfg := *rootConfig
	preloadCfg.SpecAbsolutePath = ""
	preloadIdx := &SpecIndex{config: &preloadCfg, rolodex: rolo}
	assert.Equal(t, filepath.Join(nestedDir, "common.yaml"), preloadIdx.ResolveRelativeFilePath(nestedDir, "common.yaml"))
}

func TestResolveRelativeFilePath_CoversPathBranches(t *testing.T) {
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	specDir := filepath.Join(root, "specs")
	require.NoError(t, os.MkdirAll(apiDir, 0o755))
	literal := filepath.Join(specDir, "specs", "Pet.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(literal), 0o755))
	require.NoError(t, os.WriteFile(literal, []byte("type: object"), 0o644))

	localFS, err := NewLocalFSWithConfig(&LocalFSConfig{BaseDirectory: apiDir})
	require.NoError(t, err)
	rolo := NewRolodex(CreateOpenAPIIndexConfig())
	rolo.AddLocalFS(apiDir, localFS)

	cfg := CreateOpenAPIIndexConfig()
	cfg.BasePath = apiDir
	cfg.Rolodex = rolo
	idx := &SpecIndex{config: cfg, rolodex: rolo}

	// Rooted references are not joined as literal relative paths.
	gotRooted := idx.ResolveRelativeFilePath(specDir, filepath.Join(specDir, "Pet.yaml"))
	assert.Equal(t, filepath.Join(specDir, "Pet.yaml"), gotRooted)

	// A literal candidate outside the registered roots, with overlap normalization changing the fallback.
	gotLiteral := idx.ResolveRelativeFilePath(specDir, filepath.Join("specs", "Pet.yaml"))
	assert.Equal(t, literal, gotLiteral)

	// rootSpecDirectory with fragments, nil index, and a bare relative SpecFilePath.
	var none *SpecIndex
	assert.Equal(t, "", none.rootSpecDirectory())
	assert.False(t, none.isRootDocument())

	rootConfig := CreateOpenAPIIndexConfig()
	rootConfig.BasePath = apiDir
	rootConfig.SpecAbsolutePath = filepath.Join(specDir, "spec.yaml") + "#/components/schemas/Pet"
	rolo.indexConfig = rootConfig
	assert.True(t, idx.isRootDocumentDir(specDir))

	bareConfig := CreateOpenAPIIndexConfig()
	bareConfig.BasePath = ""
	bareConfig.SpecFilePath = "spec.yaml"
	rolo.indexConfig = bareConfig
	bare := &SpecIndex{config: CreateOpenAPIIndexConfig(), rolodex: rolo}
	assert.NotEmpty(t, bare.rootSpecDirectory())
}
