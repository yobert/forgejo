import { describe, it, expect } from "vitest";
import { layoutCommits, assertNoOverlap, dumpLayout } from "./helpers";
import { FIXTURES, makeCommits } from "../fixtures";

const fixtureById = new Map(FIXTURES.map((f) => [f.id, f] as const));
const fixture = (id: string) => {
  const f = fixtureById.get(id);
  if (!f) throw new Error(`unknown fixture: ${id}`);
  return makeCommits(f.specs);
};

describe("layout", () => {
  it("does not route long edges through unrelated chains on the same rail (regression: examples/neo aab1ace7254)", () => {
    // Minimal reproduction of the bug spotted at commit aab1ace7254 in the
    // neo repo. The shape matches:
    //
    // - X0 has a long direct edge to a much-older parent P. When X0 is
    //   processed, P has no reservation, so it's claimed on X0's rail (0).
    // - X1 is a terminal commit (no parents) — its rail (1) gets freed
    //   and stays null through subsequent rows.
    // - M1 is a merge whose 2nd parent is P. M1's rail is 3, so P's
    //   reservation at rail 0 is |0-3|=3 away: the relocation fires.
    //   findNearestNull(4) skips left until it finds rail 1 (the null
    //   that X1 left behind), so P's reservation MOVES from rail 0 to
    //   rail 1.
    // - With rail 0 now freed mid-history, the single-parent chain
    //   Y0→Y1→Y2→Y3 claims rail 0. Y3's parent is P (now on rail 1),
    //   |1-0|=1 so no further relocation.
    // - P finally resolves at rail 1.
    //
    // The resulting edge X0→P is direct, fromRail=0, toRail=1. Rendered as
    // straight-on-fromRail from X0's row down to the row above P, then a
    // bezier. That straight segment passes through Y0, Y1, Y2, Y3 — all
    // sitting on rail 0 — so the line crosses four unrelated commits.
    const commits = layoutCommits(fixture("long-edge-through-chain"));
    assertNoOverlap(commits);

    // Pin the resulting layout too, so future changes to the rail algorithm
    // surface as an obvious diff. If the overall shape changes intentionally,
    // update this snapshot.
    const byHash = new Map(commits.map((c) => [c.hash, c] as const));
    expect(byHash.get("X0")!.rail).toBe(0);
    expect(byHash.get("P")!.rail).toBe(0);
    expect(byHash.get("Y0")!.rail).not.toBe(0);
    expect(dumpLayout(commits)).toMatchInlineSnapshot(`
      "     0      rail=0 H0     d0→0@4
           1      rail=1 H1     d1→1@5
           2      rail=2 H2     d2→2@6
           3      rail=3 H3     d3→3@7
           4      rail=0 X0     d0→0@12
           5      rail=1 X1     
           6      rail=2 X2     d2→2@14
           7      rail=3 M1     d3→3@13 m3→0@12
           8      rail=1 Y0     d1→1@9
           9      rail=1 Y1     d1→1@10
          10      rail=1 Y2     d1→1@11
          11      rail=1 Y3     d1→0@12
          12      rail=0 P      
          13      rail=3 B      
          14      rail=2 Z      "
    `);
  });

  it("keeps the main branch on a single rail when a sidecar would otherwise pull it off", () => {
    // Without weighting:
    // - H0 (main) reserves M1 on rail 0.
    // - S is a side merge whose 2nd parent happens to be M2 (also on
    //   main). S's p=1 allocates a sidecar rail for M2 (rail 2).
    // - M1 (main) has M2 as its first parent. When M1 processes, M2 is
    //   already sitting on the sidecar. Current behavior: block M1's
    //   rail, leave M2 where it is. M2 resolves to rail 2.
    // - Result: the main line M1(rail 0) → M2(rail 2) curves across
    //   two rails for no good reason.
    //
    // Expected: main-line commits should prefer staying on a single
    // rail when they have the option. So M2 should be pulled onto M1's
    // rail (0), leaving the main line straight.
    const commits = layoutCommits(fixture("main-rail-stays-straight"));
    const byHash = new Map(commits.map((c) => [c.hash, c] as const));
    expect(byHash.get("M1")!.rail).toBe(byHash.get("M2")!.rail);
  });

  it("does not drag a sidecar-reserved merge parent onto a lower rail via duplicate reservation (regression: examples/cadurx 7143cf5b151)", () => {
    // Spotted at commit 7143cf5b151 in examples/cadurx. Pattern:
    //
    // - M is a merge with 2nd parent C. M's p=1 handling allocates a
    //   sidecar rail for C via findNearestNull(rail + 1), so C is
    //   reserved at a rail higher than M's rail (rail 1).
    // - A → B is a chain on rail 0 (M's own rail, following the first
    //   parent).
    // - B's p=0 parent is also C. The "always claim current rail"
    //   fix sets rails[0]=C, creating a duplicate reservation.
    // - When C finally processes, findRail returns the lowest-indexed
    //   match (rail 0). So C ends up on rail 0, NOT the sidecar it was
    //   allocated on.
    //
    // Result: M's 2nd-parent edge has fromRail=0, toRail=0 — a straight
    // line on rail 0 from M's row down to C's row, passing through A
    // and B on the same rail.
    const commits = layoutCommits(fixture("duplicate-reservation-pulls-sidecar"));
    assertNoOverlap(commits);
  });
});
