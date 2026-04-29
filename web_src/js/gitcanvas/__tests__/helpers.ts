import type { RawCommit, GraphCommit, Edge } from "../types";
import { collapseLinearRuns } from "../collapse";
import { computeRails, layoutWithRails } from "../layout";

export { makeCommits } from "../fixtures";
export type { CommitSpec } from "../fixtures";

export function layoutCommits(raw: RawCommit[]): GraphCommit[] {
  const display = collapseLinearRuns(raw, new Set());
  const railMap = computeRails(display);
  return layoutWithRails(display, railMap);
}

/**
 * Returns the rail+row-range where an edge's long straight segment sits.
 * Direct (and same-rail) edges: straight on fromRail from fromRow down to
 * toRow-1 (the bend row counts — the line still sits on fromRail there).
 * Merge edges with rail change are rendered as a pure bezier that
 * diagonals between the two rails without occupying either in its middle
 * rows, so they have no straight interior.
 */
function edgeInteriorRows(
  edge: Edge,
  fromRow: number,
): { rail: number; rowStart: number; rowEnd: number } {
  if (edge.fromRail !== edge.toRail && edge.type === "merge") {
    // No straight segment — return an empty range.
    return { rail: edge.fromRail, rowStart: 1, rowEnd: 0 };
  }
  return { rail: edge.fromRail, rowStart: fromRow + 1, rowEnd: edge.toRow - 1 };
}

export interface Overlap {
  edge: string;
  passesThrough: string;
  row: number;
  rail: number;
}

export function findOverlaps(commits: GraphCommit[]): Overlap[] {
  const overlaps: Overlap[] = [];
  for (let fromRow = 0; fromRow < commits.length; fromRow++) {
    const src = commits[fromRow];
    for (const edge of src.edges) {
      const { rail, rowStart, rowEnd } = edgeInteriorRows(edge, fromRow);
      if (rowStart > rowEnd) continue;
      const target = commits[edge.toRow];
      for (let row = rowStart; row <= rowEnd; row++) {
        if (row < 0 || row >= commits.length) continue;
        const c = commits[row];
        if (c.collapsed) continue;
        if (c.rail === rail) {
          overlaps.push({
            edge: `${src.hash} → ${target?.hash ?? "?"}`,
            passesThrough: c.hash,
            row,
            rail,
          });
        }
      }
    }
  }
  return overlaps;
}

export function assertNoOverlap(commits: GraphCommit[]): void {
  const overlaps = findOverlaps(commits);
  if (overlaps.length === 0) return;
  const lines = overlaps.map(
    (o) =>
      `  edge ${o.edge} passes through ${o.passesThrough} at row ${o.row} (rail ${o.rail})`,
  );
  throw new Error(
    `Found ${overlaps.length} overlap(s):\n${lines.join("\n")}\n\nLayout dump:\n${dumpLayout(commits)}`,
  );
}

/** Human-readable dump of the layout for debugging failed assertions. */
export function dumpLayout(
  commits: GraphCommit[],
  opts: { rowRange?: [number, number]; maxHashLen?: number } = {},
): string {
  const [start, end] = opts.rowRange ?? [0, commits.length];
  const maxHashLen = opts.maxHashLen ?? 6;
  const slice = commits.slice(start, end);
  return slice
    .map((c, k) => {
      const i = start + k;
      const edges = c.edges
        .map(
          (e) =>
            `${e.type[0]}${e.fromRail}→${e.toRail}@${e.toRow}`,
        )
        .join(" ");
      const tag = c.collapsed ? "[~]" : "   ";
      const main = c.onMainLine ? "*" : " ";
      const hash = c.hash.length > maxHashLen ? c.hash.slice(0, maxHashLen) : c.hash;
      return `  ${String(i).padStart(4)} ${tag}${main} rail=${c.rail} ${hash.padEnd(maxHashLen)} ${edges}`;
    })
    .join("\n");
}

/**
 * Find the row of a commit by a hash prefix. Useful for targeting specific
 * commits in a larger dump.
 */
export function rowOf(commits: GraphCommit[], hashPrefix: string): number {
  for (let i = 0; i < commits.length; i++) {
    if (commits[i].hash.startsWith(hashPrefix)) return i;
  }
  throw new Error(`no commit matching prefix ${hashPrefix}`);
}
