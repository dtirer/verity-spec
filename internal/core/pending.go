package core

import (
	"fmt"
	"slices"
	"sort"
)

// hasTest reports whether a platform folder has a test for the criterion.
func hasTest(s *Spec, platform, id string) bool {
	rep, err := CheckPlatform(s, platform, nil, &Issues{})
	if err != nil { // no folder yet
		return false
	}
	c := rep.Criteria[id]
	return c != nil && len(c.Tests) > 0
}

// sortPending orders a pending list the way criteria appear in the spec.
func sortPending(s *Spec, ids []string) {
	pos := map[string]int{}
	for i, c := range s.Ordered() {
		pos[c.ID] = i
	}
	sort.SliceStable(ids, func(i, j int) bool {
		pi, iok := pos[ids[i]]
		pj, jok := pos[ids[j]]
		if iok != jok {
			return iok
		}
		return pi < pj
	})
}

// PendingAdd marks criteria as pending. With no platforms given, it picks every platform
// that owns the criterion and has no test for it yet. It returns platform -> IDs added.
func PendingAdd(s *Spec, ids, platforms []string) (map[string][]string, error) {
	added := map[string][]string{}
	for _, id := range ids {
		c := s.Criteria[id]
		if c == nil || c.Removed() {
			return added, fmt.Errorf("%s is not an active criterion", id)
		}
		targets := platforms
		if len(targets) == 0 {
			for _, p := range s.Config.Names() {
				if s.Config.Owns(c, p) && !hasTest(s, p, id) {
					targets = append(targets, p)
				}
			}
		}
		for _, p := range targets {
			if _, ok := s.Config.Platform(p); !ok {
				return added, fmt.Errorf("'%s' is not a platform in %s", p, ConfigFile)
			}
			if !s.Config.Owns(c, p) {
				return added, fmt.Errorf("%s doesn't own %s (owner: %s), so it can't be pending there", p, id, c.Attrs["owner"])
			}
			if s.Config.IsPending(p, id) {
				continue
			}
			if s.Config.Pending == nil {
				s.Config.Pending = map[string][]string{}
			}
			s.Config.Pending[p] = append(s.Config.Pending[p], id)
			sortPending(s, s.Config.Pending[p])
			added[p] = append(added[p], id)
		}
	}
	return added, nil
}

// PendingRemove takes criteria off the pending lists of the given platforms (all when none).
func PendingRemove(s *Spec, ids, platforms []string) map[string][]string {
	removed := map[string][]string{}
	for p, list := range s.Config.Pending {
		if len(platforms) > 0 && !slices.Contains(platforms, p) {
			continue
		}
		kept := list[:0:0]
		for _, id := range list {
			if slices.Contains(ids, id) {
				removed[p] = append(removed[p], id)
			} else {
				kept = append(kept, id)
			}
		}
		setPending(s, p, kept)
	}
	return removed
}

// PendingPrune drops entries that no longer belong: the platform has a test for it, doesn't
// own it, or it is removed or gone. Returns platform -> IDs dropped.
func PendingPrune(s *Spec) map[string][]string {
	pruned := map[string][]string{}
	for p, list := range s.Config.Pending {
		_, platformExists := s.Config.Platform(p)
		kept := list[:0:0]
		for _, id := range list {
			c := s.Criteria[id]
			if !platformExists || c == nil || c.Removed() || !s.Config.Owns(c, p) || hasTest(s, p, id) {
				pruned[p] = append(pruned[p], id)
			} else {
				kept = append(kept, id)
			}
		}
		setPending(s, p, kept)
	}
	return pruned
}

func setPending(s *Spec, platform string, ids []string) {
	if len(ids) == 0 {
		delete(s.Config.Pending, platform)
	} else {
		s.Config.Pending[platform] = ids
	}
	if len(s.Config.Pending) == 0 {
		s.Config.Pending = nil
	}
}
