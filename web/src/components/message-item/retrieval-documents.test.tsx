import type { RetrievalStep } from '@/interfaces/database/chat';
import en from '@/locales/en';
import zh from '@/locales/zh';
import { fireEvent, render, screen } from '@testing-library/react';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import { RetrievalTrace } from './retrieval-trace';

const i18n = i18next.createInstance();
beforeAll(async () => {
  await i18n
    .use(initReactI18next)
    .init({ lng: 'zh', fallbackLng: 'en', resources: { en, zh } });
});

function openTrace(step: RetrievalStep) {
  render(<RetrievalTrace steps={[step]} />);
  fireEvent.click(
    screen.getByRole('button', { name: /检索跟踪|Retrieval trace/ }),
  );
}

it.each(['page_index', 'mindmap'])(
  'distinguishes selected %s nodes from whole outlines',
  (scope) => {
    openTrace({
      tool: 'navigate_structure',
      status: 'ok',
      scope,
      elapsed_ms: 12,
      artifacts: [scope, 'original'],
      counts: { entities: 89 },
      navigation: [
        {
          document: '第二十八回',
          mode: 'overview',
          nodes: 39,
          relations: 38,
          items: [{ name: '概览条目', depth: 0, sources: 0 }],
        },
        {
          document: '第二十九回',
          mode: 'focused',
          nodes: 50,
          relations: 49,
          items: [
            { name: '醉打蒋门神', depth: 0, sources: 0 },
            {
              name: '武松定下酒约',
              depth: 1,
              parent: '醉打蒋门神',
              description: '每店喝三碗',
              sources: 1,
              matched: ['酒约'],
            },
          ],
          excerpts: ['无三不过望'],
        },
      ],
      results: [{ kind: 'outline', text: 'flat preview' }],
    });
    expect(screen.getByText('读入 50 个节点、49 条边')).toBeVisible();
    expect(screen.getByText('选中 2 个节点')).toBeVisible();
    expect(screen.getByText('每店喝三碗')).toBeVisible();
    expect(screen.getByText('酒约')).toBeVisible();
    expect(screen.getByText('大纲关联原文')).toBeVisible();
    expect(
      screen.queryByText(/flat preview|实体 89|无三不过望|概览条目/),
    ).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /查看随大纲返回/ }));
    expect(screen.getByText('无三不过望')).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: /第二十八回/ }));
    expect(screen.getByText('概览条目')).toBeVisible();
    expect(screen.getByText(/没有匹配到分支/)).toBeVisible();
  },
);

it('displays returned wiki pages as text and separates their linked chapters', async () => {
  await i18n.changeLanguage('en');
  openTrace({
    tool: 'wiki_query',
    status: 'ok',
    scope: 'wiki',
    elapsed_ms: 4,
    artifacts: ['wiki'],
    counts: { pages: 2 },
    wiki_pages: [
      {
        title: '老管营',
        slug: 'entity/person/老管营',
        sections: ['陈述冤情与结拜'],
        excerpt: '<b>施恩的父亲</b>',
        sources: 4,
        documents: ['第二十九回', '第三十回'],
      },
      {
        title: '施恩',
        slug: 'entity/person/施恩',
        excerpt: '金眼彪',
        sources: 1,
      },
    ],
  });
  expect(screen.getByText('Look up wiki pages')).toBeVisible();
  expect(screen.getByText('4 source chunks')).toBeVisible();
  expect(screen.getByText('<b>施恩的父亲</b>')).toBeVisible();
  expect(screen.getByText('陈述冤情与结拜')).toBeVisible();
  expect(screen.getByText('第三十回')).toBeVisible();
  expect(screen.queryByText('金眼彪')).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: /施恩/ }));
  expect(screen.getByText('金眼彪')).toBeVisible();
});

it('keeps older outline previews readable', () => {
  openTrace({
    tool: 'navigate_structure',
    scope: 'page_index',
    status: 'ok',
    elapsed_ms: 1,
    results: [{ kind: 'outline', text: '原有大纲' }],
  });
  fireEvent.click(
    screen.getByRole('button', { name: /Result previews|结果预览/ }),
  );
  expect(screen.getByText('原有大纲')).toBeVisible();
});
