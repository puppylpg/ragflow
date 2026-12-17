import {
  CompiledChunkSheet,
  type CompiledSelection,
} from '@/components/compiled-chunk-sheet';
import {
  SelectWithSearch,
  type SelectWithSearchFlagOptionType,
} from '@/components/originui/select-with-search';
import { CompiledChunkButton } from '@/components/structure-graph/compiled-chunk-button';
import { compiledSelection } from '@/components/structure-graph/compiled-selection';
import { KnowledgeGraphView } from '@/components/structure-graph/knowledge-graph-view';
import {
  findEntityDisplayNameByKeyword,
  getEntityDisplayName,
} from '@/components/structure-graph/adapters';
import {
  type ClickableNode,
  RepresentationRenderer,
} from '@/components/structure-graph/representation-renderer';
import {
  useGenerateStatus,
  useTraceRunData,
} from '@/hooks/use-dataset-generate';
import {
  DatasetStructureKeys,
  useFetchDatasetStructureGraph,
  useKnowledgeBaseId,
} from '@/hooks/use-knowledge-request';
import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import {
  CompilationViewLayout,
  CompilationViewProps,
} from './compilation-view-layout';
import { StructureKind, ViewMode, ViewModeGenerateTypeMap } from './constants';
import { useRunEndEffect } from './hooks/use-run-end-effect';
import CompilationEmptyState from './empty-state';
import { CompilationLoadingCard } from './loading-card';

type DatasetStructureViewProps = CompilationViewProps & {
  kind: StructureKind;
};

export function DatasetStructureView({
  kind,
  ...viewProps
}: DatasetStructureViewProps) {
  const queryClient = useQueryClient();
  const { t } = useTranslation();
  const knowledgeBaseId = useKnowledgeBaseId();
  const [graphKeywords, setGraphKeywords] = useState('');
  const [selectedNodeId, setSelectedNodeId] = useState('');
  const [selection, setSelection] = useState<CompiledSelection | null>(null);
  const { data, loading } = useFetchDatasetStructureGraph(kind, graphKeywords);
  const template = data?.templates?.[0];
  const handleNodeClick = useCallback(
    (node: ClickableNode) => {
      if (!template) return;
      const entity = template.entities.find(
        (item) => (item.id ?? item.name) === node.id,
      );
      setSelection(compiledSelection(template, entity));
      if (entity) {
        setSelectedNodeId(getEntityDisplayName(entity));
      }
    },
    [template],
  );
  const inspectMindMapNode = useCallback(
    (name: string) => {
      const node = template?.entities.find(
        (item) => getEntityDisplayName(item) === name,
      );
      if (!node) {
        setSelectedNodeId('');
        return;
      }
      handleNodeClick({ id: node.id ?? node.name ?? name });
    },
    [template, handleNodeClick],
  );
  const handleClose = useCallback(() => setSelection(null), []);

  const generateType = ViewModeGenerateTypeMap[kind];
  const { data: structureRunData } = useTraceRunData(generateType);
  const { status: structureStatus } = useGenerateStatus(structureRunData);

  const handleRunEnd = useCallback(() => {
    queryClient.invalidateQueries({
      queryKey: DatasetStructureKeys.kind(knowledgeBaseId, kind),
    });
  }, [queryClient, knowledgeBaseId, kind]);

  useRunEndEffect(structureStatus, handleRunEnd);

  const entityOptions = useMemo<SelectWithSearchFlagOptionType[]>(
    () =>
      (template?.entities ?? []).map((entity) => {
        const name = getEntityDisplayName(entity);
        return {
          label: name,
          value: name,
          keywords: [name, ...(entity.aliases ?? [])],
        };
      }),
    [template?.entities],
  );

  // Only refill the select when the selected entity is still in the current
  // graph data, to avoid showing raw text with no matching option
  const selectedEntity = useMemo(
    () =>
      selectedNodeId
        ? template?.entities.find(
            (entity) => getEntityDisplayName(entity) === selectedNodeId,
          )
        : undefined,
    [template, selectedNodeId],
  );
  const selectedEntityName = selectedEntity ? selectedNodeId : '';
  const inspection = useMemo(
    () => (template ? compiledSelection(template, selectedEntity) : null),
    [template, selectedEntity],
  );

  const handleSelectEntity = useCallback((name: string) => {
    // Picking an option behaves like an Enter search: refetch the server-side
    // keyword subgraph for that entity and keep the node highlighted.
    setSelectedNodeId(name);
    setGraphKeywords(name);
  }, []);

  const handleNoMatchEnter = useCallback(
    (keywords: string) => {
      // Enter on a keyword that exactly names an entity must behave like
      // picking it from the dropdown. Only unmatched text falls back to the
      // raw keyword subgraph with no highlighted node.
      const entityName = findEntityDisplayNameByKeyword(
        template?.entities ?? [],
        keywords,
      );
      if (entityName) {
        handleSelectEntity(entityName);
        return;
      }
      setGraphKeywords(keywords);
      setSelectedNodeId('');
    },
    [template?.entities, handleSelectEntity],
  );

  if (loading && !data) {
    return (
      <CompilationViewLayout {...viewProps}>
        <CompilationLoadingCard />
      </CompilationViewLayout>
    );
  }

  if (!template && !graphKeywords) {
    return (
      <CompilationViewLayout {...viewProps}>
        <CompilationEmptyState type={kind} data={structureRunData} />
      </CompilationViewLayout>
    );
  }

  return (
    <CompilationViewLayout {...viewProps}>
      <div className="flex-1 min-h-0 flex flex-col">
        {kind === ViewMode.Graph ? (
          <KnowledgeGraphView
            template={template}
            entityOptions={entityOptions}
            searchValue={selectedEntityName || graphKeywords}
            highlightNodeId={selectedEntityName || null}
            totalEntities={data?.total_entities}
            returnedEntities={data?.returned_entities}
            onSelectEntity={handleSelectEntity}
            onSearch={handleNoMatchEnter}
            onNodeClick={handleNodeClick}
            toolbarAction={
              inspection && (
                <CompiledChunkButton
                  datasetId={knowledgeBaseId}
                  selection={inspection}
                />
              )
            }
          />
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-3 px-4 pt-4">
              {kind === ViewMode.MindMap && (
                <>
                  <div className="min-w-0 max-w-sm flex-1">
                    <SelectWithSearch
                      value={selectedEntityName}
                      options={entityOptions}
                      placeholder={t('knowledgeCompilation.inspectMindMap')}
                      allowClear
                      alwaysShowSearch
                      onChange={inspectMindMapNode}
                      triggerClassName="w-full"
                    />
                  </div>
                  {inspection && (
                    <CompiledChunkButton
                      datasetId={knowledgeBaseId}
                      selection={inspection}
                    />
                  )}
                </>
              )}
            </div>
            <RepresentationRenderer
              template={template}
              onNodeClick={handleNodeClick}
              highlightNodeId={selectedEntityName || null}
              totalEntities={data?.total_entities}
              returnedEntities={data?.returned_entities}
            />
          </>
        )}
        <CompiledChunkSheet
          datasetId={knowledgeBaseId}
          selection={selection}
          onClose={handleClose}
        />
      </div>
    </CompilationViewLayout>
  );
}
