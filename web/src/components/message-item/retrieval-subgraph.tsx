import { Button } from '@/components/ui/button';
import type { RetrievalGraph } from '@/interfaces/database/chat';
import { cn } from '@/lib/utils';
import { ArrowLeft, ArrowLeftRight, ArrowRight, Network } from 'lucide-react';
import { useMemo, useState, type MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { HopGraph } from './retrieval-hop-graph';
import { TraceInspectButton } from './trace-inspect-button';

const TranslationOptions = { keyPrefix: 'chat.retrievalTrace.graphView' };
type GraphNode = RetrievalGraph['nodes'][number];
type GraphEdge = RetrievalGraph['edges'][number];
type Stage = number | 'paths';

export function RetrievalSubgraph({ graph }: { graph: RetrievalGraph }) {
  const { t } = useTranslation('translation', TranslationOptions);
  const { nodes, edges, hops, paths = [] } = graph;
  const [stage, setStage] = useState<Stage>(
    paths.length ? 'paths' : (hops[0]?.hop ?? 0),
  );
  const [selected, setSelected] = useState<string>();
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const seeds = nodes.filter((node) => node.hop === 0);
  const hop = hops.find((item) => item.hop === stage);
  const focused = selected && byId.get(selected);
  const visibleNodes = useMemo(
    () =>
      nodes.filter((node) => typeof stage === 'number' && node.hop <= stage),
    [nodes, stage],
  );
  const visibleEdges = useMemo(
    () => edges.filter((e) => typeof stage === 'number' && e.hop <= stage),
    [edges, stage],
  );
  const connects = (e: GraphEdge, from: string, to: string) =>
    (e.from === from && e.to === to) || (e.to === from && e.from === to);
  const shownEdges =
    stage === 'paths'
      ? edges.filter((e) =>
          paths.some((path) =>
            path.some((id, i) => i > 0 && connects(e, path[i - 1], id)),
          ),
        )
      : visibleEdges.filter((e) =>
          focused
            ? e.from === focused.id || e.to === focused.id
            : e.hop === stage,
        );

  function handleStage(e: MouseEvent<HTMLButtonElement>) {
    const value = e.currentTarget.value;
    setStage(value === 'paths' ? value : Number(value));
    setSelected(undefined);
  }
  function selectNode(id: string) {
    setSelected((prev) => (prev === id ? undefined : id));
  }
  function handleNode(e: MouseEvent<HTMLButtonElement>) {
    selectNode(e.currentTarget.value);
  }
  function nodeButton(node: GraphNode) {
    return (
      <Button
        key={node.id}
        type="button"
        size="auto"
        variant="secondary"
        value={node.id}
        aria-pressed={selected === node.id}
        onClick={handleNode}
        className={cn(
          'min-w-0 max-w-full shrink whitespace-normal rounded-full border px-2.5 py-1 text-xs aria-pressed:border-accent-primary aria-pressed:bg-accent-primary/10 focus-visible:ring-2 focus-visible:ring-ring',
          node.hop === 0 && 'border-accent-primary/40 bg-accent-primary/5',
        )}
      >
        <bdi className="min-w-0">{node.name}</bdi>
      </Button>
    );
  }
  function stageButton(value: Stage, label: string) {
    return (
      <Button
        type="button"
        key={value}
        value={value}
        onClick={handleStage}
        aria-pressed={value === stage}
        size="sm"
        variant={value === stage ? 'default' : 'ghost'}
        className="max-w-full whitespace-normal text-xs"
      >
        {label}
      </Button>
    );
  }

  return (
    <section className="space-y-2 rounded-lg border border-border-button p-3 text-xs leading-5">
      <div className="flex flex-wrap items-center gap-x-2 font-medium">
        <Network className="size-4 text-accent-primary" />
        {t('title')}
        <span className="ms-auto text-text-secondary">
          {t('depth', { used: hops.length, max: graph.max_hops })}
        </span>
      </div>
      <div className="text-text-secondary">
        {t(graph.strategy, { defaultValue: graph.strategy })}{' '}
        {t('limits', {
          nodes: graph.node_limit_per_hop,
          edges: graph.edge_limit_per_hop,
        })}
      </div>
      {seeds.length > 0 && (
        <div className="flex flex-wrap gap-x-3">
          <span className="text-text-secondary">{t('seeds')}</span>
          {seeds.map((node) => (
            <div key={node.id} className="min-w-0">
              <bdi className="font-medium">{node.name}</bdi>
              {node.match && (
                <span className="ms-1 text-text-secondary">
                  {t(`match.${node.match}`)}
                </span>
              )}
            </div>
          ))}
        </div>
      )}
      {nodes.length > 0 && (
        <>
          {seeds.length > 1 && !paths.length && (
            <div className="text-text-secondary">{t('noPath')}</div>
          )}
          <div
            className="flex flex-wrap gap-1 border-t border-border-button pt-2"
            role="group"
            aria-label={t('title')}
          >
            {paths.length > 0 && stageButton('paths', t('paths'))}
            {stageButton(0, t('seeds'))}
            {hops.map((step) =>
              stageButton(step.hop, t('hop', { hop: step.hop })),
            )}
          </div>
          {stage === 'paths' && (
            <div className="max-h-44 space-y-1 overflow-auto">
              {paths.map((ids, i) => (
                <div
                  key={i}
                  className="flex flex-wrap items-center justify-center gap-2 rounded-lg bg-bg-card px-2 py-3"
                >
                  {ids.map((id, j) => {
                    const node = byId.get(id);
                    if (!node) return null;
                    const pair = shownEdges.filter((e) =>
                      connects(e, ids[j - 1], id),
                    );
                    const forward = pair.some((e) => e.to === id);
                    const reverse = pair.some((e) => e.from === id);
                    const Arrow =
                      forward && reverse
                        ? ArrowLeftRight
                        : forward
                          ? ArrowRight
                          : ArrowLeft;
                    return (
                      <div
                        className="flex min-w-0 max-w-full items-center gap-2"
                        key={j}
                      >
                        {j > 0 && (
                          <span className="flex min-w-0 flex-col items-center text-text-secondary">
                            <bdi>
                              {[...new Set(pair.map((e) => e.type))].join(
                                ' / ',
                              )}
                            </bdi>
                            <Arrow aria-hidden className="size-4" />
                          </span>
                        )}
                        {nodeButton(node)}
                      </div>
                    );
                  })}
                </div>
              ))}
            </div>
          )}
          {hop && (
            <>
              <div className="tabular-nums">
                {t('newCounts', {
                  candidateNodes: hop.candidate_nodes,
                  candidateEdges: hop.candidate_edges,
                  nodes: hop.added_nodes,
                  edges: hop.added_edges,
                })}
                <div className="max-h-20 overflow-auto text-text-secondary">
                  {t('frontier')} ·{' '}
                  {hop.frontier
                    .map((id) => byId.get(id)?.name)
                    .filter(Boolean)
                    .join(t('separator'))}
                </div>
              </div>
              <HopGraph
                nodes={visibleNodes}
                edges={visibleEdges}
                selected={selected}
                onSelect={selectNode}
              />
              <div className="text-text-secondary">{t('interact')}</div>
            </>
          )}
          {stage !== 'paths' && (
            <>
              {hop && (
                <div className="font-medium">
                  {t('addedNodes', { count: hop.added_nodes })}
                </div>
              )}
              <div className="flex max-h-28 flex-wrap gap-1 overflow-auto p-1">
                {visibleNodes.filter((n) => n.hop === stage).map(nodeButton)}
              </div>
            </>
          )}
          {focused && (
            <div className="rounded-md bg-bg-card p-2" aria-live="polite">
              <bdi className="font-medium">{focused.name}</bdi> ·{' '}
              <bdi>{focused.type}</bdi>
              <span className="ms-2 text-text-secondary">
                {focused.hop ? t('hop', { hop: focused.hop }) : t('seeds')}
              </span>
              <div className="empty:hidden">
                <TraceInspectButton
                  target={{ kind: 'graph', name: focused.name }}
                />
              </div>
              {focused.description && (
                <div className="mt-1">
                  <bdi>{focused.description}</bdi>
                </div>
              )}
            </div>
          )}
          {shownEdges.length > 0 && (
            <>
              <div className="font-medium">
                {t(
                  stage === 'paths'
                    ? 'pathEdges'
                    : focused
                      ? 'adjacent'
                      : 'addedEdges',
                  { count: shownEdges.length },
                )}
              </div>
              <div className="max-h-48 divide-y divide-border-button overflow-auto">
                {shownEdges.map((edge, i) => (
                  <div key={i} className="py-1.5">
                    <div className="flex flex-wrap items-center gap-x-2">
                      <bdi>{byId.get(edge.from)?.name}</bdi>
                      <bdi className="text-text-secondary">{edge.type}</bdi>
                      <ArrowRight className="size-3 text-text-secondary" />
                      <bdi>{byId.get(edge.to)?.name}</bdi>
                    </div>
                    {edge.description && (
                      <bdi className="text-text-secondary">
                        {edge.description}
                      </bdi>
                    )}
                  </div>
                ))}
              </div>
            </>
          )}
        </>
      )}
      <div className="border-t border-border-button pt-2 text-text-secondary">
        {t(`stop.${graph.stop_reason}`)}
        {graph.truncated && <div>{t('truncated')}</div>}
      </div>
    </section>
  );
}
