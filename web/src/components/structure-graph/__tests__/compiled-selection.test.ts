import { CompilationTemplateKind } from '@/constants/compilation';
import { compiledSelection } from '../compiled-selection';

const heading = { name: '回目', compiled_chunk_id: 'chapter' };
const template = {
  template_id: 'tid',
  template_name: 'PageIndex',
  kind: CompilationTemplateKind.PageIndex,
  entities: [
    heading,
    { name: '结拜', type: 'claim', compiled_chunk_id: 'claim' },
    { name: '打虎', type: 'claim', compiled_chunk_id: 'other' },
  ],
  relations: [
    { from: '回目', to: '结拜', type: 'include', compiled_chunk_id: 'include' },
    {
      from: '其他回目',
      to: '打虎',
      type: 'include',
      compiled_chunk_id: 'extra',
    },
  ],
};

it('links only the heading’s actual facts and their relationship chunks', () => {
  expect(compiledSelection(template, heading)).toEqual({
    title: '回目',
    id: 'chapter',
    related: [
      { title: '结拜', type: 'claim', id: 'claim' },
      { title: '回目 → 结拜', type: 'include', id: 'include' },
    ],
  });
});

it('does not pass a projection ID, name or original chunk ID as a compiled address', () => {
  expect(
    compiledSelection(template, {
      id: 'node',
      name: '回目',
      source_chunk_ids: ['source'],
    }),
  ).toBeNull();
});

it('retains the direction of stored graph edges, skipping projections with no stored id', () => {
  const node = { id: 'w', name: '武松', compiled_chunk_id: 'entity' };
  const result = compiledSelection(
    {
      ...template,
      kind: CompilationTemplateKind.KnowledgeGraph,
      entities: [node, { id: 's', name: '施恩' }],
      relations: [
        { from: 's', to: 'w', type: 'brother', compiled_chunk_id: 'in' },
        {
          from: 'w',
          to: '结拜',
          type: 'participates_in',
          compiled_chunk_id: 'out',
        },
        { from: 'w', to: 's' },
      ],
    },
    node,
  );
  expect(result?.related).toEqual([
    { title: '施恩 → 武松', id: 'in', type: 'brother' },
    { title: '武松 → 结拜', id: 'out', type: 'participates_in' },
  ]);
});
