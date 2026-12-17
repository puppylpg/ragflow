import { Button } from '@/components/ui/button';
import type {
  ChunkSource,
  CompiledChunkDetail,
} from '@/interfaces/database/compiled-chunk';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChunkId, evidenceFor } from './content';

function Passage({ source, quote }: { source: ChunkSource; quote?: string }) {
  const { t } = useTranslation('translation', {
    keyPrefix: 'knowledgeCompilation.chunkDetail',
  });
  const [expanded, setExpanded] = useState(false);
  const text = source.content_with_weight;
  const at = quote ? text.indexOf(quote) : -1;
  const toggle = () => setExpanded((v) => !v);
  const preview =
    at >= 0 && quote ? quote : Array.from(text).slice(0, 150).join('');
  const long = text !== preview;
  return (
    <article className="space-y-2 rounded-lg border border-border-button p-3 text-sm">
      <h4 className="font-medium">{source.docnm_kwd || t('unnamed')}</h4>
      <ChunkId id={source.id} />
      <p dir="auto" className="whitespace-pre-wrap leading-6">
        {at >= 0 && quote ? (
          <>
            {expanded && text.slice(0, at)}
            <mark className="bg-accent-primary/15 text-text-primary">
              {quote}
            </mark>
            {expanded && text.slice(at + quote.length)}
          </>
        ) : expanded ? (
          text
        ) : (
          preview + (long ? '…' : '')
        )}
      </p>
      {long && (
        <Button
          type="button"
          variant="static"
          size="auto"
          aria-expanded={expanded}
          onClick={toggle}
          className="text-xs text-accent-primary"
        >
          {t(expanded ? 'collapse' : 'expand')}
        </Button>
      )}
    </article>
  );
}

export function SourceList({
  data,
  onOffset,
}: {
  data: CompiledChunkDetail;
  onOffset: (offset: number) => void;
}) {
  const { t } = useTranslation('translation', {
    keyPrefix: 'knowledgeCompilation.chunkDetail',
  });
  const { offset, limit, total, chunk, sources } = data;
  const evidence = evidenceFor(chunk.content_with_weight);
  const end = Math.min(total, offset + limit);
  const prev = () => onOffset(Math.max(0, offset - limit));
  const next = () => onOffset(end);
  if (!total)
    return <p className="text-sm text-text-secondary">{t('noSources')}</p>;
  return (
    <div className="space-y-3">
      {total > limit && (
        <div className="flex items-center justify-between gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={prev}
            disabled={offset === 0}
          >
            <ChevronLeft />
            {t('prev')}
          </Button>
          <span className="text-xs tabular-nums text-text-secondary">
            {offset + 1}–{end} / {total}
          </span>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={next}
            disabled={end >= total}
          >
            {t('next')}
            <ChevronRight />
          </Button>
        </div>
      )}
      {sources.length < end - offset && (
        <p className="text-xs text-text-secondary">
          {t(sources.length ? 'partial' : 'missing')}
        </p>
      )}
      {sources.map((s) => (
        <Passage
          key={s.id}
          source={s}
          quote={evidence.find((e) => e.chunk_id === s.id)?.quote}
        />
      ))}
    </div>
  );
}
