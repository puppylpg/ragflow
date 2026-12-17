import { TooltipProvider } from '@/components/ui/tooltip';
import zh from '@/locales/zh';
import { getCompiledChunk } from '@/services/knowledge-service';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import { CompiledChunkSheet } from './index';

jest.mock('@/services/knowledge-service', () => ({
  getCompiledChunk: jest.fn(),
}));
jest.mock('react-markdown', () => ({
  __esModule: true,
  default: ({ children }: { children: string }) => <div>{children}</div>,
}));
beforeAll(async () => {
  await i18next
    .createInstance()
    .use(initReactI18next)
    .init({ lng: 'zh', resources: { zh } });
});
const lookup = jest.mocked(getCompiledChunk);
const detail = {
  chunk: {
    id: 'chapter1',
    compile_kwd: 'page_index',
    type_kwd: 'entity',
    scope_kwd: 'doc',
    content_with_weight: JSON.stringify({
      name: '第二十九回',
      description: '酒约',
    }),
  },
  sources: [
    {
      id: 'source1',
      doc_id: 'doc1',
      docnm_kwd: '029.txt',
      content_with_weight: '整段原文',
    },
  ],
  total: 6,
  offset: 0,
  limit: 5,
};
function display(id = 'chapter1') {
  const client = new QueryClient();
  const close = jest.fn();
  const item = (key: string) => (
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <CompiledChunkSheet
          datasetId="武松十回"
          selection={{
            id: key,
            title: '第二十九回',
            related: [
              { id: 'fact1', title: '无三不过望', type: 'claim' },
              { id: 'edge', title: '回目 → 酒约', type: 'include' },
            ],
          }}
          onClose={close}
        />
      </TooltipProvider>
    </QueryClientProvider>
  );
  const { rerender } = render(item(id));
  return (key: string) => rerender(item(key));
}
const switchTab = (name: RegExp) =>
  fireEvent.mouseDown(screen.getByRole('tab', { name }), {
    button: 0,
    ctrlKey: false,
  });
beforeEach(() => lookup.mockReset());

it('loads a related fact by its own ID and highlights only its linked quotation', async () => {
  lookup
    .mockResolvedValue(detail)
    .mockResolvedValueOnce(detail)
    .mockResolvedValueOnce({
      ...detail,
      chunk: {
        ...detail.chunk,
        id: 'fact1',
        content_with_weight: JSON.stringify({
          description: '饮酒的规矩',
          evidence: [{ chunk_id: 'source1', quote: '原文', start: 6, end: 12 }],
        }),
      },
      total: 1,
    });
  display();
  expect(await screen.findByText('酒约')).toBeVisible();
  switchTab(/关联/);
  fireEvent.change(screen.getByRole('textbox'), { target: { value: '无三' } });
  expect(screen.queryByText('回目 → 酒约')).toBeNull();
  fireEvent.click(screen.getByText('无三不过望'));
  expect(await screen.findByText('饮酒的规矩')).toBeVisible();
  expect(screen.getByText(/UTF-8.*6, 12/)).toBeVisible();
  expect(lookup).toHaveBeenLastCalledWith('武松十回', 'fact1', 0, 5);
  switchTab(/原文/);
  expect(screen.getByText('原文', { selector: 'mark' })).toBeVisible();
  fireEvent.click(screen.getByText('展开原文'));
  expect(screen.getByText('整段')).toBeVisible();
  fireEvent.click(screen.getByText('返回关联记录'));
  expect(await screen.findByDisplayValue('无三')).toBeVisible();
});
it('keeps index records separate from paginated original passages', async () => {
  lookup.mockResolvedValueOnce(detail).mockResolvedValueOnce({
    ...detail,
    offset: 5,
    sources: [
      {
        ...detail.sources[0],
        id: 'source6',
        content_with_weight: '另一段原文',
      },
    ],
  });
  display();
  await screen.findByText('酒约');
  switchTab(/原文/);
  expect(screen.getByText('整段原文')).toBeVisible();
  fireEvent.click(screen.getByText('下一页'));
  expect(await screen.findByText('另一段原文')).toBeVisible();
  expect(lookup).toHaveBeenLastCalledWith('武松十回', 'chapter1', 5, 5);
  switchTab(/索引字段/);
  expect(screen.getByText(/content_with_weight/)).toHaveTextContent(
    'page_index',
  );
  expect(screen.queryByText('另一段原文')).toBeNull();
});
it('never shows stale content after changing to an inaccessible record', async () => {
  lookup
    .mockResolvedValueOnce(detail)
    .mockRejectedValueOnce(new Error('restricted'));
  const select = display();
  await screen.findByText('酒约');
  select('missing');
  expect(await screen.findByText(/这条记录暂时/)).toBeVisible();
  expect(screen.queryByText('酒约')).toBeNull();
});
