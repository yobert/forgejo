import type { Edge } from "./types";

export const OVERSCAN = 20;

/** A contiguous rail/row range that an edge paints when rendered. */
export interface PaintedRange {
  rail: number;
  /** First row of the range (inclusive). */
  rowStart: number;
  /** Last row of the range (inclusive). */
  rowEnd: number;
}

export interface Viewport {
  /** First row considered for drawing (firstVisible - OVERSCAN, clamped). */
  start: number;
  /** One past the last row considered for drawing (lastVisible + OVERSCAN, clamped). */
  end: number;
}

/**
 * Pure model of which rails receive ink from a single edge given a viewport.
 * Used by both the canvas renderer and the overlap-detection tests. Beziers
 * are modeled as painting a single cell at each endpoint row (on the
 * respective rail); the arc between them isn't aligned to a rail.
 */
export function edgePaintedRails(
  edge: Edge,
  fromRow: number,
  viewport: Viewport,
): PaintedRange[] {
  const { start, end } = viewport;
  const { fromRail, toRail, toRow, type } = edge;
  const result: PaintedRange[] = [];

  const sourceInRange = fromRow >= start && fromRow < end;
  const targetInRange = toRow >= start && toRow < end;

  if (fromRail === toRail) {
    // Same-rail straight: paints fromRail from fromRow down to toRow.
    const visStart = Math.max(fromRow, start);
    const visEnd = Math.min(toRow, end - 1);
    if (visEnd >= visStart) {
      // Only contribute if some visible intersection exists. For long
      // edges with fromRow above the viewport, the pass-through kicks
      // in via the same math.
      if (sourceInRange || (fromRow < start && toRow >= start)) {
        result.push({ rail: fromRail, rowStart: visStart, rowEnd: visEnd });
      }
    }
    return result;
  }

  // Rails differ.
  if (type === "merge") {
    // Pure bezier spanning full distance. Paints fromRail at fromRow and
    // toRail at toRow; no straight segment in between. Only drawn when
    // the source row is within the viewport.
    if (sourceInRange) {
      result.push({ rail: fromRail, rowStart: fromRow, rowEnd: fromRow });
      if (targetInRange) {
        result.push({ rail: toRail, rowStart: toRow, rowEnd: toRow });
      }
    }
    return result;
  }

  // Direct with rail change: straight on fromRail from fromRow down to
  // toRow-1 (the bend row), then bezier to (toRail, toRow).
  const bendRow = toRow - 1;
  if (sourceInRange) {
    const visEnd = Math.min(bendRow, end - 1);
    if (visEnd >= fromRow) {
      result.push({ rail: fromRail, rowStart: fromRow, rowEnd: visEnd });
    }
    if (targetInRange) {
      result.push({ rail: toRail, rowStart: toRow, rowEnd: toRow });
    }
    return result;
  }

  // Long-edge pass-through: source scrolled above, target still reachable.
  // The straight on fromRail ends at the bend row (toRow-1); the bezier
  // then lands on toRail at toRow. Both segments are painted if their
  // rows fall inside the viewport.
  if (fromRow < start && toRow >= start && toRow - fromRow > OVERSCAN) {
    const straightEnd = Math.min(bendRow, end - 1);
    if (straightEnd >= start) {
      result.push({ rail: fromRail, rowStart: start, rowEnd: straightEnd });
    }
    if (targetInRange) {
      result.push({ rail: toRail, rowStart: toRow, rowEnd: toRow });
    }
  }
  return result;
}
