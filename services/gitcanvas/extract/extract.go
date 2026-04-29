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

// ProvenanceRef is the notes ref produced by the external git-provenance
// tool. Each note's body is consulted by MarkMainLine to decide whether
// the commit (and its main-line ancestors) were on the upstream's main
// branch at the time the note was written.
const ProvenanceRef = "refs/notes/git-provenance"

// FromPath shells out to `git -C path …` and returns the full commit graph
// in --date-order, with main-line highlighting from refs/notes/git-provenance
// when present. Suitable for the standalone CLI; Forgejo callers should
// prefer the cached, *git.Repository-based path in services/gitcanvas.
func FromPath(path string) ([]Commit, error) {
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

	provenance := ExtractProvenanceFromPath(path)
	MarkMainLine(commits, provenance)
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

// ExtractProvenanceFromPath reads the refs/notes/git-provenance notes ref
// via shell-out to `git -C path …` and returns commit-SHA → trimmed note
// body. Empty map (not an error) when the ref doesn't exist, since most
// repos don't have provenance notes.
func ExtractProvenanceFromPath(path string) map[string]string {
	listOut, err := exec.Command("git", "-C", path, "notes",
		"--ref="+ProvenanceRef, "list").Output()
	if err != nil {
		return map[string]string{}
	}
	pairs := parseNotesList(bytes.NewReader(listOut))
	if len(pairs) == 0 {
		return map[string]string{}
	}

	cmd := exec.Command("git", "-C", path, "cat-file", "--batch")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return map[string]string{}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return map[string]string{}
	}
	if err := cmd.Start(); err != nil {
		return map[string]string{}
	}
	go func() {
		defer stdin.Close()
		for _, p := range pairs {
			fmt.Fprintln(stdin, p.Blob)
		}
	}()
	result := ParseNotesBatch(bufio.NewReader(stdout), pairs)
	_ = cmd.Wait()
	return result
}

// NotesPair is one entry from `git notes list` output: the blob SHA
// holding the note body and the commit SHA the note is attached to.
type NotesPair struct{ Blob, Commit string }

// parseNotesList reads `git notes --ref=… list` output (lines of
// "<blob-sha> <commit-sha>").
func parseNotesList(r io.Reader) []NotesPair {
	var out []NotesPair
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		f := strings.Fields(scanner.Text())
		if len(f) != 2 {
			continue
		}
		out = append(out, NotesPair{Blob: f[0], Commit: f[1]})
	}
	return out
}

// ParseNotesBatch reads the stdout of `git cat-file --batch` driven by the
// blob SHAs from `pairs` (in the same order) and returns commit-SHA →
// trimmed note body. The cat-file batch protocol writes
// "<sha> <type> <size>\n<content>\n" per record.
func ParseNotesBatch(r *bufio.Reader, pairs []NotesPair) map[string]string {
	result := make(map[string]string, len(pairs))
	for _, p := range pairs {
		header, err := r.ReadString('\n')
		if err != nil {
			break
		}
		f := strings.Fields(header)
		if len(f) < 3 {
			continue
		}
		size, _ := strconv.Atoi(f[2])
		buf := make([]byte, size)
		if _, err := io.ReadFull(r, buf); err != nil {
			break
		}
		_, _ = r.ReadByte() // trailing newline after blob content
		result[p.Commit] = strings.TrimSpace(string(buf))
	}
	return result
}

// MarkMainLine sets OnMainLine on commits known to have been on the
// upstream's main branch, based exclusively on refs/notes/git-provenance
// notes. We don't guess: branches without notes are left unmarked, even
// if they look like main. Empty `provenance` means no marking at all.
//
// Note bodies (per git-provenance design):
//   - "<branch>"       — non-merge commit on main; its single parent is also on main.
//   - "<branch>:<sha>" — merge commit on main; <sha> is the parent that was on main.
//
// git-provenance places notes at the tip of the upstream main, at
// branch-off points, at main-line successors of branch-off points, and at
// merge commits on main. Linear runs between two noted commits have
// intermediate notes garbage-collected — those commits are still on main,
// so we fill them in here by walking back through single-parent ancestors
// from each noted commit. We stop at any merge without a note: we don't
// know which of its parents was on main, so we'd rather leave a gap than
// guess.
func MarkMainLine(commits []Commit, provenance map[string]string) {
	if len(provenance) == 0 {
		return
	}
	byHash := make(map[string]int, len(commits))
	for i := range commits {
		byHash[commits[i].Hash] = i
	}

	// notedMainParent returns the parent named in a "<branch>:<sha>" note
	// body, validated against the commit's actual parent list. Returns ""
	// if the body has no ":<sha>" suffix or the named SHA isn't a parent.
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
