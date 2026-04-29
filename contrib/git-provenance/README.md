# git-provenance (standalone)

Standalone CLI for the gitprovenance annotator. Same algorithm Forgejo
runs automatically on every push to a default branch
(`services/gitprovenance/notifier.go`); this binary is for running it
manually against checked-out repositories.

The annotator writes notes on `refs/notes/git-provenance` recording
which commits were on the upstream's main branch — gitcanvas uses
these notes to highlight the main line.

## Build

```sh
go build -o git-provenance ./contrib/git-provenance/
```

## Run

```sh
./git-provenance                      # discover repos under cwd
./git-provenance /path/to/repo …      # one or more repos
./git-provenance -d /path/to/repo     # dry run
./git-provenance --history-from-topology /path/to/repo
./git-provenance --history-from-prs /path/to/repo
./git-provenance --remove-all /path/to/repo
```

Branch selection (in this CLI): `origin/main` → "main", else
`origin/master` → "master", else `origin/trunk` → "trunk", else error.
The Forgejo path uses each repo's own default branch directly.

## Algorithm

See `joel/git-provenance/DESIGN.md` (kept for reference) and the
package doc-comment on `services/gitprovenance/api.go`.
