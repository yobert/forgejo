import type { DisplayCommit, GraphCommit, Edge } from "./types";

/**
 * Assigns each commit a rail (column) using a gitk-style algorithm.
 * Run this once on the full uncollapsed commit list to get stable
 * rail assignments that don't change when groups are expanded/collapsed.
 */
export function computeRails(commits: DisplayCommit[]): Map<string, number> {
  const rowIndex = new Map<string, number>();
  for (let i = 0; i < commits.length; i++) {
    rowIndex.set(commits[i].hash, i);
    const collapsed = commits[i].collapsed;
    if (collapsed) {
      rowIndex.set(collapsed.childHash, i);
    }
  }

  const rails: (string | null)[] = [];
  const result = new Map<string, number>();

  // Rails that are null but shouldn't be reused by findNearestNull. Used
  // when a commit's first parent is already reserved elsewhere: we can't
  // set `rails[rail] = parent` without creating a duplicate reservation
  // that could hijack the parent's final rail (findRail uses the lowest
  // index, so a duplicate on a lower rail overrides a previously-allocated
  // sidecar). Instead we keep the rail null but mark it as "held for
  // parent-hash". Entries are cleared when the parent processes so the
  // rail becomes available again.
  const blockedFor = new Map<number, string>();

  // For collapsed placeholders, the child of the chain reserved a rail
  // under the childHash. Map childHash -> placeholder hash so we can
  // find the reservation.
  const aliasOf = new Map<string, string>();
  for (const c of commits) {
    if (c.collapsed) {
      aliasOf.set(c.collapsed.childHash, c.hash);
    }
  }

  // Find a commit's rail, checking both its own hash and any alias
  function findRail(hash: string): number {
    let r = rails.indexOf(hash);
    if (r !== -1) return r;
    const alias = aliasOf.get(hash);
    if (alias) r = rails.indexOf(alias);
    return r;
  }

  // Find the nearest null rail to `near`, biased right (check right first).
  // Skips blocked rails so they stay reserved for the pending parent.
  function findNearestNull(near: number): number {
    const available = (r: number) =>
      r >= 0 && r < rails.length && rails[r] === null && !blockedFor.has(r);
    for (let d = 0; d <= rails.length; d++) {
      if (available(near + d)) return near + d;
      if (d > 0 && available(near - d)) return near - d;
    }
    rails.push(null);
    return rails.length - 1;
  }

  for (let i = 0; i < commits.length; i++) {
    const commit = commits[i];

    // Unblock any rails that were held open for this commit as a parent.
    // They'll now get properly released (or re-claimed) by the normal flow.
    for (const [r, parentHash] of blockedFor) {
      if (parentHash === commit.hash) blockedFor.delete(r);
    }

    // Check for reservation under hash or childHash alias
    let rail = findRail(commit.hash);
    if (commit.collapsed) {
      const aliasRail = rails.indexOf(commit.collapsed.childHash);
      if (aliasRail !== -1 && rail === -1) rail = aliasRail;
    }
    if (rail === -1) {
      // For new commits without a reservation, prefer rail 0+ (rightward)
      rail = findNearestNull(0);
    }

    rails[rail] = null;

    // Clear duplicate reservations
    for (let r = 0; r < rails.length; r++) {
      if (r !== rail && (rails[r] === commit.hash || (commit.collapsed && rails[r] === commit.collapsed.childHash))) {
        rails[r] = null;
      }
    }

    for (let p = 0; p < commit.parents.length; p++) {
      const parentHash = commit.parents[p];
      if (!rowIndex.has(parentHash)) continue;

      const parentRow = rowIndex.get(parentHash)!;
      const parentCommit = commits[parentRow];

      if (p === 0) {
        const existingRail = findRail(parentHash);
        if (existingRail === -1) {
          // Parent not yet reserved — claim it on the current rail.
          rails[rail] = parentCommit.hash;
        } else if (
          commit.onMainLine &&
          parentCommit.onMainLine &&
          existingRail > rail
        ) {
          // Main-branch weighting: if both this commit and its first
          // parent are on the main line and the parent is currently
          // sitting on a higher rail (typically a sidecar allocated by
          // a newer side-branch merge), also claim it on our rail. The
          // duplicate reservation keeps the old rail occupied (so other
          // commits/edges that depended on it keep working) while
          // findRail's lowest-index-wins rule ensures the parent
          // resolves to our rail when it finally processes. Result:
          // the main line stays straight without disrupting unrelated
          // layouts.
          rails[rail] = parentCommit.hash;
        } else {
          // Parent is reserved elsewhere. Don't duplicate-claim on our
          // rail (that would hijack the parent's final rail via findRail's
          // lowest-index wins rule). Instead block our rail so unrelated
          // chains can't claim it while our direct edge still needs to
          // travel through.
          blockedFor.set(rail, parentCommit.hash);
        }
      } else {
        const existingRail = findRail(parentHash);
        if (existingRail === -1) {
          // New 2nd-parent: allocate a sidecar rail to the right of the
          // merge commit so the side branch gets its own lane.
          const mergeRail = findNearestNull(rail + 1);
          rails[mergeRail] = parentCommit.hash;
        }
        // Otherwise the parent is already reserved. Leave it. Relocating
        // would orphan the edge path of whichever earlier commit placed
        // the reservation.
      }
    }

    result.set(commit.hash, rail);
    if (commit.collapsed) {
      result.set(commit.collapsed.childHash, rail);
    }
  }

  return result;
}

/**
 * Given a display list (possibly with collapsed placeholders) and
 * precomputed rail assignments, compute the graph layout (rail + edges).
 */
export function layoutWithRails(
  commits: DisplayCommit[],
  railMap: Map<string, number>,
): GraphCommit[] {
  const rowIndex = new Map<string, number>();
  for (let i = 0; i < commits.length; i++) {
    rowIndex.set(commits[i].hash, i);
    // Collapsed placeholders replace a range of commits. The commit above
    // the range has the first-in-range hash as its parent, so redirect
    // that hash to the placeholder's row.
    const collapsed = commits[i].collapsed;
    if (collapsed) {
      rowIndex.set(collapsed.childHash, i);
    }
  }

  const result: GraphCommit[] = [];

  for (let i = 0; i < commits.length; i++) {
    const commit = commits[i];
    const edges: Edge[] = [];

    // Look up rail: for collapsed placeholders, use the rail of the
    // first commit they replace (the childHash).
    let rail: number;
    if (commit.collapsed) {
      rail = railMap.get(commit.collapsed.childHash) ?? 0;
    } else {
      rail = railMap.get(commit.hash) ?? 0;
    }

    for (let p = 0; p < commit.parents.length; p++) {
      const parentHash = commit.parents[p];
      const parentRow = rowIndex.get(parentHash);
      if (parentRow === undefined) continue;

      const parentCommit = commits[parentRow];
      let parentRail: number;
      if (parentCommit.collapsed) {
        parentRail = railMap.get(parentCommit.collapsed.childHash) ?? 0;
      } else {
        parentRail = railMap.get(parentHash) ?? 0;
      }

      edges.push({
        fromRail: rail,
        toRail: parentRail,
        toRow: parentRow,
        type: p === 0 ? "direct" : "merge",
      });
    }

    result.push({ ...commit, rail, edges });
  }

  return result;
}
