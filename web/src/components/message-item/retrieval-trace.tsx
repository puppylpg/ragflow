import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible';
import type { RetrievalStep } from '@/interfaces/database/chat';
import { ChevronDown, Route } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { RetrievedDocuments, RetrievedWiki } from './retrieval-documents';
import { RetrievalSubgraph } from './retrieval-subgraph';

const StatusStyles = {
  ok: 'text-state-success',
  empty: 'text-text-secondary',
  error: 'text-state-error',
};

function StepDetails({ step, index }: { step: RetrievalStep; index: number }) {
  const { t } = useTranslation('translation', {
    keyPrefix: 'chat.retrievalTrace',
  });
  const sourceLabel = (kind: string) => {
    if (kind === 'original') {
      if (step.scope === 'graph') return t('sourcesByKind.graphSource');
      if (step.navigation?.length) return t('sourcesByKind.structureSource');
    }
    return t(`sourcesByKind.${kind}`, { defaultValue: kind });
  };
  const toolLabel = t(`tools.${step.tool}`, { defaultValue: step.tool });
  const scope = [
    step.scope && sourceLabel(step.scope),
    step.neighbors != null && t('neighbors', { count: step.neighbors }),
  ]
    .filter(Boolean)
    .join(' · ');
  const metrics = Object.entries(step.counts ?? {}).map(
    ([name, value]) =>
      `${t(`metrics.${name}`, { defaultValue: name })} ${value}`,
  );

  return (
    <li className="group/step flex gap-3">
      <div className="flex flex-col items-center" aria-hidden="true">
        <span className="grid size-6 place-items-center rounded-full bg-bg-card text-xs font-medium tabular-nums">
          {index + 1}
        </span>
        <span className="my-1 grow border-s border-border-button group-last/step:hidden" />
      </div>
      <div className="min-w-0 flex-1 space-y-2 pb-4">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
          <span className="text-sm font-medium">{toolLabel}</span>
          {toolLabel !== step.tool && (
            <code className="text-text-secondary">{step.tool}</code>
          )}
          <span className={StatusStyles[step.status]}>
            {t(`status.${step.status}`)}
          </span>
          <span className="ms-auto tabular-nums text-text-secondary">
            {Math.round(step.elapsed_ms)} ms
          </span>
        </div>
        {step.query && (
          <div>
            <span className="me-2 text-text-secondary">{t('query')}</span>
            <bdi>{step.query}</bdi>
          </div>
        )}
        {scope && (
          <div>
            <span className="me-2 text-text-secondary">{t('scope')}</span>
            {scope}
          </div>
        )}
        {!!step.artifacts?.length && (
          <div className="flex flex-wrap items-center gap-1">
            <span className="me-1 text-text-secondary">{t('sources')}</span>
            {step.artifacts.map((kind) => (
              <Badge key={kind} variant="secondary" className="font-normal">
                {sourceLabel(kind)}
              </Badge>
            ))}
          </div>
        )}
        {metrics.length > 0 && !step.navigation?.length && (
          <div className="tabular-nums text-text-secondary">
            {metrics.join(' · ')}
          </div>
        )}
        {step.graph && <RetrievalSubgraph graph={step.graph} />}
        {!!step.navigation?.length && (
          <RetrievedDocuments documents={step.navigation} scope={step.scope} />
        )}
        {!!step.wiki_pages?.length && <RetrievedWiki pages={step.wiki_pages} />}
        {!!step.results?.length &&
          !step.navigation?.length &&
          !step.wiki_pages?.length && (
            <Collapsible>
              <CollapsibleTrigger asChild>
                <Button
                  variant="static"
                  size="auto"
                  className="max-w-full gap-1 whitespace-normal text-xs focus-visible:ring-2 focus-visible:ring-ring [&[data-state=open]>svg]:rotate-180"
                >
                  {t('previews')} ({step.results.length})
                  <ChevronDown className="size-3 transition-transform" />
                </Button>
              </CollapsibleTrigger>
              <CollapsibleContent>
                <ul className="mt-1 divide-y divide-border-button rounded-lg bg-bg-card px-3">
                  {step.results.map((result, i) => (
                    <li key={i} className="space-y-1 py-2">
                      <div className="text-xs text-text-secondary">
                        {sourceLabel(result.kind)}
                        {result.title && (
                          <>
                            {' '}
                            · <bdi>{result.title}</bdi>
                          </>
                        )}
                      </div>
                      <div dir="auto" className="whitespace-pre-wrap">
                        {result.text}
                      </div>
                    </li>
                  ))}
                </ul>
              </CollapsibleContent>
            </Collapsible>
          )}
      </div>
    </li>
  );
}

export function RetrievalTrace({ steps }: { steps?: RetrievalStep[] }) {
  const { t } = useTranslation('translation', {
    keyPrefix: 'chat.retrievalTrace',
  });
  if (!steps?.length) return null;

  return (
    <Collapsible className="mt-3 rounded-xl border border-border-button text-sm text-text-primary [overflow-wrap:anywhere]">
      <CollapsibleTrigger asChild>
        <Button
          block
          variant="ghost"
          size="auto"
          className="justify-start whitespace-normal rounded-xl px-3 py-2.5 text-text-primary [&[data-state=open]>svg:last-child]:rotate-180"
        >
          <Route className="size-4 text-accent-primary" />
          <span className="font-medium">{t('title')}</span>
          <span className="text-xs tabular-nums text-text-secondary">
            {t('steps', { count: steps.length })}
          </span>
          <ChevronDown className="ms-auto size-4 text-text-secondary transition-transform" />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ol className="border-t border-border-button px-3 pt-3">
          {steps.map((step, i) => (
            <StepDetails key={i} step={step} index={i} />
          ))}
        </ol>
      </CollapsibleContent>
    </Collapsible>
  );
}
