// This file owns the seen-session set: which session ids a driver already
// wrote, per store root and output folder. It is the only place that reads,
// prunes and saves that file.

package seen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"contrails/agent"
)

// Set is one driver's seen-session set. The zero value is not usable; call
// Open.
type Set struct {
	mu     sync.Mutex
	name   string
	file   string
	root   string
	logger agent.Logger
	seen   map[string]map[string]map[string]bool
	dirty  bool
}

// Open loads the seen set from file. The file's current shape is store root →
// output folder → ids; a legacy output folder → ids file is filed under
// defaultRoot. An empty file path keeps the set in memory only. A missing or
// broken file starts empty and logs once. Warnings are prefixed with name.
func Open(name, file, defaultRoot string, logger agent.Logger) *Set {
	set := &Set{
		name:   name,
		file:   file,
		root:   defaultRoot,
		logger: logger,
		seen:   make(map[string]map[string]map[string]bool),
	}
	set.load()
	return set
}

// load reads the persisted set. It runs before the set is shared, so it does
// not take the lock.
func (s *Set) load() {
	if s.file == "" {
		return
	}
	data, err := os.ReadFile(s.file)
	if err != nil {
		s.warnf("cannot read seen-session file %s: %v (starting empty)", s.file, err)
		return
	}

	var nested map[string]map[string][]string
	if err := json.Unmarshal(data, &nested); err == nil {
		for root, outputs := range nested {
			rootSet := make(map[string]map[string]bool, len(outputs))
			for outputDir, ids := range outputs {
				if set := idSet(ids); len(set) > 0 {
					rootSet[outputDir] = set
				}
			}
			if len(rootSet) > 0 {
				s.seen[root] = rootSet
			}
		}
		return
	}

	var legacy map[string][]string
	if err := json.Unmarshal(data, &legacy); err != nil {
		s.warnf("cannot parse seen-session file %s: %v (starting empty)", s.file, err)
		return
	}
	rootSet := make(map[string]map[string]bool, len(legacy))
	for outputDir, ids := range legacy {
		if set := idSet(ids); len(set) > 0 {
			rootSet[outputDir] = set
		}
	}
	if len(rootSet) > 0 {
		s.seen[s.root] = rootSet
	}
}

// idSet turns a persisted id list into a set.
func idSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			set[id] = true
		}
	}
	return set
}

// Record remembers that outputDir has a contrail for id under root.
func (s *Set) Record(root, outputDir, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rootSet := s.seen[root]
	if rootSet == nil {
		rootSet = make(map[string]map[string]bool)
		s.seen[root] = rootSet
	}
	set := rootSet[outputDir]
	if set == nil {
		set = make(map[string]bool)
		rootSet[outputDir] = set
	}
	if !set[id] {
		set[id] = true
		s.dirty = true
	}
}

// Has reports whether outputDir has a contrail for id under root.
func (s *Set) Has(root, outputDir, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[root][outputDir][id]
}

// Sweep drops the ids outputDir wrote under root that present lacks, prunes
// empty maps, and reports each dropped id through onGone outside the lock in
// sorted order.
func (s *Set) Sweep(root, outputDir string, present map[string]bool, onGone func(id, outputDir string)) {
	s.mu.Lock()
	rootSet := s.seen[root]
	set := rootSet[outputDir]
	if len(set) == 0 {
		s.mu.Unlock()
		return
	}
	var gone []string
	for id := range set {
		if !present[id] {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	for _, id := range gone {
		delete(set, id)
		s.dirty = true
	}
	if len(set) == 0 {
		delete(rootSet, outputDir)
	}
	if len(rootSet) == 0 {
		delete(s.seen, root)
	}
	s.mu.Unlock()

	for _, id := range gone {
		if onGone != nil {
			onGone(id, outputDir)
		}
	}
}

// Save writes the set when it changed. An empty file path keeps it in memory.
func (s *Set) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.file == "" || !s.dirty {
		return
	}

	stored := make(map[string]map[string][]string, len(s.seen))
	for root, outputs := range s.seen {
		rootStored := make(map[string][]string, len(outputs))
		for outputDir, set := range outputs {
			ids := make([]string, 0, len(set))
			for id := range set {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			if len(ids) > 0 {
				rootStored[outputDir] = ids
			}
		}
		if len(rootStored) > 0 {
			stored[root] = rootStored
		}
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		s.warnf("cannot encode seen-session file: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o755); err != nil {
		s.warnf("cannot create seen-session directory: %v", err)
		return
	}
	if err := os.WriteFile(s.file, data, 0o644); err != nil {
		s.warnf("cannot write seen-session file %s: %v", s.file, err)
		return
	}
	s.dirty = false
}

// warnf logs through the configured logger, if any, prefixed with the
// driver name.
func (s *Set) warnf(format string, args ...interface{}) {
	if s.logger == nil {
		return
	}
	if s.name != "" {
		format = s.name + ": " + format
	}
	agent.LogWarningf(s.logger, format, args...)
}
