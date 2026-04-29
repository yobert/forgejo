// SPDX-License-Identifier: MIT

package gitcanvas

import (
	"container/list"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"sync"

	"forgejo.org/modules/git"
	"forgejo.org/services/gitcanvas/extract"
)

// cacheMaxRepos caps the LRU. With ~150 bytes of JSON per commit, 32 repos
// of up to 50k commits each ≈ 240 MB worst case — generous but bounded.
const cacheMaxRepos = 32

type cachedEntry struct {
	repoID  int64
	refKey  string
	payload []byte // pre-marshalled JSON, ready to write to ResponseWriter
}

var (
	cacheMu  sync.Mutex
	cacheLRU = list.New()                    // *cachedEntry, MRU at front
	cacheBy  = make(map[int64]*list.Element) // repoID → element in cacheLRU
)

// commitsJSON returns pre-marshalled commit-graph JSON for the repo,
// recomputing only when refs have moved since the cached version. The
// cheap ref-listing happens unconditionally — it's the cache key — but
// the expensive `git log` walk only runs on a miss.
//
// Concurrent misses on the same repo each recompute and race to insert;
// both produce the same answer so the wasted work is bounded.
func commitsJSON(ctx context.Context, repoID int64, gitRepo *git.Repository, defaultBranch string) ([]byte, error) {
	snap, err := readRefs(gitRepo)
	if err != nil {
		return nil, err
	}

	cacheMu.Lock()
	if elem, ok := cacheBy[repoID]; ok {
		entry := elem.Value.(*cachedEntry)
		if entry.refKey == snap.key {
			cacheLRU.MoveToFront(elem)
			payload := entry.payload
			cacheMu.Unlock()
			return payload, nil
		}
	}
	cacheMu.Unlock()

	commits, err := fetchCommits(ctx, gitRepo, defaultBranch, snap)
	if err != nil {
		return nil, err
	}
	if commits == nil {
		commits = []extract.Commit{}
	}
	payload, err := json.Marshal(commits)
	if err != nil {
		return nil, err
	}

	cacheMu.Lock()
	defer cacheMu.Unlock()
	if elem, ok := cacheBy[repoID]; ok {
		entry := elem.Value.(*cachedEntry)
		entry.refKey = snap.key
		entry.payload = payload
		cacheLRU.MoveToFront(elem)
		return payload, nil
	}
	elem := cacheLRU.PushFront(&cachedEntry{repoID: repoID, refKey: snap.key, payload: payload})
	cacheBy[repoID] = elem
	for cacheLRU.Len() > cacheMaxRepos {
		old := cacheLRU.Back()
		cacheLRU.Remove(old)
		delete(cacheBy, old.Value.(*cachedEntry).repoID)
	}
	return payload, nil
}

func hashString(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}
