// SPDX-License-Identifier: MIT

// Package gitprovenance is the Forgejo glue for the git-provenance
// annotator. It registers a notifier that re-annotates a repo's
// `refs/notes/git-provenance` ref on every push to the default branch.
//
// The annotation algorithm itself lives in the core/ subpackage, with
// no Forgejo runtime dependency, so the standalone CLI in
// contrib/git-provenance/ can import core directly without pulling in
// Forgejo's runtime.
package gitprovenance

import (
	"context"
	"runtime/debug"

	repo_model "forgejo.org/models/repo"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/graceful"
	"forgejo.org/modules/log"
	"forgejo.org/modules/repository"
	"forgejo.org/services/gitprovenance/core"
	notify_service "forgejo.org/services/notify"
)

type provenanceNotifier struct {
	notify_service.NullNotifier
}

// Init registers the provenance notifier so every push to a repo's
// default branch triggers a re-annotation. Called from routers/init.go.
func Init() error {
	notify_service.RegisterNotifier(&provenanceNotifier{})
	log.Info("gitprovenance: notifier registered")
	return nil
}

// PushCommits fires after a normal push lands. We re-annotate when the
// pushed ref is the repo's default branch and the push wasn't a deletion.
func (n *provenanceNotifier) PushCommits(_ context.Context, _ *user_model.User, repo *repo_model.Repository, opts *repository.PushUpdateOptions, _ *repository.PushCommits) {
	annotateIfDefaultBranch(repo, opts)
}

// SyncPushCommits fires after a mirror sync ingests new commits. Same
// rules.
func (n *provenanceNotifier) SyncPushCommits(_ context.Context, _ *user_model.User, repo *repo_model.Repository, opts *repository.PushUpdateOptions, _ *repository.PushCommits) {
	annotateIfDefaultBranch(repo, opts)
}

// annotateIfDefaultBranch fires the (possibly slow) annotation in a
// goroutine bound to the graceful-shutdown context, so the push response
// returns immediately. Provenance arriving a moment later just means a
// gitcanvas viewer opened in the same instant might see one-revision-old
// notes; the next refresh has them.
func annotateIfDefaultBranch(repo *repo_model.Repository, opts *repository.PushUpdateOptions) {
	fullName := repo.OwnerName + "/" + repo.Name

	// Verbose by design while we shake out production wiring. Drop to
	// log.Trace once we're confident the notifier fires for every push
	// we care about.
	log.Info("gitprovenance: PushCommits %s ref=%s default=%s old=%s new=%s",
		fullName, opts.RefFullName, repo.DefaultBranch, opts.OldCommitID, opts.NewCommitID)

	if !opts.RefFullName.IsBranch() {
		log.Info("gitprovenance: %s skip — not a branch ref", fullName)
		return
	}
	if opts.IsDelRef() {
		log.Info("gitprovenance: %s skip — branch deletion", fullName)
		return
	}
	if opts.RefName() != repo.DefaultBranch {
		log.Info("gitprovenance: %s skip — %s is not the default branch (%s)",
			fullName, opts.RefName(), repo.DefaultBranch)
		return
	}

	repoPath := repo.RepoPath()
	branch := repo.DefaultBranch
	tip := opts.NewCommitID
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Error("gitprovenance: %s panic: %v\n%s", fullName, r, debug.Stack())
			}
		}()
		ctx := graceful.GetManager().HammerContext()
		log.Info("gitprovenance: %s starting (branch=%s tip=%s)", fullName, branch, tip)
		if err := core.Run(ctx, repoPath, branch, tip, core.Config{}, nil); err != nil {
			log.Error("gitprovenance: %s failed: %v", fullName, err)
			return
		}
		log.Info("gitprovenance: %s done", fullName)
	}()
}
