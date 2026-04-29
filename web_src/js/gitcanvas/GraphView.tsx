import {
  useRef,
  useEffect,
  useCallback,
  memo,
} from "react";
import type { GraphCommit } from "./types";

export const ROW_HEIGHT = 24;
const RAIL_WIDTH = 16;
const NODE_RADIUS = 4;
const GRAPH_PAD_LEFT = 12;
const TEXT_PAD = 12;
const OVERSCAN = 20;

const MAIN_LINE_COLOR = "#e8e8e8";
const MAIN_LINE_WIDTH = 3;
const EDGE_WIDTH = 1.5;

const RAIL_COLORS = [
  "#4ec9b0",
  "#ce9178",
  "#569cd6",
  "#c586c0",
  "#dcdcaa",
  "#9cdcfe",
  "#d16969",
  "#b5cea8",
  "#d7ba7d",
  "#6a9955",
];

function railColor(rail: number): string {
  return RAIL_COLORS[rail % RAIL_COLORS.length];
}

function parseHex(hex: string): [number, number, number] {
  return [
    parseInt(hex.slice(1, 3), 16),
    parseInt(hex.slice(3, 5), 16),
    parseInt(hex.slice(5, 7), 16),
  ];
}

const RAIL_COLORS_RGB = RAIL_COLORS.map(parseHex);
const MAIN_LINE_RGB = parseHex(MAIN_LINE_COLOR);

type RGB = [number, number, number];

function endpointRGB(
  commit: { onMainLine: boolean } | undefined,
  rail: number,
): RGB {
  if (commit?.onMainLine) return MAIN_LINE_RGB;
  return RAIL_COLORS_RGB[rail % RAIL_COLORS_RGB.length];
}

function endpointColor(
  commit: { onMainLine: boolean } | undefined,
  rail: number,
): string {
  if (commit?.onMainLine) return MAIN_LINE_COLOR;
  return railColor(rail);
}

function lerpRGB(c1: RGB, c2: RGB, t: number): string {
  const r = Math.round(c1[0] + (c2[0] - c1[0]) * t);
  const g = Math.round(c1[1] + (c2[1] - c1[1]) * t);
  const b = Math.round(c1[2] + (c2[2] - c1[2]) * t);
  return `rgb(${r},${g},${b})`;
}

function bezierPoint(
  p0x: number, p0y: number,
  p1x: number, p1y: number,
  p2x: number, p2y: number,
  p3x: number, p3y: number,
  t: number,
): [number, number] {
  const u = 1 - t;
  const x = u * u * u * p0x + 3 * u * u * t * p1x + 3 * u * t * t * p2x + t * t * t * p3x;
  const y = u * u * u * p0y + 3 * u * u * t * p1y + 3 * u * t * t * p2y + t * t * t * p3y;
  return [x, y];
}

function formatTimeSpan(seconds: number): string | null {
  const days = Math.round(seconds / 86400);
  if (days === 0) return null;
  if (days >= 365) {
    return `${Math.round(days / 365)} years`;
  }
  if (days >= 30) {
    return `${Math.round(days / 30)} months`;
  }
  return `${days} days`;
}

function railX(rail: number): number {
  return GRAPH_PAD_LEFT + rail * RAIL_WIDTH;
}

// --- Canvas drawing (imperative, virtualized) ---

interface LongEdge {
  fromRow: number;
  toRow: number;
  fromRail: number;
  toRail: number;
  /** True when both endpoints are on main-line and this is a direct edge —
   *  render with the thick off-white main-branch style. */
  onMain: boolean;
  /** Whether the target is on main-line — used to pick the bezier end color. */
  targetOnMain: boolean;
}

function computeLongEdges(commits: GraphCommit[]): LongEdge[] {
  const result: LongEdge[] = [];
  for (let row = 0; row < commits.length; row++) {
    const src = commits[row];
    for (const edge of src.edges) {
      if (edge.toRow - row > OVERSCAN) {
        // Merge edges with rail change are pure beziers with no straight
        // segment, so they have nothing to pass through in the middle.
        // Skip them; they'll only render when their source row is in the
        // OVERSCAN window, which is fine for very long edges since the
        // bezier is so gentle that clipping is imperceptible.
        if (edge.type === "merge" && edge.fromRail !== edge.toRail) continue;
        const tgt = commits[edge.toRow];
        const onMain =
          edge.type === "direct" && src.onMainLine && (tgt?.onMainLine ?? false);
        result.push({
          fromRow: row,
          toRow: edge.toRow,
          fromRail: edge.fromRail,
          toRail: edge.toRail,
          onMain,
          targetOnMain: tgt?.onMainLine ?? false,
        });
      }
    }
  }
  return result;
}

function computeGraphWidth(commits: GraphCommit[]): number {
  let maxRail = 0;
  for (const c of commits) {
    if (c.rail > maxRail) maxRail = c.rail;
    for (const e of c.edges) {
      if (e.toRail > maxRail) maxRail = e.toRail;
      if (e.fromRail > maxRail) maxRail = e.fromRail;
    }
  }
  return GRAPH_PAD_LEFT + (maxRail + 1) * RAIL_WIDTH + TEXT_PAD;
}

function drawCanvas(
  canvas: HTMLCanvasElement,
  commits: GraphCommit[],
  longEdges: LongEdge[],
  graphWidth: number,
  scrollTop: number,
  viewH: number,
) {
  const dpr = window.devicePixelRatio || 1;
  const cw = graphWidth * dpr;
  const ch = viewH * dpr;
  if (canvas.width !== cw || canvas.height !== ch) {
    canvas.style.width = `${graphWidth}px`;
    canvas.style.height = `${viewH}px`;
    canvas.width = cw;
    canvas.height = ch;
  }

  const ctx = canvas.getContext("2d")!;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, graphWidth, viewH);

  const firstVisible = Math.floor(scrollTop / ROW_HEIGHT);
  const lastVisible = Math.ceil((scrollTop + viewH) / ROW_HEIGHT);
  const start = Math.max(0, firstVisible - OVERSCAN);
  const end = Math.min(commits.length, lastVisible + OVERSCAN);
  const offsetY = start * ROW_HEIGHT - scrollTop;

  const rowToY = (row: number) =>
    (row - start) * ROW_HEIGHT + ROW_HEIGHT / 2 + offsetY;

  // Pass-through lines for long edges
  for (const le of longEdges) {
    if (le.fromRow >= start || le.toRow < start) continue;
    const sameRail = le.fromRail === le.toRail;
    const bendRow = sameRail ? le.toRow : le.toRow - 1;
    const y1 = rowToY(Math.max(le.fromRow, start));
    const y2 = rowToY(Math.min(bendRow, end - 1));
    const x1 = railX(le.fromRail);
    ctx.strokeStyle = le.onMain ? MAIN_LINE_COLOR : railColor(le.fromRail);
    ctx.lineWidth = le.onMain ? MAIN_LINE_WIDTH : EDGE_WIDTH;
    ctx.beginPath();
    ctx.moveTo(x1, y1);
    ctx.lineTo(x1, y2);
    ctx.stroke();

    // When the target is visible and rails differ, also draw the bezier
    // that connects the source rail down to the target node. Without
    // this the long edge just ends abruptly on the source rail and
    // never visually reaches the target when scrolled past its source.
    if (!sameRail && le.toRow < end) {
      const bendY = rowToY(bendRow);
      const y3 = rowToY(le.toRow);
      const x2 = railX(le.toRail);
      if (le.onMain) {
        ctx.strokeStyle = MAIN_LINE_COLOR;
        ctx.lineWidth = MAIN_LINE_WIDTH;
        ctx.beginPath();
        ctx.moveTo(x1, bendY);
        ctx.bezierCurveTo(
          x1, bendY + ROW_HEIGHT * 0.5,
          x2, y3 - ROW_HEIGHT * 0.5,
          x2, y3,
        );
        ctx.stroke();
      } else {
        const srcRGB = RAIL_COLORS_RGB[le.fromRail % RAIL_COLORS_RGB.length];
        const tgtRGB = le.targetOnMain
          ? MAIN_LINE_RGB
          : RAIL_COLORS_RGB[le.toRail % RAIL_COLORS_RGB.length];
        const cp1x = x1, cp1y = bendY + ROW_HEIGHT * 0.5;
        const cp2x = x2, cp2y = y3 - ROW_HEIGHT * 0.5;
        const SEGMENTS = 16;
        let [prevX, prevY] = [x1, bendY];
        ctx.lineWidth = EDGE_WIDTH;
        for (let s = 1; s <= SEGMENTS; s++) {
          const t = s / SEGMENTS;
          const [nx, ny] = bezierPoint(x1, bendY, cp1x, cp1y, cp2x, cp2y, x2, y3, t);
          ctx.strokeStyle = lerpRGB(srcRGB, tgtRGB, t);
          ctx.beginPath();
          ctx.moveTo(prevX, prevY);
          ctx.lineTo(nx, ny);
          ctx.stroke();
          prevX = nx;
          prevY = ny;
        }
      }
    }
  }

  // Edges
  const canvasH = viewH;
  for (let row = start; row < end; row++) {
    const commit = commits[row];
    const y = rowToY(row);

    if (commit.collapsed) {
      const yStart = y + ROW_HEIGHT / 2;
      for (const edge of commit.edges) {
        const target = commits[edge.toRow];
        let y2 = rowToY(edge.toRow);
        if (target?.collapsed) y2 = y2 - ROW_HEIGHT / 2;
        if ((yStart < 0 && y2 < 0) || (yStart > canvasH && y2 > canvasH))
          continue;
        const isMain =
          edge.type === "direct" && commit.onMainLine && target?.onMainLine;
        ctx.strokeStyle = isMain
          ? MAIN_LINE_COLOR
          : endpointColor(target, edge.toRail);
        ctx.lineWidth = isMain ? MAIN_LINE_WIDTH : EDGE_WIDTH;
        ctx.beginPath();
        ctx.moveTo(railX(edge.fromRail), yStart);
        ctx.lineTo(railX(edge.toRail), y2);
        ctx.stroke();
      }
      continue;
    }

    for (const edge of commit.edges) {
      const target = commits[edge.toRow];
      let y2 = rowToY(edge.toRow);
      if (target?.collapsed) y2 = y2 - ROW_HEIGHT / 2;
      if ((y < 0 && y2 < 0) || (y > canvasH && y2 > canvasH)) continue;

      const x1 = railX(edge.fromRail);
      const x2 = railX(edge.toRail);
      const isMain =
        edge.type === "direct" && commit.onMainLine && target?.onMainLine;
      const srcRGB = endpointRGB(commit, edge.fromRail);
      const tgtRGB = endpointRGB(target, edge.toRail);

      if (edge.fromRail === edge.toRail) {
        ctx.strokeStyle = isMain
          ? MAIN_LINE_COLOR
          : endpointColor(target, edge.toRail);
        ctx.lineWidth = isMain ? MAIN_LINE_WIDTH : EDGE_WIDTH;
        ctx.beginPath();
        ctx.moveTo(x1, y);
        ctx.lineTo(x2, y2);
        ctx.stroke();
      } else if (isMain) {
        // Main-line edge that changes rails — draw in one solid stroke.
        const bendY = y2 - ROW_HEIGHT;
        ctx.strokeStyle = MAIN_LINE_COLOR;
        ctx.lineWidth = MAIN_LINE_WIDTH;
        ctx.beginPath();
        ctx.moveTo(x1, y);
        ctx.lineTo(x1, bendY);
        ctx.bezierCurveTo(
          x1, bendY + ROW_HEIGHT * 0.5,
          x2, y2 - ROW_HEIGHT * 0.5,
          x2, y2,
        );
        ctx.stroke();
      } else if (edge.type === "merge") {
        // Side-branch merge with rail change: draw a single bezier that
        // spans the full vertical distance. Neither fromRail (reserved
        // for the first-parent chain) nor toRail (may carry other chains
        // converging on the same parent) is safe for a straight segment,
        // so we avoid straights and let the curve diagonal between them.
        ctx.lineWidth = EDGE_WIDTH;
        const midY = (y + y2) / 2;
        const cp1x = x1, cp1y = midY;
        const cp2x = x2, cp2y = midY;
        const SEGMENTS = 16;
        let [prevX, prevY] = [x1, y];
        for (let s = 1; s <= SEGMENTS; s++) {
          const t = s / SEGMENTS;
          const [nx, ny] = bezierPoint(x1, y, cp1x, cp1y, cp2x, cp2y, x2, y2, t);
          ctx.strokeStyle = lerpRGB(srcRGB, tgtRGB, t);
          ctx.beginPath();
          ctx.moveTo(prevX, prevY);
          ctx.lineTo(nx, ny);
          ctx.stroke();
          prevX = nx;
          prevY = ny;
        }
      } else {
        // Direct edge with rail change: bend at the bottom.
        ctx.lineWidth = EDGE_WIDTH;
        const bendY = y2 - ROW_HEIGHT;
        ctx.strokeStyle = endpointColor(commit, edge.fromRail);
        ctx.beginPath();
        ctx.moveTo(x1, y);
        ctx.lineTo(x1, bendY);
        ctx.stroke();

        // Bezier curve with interpolated color
        const cp1x = x1, cp1y = bendY + ROW_HEIGHT * 0.5;
        const cp2x = x2, cp2y = y2 - ROW_HEIGHT * 0.5;
        const SEGMENTS = 16;
        let [prevX, prevY] = [x1, bendY];
        for (let s = 1; s <= SEGMENTS; s++) {
          const t = s / SEGMENTS;
          const [nx, ny] = bezierPoint(x1, bendY, cp1x, cp1y, cp2x, cp2y, x2, y2, t);
          ctx.strokeStyle = lerpRGB(srcRGB, tgtRGB, t);
          ctx.beginPath();
          ctx.moveTo(prevX, prevY);
          ctx.lineTo(nx, ny);
          ctx.stroke();
          prevX = nx;
          prevY = ny;
        }
      }
    }
  }

  // Nodes
  for (let row = start; row < end; row++) {
    const commit = commits[row];
    const x = railX(commit.rail);
    const y = rowToY(row);

    if (commit.collapsed) {
      ctx.strokeStyle = commit.onMainLine
        ? MAIN_LINE_COLOR
        : railColor(commit.rail);
      ctx.lineWidth = commit.onMainLine ? MAIN_LINE_WIDTH : EDGE_WIDTH;
      ctx.setLineDash([2, 3]);
      ctx.beginPath();
      ctx.moveTo(x, y - ROW_HEIGHT / 2);
      ctx.lineTo(x, y + ROW_HEIGHT / 2);
      ctx.stroke();
      ctx.setLineDash([]);
      continue;
    }

    // Clear pass-through lines behind the node
    ctx.fillStyle = "#1e1e2e";
    ctx.beginPath();
    ctx.arc(x, y, NODE_RADIUS + 2, 0, Math.PI * 2);
    ctx.fill();

    ctx.fillStyle = commit.onMainLine ? MAIN_LINE_COLOR : railColor(commit.rail);
    ctx.beginPath();
    ctx.arc(x, y, NODE_RADIUS, 0, Math.PI * 2);
    ctx.fill();

    if (commit.parents.length > 1) {
      ctx.strokeStyle = commit.onMainLine ? "#1e1e2e" : "#fff";
      ctx.lineWidth = 1.5;
      ctx.stroke();
    }

    // Commits expanded from a collapsed run get a small dark hole in the
    // middle, to visually distinguish them from "normal" commits.
    if (commit.expandedFrom) {
      ctx.fillStyle = "#1e1e2e";
      ctx.beginPath();
      ctx.arc(x, y, 2, 0, Math.PI * 2);
      ctx.fill();
    }
  }
}

// --- React components ---

const CommitRow = memo(function CommitRow({
  commit,
  graphWidth,
  onToggle,
}: {
  commit: GraphCommit;
  graphWidth: number;
  onToggle: (id: string) => void;
}) {
  if (commit.collapsed) {
    return (
      <div
        className="commit-row collapsed-row"
        style={{
          height: ROW_HEIGHT,
          lineHeight: `${ROW_HEIGHT}px`,
          paddingLeft: graphWidth,
        }}
      >
        <span
          className="collapsed-toggle"
          onClick={() => onToggle(commit.collapsed!.id)}
        >
          ⋯ {commit.collapsed.count} commits{(() => { const s = formatTimeSpan(commit.collapsed!.timeSpan); return s ? ` (${s})` : ""; })()}
        </span>
      </div>
    );
  }

  return (
    <div
      className="commit-row"
      style={{
        height: ROW_HEIGHT,
        lineHeight: `${ROW_HEIGHT}px`,
        paddingLeft: graphWidth,
      }}
    >
      {commit.refs
        .filter((r) => !r.startsWith("tag:"))
        .map((ref) => (
          <span key={ref} className="ref-badge">
            {ref}
          </span>
        ))}

      <span
        className={
          commit.expandedFrom
            ? "commit-hash commit-hash-collapsible"
            : "commit-hash"
        }
        onClick={
          commit.expandedFrom
            ? () => onToggle(commit.expandedFrom!)
            : undefined
        }
      >
        {commit.short}
      </span>

      <span
        className="commit-author"
        title={
          commit.authorEmail
            ? `${commit.authorName} <${commit.authorEmail}>`
            : commit.authorName
        }
      >
        {commit.authorName}
      </span>

      <span className="commit-subject">{commit.subject}</span>

      {commit.refs
        .filter((r) => r.startsWith("tag:"))
        .map((ref) => (
          <span key={ref} className="ref-tag">
            {ref.slice(4)}
          </span>
        ))}
    </div>
  );
});

export function GraphView({
  commits,
  onToggle,
}: {
  commits: GraphCommit[];
  onToggle: (id: string) => void;
}) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const rafRef = useRef(0);

  const graphWidth = computeGraphWidth(commits);
  const longEdges = computeLongEdges(commits);

  const redrawCanvas = useCallback(() => {
    const el = scrollRef.current;
    const canvas = canvasRef.current;
    if (!el || !canvas) return;

    drawCanvas(
      canvas,
      commits,
      longEdges,
      graphWidth,
      el.scrollTop,
      el.clientHeight,
    );
  }, [commits, longEdges, graphWidth]);

  // Redraw on scroll
  const onScroll = useCallback(() => {
    if (!rafRef.current) {
      rafRef.current = requestAnimationFrame(() => {
        rafRef.current = 0;
        redrawCanvas();
      });
    }
  }, [redrawCanvas]);

  // Redraw on mount and when commits change
  useEffect(() => {
    redrawCanvas();
  }, [redrawCanvas]);

  // Position the canvas viewport on scroll via the same RAF
  const vpRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = scrollRef.current;
    const vp = vpRef.current;
    if (!el || !vp) return;

    const update = () => {
      vp.style.top = `${el.scrollTop}px`;
      vp.style.height = `${el.clientHeight}px`;
      vp.style.width = `${graphWidth}px`;
    };
    update();

    const handler = () => {
      update();
      onScroll();
    };
    el.addEventListener("scroll", handler);
    return () => el.removeEventListener("scroll", handler);
  }, [graphWidth, onScroll]);

  return (
    <div
      ref={scrollRef}
      className="graph-scroll"
      style={{ position: "relative", overflow: "auto", width: "100%", height: "100%" }}
    >
      <div className="graph-text">
        {commits.map((commit) => (
          <CommitRow
            key={commit.hash}
            commit={commit}
            graphWidth={graphWidth}
            onToggle={onToggle}
          />
        ))}
      </div>
      <div
        ref={vpRef}
        style={{
          position: "absolute",
          top: 0,
          left: 0,
          pointerEvents: "none",
          overflow: "hidden",
        }}
      >
        <canvas ref={canvasRef} style={{ display: "block" }} />
      </div>
    </div>
  );
}
