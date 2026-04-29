import { useEffect, useState } from "react";
import type { RawCommit } from "./types";
import { GitCanvas } from "./GitCanvas";

export function App() {
  const [raw, setRaw] = useState<RawCommit[] | null>(null);
  const [repoName, setRepoName] = useState<string | null>(null);

  useEffect(() => {
    // Allow the host page to override the base for our JSON endpoints
    // (Forgejo mounts us under /{owner}/{repo}/canvas/ and sets this).
    const base =
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      ((window as any).GITCANVAS_BASE as string | undefined) ?? "/";
    const join = (p: string) => (base.endsWith("/") ? base + p : base + "/" + p);
    fetch(join("commits.json"))
      .then((r) => r.json())
      .then(setRaw);
    fetch(join("repo.json"))
      .then((r) => r.json())
      .then((r) => setRepoName(r.name));
  }, []);

  useEffect(() => {
    // Only set the document title when running standalone — when embedded
    // (e.g. inside Forgejo) the host page owns the title.
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const embedded = (window as any).GITCANVAS_BASE !== undefined;
    if (repoName && !embedded) {
      document.title = repoName;
    }
  }, [repoName]);

  return (
    <div className="gitcanvas">
      {raw ? (
        <GitCanvas commits={raw} />
      ) : (
        <div className="loading">Loading commits...</div>
      )}
    </div>
  );
}
