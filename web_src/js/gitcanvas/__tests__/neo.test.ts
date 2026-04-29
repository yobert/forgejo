import { describe, it } from "vitest";
import { readFileSync, existsSync } from "fs";
import type { RawCommit } from "../types";
import { layoutCommits, dumpLayout, rowOf, findOverlaps } from "./helpers";

// Smoke test against the real neo example repo. Skipped when the dump file
// isn't present (run `go run . ./examples/neo` and save /commits.json to
// /tmp/neo.json to populate it).
const dumpPath = "/tmp/neo.json";

describe.skipIf(!existsSync(dumpPath))("examples/neo live data", () => {

  it("renders the full history without edge/commit overlaps", () => {
    const raw: RawCommit[] = JSON.parse(readFileSync(dumpPath, "utf8"));
    const commits = layoutCommits(raw);
    const overlaps = findOverlaps(commits);
    if (overlaps.length === 0) return;

    const sections = overlaps.map((o) => {
      const srcHash = o.edge.split(" → ")[0];
      const srcRow = commits.findIndex((c) => c.hash === srcHash);
      const dstHash = o.edge.split(" → ")[1];
      const dstRow = commits.findIndex((c) => c.hash === dstHash);
      const fromRow = Math.max(0, Math.min(srcRow, dstRow) - 2);
      const toRow = Math.min(commits.length, Math.max(srcRow, dstRow) + 3);
      return `--- overlap at row ${o.row} (edge ${srcHash.slice(0, 11)} → ${dstHash.slice(0, 11)}, passes ${o.passesThrough.slice(0, 11)} on rail ${o.rail}) ---\n${dumpLayout(commits, { rowRange: [Math.max(0, fromRow - 2), Math.min(commits.length, toRow + 5)], maxHashLen: 11 })}`;
    });
    throw new Error(
      `Found ${overlaps.length} overlap(s):\n\n${sections.join("\n\n")}`,
    );
  });

  it("renders the region around aab1ace7254 without overlap", () => {
    const raw: RawCommit[] = JSON.parse(readFileSync(dumpPath, "utf8"));
    const commits = layoutCommits(raw);
    if (!commits.some((c) => c.hash.startsWith("aab1ace7254"))) {
      // Dump is from a repo that doesn't contain this commit (e.g. cadurx).
      return;
    }
    const aab1Row = rowOf(commits, "aab1ace7254");
    const fromRow = Math.max(0, aab1Row - 10);
    const toRow = Math.min(commits.length, aab1Row + 15);
    const overlaps = findOverlaps(commits).filter(
      (o) => o.row >= fromRow && o.row < toRow,
    );
    if (overlaps.length > 0) {
      const lines = overlaps.map(
        (o) =>
          `  edge ${o.edge.slice(0, 24)} passes through ${o.passesThrough.slice(0, 11)} at row ${o.row} (rail ${o.rail})`,
      );
      throw new Error(
        `Found ${overlaps.length} overlap(s) near aab1ace7254:\n${lines.join(
          "\n",
        )}\n\nLayout:\n${dumpLayout(commits, { rowRange: [fromRow, toRow], maxHashLen: 11 })}`,
      );
    }
  });
});
