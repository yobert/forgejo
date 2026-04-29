// SPDX-License-Identifier: MIT

// Package core is the I/O-touching half of gitprovenance: it shells out
// to git, parses the graph, walks it, and writes notes. The pure
// algorithm details live alongside (annotate.go, topology.go, prs.go)
// and the `state` struct in annotate.go is the shared workspace.
//
// Forgejo registers a notifier (see ../notifier.go) that runs Run on
// every push to a repo's default branch; the standalone CLI in
// contrib/git-provenance/ uses the same Run with caller-discovered
// repos.
//
// The algorithm is described in the project's DESIGN.md.
package core

import (
	"context"
	"fmt"
)

// Config controls optional heuristics. Default zero value (no
// heuristics) is "annotate only what we're sure of — leave gaps over
// guesses".
type Config struct {
	// Dry, when true, skips writes; ops are still computed and
	// reported via the logf callback (if any).
	Dry bool
	// Topology enables shape-based main-parent guessing for ambiguous
	// merges.
	Topology bool
	// PRs enables commit-message-based main-parent guessing
	// (recognizes GitHub / GitLab / Bitbucket PR-merge conventions).
	PRs bool
	// IdentityName / IdentityEmail are the committer identity used
	// when writing notes (each `git notes add` creates a commit on
	// the notes ref). Passed via `-c user.name=… -c user.email=…`,
	// so the operation works even when the calling process — like
	// the Forgejo daemon — has no HOME-level git identity. Zero
	// values fall back to "git-provenance" / "noreply@localhost".
	IdentityName  string
	IdentityEmail string
}

// Run annotates provenance notes on the given repo. `branch` is the
// branch name to write into note bodies (e.g. "main") and `tip` is the
// commit SHA to walk back from. Forgejo passes repo.DefaultBranch + the
// SHA the push moved to; standalone resolves these from
// origin/main / origin/master / origin/trunk.
//
// `logf` may be nil (Forgejo path); the standalone CLI passes a
// function that prints each op to stdout (matching the original tool's
// repo-prefixed line format).
func Run(ctx context.Context, repoPath, branch, tip string, cfg Config, logf func(format string, a ...any)) error {
	if branch == "" {
		return fmt.Errorf("gitprovenance: empty branch")
	}
	if tip == "" {
		return fmt.Errorf("gitprovenance: empty tip")
	}
	return annotate(newClient(ctx, repoPath, cfg), branch, tip, cfg, logf)
}

// RemoveAll deletes every note on the provenance ref. Used by the
// standalone CLI's --remove-all flag for testing; not exposed through
// Forgejo's UI.
func RemoveAll(ctx context.Context, repoPath string, dry bool, logf func(format string, a ...any)) error {
	g := newClient(ctx, repoPath, Config{Dry: dry})
	notes, err := g.loadNotes()
	if err != nil {
		return err
	}
	var ops []op
	for c, body := range notes {
		ops = append(ops, op{kind: opRemove, commit: c, body: body})
	}
	return g.applyOps(ops, dry, logf)
}

func newClient(ctx context.Context, repoPath string, cfg Config) *client {
	name := cfg.IdentityName
	email := cfg.IdentityEmail
	if name == "" {
		name = "git-provenance"
	}
	if email == "" {
		email = "noreply@localhost"
	}
	return &client{ctx: ctx, path: repoPath, identityName: name, identityEmail: email}
}
