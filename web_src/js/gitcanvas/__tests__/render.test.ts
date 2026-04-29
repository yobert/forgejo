import { describe, it, expect } from "vitest";
import { edgePaintedRails } from "../render";

describe("edgePaintedRails", () => {
  it("paints the target rail at the target row for a long direct edge whose source is above the viewport (regression: examples/neo 33a980e54ab)", () => {
    // In neo, commit 33a980e54ab sits at row 222 on rail 1 with a direct
    // edge to bea16316b6e at row 269 on rail 15 — a 47-row span.
    //
    // When the user scrolls past row 222, the source is off-screen above
    // the OVERSCAN range but the target is still on screen. The current
    // long-edge pass-through draws a straight on the source rail (1) and
    // stops at the target row center — so the line "disappears" at the
    // target row on rail 1 instead of curving over to rail 15 and
    // visually connecting to the target node.
    //
    // Correct behavior: the target rail (15) must receive ink at the
    // target row (269) so the edge visually connects to the target node.
    const painted = edgePaintedRails(
      { fromRail: 1, toRail: 15, toRow: 269, type: "direct" },
      222, // fromRow
      { start: 243, end: 296 }, // viewport where source is above and target is visible
    );
    const targetPainted = painted.some(
      (r) => r.rail === 15 && r.rowStart <= 269 && r.rowEnd >= 269,
    );
    expect(targetPainted).toBe(true);
  });
});
