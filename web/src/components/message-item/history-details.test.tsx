import { fireEvent, render, screen } from '@testing-library/react';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import { MessageType } from '@/constants/chat';
import en from '@/locales/en';
import zh from '@/locales/zh';
import { buildMessageListWithUuid } from '@/utils/chat';
import MessageItem from './index';

jest.mock('../theme-provider', () => ({
  useTheme: () => ({ theme: 'light' }),
}));
jest.mock('../markdown-content', () => ({
  __esModule: true,
  default: ({ content }: { content: string }) => <div>{content}</div>,
}));
jest.mock('../svg-icon', () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock('../ragflow-avatar', () => ({ RAGFlowAvatar: () => null }));
jest.mock('../document-download-button', () => ({
  DocumentDownloadButton: () => null,
}));
jest.mock('../next-message-item/reference-image-list', () => ({
  ReferenceImageList: () => null,
}));
jest.mock('../next-message-item/uploaded-message-files', () => ({
  UploadedMessageFiles: () => null,
}));
jest.mock('./group-button', () => ({
  AssistantGroupButton: ({ prompt }: { prompt?: string }) => (
    <div data-testid="prompt-details">{prompt}</div>
  ),
  UserGroupButton: () => null,
}));

const i18n = i18next.createInstance();
beforeAll(async () => {
  await i18n.use(initReactI18next).init({
    lng: 'en',
    fallbackLng: 'en',
    resources: { en, zh },
  });
});

describe('History answer details', () => {
  it('preserves API message details for the prompt action and usage footer', () => {
    const [message] = buildMessageListWithUuid([
      {
        id: 'turn-1',
        role: MessageType.Assistant,
        content: 'Saved answer',
        prompt: 'Saved system prompt',
        usage: {
          prompt_tokens: 896,
          completion_tokens: 71,
          total_tokens: 967,
        },
        elapsed_ms: 4168.774506,
      },
    ]);

    render(
      <MessageItem
        item={message}
        reference={{ chunks: [], doc_aggs: [], total: 0 }}
        index={2}
      />,
    );

    expect(screen.getByTestId('prompt-details')).toHaveTextContent(
      'Saved system prompt',
    );
    expect(screen.getByTestId('turn-usage')).toHaveTextContent(
      '967 tokens (896 input, 71 output) · 4.2s',
    );
  });

  it('renders old answers without a usage footer', () => {
    render(
      <MessageItem
        item={{
          id: 'old-turn',
          role: MessageType.Assistant,
          content: 'Old answer',
        }}
        reference={{ chunks: [], doc_aggs: [], total: 0 }}
        showRetrievalTrace
        index={2}
      />,
    );

    expect(screen.getByText('Old answer')).toBeInTheDocument();
    expect(screen.queryByTestId('turn-usage')).not.toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it.each([
    [
      'en',
      'Requested scope',
      'Prefer compiled claims',
      '0 chunks on either side',
      'Document navigation tree',
    ],
    ['zh', '请求范围', '优先编译事实', '前后各 0 个片段', '文档导航树'],
  ])(
    'distinguishes requested scope from returned artifacts (%s)',
    async (language, scope, preference, neighbors, tree) => {
      await i18n.changeLanguage(language);
      render(
        <MessageItem
          item={{
            id: 'turn-3',
            role: MessageType.Assistant,
            content: 'Answer',
            retrieval_trace: [
              {
                tool: 'navigate_tree',
                status: 'ok',
                elapsed_ms: 1,
                artifacts: ['dataset_nav'],
              },
              {
                tool: 'list_chunks',
                status: 'ok',
                elapsed_ms: 2,
                scope: 'auto',
                neighbors: 0,
                artifacts: ['original'],
              },
            ],
          }}
          showRetrievalTrace
          index={2}
          reference={{ chunks: [], doc_aggs: [], total: 0 }}
        />,
      );
      fireEvent.click(screen.getByRole('button'));
      const steps = screen.getAllByRole('listitem');
      expect(steps[0]).toHaveTextContent(tree);
      expect(steps[0]).not.toHaveTextContent(scope);
      expect(steps[1]).toHaveTextContent(scope);
      expect(steps[1]).toHaveTextContent(preference);
      expect(steps[1]).toHaveTextContent(neighbors);
    },
  );

  it.each([
    [
      'en',
      'Retrieval trace',
      'No matches',
      'Knowledge graph',
      'Result previews',
      'Failed',
    ],
    ['zh', '检索跟踪', '未命中', '知识图谱', '返回结果预览', '调用失败'],
  ])(
    'shows ordered retrieval steps only in an opted-in chat (%s)',
    async (language, title, empty, graph, previews, failed) => {
      await i18n.changeLanguage(language);
      const [item] = buildMessageListWithUuid([
        {
          id: 'turn-2',
          role: MessageType.Assistant,
          content: 'Answer',
          retrieval_trace: [
            {
              tool: 'graph_explore',
              status: 'empty',
              query: 'first',
              elapsed_ms: 2,
            },
            {
              tool: 'graph_explore',
              status: 'ok',
              query: 'second',
              elapsed_ms: 31,
              artifacts: ['graph', 'page_index'],
              counts: { entities: 24 },
              results: [
                { kind: 'entity', title: '人物', text: '<em>施恩</em>' },
              ],
            },
            { tool: 'list_chunks', status: 'error', elapsed_ms: 55 },
          ],
        },
      ]);
      const props = {
        item,
        index: 2,
        reference: { chunks: [], doc_aggs: [], total: 0 },
      };
      const view = render(<MessageItem {...props} />);
      expect(screen.queryByText(title)).not.toBeInTheDocument();

      view.rerender(<MessageItem {...props} showRetrievalTrace />);
      const trigger = screen.getByRole('button', { name: new RegExp(title) });
      expect(trigger).toHaveAttribute('aria-expanded', 'false');
      fireEvent.click(trigger);
      const steps = screen.getAllByRole('listitem');
      expect(steps).toHaveLength(3);
      expect(steps[0]).toHaveTextContent('first');
      expect(steps[0]).toHaveTextContent(empty);
      expect(steps[1]).toHaveTextContent('graph_explore');
      expect(steps[1]).toHaveTextContent('31 ms');
      expect(steps[1]).toHaveTextContent('second');
      expect(steps[1]).toHaveTextContent(graph);
      expect(steps[1]).toHaveTextContent('PageIndex');
      expect(steps[1]).toHaveTextContent('24');
      expect(steps[2]).toHaveTextContent(failed);
      fireEvent.click(
        screen.getByRole('button', { name: new RegExp(previews) }),
      );
      expect(screen.getByText('人物')).toBeInTheDocument();
      expect(screen.getByText('<em>施恩</em>')).toBeInTheDocument();
    },
  );
});
