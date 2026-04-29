// SPDX-License-Identifier: MIT

package core

// topologyRuleAMainParent applies the "merge-with-ancestor" rule:
// if one parent of a 2-parent merge is an ancestor of the other, the
// ancestor was the main parent.
func (s *state) topologyRuleAMainParent(mergeHash string) (string, bool) {
	c := s.graph[mergeHash]
	if len(c.parents) != 2 {
		return "", false
	}
	p1, p2 := c.parents[0], c.parents[1]
	a12, err := s.g.isAncestor(p1, p2)
	if err != nil {
		return "", false
	}
	a21, err := s.g.isAncestor(p2, p1)
	if err != nil {
		return "", false
	}
	if a12 && !a21 {
		return p1, true
	}
	if a21 && !a12 {
		return p2, true
	}
	return "", false
}

// findSolePathForward applies the "sole path forwards" rule. For any
// commit X that is an ancestor of origin/main (i.e., in s.graph), if X
// has multiple children but exactly one of them is also an ancestor of
// origin/main, that child was on main. Returns newly-identified commits
// not already in s.known.
func (s *state) findSolePathForward() []string {
	var result []string
	seen := map[string]bool{}
	for hash := range s.graph {
		kids := s.children[hash]
		if len(kids) < 2 {
			continue
		}
		var mainBound []string
		for _, k := range kids {
			if _, ok := s.graph[k]; ok {
				mainBound = append(mainBound, k)
			}
		}
		if len(mainBound) != 1 {
			continue
		}
		sole := mainBound[0]
		if s.known[sole] || seen[sole] {
			continue
		}
		seen[sole] = true
		result = append(result, sole)
	}
	return result
}

// findTopologyIslands applies the "nested diamond" rule to each known
// merge: for a merge with 2+ parents, compute pairwise merge-bases of
// its parents. If the distinct merge-bases include more than one
// commit, the most recent one is known to have been on main. Returns
// newly-identified commits that aren't already in s.known.
func (s *state) findTopologyIslands() []string {
	var result []string
	seen := map[string]bool{}
	for _, merge := range s.knownMerges {
		c := s.graph[merge]
		if len(c.parents) < 2 {
			continue
		}
		bases := map[string]bool{}
		for i := 0; i < len(c.parents); i++ {
			for j := i + 1; j < len(c.parents); j++ {
				mb, err := s.g.mergeBase(c.parents[i], c.parents[j])
				if err != nil || mb == "" {
					continue
				}
				bases[mb] = true
			}
		}
		if len(bases) <= 1 {
			continue
		}
		// Select the most-descendant base (the "max").
		var chosen string
		baseList := make([]string, 0, len(bases))
		for b := range bases {
			baseList = append(baseList, b)
		}
		chosen = baseList[0]
		for _, b := range baseList[1:] {
			anc, err := s.g.isAncestor(chosen, b)
			if err == nil && anc {
				chosen = b
				continue
			}
			anc2, err := s.g.isAncestor(b, chosen)
			if err == nil && anc2 {
				continue
			}
			// Neither ancestor of the other — ambiguous, abandon.
			chosen = ""
			break
		}
		if chosen == "" || s.known[chosen] || seen[chosen] {
			continue
		}
		seen[chosen] = true
		result = append(result, chosen)
	}
	return result
}
