import { lazy, Suspense, useCallback, useState, type ReactNode } from 'react';
import { TraceInspectContext, type TraceTarget } from './trace-inspect-context';

const TraceSelection = lazy(() => import('./trace-selection'));

export function TraceInspectProvider({
  datasetId,
  children,
}: {
  datasetId?: string;
  children: ReactNode;
}) {
  const [target, setTarget] = useState<TraceTarget | null>(null);
  const handleClose = useCallback(() => setTarget(null), []);

  return (
    <TraceInspectContext.Provider value={datasetId ? setTarget : null}>
      {children}
      {datasetId && target && (
        <Suspense fallback={null}>
          <TraceSelection
            datasetId={datasetId}
            target={target}
            onClose={handleClose}
          />
        </Suspense>
      )}
    </TraceInspectContext.Provider>
  );
}
