// SPDX-License-Identifier: MIT

package gitcanvas

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"

	"forgejo.org/modules/git"
	"forgejo.org/services/gitcanvas/extract"
)

// refsSnapshot bundles the cheap output of GetRefs (the per-commit ref
// label map for the frontend) with the cache key used to decide whether a
// recompute is needed. The cache lookup runs against `key`; on a miss,
// `labels` is reused by fetchCommits so we don't re-list refs.
type refsSnapshot struct {
	labels map[string][]string // commit-SHA → []formatted ref label
	key    string              // sha1 of every (sha, refname) sorted
}

// readRefs is the cheap leg of the fetch: list refs, build the ref-label
// map and a stable cache key. Should be fast even on huge repos because
// it only touches the refs DB, not the commit graph.
func readRefs(gitRepo *git.Repository) (refsSnapshot, error) {
	refs, err := gitRepo.GetRefs()
	if err != nil {
		return refsSnapshot{}, fmt.Errorf("GetRefs: %w", err)
	}

	type rt struct{ sha, name string }
	tips := make([]rt, 0, len(refs))
	labels := make(map[string][]string, len(refs))

	for _, r := range refs {
		if r.Name == "" || strings.HasSuffix(r.Name, "/HEAD") {
			continue
		}
		sha := r.Object.String()
		tips = append(tips, rt{sha, r.Name})

		// Label the ref for the frontend the same way the standalone
		// extract.ParseRefs does. Refs that don't match one of these
		// shapes (refs/pull/*, refs/notes/*, etc.) still feed the cache
		// key — a move there correctly invalidates — but we skip
		// surfacing them to the UI to keep it uncluttered.
		var label string
		switch {
		case strings.HasPrefix(r.Name, "refs/tags/"):
			label = "tag:" + strings.TrimPrefix(r.Name, "refs/tags/")
		case strings.HasPrefix(r.Name, "refs/heads/"):
			label = strings.TrimPrefix(r.Name, "refs/heads/")
		case strings.HasPrefix(r.Name, "refs/remotes/"):
			label = strings.TrimPrefix(r.Name, "refs/remotes/")
		default:
			continue
		}
		labels[sha] = append(labels[sha], label)
	}

	sort.Slice(tips, func(i, j int) bool {
		if tips[i].sha != tips[j].sha {
			return tips[i].sha < tips[j].sha
		}
		return tips[i].name < tips[j].name
	})
	var keyBuf bytes.Buffer
	for _, t := range tips {
		keyBuf.WriteString(t.sha)
		keyBuf.WriteByte(' ')
		keyBuf.WriteString(t.name)
		keyBuf.WriteByte('\n')
	}
	return refsSnapshot{labels: labels, key: hashString(keyBuf.Bytes())}, nil
}

// fetchCommits is the expensive leg: run git log, parse the stream, mark
// the main line. Reuses the labels from readRefs so we don't re-list refs.
//
// Main-line marking comes from refs/notes/git-provenance notes when
// present (see extract.MarkMainLine). Repos without those notes get no
// highlighting — we deliberately don't fall back to first-parent because
// non-PR merges make first-parent unreliable.
func fetchCommits(ctx context.Context, gitRepo *git.Repository, snap refsSnapshot) ([]extract.Commit, error) {
	var stdout bytes.Buffer
	logCmd := git.NewCommand(ctx, "log", "--exclude=refs/notes/*", "--all", "--date-order").
		AddArguments(extract.LogFormat)
	if err := logCmd.Run(&git.RunOpts{
		Dir:    gitRepo.Path,
		Stdout: &stdout,
	}); err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	commits, err := extract.ParseLog(&stdout, snap.labels)
	if err != nil {
		return nil, err
	}
	provenance := extract.ExtractProvenanceFromPath(gitRepo.Path)
	extract.MarkMainLine(commits, provenance)
	return commits, nil
}
