import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion';
import { Button } from '@/components/ui/button';
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible';
import type {
  RetrievedStructure,
  RetrievedWikiPage,
} from '@/interfaces/database/chat';
import { cn } from '@/lib/utils';
import { BookOpen, ChevronDown, FileText, GitFork, Quote } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { TraceInspectButton } from './trace-inspect-button';

function useTraceLabels() {
  return useTranslation('translation', {
    keyPrefix: 'chat.retrievalTrace.documents',
  });
}

function LinkedExcerpts({ excerpts }: { excerpts: string[] }) {
  const { t } = useTraceLabels();
  return (
    <Collapsible className="mt-2">
      <CollapsibleTrigger asChild>
        <Button
          variant="static"
          size="auto"
          className="max-w-full gap-1 whitespace-normal text-xs text-text-secondary [&[data-state=open]>svg:last-child]:rotate-180"
        >
          <Quote className="size-3" />
          {t('excerpts', { count: excerpts.length })}
          <ChevronDown className="size-3" />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent className="mt-2 space-y-2">
        {excerpts.map((text, i) => (
          <p
            key={i}
            dir="auto"
            className="border-s-2 border-border-button ps-2 text-sm leading-6"
          >
            {text}
          </p>
        ))}
      </CollapsibleContent>
    </Collapsible>
  );
}

function Outline({
  document,
  scope,
}: {
  document: RetrievedStructure;
  scope?: string;
}) {
  const { t } = useTraceLabels();
  const focused = document.mode === 'focused';
  return (
    <div className="text-xs leading-5">
      <p className="mb-2 text-text-secondary">
        {focused ? t('matchRule') : t('overviewHint')}
      </p>
      <ol className="space-y-1">
        {document.items.map((item, index) => {
          const depth = focused ? Math.min(Math.max(item.depth, 0), 3) : 0;
          return (
            <li
              key={index}
              className={cn('relative', ['', 'ms-4', 'ms-8', 'ms-12'][depth])}
            >
              {depth > 0 && (
                <span
                  aria-hidden
                  className="absolute -start-3 top-0 h-4 w-2 rounded-es border-b border-s border-border-button"
                />
              )}
              <div className="rounded-md bg-bg-card px-2.5 py-1.5">
                <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
                  <TraceInspectButton
                    target={{
                      kind: scope ?? '',
                      document: document.document,
                      name: item.name,
                    }}
                  >
                    <bdi className="min-w-0 text-sm font-medium">
                      {item.name}
                    </bdi>
                  </TraceInspectButton>
                  {!!item.matched?.length && (
                    <span className="min-w-0 text-accent-primary">
                      {t('match')} <bdi>{item.matched.join(' · ')}</bdi>
                    </span>
                  )}
                  {item.sources > 0 && (
                    <span className="ms-auto text-text-secondary">
                      {t('sources', { count: item.sources })}
                    </span>
                  )}
                </div>
                {item.description && (
                  <p dir="auto" className="mt-0.5 text-text-secondary">
                    {item.description}
                  </p>
                )}
              </div>
            </li>
          );
        })}
      </ol>
      {!!document.excerpts?.length && (
        <LinkedExcerpts excerpts={document.excerpts} />
      )}
    </div>
  );
}

export function RetrievedDocuments({
  documents,
  scope,
}: {
  documents: RetrievedStructure[];
  scope?: string;
}) {
  const { t } = useTraceLabels();
  const Icon = scope === 'mindmap' ? GitFork : FileText;
  const selected = documents.findIndex((doc) => doc.mode === 'focused');
  return (
    <Accordion
      type="multiple"
      defaultValue={[String(Math.max(0, selected))]}
      className="rounded-lg border border-border-button px-3 [overflow-wrap:anywhere]"
    >
      {documents.map((doc, i) => (
        <AccordionItem key={i} value={String(i)}>
          <AccordionTrigger className="min-w-0 gap-2 py-2.5">
            <Icon className="mt-0.5 size-4 shrink-0 text-accent-primary" />
            <span className="min-w-0 flex-1 space-y-1">
              <bdi className="block">
                {doc.document || t('untitled', { index: i + 1 })}
              </bdi>
              <span className="flex flex-wrap gap-x-2 text-xs font-normal text-text-secondary">
                <span>
                  {t('loaded', { nodes: doc.nodes, edges: doc.relations })}
                </span>
                <span
                  className={
                    doc.mode === 'focused' ? 'text-accent-primary' : undefined
                  }
                >
                  {doc.mode === 'focused'
                    ? t('focused', { count: doc.items.length })
                    : t('overview')}
                </span>
              </span>
            </span>
          </AccordionTrigger>
          <AccordionContent>
            <Outline document={doc} scope={scope} />
          </AccordionContent>
        </AccordionItem>
      ))}
    </Accordion>
  );
}

export function RetrievedWiki({ pages }: { pages: RetrievedWikiPage[] }) {
  const { t } = useTraceLabels();
  return (
    <Accordion
      type="multiple"
      defaultValue={['0']}
      className="rounded-lg border border-border-button px-3 [overflow-wrap:anywhere]"
    >
      {pages.map((page, i) => (
        <AccordionItem key={i} value={String(i)}>
          <AccordionTrigger className="min-w-0 gap-2 py-2.5">
            <BookOpen className="mt-0.5 size-4 shrink-0 text-accent-primary" />
            <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
              <bdi className="min-w-0">{page.title || page.slug}</bdi>
              {page.slug && page.slug !== page.title && (
                <bdi className="min-w-0 text-xs font-normal text-text-secondary">
                  {page.slug}
                </bdi>
              )}
              <span className="ms-auto text-xs font-normal text-text-secondary">
                {t('sources', { count: page.sources })}
              </span>
            </span>
          </AccordionTrigger>
          <AccordionContent className="space-y-2">
            <TraceInspectButton
              target={{ kind: 'wiki', name: page.title, slug: page.slug }}
            />
            {page.excerpt && (
              <p
                dir="auto"
                className="rounded-lg bg-bg-card p-2.5 text-sm leading-6"
              >
                {page.excerpt}
              </p>
            )}
            {!!page.sections?.length && (
              <div className="space-y-1 text-xs">
                <div className="text-text-secondary">{t('sections')}</div>
                <ol className="space-y-1 border-s-2 border-border-button ps-3">
                  {page.sections.map((section, index) => (
                    <li dir="auto" key={index}>
                      {section}
                    </li>
                  ))}
                </ol>
              </div>
            )}
            {!!page.documents?.length && (
              <div className="space-y-1 border-t border-border-button pt-2 text-xs">
                <div className="text-text-secondary">
                  {t('linkedDocuments')}
                </div>
                {page.documents.map((name, i) => (
                  <div className="flex items-center gap-1.5" key={i}>
                    <FileText className="size-3 shrink-0 text-accent-primary" />
                    <bdi className="min-w-0">{name}</bdi>
                  </div>
                ))}
              </div>
            )}
          </AccordionContent>
        </AccordionItem>
      ))}
    </Accordion>
  );
}
