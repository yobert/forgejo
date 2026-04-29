# gitcanvas (standalone)

Standalone HTTP server for the gitcanvas commit-graph viewer. Same React app
that's embedded inside Forgejo (`web_src/js/gitcanvas/`), served from a
self-contained Go binary.

## Build

The frontend bundle has to exist on disk before the Go embed can pick it up:

```sh
make gitcanvas-standalone
```

This runs the Forgejo webpack build, copies `gitcanvas.js`/`gitcanvas.css`
into `contrib/gitcanvas/dist/`, then runs `go build`.

## Run

```sh
./gitcanvas /path/to/repo
```

Without an argument it uses the current directory. Prints a `localhost:<port>`
URL to stdout once the server is up.
