import message from '@/components/ui/message';
import zh from '@/locales/zh';
import { getDocumentStructureGraph } from '@/services/document-structure-service';
import {
  getArtifactPage,
  getArtifactsStructure,
  listDocument,
} from '@/services/knowledge-service';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import { RetrievedDocuments, RetrievedWiki } from './retrieval-documents';
import { RetrievalSubgraph } from './retrieval-subgraph';
import { TraceInspectContext } from './trace-inspect-context';
import TraceSelection from './trace-selection';

jest.mock('@/services/document-structure-service', () => ({
  getDocumentStructureGraph: jest.fn(),
}));
jest.mock('@/services/knowledge-service', () => ({
  getArtifactPage: jest.fn(),
  getArtifactsStructure: jest.fn(),
  listDocument: jest.fn(),
}));
jest.mock('@/components/ui/message', () => ({ warning: jest.fn() }));
jest.mock('./retrieval-hop-graph', () => ({ HopGraph: () => null }));
jest.mock('@/components/compiled-chunk-sheet', () => ({
  CompiledChunkSheet: ({ selection }: { selection: { id: string } }) => (
    <div role="dialog">{selection.id}</div>
  ),
}));

beforeAll(async () => {
  await i18next
    .createInstance()
    .use(initReactI18next)
    .init({ lng: 'zh', resources: { zh } });
});
beforeEach(() => {
  jest.clearAllMocks();
});

const chapter = '第二十九回.txt';
const name = '无三不过望';
const data = (body: unknown) => ({ data: { code: 0, data: body } });
const record = (kind: string, id: string, title = name) => ({
  kind,
  entities: [{ name: title, compiled_chunk_id: id }],
  relations: [],
});
function show(withLookup = false) {
  const select = jest.fn();
  render(
    <TraceInspectContext.Provider value={withLookup ? select : null}>
      <RetrievedDocuments
        scope="page_index"
        documents={[
          {
            document: chapter,
            mode: 'focused',
            nodes: 2,
            relations: 1,
            items: [
              { name, depth: 1, sources: 1 },
              { name: '截断...', depth: 0, sources: 1 },
            ],
          },
        ]}
      />
      <RetrievedWiki
        pages={[
          {
            title: '老管营',
            slug: 'entity/person/老管营',
            sources: 4,
            excerpt: '施恩的父亲',
          },
        ]}
      />
      <RetrievalSubgraph
        graph={{
          nodes: [{ id: 'n0', name: '施恩', hop: 0, type: 'person' }],
          edges: [],
          hops: [],
          strategy: 'bidirectional_bfs',
          max_hops: 2,
          node_limit_per_hop: 10,
          edge_limit_per_hop: 10,
          stop_reason: 'exhausted',
          truncated: false,
        }}
      />
    </TraceInspectContext.Provider>,
  );
  return select;
}
function renderSelection() {
  const client = new QueryClient();
  const close = jest.fn();
  function view(target: import('./trace-inspect-context').TraceTarget) {
    return (
      <QueryClientProvider client={client}>
        <TraceSelection datasetId="kb" target={target} onClose={close} />
      </QueryClientProvider>
    );
  }
  return view;
}
function click(label: string) {
  fireEvent.click(screen.getByRole('button', { name: label }));
}
const inspect = (title: string) =>
  click(
    zh.translation.knowledgeCompilation.inspectCurrentChunk + ' · ' + title,
  );

it('keeps the trace read-only without a single accessible dataset', () => {
  show();
  expect(screen.getByText(name)).toBeVisible();
  expect(
    screen.queryByTitle(
      zh.translation.knowledgeCompilation.inspectCurrentChunk,
    ),
  ).toBeNull();
});

it('resolves a unique document and the correct compiler only after a click', async () => {
  (listDocument as jest.Mock).mockResolvedValue(
    data({ docs: [{ name: chapter, id: 'doc' }], total: 1 }),
  );
  (getDocumentStructureGraph as jest.Mock).mockResolvedValue(
    data({
      templates: [record('mind_map', 'wrong'), record('page_index', 'fact')],
    }),
  );
  const select = show(true);
  const selection = renderSelection();
  expect(listDocument).not.toHaveBeenCalled();
  inspect(name);
  render(selection(select.mock.calls[0][0]));
  expect(await screen.findByRole('dialog')).toHaveTextContent('fact');
  expect(listDocument).toHaveBeenCalledWith(
    expect.objectContaining({ keywords: chapter, id: 'kb' }),
  );
  expect(getDocumentStructureGraph).toHaveBeenCalledWith('kb', 'doc');
});

it('ignores a stale graph lookup after a wiki page is selected', async () => {
  let finish!: (value: unknown) => void;
  (getArtifactsStructure as jest.Mock).mockReturnValue(
    new Promise((r) => {
      finish = r;
    }),
  );
  (getArtifactPage as jest.Mock).mockResolvedValue(
    data({
      title: '老管营',
      slug: 'person/老管营',
      page_type: 'entity',
      compiled_chunk_id: 'wiki-id',
    }),
  );
  const select = show(true);
  const selection = renderSelection();
  click('施恩');
  inspect('施恩');
  const { rerender } = render(selection(select.mock.calls[0][0]));
  await waitFor(() =>
    expect(getArtifactsStructure).toHaveBeenCalledWith(
      'kb',
      'knowledge_graph',
      '施恩',
    ),
  );
  inspect('老管营');
  rerender(selection(select.mock.calls[1][0]));
  expect(await screen.findByRole('dialog')).toHaveTextContent('wiki-id');
  expect(getArtifactPage).toHaveBeenCalledWith(
    'kb',
    'entity',
    'person/' + encodeURIComponent('老管营'),
  );
  await act(async () =>
    finish(
      data({ templates: [record('knowledge_graph', 'graph-id', '施恩')] }),
    ),
  );
  expect(screen.getByRole('dialog')).toHaveTextContent('wiki-id');
});

it('does not guess truncated names or duplicate document matches', async () => {
  (listDocument as jest.Mock).mockResolvedValue(
    data({
      docs: [
        { name: chapter, id: 'd1' },
        { name: chapter, id: 'd2' },
      ],
      total: 2,
    }),
  );
  const select = show(true);
  const selection = renderSelection();
  inspect('截断...');
  const { rerender } = render(selection(select.mock.calls[0][0]));
  await waitFor(() => expect(message.warning).toHaveBeenCalledTimes(1));
  expect(listDocument).not.toHaveBeenCalled();
  inspect(name);
  rerender(selection(select.mock.calls[1][0]));
  await waitFor(() => expect(message.warning).toHaveBeenCalledTimes(2));
  expect(getDocumentStructureGraph).not.toHaveBeenCalled();
  expect(screen.queryByRole('dialog')).toBeNull();
});
