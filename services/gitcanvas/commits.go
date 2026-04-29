// SPDX-License-Identifier: MIT

// Package gitcanvas provides the Forgejo integration for the gitcanvas
// commit-graph viewer. The frontend bundle lives in dist/ (built from the
// standalone gitcanvas project) and is embedded via embed.go.
//
// For now, the backend extracts commits using the same `git` shell-out
// approach the standalone tool uses. This will later be replaced with
// Forgejo's internal git APIs.
package gitcanvas

import (
	"bufio"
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

// extractProvenance reads the refs/notes/git-provenance notes ref and returns
// a map of commit-SHA -> note body. Returns empty map if the ref doesn't exist.
func extractProvenance(repo string) map[string]string {
	result := make(map[string]string)

	listOut, err := exec.Command("git", "-C", repo, "notes", "--ref=refs/notes/git-provenance", "list").Output()
	if err != nil {
		return result
	}

	type pair struct{ blob, commit string }
	var pairs []pair
	for _, line := range strings.Split(string(listOut), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pairs = append(pairs, pair{f[0], f[1]})
	}
	if len(pairs) == 0 {
		return result
	}

	cmd := exec.Command("git", "-C", repo, "cat-file", "--batch")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return result
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return result
	}
	if err := cmd.Start(); err != nil {
		return result
	}

	go func() {
		defer stdin.Close()
		for _, p := range pairs {
			fmt.Fprintln(stdin, p.blob)
		}
	}()

	reader := bufio.NewReader(stdout)
	for _, p := range pairs {
		header, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		f := strings.Fields(header)
		if len(f) < 3 {
			continue
		}
		size, _ := strconv.Atoi(f[2])
		buf := make([]byte, size)
		if _, err := io.ReadFull(reader, buf); err != nil {
			break
		}
		reader.ReadByte() // trailing newline after blob content
		result[p.commit] = strings.TrimSpace(string(buf))
	}
	cmd.Wait()
	return result
}

// markMainLine sets OnMainLine on commits known to have been on origin/main,
// based exclusively on refs/notes/git-provenance notes. See the standalone
// gitcanvas main.go for the full design rationale.
func markMainLine(commits []Commit, provenance map[string]string) {
	byHash := make(map[string]int, len(commits))
	for i := range commits {
		byHash[commits[i].Hash] = i
	}

	notedMainParent := func(body string, parents []string) string {
		colon := strings.IndexByte(body, ':')
		if colon < 0 {
			return ""
		}
		mp := strings.TrimSpace(body[colon+1:])
		for _, p := range parents {
			if p == mp {
				return mp
			}
		}
		return ""
	}

	for sha := range provenance {
		if i, ok := byHash[sha]; ok {
			commits[i].OnMainLine = true
		}
	}

	for sha, body := range provenance {
		i, ok := byHash[sha]
		if !ok {
			continue
		}
		parents := commits[i].Parents
		var next string
		switch {
		case len(parents) == 0:
			continue
		case len(parents) == 1:
			next = parents[0]
		default:
			next = notedMainParent(body, parents)
			if next == "" {
				continue
			}
		}
		for next != "" {
			ni, ok := byHash[next]
			if !ok {
				break
			}
			if commits[ni].OnMainLine {
				break
			}
			commits[ni].OnMainLine = true
			np := commits[ni].Parents
			switch {
			case len(np) == 0:
				next = ""
			case len(np) == 1:
				next = np[0]
			default:
				if b, has := provenance[next]; has {
					next = notedMainParent(b, np)
				} else {
					next = ""
				}
			}
		}
	}
}

// ExtractCommits extracts the commit graph for the given repository path.
// `repo` must point at a directory containing a git repository (bare or
// otherwise). The returned slice is in --date-order.
func ExtractCommits(repo string) ([]Commit, error) {
	refs := make(map[string][]string)
	refCmd := exec.Command("git", "-C", repo, "for-each-ref",
		"--format=%(objectname) %(*objectname) %(refname)",
		"refs/heads", "refs/remotes", "refs/tags")
	refOut, err := refCmd.Output()
	if err == nil {
		for _, line := range strings.Split(string(refOut), "\n") {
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
	}

	sep := "\x1e"
	logArgs := []string{
		"-C", repo, "log", "--exclude=refs/notes/*", "--all", "--date-order",
		"--format=" + sep + "%H" + sep + "%P" + sep + "%ct" + sep + "%aN" + sep + "%aE" + sep + "%s",
	}
	logCmd := exec.Command("git", logArgs...)
	pipe, err := logCmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("pipe error: %w", err)
	}
	if err := logCmd.Start(); err != nil {
		return nil, fmt.Errorf("git log error: %w", err)
	}

	var commits []Commit
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, sep, 7)
		if len(parts) < 7 {
			continue
		}
		hash := parts[1]
		if hash == "" {
			continue
		}
		parentStr := parts[2]
		dateStr := parts[3]
		authorName := parts[4]
		authorEmail := parts[5]
		subject := parts[6]

		date, _ := strconv.ParseInt(dateStr, 10, 64)

		var parents []string
		if parentStr != "" {
			parents = strings.Split(parentStr, " ")
		} else {
			parents = []string{}
		}

		commitRefs := refs[hash]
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
			Subject:     subject,
			AuthorName:  authorName,
			AuthorEmail: authorEmail,
			Parents:     parents,
			Refs:        commitRefs,
			Date:        date,
		})
	}
	logCmd.Wait()

	provenance := extractProvenance(repo)
	markMainLine(commits, provenance)

	return commits, nil
}
