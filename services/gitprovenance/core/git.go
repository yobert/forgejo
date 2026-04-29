// SPDX-License-Identifier: MIT

package core

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// NotesRef is the notes namespace gitcanvas reads to highlight the main line.
const NotesRef = "refs/notes/git-provenance"

// client bundles the context + repo path so the many small `git` calls
// the algorithm makes don't have to thread both through every helper.
// identityName/identityEmail are passed via `-c user.name=… -c user.email=…`
// so `git notes add` (which creates a commit on the notes ref) doesn't fail
// when the daemon's HOME has no committer identity configured.
type client struct {
	ctx           context.Context
	path          string
	identityName  string
	identityEmail string
}

// gitArgs prepends the `-C path -c user.name=… -c user.email=…` block. The
// identity overrides only matter for `git notes add`, but injecting them
// uniformly is cheaper than branching per-command and read-only commands
// ignore them.
func (g *client) gitArgs(args []string) []string {
	prefix := []string{
		"-C", g.path,
		"-c", "user.name=" + g.identityName,
		"-c", "user.email=" + g.identityEmail,
	}
	return append(prefix, args...)
}

func (g *client) output(args ...string) (string, error) {
	cmd := exec.CommandContext(g.ctx, "git", g.gitArgs(args)...)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

func (g *client) run(args ...string) error {
	_, err := g.output(args...)
	return err
}

type commit struct {
	hash    string
	parents []string
}

// loadGraph returns all commits reachable from tip, keyed by hash.
func (g *client) loadGraph(tip string) (map[string]*commit, error) {
	out, err := g.output("rev-list", "--parents", tip)
	if err != nil {
		return nil, err
	}
	graph := make(map[string]*commit)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		c := &commit{hash: fields[0], parents: fields[1:]}
		graph[c.hash] = c
	}
	return graph, nil
}

// loadChildren returns a map from commit hash to the set of commits that
// reference it as a parent, computed across every ref in the repo (so
// branches that diverge from main show up as children). Used to detect
// branch-off points on main.
func (g *client) loadChildren() (map[string][]string, error) {
	out, err := g.output("rev-list", "--all", "--parents")
	if err != nil {
		return nil, err
	}
	children := make(map[string][]string)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		child := fields[0]
		for _, parent := range fields[1:] {
			children[parent] = append(children[parent], child)
		}
	}
	return children, nil
}

// commitSubject returns the first line of a commit message.
func (g *client) commitSubject(hash string) (string, error) {
	out, err := g.output("log", "-1", "--format=%s", hash)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(out, "\n"), nil
}

// isAncestor reports whether ancestor is a (not-necessarily-strict)
// ancestor of descendant.
func (g *client) isAncestor(ancestor, descendant string) (bool, error) {
	cmd := exec.CommandContext(g.ctx, "git", g.gitArgs([]string{"merge-base", "--is-ancestor", ancestor, descendant})...)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// mergeBase returns the best common ancestor of a and b, or "" if none.
func (g *client) mergeBase(a, b string) (string, error) {
	out, err := g.output("merge-base", a, b)
	if err != nil {
		// Exit code 1 with no output means no common ancestor.
		return "", nil
	}
	return strings.TrimSpace(out), nil
}
