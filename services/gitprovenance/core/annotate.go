// SPDX-License-Identifier: MIT

package core

import (
	"fmt"
	"strings"
)

type state struct {
	g             *client
	branch        string
	tip           string
	cfg           Config
	graph         map[string]*commit
	children      map[string][]string
	existingNotes map[string]string
	known         map[string]bool
	noteWorthy    map[string]string
	knownMerges   []string
}


func annotate(g *client, branch, tip string, cfg Config, logf func(format string, a ...any)) error {
	graph, err := g.loadGraph(tip)
	if err != nil {
		return fmt.Errorf("load graph: %w", err)
	}
	children, err := g.loadChildren()
	if err != nil {
		return fmt.Errorf("load children: %w", err)
	}
	notes, err := g.loadNotes()
	if err != nil {
		return fmt.Errorf("load notes: %w", err)
	}
	s := &state{
		g:             g,
		branch:        branch,
		tip:           tip,
		cfg:           cfg,
		graph:         graph,
		children:      children,
		existingNotes: notes,
		known:         map[string]bool{},
		noteWorthy:    map[string]string{},
	}

	s.walkFromKnown(tip, true)

	for _, c := range s.findArticulationPoints() {
		if s.known[c] {
			continue
		}
		// mandatory=false: articulation points aren't necessarily branch-offs
		// or main-line successors of one. Let walkFrom decide based on the
		// commit's neighborhood. Merges in walkFromKnown are marked regardless.
		s.walkFromKnown(c, false)
		s.walkForward(c)
	}

	for {
		progress := false
		for _, c := range s.findSolePathForward() {
			s.walkFromKnown(c, true)
			s.walkForward(c)
			progress = true
		}
		if cfg.Topology {
			for _, c := range s.findTopologyIslands() {
				s.walkFromKnown(c, true)
				s.walkForward(c)
				progress = true
			}
		}
		if !progress {
			break
		}
	}

	return g.applyOps(s.computeOps(), cfg.Dry, logf)
}

func (s *state) walkFromKnown(start string, mandatory bool) {
	c, ok := s.graph[start]
	if !ok {
		return
	}

	if len(c.parents) >= 2 {
		if s.known[start] {
			return
		}
		s.known[start] = true
		s.knownMerges = append(s.knownMerges, start)
		body, mainParent := s.resolveMainParent(start)
		if body == "" {
			// We're sure this merge was on main (the caller wouldn't have
			// invoked us otherwise) but we couldn't resolve its main-parent.
			// Record a bare branch-name note; the walk stops here.
			s.noteWorthy[start] = s.branch
			return
		}
		s.noteWorthy[start] = body
		s.walkFrom(mainParent)
		return
	}

	if s.known[start] {
		return
	}
	if mandatory {
		s.noteWorthy[start] = s.branch
	}
	s.walkFrom(start)
}

// walkForward propagates "on main" status forward from a known on-main
// commit through unique main-bound children. Sound under no-force-push:
// if X is on main and exactly one of its children is also an ancestor of
// origin/main, main moved forward through that child. Stops at
// divergences with multiple main-bound children, at the tip, or at a
// commit already known.
func (s *state) walkForward(start string) {
	cur := start
	for {
		var mainBound []string
		for _, k := range s.children[cur] {
			if _, ok := s.graph[k]; ok {
				mainBound = append(mainBound, k)
			}
		}
		if len(mainBound) != 1 {
			return
		}
		next := mainBound[0]
		if s.known[next] {
			return
		}
		s.known[next] = true
		c := s.graph[next]
		if len(c.parents) >= 2 {
			s.knownMerges = append(s.knownMerges, next)
			body := fmt.Sprintf("%s:%s", s.branch, cur)
			if existing, ok := s.existingNotes[next]; ok {
				if mp, okp := parseMainParentNote(existing, s.branch); okp {
					for _, p := range c.parents {
						if p == mp {
							body = existing
							break
						}
					}
				}
			}
			s.noteWorthy[next] = body
		} else if len(s.children[next]) >= 2 || len(s.children[cur]) >= 2 {
			s.noteWorthy[next] = s.branch
		}
		cur = next
	}
}

func (s *state) walkFrom(start string) {
	stack := []string{start}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s.known[cur] {
			continue
		}
		s.known[cur] = true
		c, ok := s.graph[cur]
		if !ok {
			continue
		}
		if len(c.parents) >= 2 {
			s.knownMerges = append(s.knownMerges, cur)
			body, mainParent := s.resolveMainParent(cur)
			if body == "" {
				// Reached via a known main-parent of a descendant, so this
				// merge was on main; its own main-parent just isn't resolvable.
				s.noteWorthy[cur] = s.branch
				continue
			}
			s.noteWorthy[cur] = body
			stack = append(stack, mainParent)
		} else if len(c.parents) == 1 {
			parent := c.parents[0]
			if len(s.children[cur]) >= 2 || len(s.children[parent]) >= 2 {
				// cur is itself a branch-off point, or cur is the main-line
				// successor of one. Either way, preserve its note so future
				// merges from the sibling branch can be resolved.
				s.noteWorthy[cur] = s.branch
			}
			stack = append(stack, parent)
		}
	}
}

// resolveMainParent returns (note body, main-parent hash) for a merge
// commit, or ("", "") if we cannot determine it.
func (s *state) resolveMainParent(mergeHash string) (string, string) {
	c := s.graph[mergeHash]

	// 1. Existing note — authoritative.
	if existing, ok := s.existingNotes[mergeHash]; ok {
		if mp, okp := parseMainParentNote(existing, s.branch); okp {
			for _, p := range c.parents {
				if p == mp {
					return existing, mp
				}
			}
			// Parent named by note isn't actually a parent — ignore.
		}
	}

	// 2. Merge-base annotation lookup: if the merge-base of the two
	// parents is annotated as a branch-off point and has exactly one
	// annotated child, the parent descended from that child is the
	// main-parent.
	if mp, ok := s.mergeBaseMainParent(mergeHash); ok {
		return fmt.Sprintf("%s:%s", s.branch, mp), mp
	}

	var chosen string
	choose := func(label, mp string) bool {
		if mp == "" {
			return true
		}
		if chosen != "" && chosen != mp {
			// Conflict between heuristics.
			return false
		}
		chosen = mp
		_ = label
		return true
	}

	if s.cfg.PRs {
		mp, _ := s.prMainParent(mergeHash)
		if !choose("prs", mp) {
			return "", ""
		}
	}
	if s.cfg.Topology {
		mp, _ := s.topologyRuleAMainParent(mergeHash)
		if !choose("topology", mp) {
			return "", ""
		}
	}

	if chosen == "" {
		return "", ""
	}
	return fmt.Sprintf("%s:%s", s.branch, chosen), chosen
}

// mergeBaseMainParent applies the merge-base annotation rule. For a
// 2-parent merge whose merge-base is annotated as on main and has exactly
// one annotated child, returns the parent descended from that child.
func (s *state) mergeBaseMainParent(mergeHash string) (string, bool) {
	c := s.graph[mergeHash]
	if len(c.parents) != 2 {
		return "", false
	}
	p1, p2 := c.parents[0], c.parents[1]
	mb, err := s.g.mergeBase(p1, p2)
	if err != nil || mb == "" {
		return "", false
	}
	if note, has := s.existingNotes[mb]; !has || !isOnBranchNote(note, s.branch) {
		return "", false
	}
	var annotatedChildren []string
	for _, child := range s.children[mb] {
		if n, ok := s.existingNotes[child]; ok && isOnBranchNote(n, s.branch) {
			annotatedChildren = append(annotatedChildren, child)
		}
	}
	if len(annotatedChildren) != 1 {
		return "", false
	}
	succ := annotatedChildren[0]
	a1, err := s.g.isAncestor(succ, p1)
	if err != nil {
		return "", false
	}
	a2, err := s.g.isAncestor(succ, p2)
	if err != nil {
		return "", false
	}
	if a1 && !a2 {
		return p1, true
	}
	if a2 && !a1 {
		return p2, true
	}
	return "", false
}

// isOnBranchNote reports whether a note body indicates the commit was on
// the named branch — either the bare branch name or `branch:<hash>` for
// merges.
func isOnBranchNote(note, branch string) bool {
	note = strings.TrimSpace(note)
	if note == branch {
		return true
	}
	return strings.HasPrefix(note, branch+":")
}

func parseMainParentNote(note, branch string) (string, bool) {
	// Accept either plain `branch` (linear commit on branch) or
	// `branch:<hash>`.
	note = strings.TrimSpace(note)
	if note == branch {
		return "", false
	}
	prefix := branch + ":"
	if !strings.HasPrefix(note, prefix) {
		return "", false
	}
	return strings.TrimPrefix(note, prefix), true
}

func (s *state) computeOps() []op {
	var ops []op

	for c, body := range s.noteWorthy {
		existing, has := s.existingNotes[c]
		if !has || existing != body {
			ops = append(ops, op{kind: opAdd, commit: c, body: body})
		}
	}

	for c, body := range s.existingNotes {
		if !s.known[c] {
			continue
		}
		if _, keep := s.noteWorthy[c]; keep {
			continue
		}
		ops = append(ops, op{kind: opRemove, commit: c, body: body})
	}

	return ops
}
