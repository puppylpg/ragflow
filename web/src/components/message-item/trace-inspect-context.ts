import { createContext } from 'react';

// A stored trace identifies the returned item, not its current index row.
export interface TraceTarget {
  kind: string;
  name: string;
  document?: string;
  slug?: string;
}

export const TraceInspectContext = createContext<
  ((target: TraceTarget) => void) | null
>(null);
