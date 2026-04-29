// SPDX-License-Identifier: MIT

// Package extract is the part of gitcanvas with no Forgejo runtime
// dependency: pure shell-out to git plus parsing. The standalone CLI
// imports this directly; the Forgejo handler uses
// services/gitcanvas (which wraps these helpers in caching + Forgejo's
// git command wrappers).
package extract

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

type Commit struct {
	Hash        string   `json:"hash"`
	Short       string   `json:"short"`
	Subject     string   `json:"subject"`
	AuthorName  string   `json:"authorName"`
	AuthorEmail string   `json:"authorEmail"`
	Parents     []string `json:"parents"`
	Refs        []string `json:"refs"`
	Date        int64    `json:"date"`
	OnMainLine  bool     `json:"onMainLine"`
}

// LogSep is the field separator used inside the --format string. The byte
// is ASCII record-separator (0x1E) — extremely unlikely to appear in any
// commit metadata, so we don't need to escape on either side.
const LogSep = "\x1e"

// LogFormat is the --format argument paired with LogSep. The leading
// separator marks the start of each record; ParseLog uses it to
// resynchronize if anything weird shows up in stdout.
const LogFormat = "--format=" + LogSep + "%H" + LogSep + "%P" + LogSep + "%ct" + LogSep + "%aN" + LogSep + "%aE" + LogSep + "%s"

// FromPath shells out to `git -C path …` and returns the full commit graph
// in --date-order. Suitable for the standalone CLI; Forgejo callers should
// prefer the cached, *git.Repository-based path in services/gitcanvas.
//
// Pass an empty defaultBranch to skip first-parent main-line marking.
func FromPath(path, defaultBranch string) ([]Commit, error) {
	refOut, err := exec.Command("git", "-C", path, "for-each-ref",
		"--format=%(objectname) %(*objectname) %(refname)",
		"refs/heads", "refs/remotes", "refs/tags").Output()
	if err != nil {
		return nil, fmt.Errorf("git for-each-ref: %w", err)
	}
	refMap := ParseRefs(bytes.NewReader(refOut))

	logCmd := exec.Command("git", "-C", path, "log",
		"--exclude=refs/notes/*", "--all", "--date-order", LogFormat)
	pipe, err := logCmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := logCmd.Start(); err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	commits, err := ParseLog(pipe, refMap)
	_ = logCmd.Wait()
	if err != nil {
		return nil, err
	}

	if defaultBranch != "" {
		tipOut, err := exec.Command("git", "-C", path, "rev-parse", defaultBranch).Output()
		if err == nil {
			MarkMainLineFirstParent(commits, strings.TrimSpace(string(tipOut)))
		}
	}
	return commits, nil
}

// ParseRefs reads `git for-each-ref --format='%(objectname) %(*objectname)
// %(refname)' …` output and returns a map: commit-SHA → []formatted ref
// labels. `%(*objectname)` is non-empty only for annotated tags (it's the
// dereferenced tagged commit); otherwise we use `%(objectname)` directly.
func ParseRefs(r io.Reader) map[string][]string {
	refs := make(map[string][]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " ", 3)
		if len(parts) < 3 {
			continue
		}
		objHash := parts[0]
		derefHash := parts[1]
		ref := parts[2]
		hash := objHash
		if derefHash != "" {
			hash = derefHash
		}
		if strings.HasSuffix(ref, "/HEAD") {
			continue
		}
		switch {
		case strings.HasPrefix(ref, "refs/tags/"):
			ref = "tag:" + strings.TrimPrefix(ref, "refs/tags/")
		case strings.HasPrefix(ref, "refs/heads/"):
			ref = strings.TrimPrefix(ref, "refs/heads/")
		case strings.HasPrefix(ref, "refs/remotes/"):
			ref = strings.TrimPrefix(ref, "refs/remotes/")
		}
		refs[hash] = append(refs[hash], ref)
	}
	return refs
}

// ParseLog reads `git log --format=…` output produced with LogFormat and
// returns the commits in stream order. Each line begins with LogSep, then
// six LogSep-separated fields: hash, parents, ctime, author name, author
// email, subject.
func ParseLog(r io.Reader, refMap map[string][]string) ([]Commit, error) {
	var commits []Commit
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, LogSep, 7)
		if len(parts) < 7 {
			continue
		}
		hash := parts[1]
		if hash == "" {
			continue
		}
		date, _ := strconv.ParseInt(parts[3], 10, 64)
		var parents []string
		if parts[2] != "" {
			parents = strings.Split(parts[2], " ")
		} else {
			parents = []string{}
		}
		commitRefs := refMap[hash]
		if commitRefs == nil {
			commitRefs = []string{}
		}
		short := hash
		if len(short) > 11 {
			short = short[:11]
		}
		commits = append(commits, Commit{
			Hash:        hash,
			Short:       short,
			Subject:     parts[6],
			AuthorName:  parts[4],
			AuthorEmail: parts[5],
			Parents:     parents,
			Refs:        commitRefs,
			Date:        date,
		})
	}
	return commits, scanner.Err()
}

// MarkMainLineFirstParent walks the first-parent chain from `tip` and sets
// OnMainLine=true on every commit reachable that way. This is the
// Forgejo-friendly substitute for the notes-based provenance marking the
// standalone tool uses upstream — equivalent in practice for any history
// that hasn't been force-pushed away.
func MarkMainLineFirstParent(commits []Commit, tip string) {
	if tip == "" {
		return
	}
	byHash := make(map[string]int, len(commits))
	for i := range commits {
		byHash[commits[i].Hash] = i
	}
	cur := tip
	for cur != "" {
		i, ok := byHash[cur]
		if !ok {
			return
		}
		if commits[i].OnMainLine {
			return
		}
		commits[i].OnMainLine = true
		if len(commits[i].Parents) == 0 {
			return
		}
		cur = commits[i].Parents[0]
	}
}
