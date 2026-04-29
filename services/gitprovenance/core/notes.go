// SPDX-License-Identifier: MIT

package core

import (
	"fmt"
	"strings"
)

// loadNotes returns a map from commit hash to note body.
func (g *client) loadNotes() (map[string]string, error) {
	out, err := g.output("notes", "--ref="+NotesRef, "list")
	if err != nil {
		// If the notes ref doesn't exist or has no notes yet, treat as empty.
		if strings.Contains(err.Error(), "does not exist") || strings.Contains(err.Error(), "Cannot read") {
			return map[string]string{}, nil
		}
		return map[string]string{}, nil
	}
	result := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		commitHash := fields[1]
		body, err := g.output("notes", "--ref="+NotesRef, "show", commitHash)
		if err != nil {
			return nil, fmt.Errorf("read note for %s: %w", commitHash, err)
		}
		result[commitHash] = strings.TrimRight(body, "\n")
	}
	return result, nil
}

// opKind enumerates the operations we can perform on notes.
type opKind int

const (
	opAdd opKind = iota
	opRemove
)

type op struct {
	kind   opKind
	commit string
	body   string // for opAdd
}

// applyOps performs each operation. With a non-nil log function, every op
// is also reported via that callback (used by the standalone CLI for its
// dry-run / progress output).
func (g *client) applyOps(ops []op, dry bool, logf func(format string, a ...any)) error {
	for _, o := range ops {
		switch o.kind {
		case opAdd:
			if logf != nil {
				logf("%s add     %s  %s\n", g.path, shortHash(o.commit), o.body)
			}
			if !dry {
				if err := g.run("notes", "--ref="+NotesRef, "add", "-f", "-m", o.body, o.commit); err != nil {
					return fmt.Errorf("add note %s: %w", o.commit, err)
				}
			}
		case opRemove:
			if logf != nil {
				logf("%s remove  %s  %s\n", g.path, shortHash(o.commit), o.body)
			}
			if !dry {
				if err := g.run("notes", "--ref="+NotesRef, "remove", o.commit); err != nil {
					return fmt.Errorf("remove note %s: %w", o.commit, err)
				}
			}
		}
	}
	return nil
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
