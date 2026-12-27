//go:build frameworksproof

package proof

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type templateEntry struct {
	path string
	mode fs.FileMode
	data []byte
}

type freezeTemplate struct {
	entries []templateEntry
	fixture freezeFixture
}

type templateStore struct {
	mu     sync.Mutex
	byName map[string]*freezeTemplate
}

var freezeTemplates = &templateStore{byName: map[string]*freezeTemplate{}}

func (s *templateStore) get(name string) *freezeTemplate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byName[name]
}

func (s *templateStore) put(name string, template *freezeTemplate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byName[name] = template
}

func captureFreezeTemplate(t *testing.T, f *freezeFixture) *freezeTemplate {
	t.Helper()
	template := &freezeTemplate{fixture: freezeFixture{
		pools: slices.Clone(f.pools), pairManifest: bytes.Clone(f.pairManifest), report: bytes.Clone(f.report),
		activeIdentity: bytes.Clone(f.activeIdentity), golden: bytes.Clone(f.golden), dump: bytes.Clone(f.dump), buildJSON: bytes.Clone(f.buildJSON),
	}}
	rootSuffix := strings.TrimPrefix(f.root, "/private")
	require.NoError(t, filepath.WalkDir(f.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(f.root, path)
		if err != nil {
			return err
		}
		item := templateEntry{path: rel, mode: info.Mode()}
		if !entry.IsDir() {
			require.True(t, info.Mode().IsRegular(), rel)
			if item.data, err = os.ReadFile(path); err != nil {
				return err
			}
			require.NotContains(t, string(item.data), rootSuffix, rel)
		}
		template.entries = append(template.entries, item)
		return nil
	}))
	return template
}

func (p *freezeTemplate) restore(t *testing.T, f *freezeFixture) {
	t.Helper()
	for _, entry := range p.entries {
		path := filepath.Join(f.root, entry.path)
		if entry.mode.IsDir() {
			require.NoError(t, os.MkdirAll(path, 0o700))
		} else {
			require.NoError(t, os.WriteFile(path, entry.data, 0o600))
		}
		require.NoError(t, os.Chmod(path, entry.mode.Perm()))
	}
	source := &p.fixture
	f.pools, f.pairManifest, f.report = slices.Clone(source.pools), bytes.Clone(source.pairManifest), bytes.Clone(source.report)
	f.activeIdentity, f.golden = bytes.Clone(source.activeIdentity), bytes.Clone(source.golden)
	f.dump, f.buildJSON = bytes.Clone(source.dump), bytes.Clone(source.buildJSON)
	f.bind(t)
}
