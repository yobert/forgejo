// SPDX-License-Identifier: MIT

package core

import "math/bits"

// findArticulationPoints returns commits in graph that lie on every path
// from any source (commit with no parents in graph) to the tip — i.e.,
// dominators of the tip in the reachable-from-origin/main subgraph. Such
// commits must have been on origin/main historically: under no-force-push,
// the first-parent chain of origin/main is one such source-to-tip path, so
// any dominator of the tip lies on it.
//
// Computed via post-dominator bitsets in reverse topological order:
// pdom(X) = {X} ∪ ⋂_{c child in graph} pdom(c). The articulation set is
// the intersection of pdom(source) over every source. Memory O(N^2 / 8)
// bytes; suitable for repos up to a few hundred thousand commits.
func (s *state) findArticulationPoints() []string {
	n := len(s.graph)
	if n < 2 {
		return nil
	}

	idx := make(map[string]int, n)
	hashes := make([]string, 0, n)
	for h := range s.graph {
		idx[h] = len(hashes)
		hashes = append(hashes, h)
	}

	inDeg := make([]int, n)
	for h, c := range s.graph {
		for _, p := range c.parents {
			if _, ok := s.graph[p]; ok {
				inDeg[idx[h]]++
			}
		}
	}
	queue := make([]int, 0, n)
	for i, d := range inDeg {
		if d == 0 {
			queue = append(queue, i)
		}
	}
	sources := append([]int(nil), queue...)
	topo := make([]int, 0, n)
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		topo = append(topo, x)
		for _, c := range s.children[hashes[x]] {
			ci, ok := idx[c]
			if !ok {
				continue
			}
			inDeg[ci]--
			if inDeg[ci] == 0 {
				queue = append(queue, ci)
			}
		}
	}
	if len(topo) != n || len(sources) == 0 {
		return nil
	}

	words := (n + 63) / 64
	pdom := make([][]uint64, n)
	for i := len(topo) - 1; i >= 0; i-- {
		x := topo[i]
		var bs []uint64
		first := true
		for _, c := range s.children[hashes[x]] {
			ci, ok := idx[c]
			if !ok {
				continue
			}
			if first {
				bs = make([]uint64, words)
				copy(bs, pdom[ci])
				first = false
			} else {
				for j := range bs {
					bs[j] &= pdom[ci][j]
				}
			}
		}
		if first {
			bs = make([]uint64, words)
		}
		bs[x/64] |= 1 << uint(x%64)
		pdom[x] = bs
	}

	arti := make([]uint64, words)
	copy(arti, pdom[sources[0]])
	for _, src := range sources[1:] {
		for j := range arti {
			arti[j] &= pdom[src][j]
		}
	}

	count := 0
	for _, w := range arti {
		count += bits.OnesCount64(w)
	}
	result := make([]string, 0, count)
	for i := 0; i < n; i++ {
		if arti[i/64]&(1<<uint(i%64)) == 0 {
			continue
		}
		if s.known[hashes[i]] {
			continue
		}
		result = append(result, hashes[i])
	}
	return result
}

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
// commit X known to be on main, if X has multiple children but exactly
// one of them is also an ancestor of origin/main, that child was on
// main too. Returns newly-identified commits not already in s.known.
//
// X must be on main, not merely an ancestor of origin/main: if X is on
// a side branch that eventually merges to main, X's unique main-bound
// child is on the same side branch — also reaches origin/main, but not
// on the first-parent chain. Iterating over arbitrary ancestors would
// mark side-branch commits as on main.
func (s *state) findSolePathForward() []string {
	var result []string
	seen := map[string]bool{}
	for hash := range s.graph {
		if !s.known[hash] {
			continue
		}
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
