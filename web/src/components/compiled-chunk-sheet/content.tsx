import CopyToClipboard from '@/components/copy-to-clipboard';
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion';
import { Badge } from '@/components/ui/badge';
import type { CompiledChunkDetail } from '@/interfaces/database/compiled-chunk';
import type { IClaimEvidence } from '@/interfaces/database/document-structure';
import { ArrowRight } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import Markdown from 'react-markdown';

const prefix = 'knowledgeCompilation.chunkDetail';

export function ChunkId({ id }: { id: string }) {
  const { t } = useTranslation();
  return (
    <div className="flex items-center gap-2 text-xs text-text-secondary">
      <span className="shrink-0">Chunk ID</span>
      <code className="min-w-0 select-all text-[11px] leading-4 [overflow-wrap:anywhere]">
        {id}
      </code>
      <CopyToClipboard
        text={id}
        aria-label={t('knowledgeCompilation.chunkDetail.copyId')}
      />
    </div>
  );
}

export function IndexFields({ text }: { text: string }) {
  const { t } = useTranslation();
  return (
    <div className="relative rounded-md border border-border-button bg-bg-card">
      <CopyToClipboard
        className="absolute end-2 top-2"
        text={text}
        aria-label={t('common.copy')}
      />
      <pre
        dir="auto"
        className="select-text whitespace-pre-wrap p-3 pe-11 font-mono text-xs leading-5 [overflow-wrap:anywhere]"
      >
        {text}
      </pre>
    </div>
  );
}

function payloadOf(raw: string): Record<string, unknown> {
  if (!raw?.trim().startsWith('{')) return {};
  try {
    return JSON.parse(raw);
  } catch {
    return {};
  }
}

export function evidenceFor(raw: string): IClaimEvidence[] {
  const { evidence } = payloadOf(raw);
  return Array.isArray(evidence)
    ? evidence.filter(
        (e) =>
          typeof e?.quote === 'string' &&
          e.quote &&
          typeof e.chunk_id === 'string',
      )
    : [];
}

function Body({ text, wiki }: { text: string; wiki: boolean }) {
  if (!wiki)
    return (
      <p dir="auto" className="whitespace-pre-wrap">
        {text}
      </p>
    );
  return (
    <div className="space-y-3 [&_h1]:text-lg [&_h2]:text-base [&_h2]:font-semibold [&_li]:ms-4 [&_pre]:whitespace-pre-wrap [&_ul]:list-disc">
      <Markdown skipHtml disallowedElements={['img', 'a']} unwrapDisallowed>
        {text}
      </Markdown>
    </div>
  );
}

export function CompiledContent({ data }: { data: CompiledChunkDetail }) {
  const { t } = useTranslation('translation', { keyPrefix: prefix });
  const { chunk, vector_dimensions: dimensions } = data;
  const {
    content_with_weight: raw,
    scope_kwd: scope,
    type_kwd: role,
    compile_kwd: kind,
  } = chunk;
  const body = payloadOf(raw);
  const evidence = evidenceFor(raw);
  const value = (k: string) => (typeof body[k] === 'string' ? body[k] : '');
  const from = chunk.from_entity_kwd || value('from') || value('source');
  const to = chunk.to_entity_kwd || value('to') || value('target');
  const text = value('description') || value('name') || raw;
  const type = chunk.entity_type_kwd || value('type');
  const documentCount = chunk.source_doc_ids?.length;
  const fields = [
    [t('kind'), kind],
    [t('role'), [role, type].filter(Boolean).join(' · ')],
    [
      t('level'),
      scope === 'dataset' ? t('dataset') : scope === 'doc' ? t('doc') : scope,
    ],
    [t('document'), chunk.docnm_kwd],
    ['Slug', chunk.slug_kwd],
  ];
  return (
    <div className="space-y-4 text-sm leading-6">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 rounded-lg bg-bg-card p-3">
        {fields.map(
          ([label, v]) =>
            v && (
              <div key={label} className="contents">
                <dt className="text-text-secondary">{label}</dt>
                <dd dir="auto" className="font-medium">
                  {v}
                </dd>
              </div>
            ),
        )}
      </dl>
      <div className="flex flex-wrap gap-1.5">
        {!!documentCount && (
          <Badge variant="outline">
            {t('sourceDocs', { count: documentCount })}
          </Badge>
        )}
        <Badge variant="secondary">
          {t('sourceCount', { count: data.total })}
        </Badge>
        {dimensions?.map((n) => (
          <Badge variant="secondary" key={n}>
            {t('vector', { size: n })}
          </Badge>
        ))}
      </div>
      {from && to && role === 'relation' && (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-border-button p-3">
          <bdi className="min-w-0">{from}</bdi>
          <ArrowRight className="size-4 shrink-0" />
          <span className="min-w-0 text-accent-primary">{type}</span>
          <ArrowRight className="size-4 shrink-0" />
          <bdi className="min-w-0">{to}</bdi>
        </div>
      )}
      <div className="space-y-1.5">
        <h4 className="text-xs font-medium text-text-secondary">
          {t('payload')}
        </h4>
        <Body text={text} wiki={kind === 'wiki'} />
      </div>
      {evidence.map((e, i) => (
        <div
          key={i}
          className="space-y-2 border-s-2 border-accent-primary ps-3"
        >
          <div className="text-xs text-text-secondary">
            {t('evidence')}{' '}
            {e.start != null &&
              e.end != null &&
              t('bytes', { start: e.start, end: e.end })}
          </div>
          <blockquote className="whitespace-pre-wrap">{e.quote}</blockquote>
          <ChunkId id={e.chunk_id} />
        </div>
      ))}
      <Accordion type="single" collapsible>
        <AccordionItem value="raw">
          <AccordionTrigger className="py-2 text-xs text-text-secondary">
            {t('stored')}
          </AccordionTrigger>
          <AccordionContent>
            <IndexFields text={raw} />
          </AccordionContent>
        </AccordionItem>
      </Accordion>
    </div>
  );
}
