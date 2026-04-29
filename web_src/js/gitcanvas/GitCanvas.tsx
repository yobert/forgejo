import { useState, useCallback, useMemo } from "react";
import type { CSSProperties } from "react";
import type { RawCommit } from "./types";
import { collapseLinearRuns } from "./collapse";
import { computeRails, layoutWithRails } from "./layout";
import { GraphView, ROW_HEIGHT } from "./GraphView";

/**
 * Embeddable git history view. Takes raw commits, manages collapse state,
 * computes the layout, and renders the canvas-backed GraphView.
 *
 * `fit` sizes the container to the rendered row count (useful inside cards
 * or other layouts that want each instance as tall as its content).
 * Otherwise the component fills its parent.
 */
export function GitCanvas({
  commits,
  fit,
  className,
  style,
}: {
  commits: RawCommit[];
  fit?: boolean;
  className?: string;
  style?: CSSProperties;
}) {
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set());

  const graph = useMemo(() => {
    const display = collapseLinearRuns(commits, expanded);
    const railMap = computeRails(display);
    return layoutWithRails(display, railMap);
  }, [commits, expanded]);

  const onToggle = useCallback((id: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }, []);

  const containerStyle: CSSProperties = {
    ...(fit ? { height: graph.length * ROW_HEIGHT } : { height: "100%" }),
    ...style,
  };

  return (
    <div className={className} style={containerStyle}>
      <GraphView commits={graph} onToggle={onToggle} />
    </div>
  );
}
