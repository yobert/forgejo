// SPDX-License-Identifier: MIT

package gitcanvas

import (
	"net/http"

	"forgejo.org/modules/base"
	"forgejo.org/modules/log"
	"forgejo.org/services/context"
)

const tplCanvas base.TplName = "repo/canvas"

// Page renders the gitcanvas viewer inside Forgejo's standard repo chrome.
// The frontend bundle is built by Forgejo's webpack pipeline and served at
// /assets/js/gitcanvas.js (+ matching CSS) by the standard public-asset
// handler — we just point the template at it.
func Page(ctx *context.Context) {
	ctx.Data["Title"] = "Canvas"
	ctx.Data["PageIsCanvas"] = true
	ctx.Data["PageIsViewCode"] = true
	ctx.HTML(http.StatusOK, tplCanvas)
}

// Commits returns the JSON commit graph for the current repo, served from
// the in-memory LRU. Cache misses re-run `git log`; ref-tip moves
// invalidate naturally.
func Commits(ctx *context.Context) {
	payload, err := commitsJSON(
		ctx, ctx.Repo.Repository.ID, ctx.Repo.GitRepo, ctx.Repo.Repository.DefaultBranch,
	)
	if err != nil {
		log.Error("gitcanvas.commitsJSON: %v", err)
		ctx.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	ctx.Resp.Header().Set("Content-Type", "application/json")
	ctx.Resp.WriteHeader(http.StatusOK)
	_, _ = ctx.Resp.Write(payload)
}

// RepoInfo returns minimal repo metadata the gitcanvas frontend needs (the
// repo display name).
func RepoInfo(ctx *context.Context) {
	ctx.JSON(http.StatusOK, map[string]string{"name": ctx.Repo.Repository.Name})
}
