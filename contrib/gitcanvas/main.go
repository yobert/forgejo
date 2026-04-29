// SPDX-License-Identifier: MIT

// Command gitcanvas runs the gitcanvas commit-graph viewer as a standalone
// HTTP server. It's the same React app shipped inside Forgejo, but with no
// Forgejo runtime dependency — point it at any local git repo and visit
// the URL.
//
// Build prerequisite: the webpack-built bundle must live in
// contrib/gitcanvas/dist/ before `go build`. The Makefile target
// `gitcanvas-standalone` does both steps; or run `make webpack` and copy
// public/assets/js/gitcanvas.js + public/assets/css/gitcanvas.css into
// contrib/gitcanvas/dist/ manually.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"forgejo.org/services/gitcanvas/extract"
)

//go:embed all:dist
var distFS embed.FS

const indexHTML = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>gitcanvas</title>
    <link rel="stylesheet" href="/dist/gitcanvas.css">
    <style>body { margin: 0; height: 100vh; overflow: hidden; }
    #gitcanvas-app { width: 100vw; height: 100vh; }</style>
  </head>
  <body>
    <div id="gitcanvas-app"></div>
    <script type="module" src="/dist/gitcanvas.js"></script>
  </body>
</html>`

func findFreePort(start int) int {
	for port := start; ; port++ {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err == nil {
			ln.Close()
			return port
		}
	}
}

// resolveDefaultBranch tries `git symbolic-ref refs/remotes/origin/HEAD`
// first (gives the upstream's default), falls back to "main" then
// "master" by checking which branch exists. Empty string ⇒ skip
// main-line marking.
func resolveDefaultBranch(repoPath string) string {
	out, err := exec.Command("git", "-C", repoPath, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output()
	if err == nil {
		// Output is "origin/<branch>"; strip the remote name.
		if name := strings.TrimSpace(string(out)); strings.HasPrefix(name, "origin/") {
			return strings.TrimPrefix(name, "origin/")
		}
	}
	for _, b := range []string{"main", "master"} {
		if err := exec.Command("git", "-C", repoPath, "rev-parse", "--verify", "--quiet", b).Run(); err == nil {
			return b
		}
	}
	return ""
}

func main() {
	flag.Parse()
	repo := "."
	if flag.NArg() > 0 {
		repo = flag.Arg(0)
	}
	absRepo, err := filepath.Abs(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to resolve repo path: %v\n", err)
		os.Exit(1)
	}
	repoName := filepath.Base(absRepo)

	commits, err := extract.FromPath(absRepo, resolveDefaultBranch(absRepo))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error extracting commits: %v\n", err)
		os.Exit(1)
	}
	if commits == nil {
		commits = []extract.Commit{}
	}

	commitsJSON, err := json.Marshal(commits)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error marshaling commits: %v\n", err)
		os.Exit(1)
	}
	repoJSON, err := json.Marshal(map[string]string{"name": repoName})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error marshaling repo info: %v\n", err)
		os.Exit(1)
	}

	dist, err := fs.Sub(distFS, "dist")
	if err != nil {
		fmt.Fprintf(os.Stderr, "embedded dist unavailable: %v\n", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(indexHTML))
	})
	mux.HandleFunc("/commits.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(commitsJSON)
	})
	mux.HandleFunc("/repo.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(repoJSON)
	})
	mux.Handle("/dist/", http.StripPrefix("/dist/", http.FileServer(http.FS(dist))))

	port := findFreePort(2000)
	fmt.Printf("gitcanvas: http://localhost:%d\n", port)
	if err := http.ListenAndServe(fmt.Sprintf(":%d", port), mux); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}
