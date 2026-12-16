import { fireEvent, render, screen } from '@testing-library/react';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import en from '@/locales/en';
import zh from '@/locales/zh';
import { RetrievalSubgraph } from './retrieval-subgraph';
import { RetrievalTrace } from './retrieval-trace';

jest.mock('./retrieval-hop-graph', () => ({
  HopGraph: ({ nodes, edges }: { nodes: unknown[]; edges: unknown[] }) => (
    <div>
      Graph {nodes.length} / {edges.length}
    </div>
  ),
}));

const i18n = i18next.createInstance();
beforeAll(async () => {
  await i18n
    .use(initReactI18next)
    .init({ lng: 'en', fallbackLng: 'en', resources: { en, zh } });
});

const graph: import('@/interfaces/database/chat').RetrievalGraph = {
  strategy: 'bidirectional_bfs',
  max_hops: 2,
  node_limit_per_hop: 16,
  edge_limit_per_hop: 30,
  stop_reason: 'max_hops',
  truncated: true,
  nodes: [
    { id: 'a', name: '武松', hop: 0, match: 'name', type: 'person' },
    { id: 'b', name: '施恩', hop: 0, match: 'alias', type: 'person' },
    {
      id: 'c',
      name: '快活林',
      hop: 1,
      type: 'location',
      description: '快活林酒店',
    },
    { id: 'd', name: '孟州', hop: 2, type: 'location' },
  ],
  edges: [
    { from: 'a', to: 'b', type: 'ally', hop: 1, description: '帮助夺回快活林' },
    { from: 'b', to: 'a', type: 'ally', hop: 1, description: '入牢探望武松' },
    { from: 'b', to: 'c', type: 'located_in', hop: 1 },
    { from: 'c', to: 'd', type: 'part_of', hop: 2 },
  ],
  hops: [
    {
      hop: 1,
      frontier: ['a', 'b'],
      candidate_nodes: 5,
      candidate_edges: 7,
      added_nodes: 1,
      added_edges: 3,
    },
    {
      hop: 2,
      frontier: ['c'],
      candidate_nodes: 1,
      candidate_edges: 1,
      added_nodes: 1,
      added_edges: 1,
    },
  ],
  paths: [['a', 'b']],
};

function clickButton(name: string) {
  fireEvent.click(screen.getByRole('button', { name }));
}

it('shows both directed edges and allows inspection of each hop', async () => {
  render(<RetrievalSubgraph graph={graph} />);
  expect(screen.getByText('Name match')).toBeVisible();
  expect(screen.getByText('Alias match')).toBeVisible();
  expect(screen.getByText('帮助夺回快活林')).toBeVisible();
  expect(screen.getByText('入牢探望武松')).toBeVisible();
  expect(screen.getByText(/Some candidates exceeded/)).toBeVisible();
  expect(screen.getByText('Stopped at the hop limit.')).toBeVisible();
  clickButton('Seeds');
  expect(screen.queryByText('帮助夺回快活林')).toBeNull();
  clickButton('Hop 1');
  expect(await screen.findByText('Graph 3 / 3')).toBeVisible();
  expect(screen.getByText(/Candidates 5 nodes, 7 edges/)).toBeVisible();
  expect(screen.queryByText('孟州')).toBeNull();
  clickButton('快活林');
  expect(screen.getByText('快活林酒店')).toBeVisible();
  expect(screen.getByText('Selected node connections (1)')).toBeVisible();
  expect(screen.queryByText('入牢探望武松')).toBeNull();
  clickButton('Hop 2');
  expect(screen.getByText('Graph 4 / 4')).toBeVisible();
  expect(screen.getByText(/Expanded from .*快活林/)).toBeVisible();
  expect(screen.getByText('part_of')).toBeVisible();
  expect(screen.queryByText('快活林酒店')).toBeNull();
});

it('explains why an empty lookup did not expand', async () => {
  await i18n.changeLanguage('zh');
  render(
    <RetrievalSubgraph
      graph={{
        ...graph,
        paths: [],
        nodes: [],
        edges: [],
        hops: [],
        stop_reason: 'no_seed',
        truncated: false,
      }}
    />,
  );
  expect(screen.getByText('没有找到匹配的起点，未展开子图。')).toBeVisible();
  expect(screen.queryByRole('button')).toBeNull();
});

it('distinguishes linked source text from an independent text search', async () => {
  await i18n.changeLanguage('zh');
  render(
    <RetrievalTrace
      steps={[
        {
          tool: 'graph_explore',
          scope: 'graph',
          artifacts: ['graph', 'original'],
          status: 'ok',
          elapsed_ms: 1,
          graph,
        },
        {
          tool: 'grep_chunks',
          artifacts: ['original'],
          status: 'ok',
          elapsed_ms: 2,
        },
      ]}
    />,
  );
  fireEvent.click(screen.getByRole('button', { name: /检索跟踪/ }));
  expect(screen.getByText('图谱关联原文')).toBeVisible();
  expect(screen.getByText('原文')).toBeVisible();
});
