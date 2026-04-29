import type { RawCommit } from "./types";

export interface CommitSpec {
  hash: string;
  parents?: string[];
  refs?: string[];
  onMainLine?: boolean;
}

/**
 * Turn a terse spec into RawCommits. The input order is newest-first, matching
 * how `git log --date-order` feeds the extractor.
 */
export function makeCommits(specs: CommitSpec[]): RawCommit[] {
  return specs.map((s, i) => ({
    hash: s.hash,
    short: s.hash,
    subject: s.hash,
    authorName: "",
    authorEmail: "",
    parents: s.parents ?? [],
    refs: s.refs ?? [],
    date: specs.length - i,
    onMainLine: s.onMainLine ?? false,
  }));
}

export interface Fixture {
  id: string;
  title: string;
  description: string;
  specs: CommitSpec[];
}

export const FIXTURES: Fixture[] = [
  {
    id: "long-edge-through-chain",
    title: "Long edge routed through unrelated chain",
    description:
      "Regression from examples/neo aab1ace7254. X0 has a long direct edge to a much-older parent P; rail relocation moves P's reservation from rail 0 to rail 1, freeing rail 0 mid-history so an unrelated Y0→Y3 chain claims it. The straight segment of X0→P then crosses all four Y commits.",
    specs: [
      { hash: "H0", parents: ["X0"] },
      { hash: "H1", parents: ["X1"] },
      { hash: "H2", parents: ["X2"] },
      { hash: "H3", parents: ["M1"] },
      { hash: "X0", parents: ["P"] },
      { hash: "X1", parents: [] },
      { hash: "X2", parents: ["Z"] },
      { hash: "M1", parents: ["B", "P"] },
      { hash: "Y0", parents: ["Y1"] },
      { hash: "Y1", parents: ["Y2"] },
      { hash: "Y2", parents: ["Y3"] },
      { hash: "Y3", parents: ["P"] },
      { hash: "P", parents: [] },
      { hash: "B", parents: [] },
      { hash: "Z", parents: [] },
    ],
  },
  {
    id: "main-rail-stays-straight",
    title: "Main branch stays on a single rail",
    description:
      "Without weighting, a sidecar-allocated merge parent (M2 reached via S) pulls the main line off rail 0 — even though M1's first parent is M2 and they could share a rail. Expected: main-line commits prefer staying on a single rail when possible.",
    specs: [
      { hash: "H0", parents: ["M1"], onMainLine: true },
      { hash: "S", parents: ["F", "M2"] },
      { hash: "M1", parents: ["M2"], onMainLine: true },
      { hash: "M2", parents: [], onMainLine: true },
      { hash: "F", parents: [] },
    ],
  },
  {
    id: "duplicate-reservation-pulls-sidecar",
    title: "Duplicate reservation pulls sidecar onto lower rail",
    description:
      "Regression from examples/cadurx 7143cf5b151. M's 2nd parent C is sidecar-reserved at a higher rail, but B's first-parent claim on rail 0 creates a duplicate reservation. findRail returns the lowest match, so C ends up on rail 0 and M's 2nd-parent edge becomes a straight line passing through A and B.",
    specs: [
      { hash: "M", parents: ["A", "C"] },
      { hash: "A", parents: ["B"] },
      { hash: "B", parents: ["C"] },
      { hash: "C", parents: [] },
    ],
  },
];
