import type { RetrievalGraph } from '@/interfaces/database/chat';
import type { IArtifactGraphEntity } from '@/interfaces/database/dataset';
import escape from 'lodash/escape';
import { lazy, Suspense, useMemo } from 'react';
import { useTranslation } from 'react-i18next';

const ForceGraph = lazy(async () => {
  const { ArtifactForceGraph } =
    await import('@/components/artifact-force-graph');
  return { default: ArtifactForceGraph<IArtifactGraphEntity> };
});
const TranslationOptions = { keyPrefix: 'chat.retrievalTrace.graphView' };
type GraphNode = RetrievalGraph['nodes'][number];
type GraphEdge = RetrievalGraph['edges'][number];

const nodeLabel = (node: IArtifactGraphEntity) => node.description || node.name;
const nodeRadius = (node: IArtifactGraphEntity) => (node.weight > 1 ? 18 : 7);

export function HopGraph({
  nodes,
  edges,
  selected,
  onSelect,
}: {
  nodes: GraphNode[];
  edges: GraphEdge[];
  selected?: string;
  onSelect: (id: string) => void;
}) {
  const { t } = useTranslation('translation', TranslationOptions);
  const data = useMemo(
    () => ({
      entities: nodes.map((node) => ({
        slug: node.id,
        name: node.name,
        description: [node.name, node.description].filter(Boolean).join(' · '),
        aliases: [],
        type: node.hop === 0 ? t('seeds') : t('hop', { hop: node.hop }),
        weight: node.hop === 0 ? 2 : 1,
      })),
      relations: edges.map((edge) => ({
        from: edge.from,
        to: edge.to,
        type: escape(edge.type),
      })),
    }),
    [nodes, edges, t],
  );
  const seed = t('seeds');
  const current = t('hop', { hop: Math.max(...nodes.map((n) => n.hop)) });
  const nodeColor = useMemo(() => {
    const css = getComputedStyle(document.documentElement);
    return (node: IArtifactGraphEntity) => {
      const token =
        node.type === seed
          ? '--accent-primary'
          : node.type === current
            ? '--text-primary'
            : '--text-secondary';
      return `rgb(${css.getPropertyValue(token).trim().replace(/\s+/g, ',')})`;
    };
  }, [seed, current]);

  function handleNodeClick(node: IArtifactGraphEntity) {
    onSelect(node.slug);
  }

  return (
    <div className="h-96 overflow-hidden rounded-md bg-bg-canvas pb-14">
      <Suspense fallback={<span className="p-2">{t('loading')}</span>}>
        <ForceGraph
          directed
          minLabelPixels={11}
          legendClassName="-bottom-12"
          data={data}
          getNodeLabel={nodeLabel}
          getNodeColor={nodeColor}
          getNodeRadius={nodeRadius}
          onNodeClick={handleNodeClick}
          highlightNodeId={selected}
        />
      </Suspense>
    </div>
  );
}
