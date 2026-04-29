export interface RawCommit {
  hash: string;
  short: string;
  subject: string;
  authorName: string;
  authorEmail: string;
  parents: string[];
  refs: string[];
  date: number;
  onMainLine: boolean;
}

export interface CollapsedRange {
  id: string;
  count: number;
  /** Time span in seconds between newest and oldest commit in the range */
  timeSpan: number;
  /** The hash of the commit just before (above) this range */
  childHash: string;
  /** The parent hash that the range connects down to */
  parentHash: string;
}

export interface DisplayCommit extends RawCommit {
  collapsed?: CollapsedRange;
  /** Set on commits that belong to a currently-expanded collapsible range */
  expandedFrom?: string;
}

export interface GraphCommit extends DisplayCommit {
  rail: number;
  edges: Edge[];
}

export interface Edge {
  fromRail: number;
  toRail: number;
  toRow: number;
  type: "direct" | "merge" | "fork";
}
