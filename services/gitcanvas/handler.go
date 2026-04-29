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

// Commits returns the JSON commit graph for the current repo.
func Commits(ctx *context.Context) {
	commits, err := ExtractCommits(ctx.Repo.Repository.RepoPath())
	if err != nil {
		log.Error("gitcanvas.ExtractCommits: %v", err)
		ctx.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if commits == nil {
		commits = []Commit{}
	}
	ctx.JSON(http.StatusOK, commits)
}

// RepoInfo returns minimal repo metadata the gitcanvas frontend needs (the
// repo display name).
func RepoInfo(ctx *context.Context) {
	ctx.JSON(http.StatusOK, map[string]string{"name": ctx.Repo.Repository.Name})
}
