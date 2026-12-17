import { act, render, screen } from '@testing-library/react';
import { ViewMode } from './constants';
import { DatasetStructureView } from './dataset-structure-view';

const mockGraph = jest.fn();
const mockMindMap = jest.fn();
const mockSearch = jest.fn();

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
jest.mock('@/components/originui/select-with-search', () => ({
  SelectWithSearch: (props: unknown) => {
    mockSearch(props);
    return null;
  },
}));

jest.mock('@/components/structure-graph/knowledge-graph-view', () => ({
  KnowledgeGraphView: (props: unknown) => {
    mockGraph(props);
    return null;
  },
}));
jest.mock('@/components/structure-graph/representation-renderer', () => ({
  RepresentationRenderer: (props: unknown) => {
    mockMindMap(props);
    return null;
  },
}));
jest.mock('@/components/compiled-chunk-sheet', () => ({
  CompiledChunkSheet: ({
    datasetId,
    selection,
  }: {
    datasetId: string;
    selection: { id: string } | null;
  }) =>
    selection ? (
      <div>
        {datasetId}/{selection.id}
      </div>
    ) : null,
}));
jest.mock('@tanstack/react-query', () => ({ useQueryClient: () => ({}) }));
jest.mock('@/hooks/use-knowledge-request', () => ({
  useKnowledgeBaseId: () => 'dataset',
  useFetchDatasetStructureGraph: (kind: string) => ({
    data: {
      templates: [
        {
          kind,
          entities: [
            {
              name: '结拜',
              compiled_chunk_id: 'event',
              source_chunk_ids: ['original'],
            },
            { name: '武松', compiled_chunk_id: 'person' },
          ],
          relations: [],
        },
      ],
    },
  }),
}));
jest.mock('@/hooks/use-dataset-generate', () => ({
  useTraceRunData: () => ({}),
  useGenerateStatus: () => ({}),
}));
jest.mock('./compilation-view-layout', () => ({
  CompilationViewLayout: ({ children }: { children: React.ReactNode }) =>
    children,
}));
jest.mock('./loading-card', () => ({}));
jest.mock('./empty-state', () => ({}));

it.each([ViewMode.Graph, ViewMode.MindMap] as const)(
  'opens %s nodes by stored ID, including nodes without text anchors',
  (kind) => {
    render(
      <DatasetStructureView
        kind={kind}
        viewMode={kind}
        artifactsOpen
        onArtifactsOpenChange={jest.fn()}
        onViewModeChange={jest.fn()}
      />,
    );
    const rendered = kind === ViewMode.Graph ? mockGraph : mockMindMap;
    if (kind === ViewMode.MindMap) {
      const { onChange } = mockSearch.mock.calls.at(-1)![0];
      act(() => onChange('武松'));
      expect(screen.getByText('dataset/person')).toBeVisible();
    }
    const { onNodeClick } = rendered.mock.calls.at(-1)![0];
    act(() => onNodeClick({ id: '结拜' }));
    expect(screen.getByText('dataset/event')).toBeVisible();
    act(() => onNodeClick({ id: '武松' }));
    expect(screen.getByText('dataset/person')).toBeVisible();
    expect(screen.queryByText('dataset/event')).not.toBeInTheDocument();
  },
);
