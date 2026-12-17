import { CompilationTemplateKind } from '@/constants/compilation';
import { fireEvent, render, screen } from '@testing-library/react';
import Representation from '.';

const mockKnowledgeGraphView = jest.fn();
const mockRepresentationRenderer = jest.fn();

jest.mock('@/hooks/route-hook', () => ({
  useGetKnowledgeSearchParams: () => ({ knowledgeId: 'dataset' }),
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

jest.mock('@/components/structure-graph/knowledge-graph-view', () => ({
  KnowledgeGraphView: (props: { toolbarAction?: React.ReactNode }) => {
    mockKnowledgeGraphView(props);
    return <div data-testid="shared-graph-view">{props.toolbarAction}</div>;
  },
}));

jest.mock('@/components/structure-graph/representation-renderer', () => ({
  RepresentationRenderer: (props: unknown) => {
    mockRepresentationRenderer(props);
    return <div data-testid="representation-renderer" />;
  },
}));

jest.mock('@/components/expandable-search-input', () => ({
  ExpandableSearchInput: () => <div data-testid="representation-search" />,
}));

jest.mock('@/hooks/use-document-request', () => ({
  useFetchDocumentClaims: () => ({ data: undefined, loading: false }),
}));

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

const GraphTemplate = {
  kind: CompilationTemplateKind.KnowledgeGraph,
  template_id: 'graph',
  template_name: 'Graph',
  entities: [],
  relations: [],
};

function createGraphSearch(isGraphKind: boolean) {
  const template = isGraphKind
    ? GraphTemplate
    : { ...GraphTemplate, kind: CompilationTemplateKind.MindMap };

  return {
    data: {
      templates: [template],
      total_entities: 20,
      returned_entities: 12,
    },
    loading: false,
    templates: [template],
    selectedTemplateId: template.template_id,
    selectedTemplate: template,
    isGraphKind,
    entityOptions: [],
    searchKeyword: '',
    graphSelectValue: 'Tokyo',
    highlightNodeId: 'Tokyo',
    handleSelectEntity: jest.fn(),
    handleNoMatchEnter: jest.fn(),
    handleSearchKeywordChange: jest.fn(),
    handleNodeClick: jest.fn(),
  };
}

describe('Representation graph layout', () => {
  it('uses the shared graph view with search, counts, fullscreen and node navigation', () => {
    render(<Representation graphSearch={createGraphSearch(true) as never} />);

    expect(screen.getByTestId('shared-graph-view')).toBeInTheDocument();
    expect(
      screen.queryByTestId('representation-renderer'),
    ).not.toBeInTheDocument();

    const props = mockKnowledgeGraphView.mock.calls.at(-1)![0];
    expect(props).toEqual(
      expect.objectContaining({
        searchValue: 'Tokyo',
        highlightNodeId: 'Tokyo',
        totalEntities: 20,
        returnedEntities: 12,
        onSelectEntity: expect.any(Function),
        onSearch: expect.any(Function),
        onNodeClick: expect.any(Function),
      }),
    );
  });

  it('keeps non-graph representations on the existing renderer', () => {
    render(<Representation graphSearch={createGraphSearch(false) as never} />);

    expect(screen.getByTestId('representation-search')).toBeInTheDocument();
    expect(screen.getByTestId('representation-renderer')).toBeInTheDocument();
    expect(screen.queryByTestId('shared-graph-view')).not.toBeInTheDocument();
  });

  it.each([true, false])(
    'opens the compiled record beside source navigation (graph %s)',
    (isGraph) => {
      const graphSearch = {
        ...createGraphSearch(isGraph),
        inspection: { id: 'compiled', title: '武松' },
      };
      render(<Representation graphSearch={graphSearch as never} />);
      expect(screen.queryByText('dataset/compiled')).not.toBeInTheDocument();
      fireEvent.click(
        screen.getByRole('button', {
          name: 'knowledgeCompilation.inspectChunk',
        }),
      );
      expect(screen.getByText('dataset/compiled')).toBeVisible();
    },
  );
});
