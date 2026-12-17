import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs';
import { useCompiledChunk } from '@/hooks/use-compiled-chunk';
import { ArrowLeft, ChevronRight, Layers, LoaderCircle } from 'lucide-react';
import { useState, type MouseEvent, type ChangeEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ChunkId, CompiledContent, IndexFields } from './content';
import { SourceList } from './sources';

type Link = { id: string; title: string; type?: string };
export type CompiledSelection = { id: string; title: string; related?: Link[] };
type Props = {
  datasetId: string;
  selection: CompiledSelection | null;
  onClose: () => void;
};
const prefix = 'knowledgeCompilation.chunkDetail';

enum Section {
  Content = 'content',
  Sources = 'sources',
  Related = 'related',
  Fields = 'fields',
}

function Details({
  datasetId,
  selection,
}: {
  datasetId: string;
  selection: CompiledSelection;
}) {
  const { t } = useTranslation('translation', { keyPrefix: prefix });
  const [active, setActive] = useState<Link>();
  const [tab, setTab] = useState<string>(Section.Content);
  const [offset, setOffset] = useState(0);
  const [filter, setFilter] = useState('');
  const row = active ?? selection;
  const { data, isPending, refetch } = useCompiledChunk(
    datasetId,
    row.id,
    offset,
  );
  const related = active ? [] : (selection.related ?? []);
  const search = filter.trim().toLocaleLowerCase();
  const matches = related.filter((item) =>
    [item.title, item.type].some((v) =>
      v?.toLocaleLowerCase().includes(search),
    ),
  );
  const handleSelect = (event: MouseEvent<HTMLButtonElement>) => {
    const entry = related.find((item) => item.id === event.currentTarget.value);
    if (!entry) return;
    setActive(entry);
    setOffset(0);
    setTab(Section.Content);
  };
  const handleBack = () => {
    setActive(undefined);
    setOffset(0);
    setTab(Section.Related);
  };
  const handleFilter = (e: ChangeEvent<HTMLInputElement>) =>
    setFilter(e.target.value);
  const retry = () => void refetch();
  return (
    <>
      <SheetHeader className="min-w-0 shrink-0 space-y-2 pe-6 text-start">
        {active ? (
          <Button
            type="button"
            variant="static"
            size="auto"
            className="self-start text-xs text-text-secondary"
            onClick={handleBack}
          >
            <ArrowLeft />
            {t('back')}
          </Button>
        ) : (
          <span className="flex items-center gap-1.5 text-xs font-medium text-text-secondary">
            <Layers className="size-4 text-accent-primary" />
            {t('title')}
          </span>
        )}
        <SheetTitle
          tabIndex={-1}
          className="line-clamp-2 text-start text-base leading-6"
          title={row.title}
        >
          {row.title}
        </SheetTitle>
        <SheetDescription asChild>
          <div>
            <ChunkId id={row.id} />
          </div>
        </SheetDescription>
      </SheetHeader>
      {!data ? (
        <div
          role="status"
          className="flex flex-wrap items-center gap-2 text-sm text-text-secondary"
        >
          {isPending ? (
            <>
              <LoaderCircle className="size-4 animate-spin" />
              {t('loading')}
            </>
          ) : (
            <>
              {t('unavailable')}
              <Button variant="outline" size="sm" onClick={retry}>
                {t('retry')}
              </Button>
            </>
          )}
        </div>
      ) : (
        <Tabs
          value={tab}
          onValueChange={setTab}
          className="flex min-h-0 flex-1 flex-col"
        >
          <TabsList className="h-auto shrink-0 flex-wrap rounded-lg">
            {[
              Section.Content,
              Section.Sources,
              ...(related.length ? [Section.Related] : []),
              Section.Fields,
            ].map((section) => (
              <TabsTrigger
                key={section}
                value={section}
                className="flex-1 gap-1 rounded-md px-2 text-xs"
              >
                {t(section)}
                {section === Section.Sources && (
                  <span className="tabular-nums text-text-secondary">
                    {data.total}
                  </span>
                )}
                {section === Section.Related && (
                  <span className="tabular-nums text-text-secondary">
                    {related.length}
                  </span>
                )}
              </TabsTrigger>
            ))}
          </TabsList>
          <div
            key={tab + offset}
            className="mt-2 min-h-0 flex-1 overflow-y-auto overscroll-contain pe-1 pb-4 scrollbar-auto"
          >
            <TabsContent value={Section.Content}>
              <CompiledContent data={data} />
            </TabsContent>
            <TabsContent value={Section.Sources}>
              <SourceList data={data} onOffset={setOffset} />
            </TabsContent>
            {related.length > 0 && (
              <TabsContent value={Section.Related} className="space-y-3">
                <Input
                  placeholder={t('filter')}
                  aria-label={t('filter')}
                  value={filter}
                  onChange={handleFilter}
                />
                {!matches.length && (
                  <p className="text-xs text-text-secondary">{t('empty')}</p>
                )}
                <div className="space-y-2">
                  {matches.map((entry) => (
                    <Button
                      type="button"
                      key={entry.id}
                      value={entry.id}
                      variant="outline"
                      size="auto"
                      onClick={handleSelect}
                      className="flex w-full gap-2 whitespace-normal p-3 text-start"
                    >
                      <span className="min-w-0 flex-1">
                        {entry.type && (
                          <Badge
                            variant="secondary"
                            className="mb-1 max-w-full font-mono font-normal"
                          >
                            {entry.type}
                          </Badge>
                        )}
                        <bdi className="block text-text-primary">
                          {entry.title}
                        </bdi>
                      </span>
                      <ChevronRight className="size-4 shrink-0" />
                    </Button>
                  ))}
                </div>
              </TabsContent>
            )}
            <TabsContent value={Section.Fields} className="space-y-2">
              <p className="text-xs text-text-secondary">{t('index')}</p>
              <IndexFields text={JSON.stringify(data.chunk, null, 2)} />
            </TabsContent>
          </div>
        </Tabs>
      )}
    </>
  );
}

function focusChunkTitle(event: Event) {
  if (!(event.currentTarget instanceof HTMLElement)) return;
  const title = event.currentTarget.querySelector<HTMLElement>('h2');
  if (!title) return;
  event.preventDefault();
  title.focus();
}

export function CompiledChunkSheet({ datasetId, selection, onClose }: Props) {
  const handleOpenChange = (open: boolean) => {
    if (!open) onClose();
  };
  if (!selection || !datasetId) return null;
  return (
    <Sheet open onOpenChange={handleOpenChange}>
      <SheetContent
        data-testid="compiled-chunk-sheet"
        onOpenAutoFocus={focusChunkTitle}
        className="flex w-full max-w-[620px] flex-col overflow-y-auto rounded-none p-4 text-text-primary [overflow-wrap:anywhere] sm:p-6"
      >
        <Details
          key={datasetId + ':' + selection.id}
          datasetId={datasetId}
          selection={selection}
        />
      </SheetContent>
    </Sheet>
  );
}
