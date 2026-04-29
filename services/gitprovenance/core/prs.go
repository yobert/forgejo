// SPDX-License-Identifier: MIT

package core

import "regexp"

var (
	githubMergeRE    = regexp.MustCompile(`^Merge pull request #\d+ from \S+`)
	bitbucketMergeRE = regexp.MustCompile(`^Merged in \S+ \(pull request #\d+\)`)
	gitlabMergeRE    = regexp.MustCompile(`^Merge branch '[^']+' into '([^']+)'`)
)

// prMainParent inspects the subject of a merge commit and, if it matches
// a known PR-merge convention, returns its first parent as the main-parent.
func (s *state) prMainParent(mergeHash string) (string, bool) {
	c := s.graph[mergeHash]
	if len(c.parents) < 2 {
		return "", false
	}
	subj, err := s.g.commitSubject(mergeHash)
	if err != nil {
		return "", false
	}
	if !matchesPRConvention(subj, s.branch) {
		return "", false
	}
	return c.parents[0], true
}

func matchesPRConvention(subject, branch string) bool {
	if githubMergeRE.MatchString(subject) {
		return true
	}
	if bitbucketMergeRE.MatchString(subject) {
		return true
	}
	if m := gitlabMergeRE.FindStringSubmatch(subject); m != nil {
		if m[1] == branch {
			return true
		}
	}
	return false
}
