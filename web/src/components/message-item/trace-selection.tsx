import {
  CompiledChunkSheet,
  type CompiledSelection,
} from '@/components/compiled-chunk-sheet';
import { compiledSelection } from '@/components/structure-graph/compiled-selection';
import message from '@/components/ui/message';
import { Spin } from '@/components/ui/spin';
import { CompilationTemplateKind } from '@/constants/compilation';
import type { IArtifactPage } from '@/interfaces/database/dataset';
import type { IDocumentInfo } from '@/interfaces/database/document';
import type { IStructureGraphResponse } from '@/interfaces/database/document-structure';
import { getDocumentStructureGraph } from '@/services/document-structure-service';
import {
  getArtifactPage,
  getArtifactsStructure,
  listDocument,
} from '@/services/knowledge-service';
import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import type { TraceTarget } from './trace-inspect-context';

const SelectionKeys = {
  current: (datasetId: string, target: TraceTarget) =>
    ['trace-compiled-selection', datasetId, target] as const,
};

// Trace text folds whitespace (including full-width spaces) and appends
// "..." on truncation. Never infer object identity from a prefix.
function traceName(value?: string) {
  return value?.trim().replace(/\s+/gu, ' ');
}

function complete(value: string) {
  return value && !value.endsWith('...') && !value.includes('[REDACTED]');
}

async function lookupSelection(
  datasetId: string,
  target: TraceTarget,
): Promise<CompiledSelection | null> {
  const { kind, name, slug, document } = target;
  if (!complete(name)) return null;
  if (kind === 'wiki') {
    if (!slug || !complete(slug)) return null;
    const parts = slug.split('/');
    if (parts.length < 2 || parts.some((s) => !s || s === '.' || s === '..'))
      return null;
    const [pageType, ...path] = parts.map(encodeURIComponent);
    const { data } = await getArtifactPage(datasetId, pageType, path.join('/'));
    const page: IArtifactPage | undefined = data?.data;
    if (
      !page?.compiled_chunk_id ||
      page.page_type + '/' + page.slug !== slug ||
      traceName(page.title) !== name
    )
      return null;
    return { id: page.compiled_chunk_id, title: page.title };
  }
  const product =
    kind === 'graph'
      ? CompilationTemplateKind.KnowledgeGraph
      : kind === 'mindmap'
        ? CompilationTemplateKind.MindMap
        : kind;
  let graph: IStructureGraphResponse | undefined;
  if (document !== undefined) {
    if (!complete(document)) return null;
    const { data } = await listDocument({
      id: datasetId,
      keywords: document,
      page: 1,
      page_size: 100,
    });
    const result: { docs: IDocumentInfo[]; total: number } | undefined =
      data?.data;
    if (!result?.docs || result.total !== result.docs.length) return null;
    const docs = result.docs.filter((d) => traceName(d.name) === document);
    if (docs.length !== 1 || !docs[0].id) return null;
    graph = (await getDocumentStructureGraph(datasetId, docs[0].id)).data?.data;
  } else if (kind === 'graph') {
    graph = (await getArtifactsStructure(datasetId, product, name)).data?.data;
  }

  const matches = graph?.templates
    .filter((template) => template.kind === product)
    .flatMap((template) =>
      template.entities
        .filter((e) => traceName(e.name) === name)
        .map((entity) => ({ template, entity })),
    );
  if (matches?.length !== 1) return null;
  return compiledSelection(matches[0].template, matches[0].entity);
}

export default function TraceSelection({
  datasetId,
  target,
  onClose,
}: {
  datasetId: string;
  target: TraceTarget;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { data, isPending } = useQuery({
    queryKey: SelectionKeys.current(datasetId, target),
    queryFn: () => lookupSelection(datasetId, target),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  useEffect(() => {
    if (!isPending && !data) {
      message.warning(t('knowledgeCompilation.chunkNotFound'));
      onClose();
    }
  }, [isPending, data, t, onClose]);
  if (isPending)
    return <Spin className="pointer-events-none fixed inset-x-0 top-8 z-50" />;
  return data ? (
    <CompiledChunkSheet
      datasetId={datasetId}
      selection={data}
      onClose={onClose}
    />
  ) : null;
}
