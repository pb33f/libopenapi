// Copyright 2022-2025 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package low

import (
	"encoding/binary"
	"hash/maphash"
	"slices"
	"strings"
	"sync"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/orderedmap"
)

// globalHashSeed ensures consistent hashes across all pooled instances.
// Set once at init, deterministic within a process run.
var globalHashSeed maphash.Seed

func init() {
	globalHashSeed = maphash.MakeSeed()
}

// hasherPool pools maphash.Hash instances for reuse
var hasherPool = sync.Pool{
	New: func() any {
		h := &maphash.Hash{}
		h.SetSeed(globalHashSeed)
		return h
	},
}

// visitedPool pools visited maps for hashNodeTree to reduce allocations.
var visitedPool = sync.Pool{
	New: func() any { return make(map[*yaml.Node]bool, 32) },
}

// getVisitedMap returns a cleared map from the pool.
func getVisitedMap() map[*yaml.Node]bool {
	return visitedPool.Get().(map[*yaml.Node]bool)
}

// putVisitedMap returns a map to the pool, discarding maps that grew too large.
func putVisitedMap(m map[*yaml.Node]bool) {
	if len(m) > 1024 {
		return // let GC collect oversized maps
	}
	clear(m)
	visitedPool.Put(m)
}

// ClearNodePools does nothing. Pooled visited maps are cleared before they are returned to the pool, so they
// never hold *yaml.Node pointers between uses and there is nothing to release.
//
// Deprecated: there is no longer anything to clear. Replacing the pool while other goroutines used it was also
// a data race.
func ClearNodePools() {}

// WithHasher provides a pooled hasher for the duration of fn.
// The hasher is automatically returned to the pool after fn completes.
// This pattern eliminates forgotten PutHasher() bugs.
func WithHasher(fn func(h *maphash.Hash) uint64) uint64 {
	hasher := hasherPool.Get().(*maphash.Hash)
	hasher.Reset()
	result := fn(hasher)
	hasherPool.Put(hasher)
	return result
}

// HashBool writes a boolean as a single byte.
func HashBool(h *maphash.Hash, b bool) {
	if b {
		h.WriteByte(1)
	} else {
		h.WriteByte(0)
	}
}

// HashInt64 writes an int64 without allocation using binary encoding.
func HashInt64(h *maphash.Hash, n int64) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(n))
	h.Write(buf[:])
}

// HashUint64 writes another hash value (for composition of nested Hashable objects).
func HashUint64(h *maphash.Hash, v uint64) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], v)
	h.Write(buf[:])
}

// HASH_PIPE is the separator byte used between hash fields. :)
const HASH_PIPE = '|'

// HashLabel writes the name of a field ahead of its value. Labelling every field that is only written when it is
// set means two fields holding the same value, like minimum and maximum, can never produce the same hash.
func HashLabel(h *maphash.Hash, label string) {
	h.WriteString(label)
	h.WriteByte(':')
}

// HashString writes a labelled string. The length goes ahead of the string, so a value that contains the separator
// cannot run on into the field after it.
func HashString(h *maphash.Hash, label, value string) {
	HashLabel(h, label)
	HashInt64(h, int64(len(value)))
	h.WriteString(value)
	h.WriteByte(HASH_PIPE)
}

// HashMap writes a labelled map as the key and value hash of every entry, in key order. Sorting keeps the order the
// entries were declared in out of the hash, while writing the keys means renaming an entry changes it.
func HashMap[V any](h *maphash.Hash, label string, m *orderedmap.Map[KeyReference[string], ValueReference[V]]) {
	if m == nil || m.Len() == 0 {
		return
	}

	HashLabel(h, label)
	HashInt64(h, int64(m.Len()))
	write := func(key string, value V) {
		HashInt64(h, int64(len(key)))
		h.WriteString(key)
		h.WriteString(GenerateHashString(value))
		h.WriteByte(HASH_PIPE)
	}
	if m.Len() == 1 {
		for k, v := range m.FromOldest() {
			write(k.Value, v.Value)
		}
		return
	}

	type entry struct {
		key   string
		value V
	}
	entries := make([]entry, 0, m.Len())
	for k, v := range m.FromOldest() {
		entries = append(entries, entry{key: k.Value, value: v.Value})
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.key, b.key) })
	for _, e := range entries {
		write(e.key, e.value)
	}
}

// HashHeaders writes a map of headers as the name and value hash of every entry, in name order. Header names are
// case-insensitive, so a name is written in lower case, unless the map spells it in more than one way.
func HashHeaders[V any](h *maphash.Hash, m *orderedmap.Map[KeyReference[string], ValueReference[V]]) {
	if m == nil || m.Len() == 0 {
		return
	}

	type entry struct {
		name  string
		value V
	}
	entries := make([]entry, 0, m.Len())
	for k, v := range m.FromOldest() {
		entries = append(entries, entry{name: k.Value, value: v.Value})
	}
	slices.SortFunc(entries, func(a, b entry) int {
		if c := compareFold(a.name, b.name); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})

	for i, e := range entries {
		if i > 0 && strings.EqualFold(entries[i-1].name, e.name) ||
			i < len(entries)-1 && strings.EqualFold(entries[i+1].name, e.name) {
			h.WriteString(e.name)
		} else {
			for j := range len(e.name) {
				h.WriteByte(lowerASCII(e.name[j]))
			}
		}
		h.WriteByte('-')
		h.WriteString(GenerateHashString(e.value))
		h.WriteByte(HASH_PIPE)
	}
}

// compareFold compares two header names, which are ASCII, ignoring case and without allocating.
func compareFold(a, b string) int {
	for i := range min(len(a), len(b)) {
		if x, y := lowerASCII(a[i]), lowerASCII(b[i]); x != y {
			return int(x) - int(y)
		}
	}
	return len(a) - len(b)
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		c += 'a' - 'A'
	}
	return c
}
