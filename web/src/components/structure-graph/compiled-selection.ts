import type { CompiledSelection } from '@/components/compiled-chunk-sheet';
import { CompilationTemplateKind } from '@/constants/compilation';
import type {
  IStructureGraphEntity,
  IStructureGraphTemplate,
} from '@/interfaces/database/document-structure';
import { getEntityDisplayName, isPageIndexClaim } from './adapters';

// The renderer identifies nodes by their projection ID (often a name).
// Only the compiler's stored chunk ID can address a detail record.
export function compiledSelection(
  template: IStructureGraphTemplate,
  entity: IStructureGraphEntity | undefined,
): CompiledSelection | null {
  if (!entity?.compiled_chunk_id) return null;
  const key = entity.id ?? entity.name;
  const byId = new Map(template.entities.map((e) => [e.id ?? e.name, e]));
  const edges = template.relations ?? [];
  const related: NonNullable<CompiledSelection['related']> = [];
  const seen = new Set([entity.compiled_chunk_id]);
  const label = (id: string) => {
    const node = byId.get(id);
    return node ? getEntityDisplayName(node) : id;
  };

  // PageIndex hides facts from the outline. Expose them before the edges
  // connecting them, without pulling in other chapters sharing a text chunk.
  if (template.kind === CompilationTemplateKind.PageIndex) {
    for (const edge of edges) {
      if (edge.from !== key || edge.type !== 'include') continue;
      const child = byId.get(edge.to);
      if (
        child?.compiled_chunk_id &&
        isPageIndexClaim(child) &&
        !seen.has(child.compiled_chunk_id)
      ) {
        seen.add(child.compiled_chunk_id);
        related.push({
          id: child.compiled_chunk_id,
          title: getEntityDisplayName(child),
          type: child.type,
        });
      }
    }
  }
  for (const edge of edges) {
    if (edge.from !== key && edge.to !== key) continue;
    const id = edge.compiled_chunk_id;
    if (!id || seen.has(id)) continue;
    seen.add(id);
    related.push({
      id,
      title: `${label(edge.from)} → ${label(edge.to)}`,
      type: edge.type,
    });
  }
  return {
    id: entity.compiled_chunk_id,
    title: getEntityDisplayName(entity),
    related,
  };
}
