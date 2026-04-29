import type { RawCommit, DisplayCommit } from "./types";

const MIN_RUN_LENGTH = 4;

/**
 * Identifies chains of "boring" linear commits and collapses them.
 * Unlike adjacency-based collapsing, this follows parent links so it
 * works correctly with date-ordered interleaved branches.
 *
 * A commit is boring if:
 *   - It has exactly 1 parent
 *   - It has no refs (no branches, tags, etc.)
 *   - It has exactly 1 child (nothing else references it as a parent)
 */
export function collapseLinearRuns(
  commits: RawCommit[],
  expanded: Set<string>,
): DisplayCommit[] {
  const hashToIndex = new Map<string, number>();
  for (let i = 0; i < commits.length; i++) {
    hashToIndex.set(commits[i].hash, i);
  }

  // Count how many commits reference each hash as a parent
  const childCount = new Map<string, number>();
  for (const c of commits) {
    for (const p of c.parents) {
      childCount.set(p, (childCount.get(p) ?? 0) + 1);
    }
  }

  // Mark each commit as boring or not
  const boring = new Set<string>();
  for (const c of commits) {
    if (
      c.parents.length === 1 &&
      c.refs.length === 0 &&
      hashToIndex.has(c.parents[0]) &&
      (childCount.get(c.hash) ?? 0) <= 1 &&
      // Don't collapse the first commit after a fork (parent has multiple children)
      (childCount.get(c.parents[0]) ?? 0) <= 1
    ) {
      boring.add(c.hash);
    }
  }

  // Build chains by following parent links among boring commits.
  // Start from boring commits whose child is NOT boring (chain heads).
  // chainId maps hash -> chain identifier (the head commit's hash)
  const chainOf = new Map<string, string>();
  const chains = new Map<string, string[]>(); // chainId -> [hashes in parent order]

  for (const c of commits) {
    if (!boring.has(c.hash)) continue;
    if (chainOf.has(c.hash)) continue;

    // Walk up to find the start of this chain (the child-most boring commit).
    // In the list, children come before parents. A chain head is a boring
    // commit whose child (the commit that has it as parent) is not boring.
    // Since we iterate in list order, the first unvisited boring commit
    // we encounter IS a chain head.

    const chain: string[] = [];
    let hash: string | undefined = c.hash;
    while (hash && boring.has(hash) && !chainOf.has(hash)) {
      chainOf.set(hash, c.hash);
      chain.push(hash);
      const parentHash: string | undefined = commits[hashToIndex.get(hash)!].parents[0];
      hash = parentHash;
    }
    if (chain.length > 0) {
      chains.set(c.hash, chain);
    }
  }

  // For each chain >= MIN_RUN_LENGTH, decide if it's collapsed or expanded.
  // Track which commits to skip and where to insert placeholders.
  const skipSet = new Set<string>();
  const placeholderAt = new Map<string, DisplayCommit>(); // first-encountered hash -> placeholder

  for (const [, chain] of chains) {
    if (chain.length < MIN_RUN_LENGTH) continue;

    const id = `collapsed-${hashToIndex.get(chain[0])}`;

    if (expanded.has(id)) continue; // expanded, don't collapse

    // Mark all chain commits for skipping
    for (const h of chain) {
      skipSet.add(h);
    }

    const firstHash = chain[0]; // child-most (appears first in list)
    const lastHash = chain[chain.length - 1]; // parent-most
    const firstCommit = commits[hashToIndex.get(firstHash)!];
    const lastCommit = commits[hashToIndex.get(lastHash)!];

    const timeSpan = Math.abs(firstCommit.date - lastCommit.date);

    // Place the placeholder at the last (parent-most) chain member's
    // position so it sits just above its parent in the output,
    // preserving topological order.
    placeholderAt.set(lastHash, {
      hash: id,
      short: "",
      subject: "",
      authorName: "",
      authorEmail: "",
      parents: lastCommit.parents,
      refs: [],
      date: lastCommit.date,
      onMainLine: chain.every(
        (h) => commits[hashToIndex.get(h)!].onMainLine,
      ),
      collapsed: {
        id,
        count: chain.length,
        timeSpan,
        childHash: firstHash,
        parentHash: lastCommit.parents[0] ?? "",
      },
    });
  }

  // Build output: iterate in original order, skip collapsed commits,
  // insert placeholder when we encounter the chain head.
  const result: DisplayCommit[] = [];

  for (const c of commits) {
    if (skipSet.has(c.hash)) {
      const placeholder = placeholderAt.get(c.hash);
      if (placeholder) {
        result.push(placeholder);
      }
      // else: interior chain member, skip
      continue;
    }

    // Check if this commit is part of an expanded chain
    const cid = chainOf.get(c.hash);
    if (cid) {
      const chain = chains.get(cid)!;
      if (chain.length >= MIN_RUN_LENGTH) {
        const id = `collapsed-${hashToIndex.get(chain[0])}`;
        if (expanded.has(id)) {
          result.push({ ...c, expandedFrom: id });
          continue;
        }
      }
    }

    result.push(c);
  }

  return result;
}
