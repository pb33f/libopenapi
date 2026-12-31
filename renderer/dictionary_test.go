// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package renderer

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestDictionaryKeepsItsWords(t *testing.T) {
	location := filepath.Join(t.TempDir(), "words")
	words := dictionary{location: location}
	assert.Empty(t, words.load())

	// Finding none is not kept: the file may be there next time.
	require.NoError(t, os.WriteFile(location, []byte("cotton\nshirt"), 0o644))
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { assert.Equal(t, []string{"cotton", "shirt"}, words.load()) })
	}
	wg.Wait()

	require.NoError(t, os.Remove(location))
	assert.Equal(t, []string{"cotton", "shirt"}, words.load())
}
