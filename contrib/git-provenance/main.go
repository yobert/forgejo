// SPDX-License-Identifier: MIT

// Command git-provenance is the standalone CLI version of the
// gitprovenance annotator. The same algorithm runs inside Forgejo
// automatically on every push to a default branch (see
// services/gitprovenance/notifier.go); this binary is for running it
// manually against arbitrary checked-out repos.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"forgejo.org/services/gitprovenance/core"
)

func main() {
	var (
		dry       bool
		topology  bool
		prs       bool
		removeAll bool
	)
	flag.BoolVar(&dry, "dry", false, "Dry run: print operations, make no changes")
	flag.BoolVar(&dry, "d", false, "Dry run (alias for --dry)")
	flag.BoolVar(&topology, "history-from-topology", false, "Also infer main from graph topology")
	flag.BoolVar(&prs, "history-from-prs", false, "Also infer main from GitHub/GitLab/Bitbucket merge-commit messages")
	flag.BoolVar(&removeAll, "remove-all", false, "Remove all git-provenance notes (testing)")
	flag.Parse()

	repoPaths := flag.Args()
	if len(repoPaths) == 0 {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "getwd: %v\n", err)
			os.Exit(1)
		}
		found, err := discoverRepos(cwd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "discover: %v\n", err)
			os.Exit(1)
		}
		if len(found) == 0 {
			fmt.Fprintf(os.Stderr, "no git repositories found under %s\n", cwd)
			os.Exit(1)
		}
		repoPaths = found
	}

	cfg := core.Config{Dry: dry, Topology: topology, PRs: prs}
	logf := func(format string, a ...any) { fmt.Printf(format, a...) }
	ctx := context.Background()

	hadError := false
	for _, p := range repoPaths {
		var err error
		if removeAll {
			err = core.RemoveAll(ctx, p, dry, logf)
		} else {
			branch, tip, e := selectBranch(p)
			if e != nil {
				err = e
			} else {
				err = core.Run(ctx, p, branch, tip, cfg, logf)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", p, err)
			hadError = true
		}
	}
	if hadError {
		os.Exit(1)
	}
}

// selectBranch matches the original tool's branch-selection rule:
// origin/main → "main", else origin/master → "master", else origin/trunk
// → "trunk". Fails if none exists. Forgejo's notifier path doesn't use
// this — it has the repo's own default branch directly.
func selectBranch(repoPath string) (branch, tip string, err error) {
	for _, b := range []string{"main", "master", "trunk"} {
		if hash, ok := tryRef(repoPath, "refs/remotes/origin/"+b); ok {
			return b, hash, nil
		}
	}
	return "", "", fmt.Errorf("none of origin/main, origin/master, or origin/trunk exists")
}

func tryRef(repoPath, ref string) (string, bool) {
	out, err := exec.Command("git", "-C", repoPath, "rev-parse", "--verify", "--quiet", ref).Output()
	if err != nil {
		return "", false
	}
	hash := strings.TrimSpace(string(out))
	if hash == "" {
		return "", false
	}
	return hash, true
}

// discoverRepos walks `root` looking for `.git` entries (directories,
// gitfiles, or `*.git` bare-repo dirs) and returns the unique set of
// containing repository paths, sorted.
func discoverRepos(root string) ([]string, error) {
	var repos []string
	seen := make(map[string]bool)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Name() != ".git" {
			return nil
		}
		repoRoot := filepath.Dir(path)
		if !seen[repoRoot] {
			seen[repoRoot] = true
			repos = append(repos, repoRoot)
		}
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(repos)
	return repos, nil
}
