import { Button } from '@/components/ui/button';
import { FileSearch } from 'lucide-react';
import { useContext, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { TraceInspectContext, type TraceTarget } from './trace-inspect-context';

export function TraceInspectButton({
  target,
  children,
}: {
  target: TraceTarget;
  children?: ReactNode;
}) {
  const inspect = useContext(TraceInspectContext);
  const { t } = useTranslation();
  if (!inspect || !target.kind) return children ?? null;

  const label = t('knowledgeCompilation.inspectCurrentChunk');
  function handleInspect() {
    inspect?.(target);
  }

  return (
    <Button
      type="button"
      variant="static"
      size="auto"
      onClick={handleInspect}
      title={label}
      aria-label={label + ' · ' + target.name}
      className="min-w-0 max-w-full shrink gap-1.5 whitespace-normal text-start text-xs text-accent-primary hover:underline focus-visible:ring-2 focus-visible:ring-ring [overflow-wrap:anywhere]"
    >
      {children ?? label}
      <FileSearch className="size-3.5" />
    </Button>
  );
}
