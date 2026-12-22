import fs from 'node:fs';
import path from 'node:path';
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppShell } from '../App';
import { streamSearch } from '../api';
import { MediaDrawer } from '../components/MediaDrawer';
import { PosterImage } from '../components/PosterImage';
import { SearchBox } from '../components/SearchBox';
import { ToastProvider } from '../context/ToastContext';
import { UIProvider } from '../context/UIContext';
import type { DiscoverItem, Resource } from '../types';
import {
  buildSearchOwnerKey,
  clearAllSearchSnapshots,
  getSearchSnapshot,
} from '../utils/searchSession';
import {
  extractTelegramChannelId,
  isSafeShareUrl,
  stripImageProxyUrl,
  toProxiedImageUrl,
  validateBackupJsonText,
} from '../utils/urlSafety';

vi.mock('qrcode', () => ({
  toDataURL: vi.fn(async (text: string) => `data:image/png;base64,MOCK_QR_${encodeURIComponent(text)}`),
  default: {
    toDataURL: vi.fn(async (text: string) => `data:image/png;base64,MOCK_QR_${encodeURIComponent(text)}`),
  },
}));

function makeSseResponse(framesText: string): Response {
  const encoder = new TextEncoder();
  const bytes = encoder.encode(framesText);
  // 故意切成多个小字节块，覆盖 UTF-8 与分块 JSON 拼接
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      const step = 19;
      for (let i = 0; i < bytes.length; i += step) {
        controller.enqueue(bytes.slice(i, i + step));
      }
      controller.close();
    },
  });
  return new Response(stream, {
    status: 200,
    headers: { 'Content-Type': 'text/event-stream' },
  });
}

function makeJsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function resolveFetchUrl(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input;
  if (input instanceof URL) return input.toString();
  return input.url;
}

const SAMPLE_BAIDU_RES: Resource = {
  id: 'res_and_then_1',
  canonical_key: 'baidu:abc12345',
  title: '无人生还 And Then There Were None (2015) 1080P 中英双字全集',
  description: '阿加莎经典悬疑剧集三集全',
  drive_type: 'baidu',
  drive_label: '百度网盘',
  share_url: 'https://pan.baidu.com/s/1abc12345',
  passcode: 'f8k2',
  file_size_bytes: 8589934592,
  size_label: '8.0 GB',
  quality_tags: ['1080P', '中字'],
  source: 'pansou:tg:bdwpzhpd',
  poster_url: '',
  check_status: 'ok',
  check_summary: '链接有效',
  checked_at: 1730000000,
  published_at: '2026-01-10',
  clicks: 3,
  updated_at: 1730000000,
  score: 95,
  match_level: 'primary',
  saved: false,
};

const SAMPLE_MENTION_RES: Resource = {
  id: 'res_mention_2',
  canonical_key: 'quark:xyz999',
  title: '悬疑推理影视百部大合集 4K 珍藏',
  description: '内含控方证人、无人生还、东方快车谋杀案',
  drive_type: 'quark',
  drive_label: '夸克网盘',
  share_url: 'https://pan.quark.cn/s/xyz999',
  passcode: '',
  file_size_bytes: 107374182400,
  size_label: '100.0 GB',
  quality_tags: ['4K'],
  source: 'tg:Quark_Movies',
  poster_url: '',
  check_status: '',
  check_summary: '',
  checked_at: 0,
  published_at: '2026-01-09',
  clicks: 1,
  updated_at: 1730000000,
  score: 42,
  match_level: 'mention',
  saved: false,
};

const SAMPLE_FREQ_RES: Resource = {
  id: 'res_freq_1',
  canonical_key: 'quark:freq2000',
  title: '黑洞频率 Frequency (2000) 4K REMUX 原盘次世代国英双语',
  description: '跨时空父子温情科幻经典',
  drive_type: 'quark',
  drive_label: '夸克网盘',
  share_url: 'https://pan.quark.cn/s/freq2000',
  passcode: '9911',
  file_size_bytes: 48318382080,
  size_label: '45.0 GB',
  quality_tags: ['4K', 'REMUX', '中字'],
  source: 'plugin:wanou',
  poster_url: '',
  check_status: 'ok',
  check_summary: '链接有效',
  checked_at: 1730000000,
  published_at: '2026-02-01',
  clicks: 5,
  updated_at: 1730000000,
  score: 98,
  match_level: 'primary',
  saved: false,
};

describe('影盘 ReelPan 双端前端红线与核心交互单元测试', () => {
  beforeEach(() => {
    clearAllSearchSnapshots();
    localStorage.clear();
    sessionStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('1. [R-04 铁律] 中文输入法 compositionstart 组词未结束时：按 Enter 不误提交，但点击「搜索」按钮立即提交搜索', () => {
    const onSubmitSearch = vi.fn();

    render(
      <UIProvider>
        <SearchBox onSubmitSearch={onSubmitSearch} />
      </UIProvider>
    );

    const input = screen.getByRole('textbox', { name: '搜索影视或网盘资源' });
    const searchBtn = screen.getByRole('button', { name: '搜索' });

    // 模拟用户正在用中文输入法组词（触发 compositionstart 且尚未触发 compositionend）
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: '黑洞频率' } });

    // 组词期间按键盘 Enter（包括 keyCode 229 或 isComposing）：绝不能误提交！
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true, keyCode: 229 });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(onSubmitSearch).toHaveBeenCalledTimes(0);

    // 组词尚未结束（未派发 compositionEnd），直接用手指/鼠标点击「搜索」按钮：必须 100% 立即提交！
    fireEvent.click(searchBtn);
    expect(onSubmitSearch).toHaveBeenCalledTimes(1);
    expect(onSubmitSearch).toHaveBeenCalledWith('黑洞频率', undefined);
  });

  it('2. [R-02 & R-05 铁律] 搜索页仅唯一「搜索」按钮；同词再点触发 refresh=true 重搜；切新片名严格隔离 ownerKey 不串缓存；详情返回原位秒恢复', async () => {
    const streamUrls: string[] = [];

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = resolveFetchUrl(input);

      if (url.startsWith('/api/v1/search/stream')) {
        streamUrls.push(url);
        const parsed = new URL(url, 'http://localhost');
        const kw = parsed.searchParams.get('keyword');
        if (kw === '无人生还') {
          const sse = [
            `event: message`,
            `data: ${JSON.stringify({
              type: 'items',
              items: [SAMPLE_BAIDU_RES, SAMPLE_MENTION_RES],
              stats: { total: 2, primary_count: 1, mention_count: 1 },
            })}`,
            ``,
            `event: done`,
            `data: ${JSON.stringify({ type: 'done', stats: { total: 2 } })}`,
            ``,
          ].join('\n');
          return makeSseResponse(sse);
        }
        if (kw === '黑洞频率') {
          const sse = [
            `data: ${JSON.stringify({
              type: 'items',
              items: [SAMPLE_FREQ_RES],
              stats: { total: 1, primary_count: 1, mention_count: 0 },
            })}`,
            ``,
            `event: done`,
            `data: {}`,
            ``,
          ].join('\n');
          return makeSseResponse(sse);
        }
      }

      if (url.startsWith('/api/v1/resources/res_freq_1/files')) {
        return makeJsonResponse({
          supported: true,
          message: '',
          files: [{ name: 'Frequency.2000.2160p.REMUX.mkv', is_dir: false, size: 48318382080 }],
        });
      }

      if (url.startsWith('/api/v1/resources/res_freq_1')) {
        return makeJsonResponse({
          resource: SAMPLE_FREQ_RES,
          saved_info: null,
          related: [],
        });
      }

      if (url.startsWith('/api/v1/library/history') || url.startsWith('/api/v1/search/suggest')) {
        return makeJsonResponse({ items: [] });
      }

      return makeJsonResponse({ ok: true });
    });

    render(
      <MemoryRouter initialEntries={['/search?q=无人生还']}>
        <AppShell />
      </MemoryRouter>
    );

    // 等待首次搜索结果渲染
    expect(
      await screen.findByText(/无人生还 And Then There Were None/)
    ).toBeInTheDocument();

    // R-02 断言：全页搜索表单中只有唯一一个「搜索」提交按钮，绝不存在“刷新重搜”第二按钮
    expect(screen.queryByText(/刷新重搜/)).not.toBeInTheDocument();
    const searchForm = screen.getByRole('search');
    const submitButtons = within(searchForm)
      .getAllByRole('button')
      .filter((btn) => btn.textContent?.includes('搜索'));
    expect(submitButtons).toHaveLength(1);

    // 首次请求不带 refresh=true
    expect(streamUrls).toHaveLength(1);
    expect(streamUrls[0]).not.toContain('refresh=true');

    // 验证弱相关提及结果默认收起在底部折叠区，且内部代号 pansou: 已被彻底剥离
    expect(
      screen.getByRole('button', { name: /展开其余 1 条仅简介提及结果/ })
    ).toBeInTheDocument();
    expect(screen.queryByText(/pansou:/i)).not.toBeInTheDocument();

    // R-02 断言：关键词未变，再次点击唯一「搜索」按钮 -> 自动以 refresh=true 触发实时重搜！
    fireEvent.click(submitButtons[0]);
    await waitFor(() => {
      expect(streamUrls).toHaveLength(2);
    });
    expect(streamUrls[1]).toContain('refresh=true');

    // R-05 断言：切换新片名《黑洞频率》点击「搜索」，立即搜新片且绝不把旧片结果串入新片缓存
    const input = within(searchForm).getByRole('textbox');
    fireEvent.change(input, { target: { value: '黑洞频率' } });
    fireEvent.click(submitButtons[0]);

    expect(
      await screen.findByText(/黑洞频率 Frequency \(2000\)/)
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/无人生还 And Then There Were None/)
    ).not.toBeInTheDocument();

    const oldSnap = getSearchSnapshot(buildSearchOwnerKey('无人生还'));
    const newSnap = getSearchSnapshot(buildSearchOwnerKey('黑洞频率'));
    expect(oldSnap?.items.map((i) => i.id)).toEqual([
      'res_and_then_1',
      'res_mention_2',
    ]);
    expect(newSnap?.items.map((i) => i.id)).toEqual(['res_freq_1']);

    // 模拟用户滚动到 Y=420px 并点进资源详情页，再点面包屑返回，验证零重复拉流 + 原位恢复
    Object.defineProperty(window, 'scrollY', { value: 420, configurable: true });
    const scrollSpy = vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
    const countBeforeDetail = streamUrls.length;

    fireEvent.click(screen.getByRole('link', { name: /查看详情/ }));
    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: /黑洞频率 Frequency/,
      })
    ).toBeInTheDocument();

    fireEvent.click(
      screen.getByRole('link', { name: /返回「黑洞频率」搜索结果/ })
    );

    expect(
      await screen.findByText(/黑洞频率 Frequency \(2000\)/)
    ).toBeInTheDocument();
    // 命中会话快照秒恢复，不重新发起 SSE 流请求！
    expect(streamUrls).toHaveLength(countBeforeDetail);
    expect(scrollSpy).toHaveBeenCalledWith(0, 420);
  });

  it('3. 二维码弹窗随时支持右上角 ×、点击背景遮罩与按 Escape 键关闭', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = resolveFetchUrl(input);
      if (url.startsWith('/api/v1/resources/res_freq_1/files')) {
        return makeJsonResponse({ supported: false, message: '', files: [] });
      }
      if (url.startsWith('/api/v1/resources/res_freq_1')) {
        return makeJsonResponse({
          resource: SAMPLE_FREQ_RES,
          saved_info: null,
          related: [],
        });
      }
      return makeJsonResponse({ items: [] });
    });

    render(
      <MemoryRouter initialEntries={['/resource/res_freq_1?q=黑洞频率']}>
        <AppShell />
      </MemoryRouter>
    );

    // 验证 /resource/:id 自动保留 query 重定向到 /res/:id
    expect(
      await screen.findByRole('link', { name: /返回「黑洞频率」搜索结果/ })
    ).toBeInTheDocument();

    const openQrBtn = screen.getByRole('button', { name: /扫码转存/ });

    // 方式 A：点击右上角 × 关闭
    fireEvent.click(openQrBtn);
    expect(
      await screen.findByRole('dialog', { name: '手机扫码打开网盘' })
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '关闭二维码弹窗' }));
    expect(
      screen.queryByRole('dialog', { name: '手机扫码打开网盘' })
    ).not.toBeInTheDocument();

    // 方式 B：点击半透明背景遮罩关闭
    fireEvent.click(openQrBtn);
    expect(
      await screen.findByRole('dialog', { name: '手机扫码打开网盘' })
    ).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('qr-modal-backdrop'));
    expect(
      screen.queryByRole('dialog', { name: '手机扫码打开网盘' })
    ).not.toBeInTheDocument();

    // 方式 C：按键盘 Escape 关闭
    fireEvent.click(openQrBtn);
    expect(
      await screen.findByRole('dialog', { name: '手机扫码打开网盘' })
    ).toBeInTheDocument();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(
      screen.queryByRole('dialog', { name: '手机扫码打开网盘' })
    ).not.toBeInTheDocument();
  });

  it('4. [R-11 & 安全护栏] 详情页打标签按回车立即自动落盘；MediaDrawer 关闭自动落盘且还原原始海报 URL；危险 javascript: 链接被拦截；非法/空备份导入在前端被拦截', async () => {
    const savedPayloads: unknown[] = [];
    const watchlistPayloads: unknown[] = [];
    const diagnosePayloads: unknown[] = [];
    let restoreCallCount = 0;

    const unsafeResource: Resource = {
      ...SAMPLE_BAIDU_RES,
      id: 'res_unsafe_js',
      share_url: 'javascript:alert(document.cookie)',
    };

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = resolveFetchUrl(input);
      const method = init?.method || 'GET';

      if (url.startsWith('/api/v1/resources/res_unsafe_js/files')) {
        return makeJsonResponse({ supported: false, message: '', files: [] });
      }
      if (url.startsWith('/api/v1/resources/res_unsafe_js')) {
        return makeJsonResponse({
          resource: unsafeResource,
          saved_info: null,
          related: [],
        });
      }
      if (url === '/api/v1/library/saved' && method === 'POST') {
        const body = JSON.parse(String(init?.body || '{}'));
        savedPayloads.push(body);
        return makeJsonResponse({
          item: { ...body, updated_at: 1730000100 },
        });
      }
      if (url === '/api/v1/library/watchlist' && method === 'POST') {
        const body = JSON.parse(String(init?.body || '{}'));
        watchlistPayloads.push(body);
        return makeJsonResponse({ item: body });
      }
      if (url.startsWith('/api/v1/media/')) {
        return makeJsonResponse({
          id: '1291546',
          source: 'douban',
          media_type: 'movie',
          title: '控方证人',
          aliases: ['Witness for the Prosecution'],
          year: '1957',
          rating: 9.6,
          poster_url:
            '/api/v1/image-proxy?url=https%3A%2F%2Fimg1.doubanio.com%2Fview%2Fphoto%2Fp123.jpg',
          summary: '比利·怀尔德法庭悬疑神作',
          directors: ['比利·怀尔德'],
          actors: ['泰隆·鲍华'],
        });
      }
      if (url === '/api/v1/settings' && method === 'GET') {
        return makeJsonResponse({
          settings: {
            proxy_url: '',
            default_hide_unrated: false,
            builtin_engine_enabled: true,
            search_concurrency: 16,
            channel_timeout_sec: 8,
            telegram_channels: [{ id: 'tgsearchers7', name: '@tgsearchers7', enabled: true }],
            external_pansou: { enabled: false, base_url: '' },
            custom_webhook: { enabled: false, name: '', url_template: '' },
          },
          effective_proxy: '',
          proxy_source: '自动检测',
        });
      }
      if (url === '/api/v1/settings/diagnose' && method === 'POST') {
        const body = JSON.parse(String(init?.body || '{}'));
        diagnosePayloads.push(body);
        return makeJsonResponse({
          configured_proxy: '',
          effective_proxy: body.proxy_url || '',
          proxy_source: '未保存草稿测试',
          direct_probe: {
            name: '国内影视直连（豆瓣）',
            target: 'https://m.douban.com',
            route_mode: '强制直连',
            ok: true,
            status_code: 200,
            latency_ms: 42,
            message: '连通正常 (HTTP 200)',
          },
          overseas_probe: {
            name: '海外频道检索（Telegram）',
            target: 'https://t.me/s/tgsearchers7',
            route_mode: '海外代理转发',
            ok: true,
            status_code: 200,
            latency_ms: 165,
            message: '连通正常 (HTTP 200)',
          },
        });
      }
      if (url.startsWith('/api/v1/settings/restore')) {
        restoreCallCount += 1;
        return makeJsonResponse({ ok: true, imported: {} });
      }
      return makeJsonResponse({ items: [] });
    });

    const openSpy = vi.spyOn(window, 'open').mockImplementation(() => null);

    // 4A. 详情页危险 javascript: 链接拦截 + 回车添加标签自动落盘
    const { unmount } = render(
      <MemoryRouter initialEntries={['/res/res_unsafe_js']}>
        <AppShell />
      </MemoryRouter>
    );

    expect(
      await screen.findByText(/检测到不安全的链接协议，系统已自动拦截外跳/)
    ).toBeInTheDocument();

    expect(isSafeShareUrl('javascript:alert(1)')).toBe(false);
    expect(isSafeShareUrl('data:text/html,<script>alert(1)</script>')).toBe(false);
    expect(isSafeShareUrl('https://pan.quark.cn/s/abc123')).toBe(true);
    expect(isSafeShareUrl('magnet:?xt=urn:btih:1234567890abcdef')).toBe(true);

    fireEvent.click(screen.getByRole('button', { name: /直达网盘打开/ }));
    expect(openSpy).not.toHaveBeenCalled();

    // 在标签框输入标签并按回车 -> 无需点任何额外保存按钮，立即自动落盘！
    const tagInput = screen.getByRole('textbox', { name: '添加收藏标签' });
    fireEvent.change(tagInput, { target: { value: '4K洗版' } });
    fireEvent.keyDown(tagInput, { key: 'Enter' });

    await waitFor(() => {
      expect(savedPayloads).toHaveLength(1);
    });
    expect(savedPayloads[0]).toEqual({
      resource_id: 'res_unsafe_js',
      tags: ['4K洗版'],
      note: '',
    });
    unmount();

    // 4B. MediaDrawer 输入备注后立刻按 Escape 关闭 -> 立即兜底落盘且剥离 image-proxy 前缀
    const sampleMovie: DiscoverItem = {
      id: '1291546',
      source: 'douban',
      media_type: 'movie',
      title: '控方证人',
      year: '1957',
      rating: 9.6,
      poster_url: toProxiedImageUrl('https://img1.doubanio.com/view/photo/p123.jpg'),
    };
    const onCloseDrawer = vi.fn();
    const drawerView = render(
      <MemoryRouter>
        <ToastProvider>
          <UIProvider>
            <MediaDrawer target={sampleMovie} onClose={onCloseDrawer} />
          </UIProvider>
        </ToastProvider>
      </MemoryRouter>
    );

    const drawerNote = await screen.findByLabelText(/个人观影备注/);
    fireEvent.change(drawerNote, { target: { value: '周末家庭影院重温' } });
    // 不等 420ms 防抖结束，立刻按 Escape 关闭抽屉！
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onCloseDrawer).toHaveBeenCalledTimes(1);

    await waitFor(() => {
      expect(watchlistPayloads).toHaveLength(1);
    });
    expect(watchlistPayloads[0]).toMatchObject({
      media_id: '1291546',
      note: '周末家庭影院重温',
      poster_url: 'https://img1.doubanio.com/view/photo/p123.jpg',
    });
    expect(stripImageProxyUrl(sampleMovie.poster_url)).toBe(
      'https://img1.doubanio.com/view/photo/p123.jpg'
    );
    drawerView.unmount();

    // 4C. 设置页：草稿代理未点保存直接测速、无假 TMDB 框、粘贴 t.me 链接提取 ID、非法空备份文件导入前被拦截
    render(
      <MemoryRouter initialEntries={['/settings']}>
        <AppShell />
      </MemoryRouter>
    );

    // 修改草稿代理但未点「保存全部设置」，直接点「双路连通诊断」
    const proxyInput = await screen.findByLabelText('海外分流代理地址');
    expect(screen.queryByText(/TMDB/i)).not.toBeInTheDocument();
    fireEvent.change(proxyInput, {
      target: { value: 'http://127.0.0.1:7897' },
    });
    fireEvent.click(screen.getByRole('button', { name: /双路连通诊断/ }));

    await waitFor(() => {
      expect(diagnosePayloads).toHaveLength(1);
    });
    expect(diagnosePayloads[0]).toEqual({
      proxy_url: 'http://127.0.0.1:7897',
    });

    // 验证 Telegram URL 自动提取频道 ID
    expect(extractTelegramChannelId('https://t.me/s/Quark_Movies?before=9')).toBe(
      'Quark_Movies'
    );
    expect(extractTelegramChannelId('https://t.me/bdwpzhpd')).toBe('bdwpzhpd');

    // 验证空文件、空对象、无字段对象及覆盖模式下 0 条记录均被严格拦截，绝不触发后端 restore
    expect(validateBackupJsonText('', true).ok).toBe(false);
    expect(validateBackupJsonText('{}', false).ok).toBe(false);
    expect(
      validateBackupJsonText(
        JSON.stringify({ watchlist: [], saved_resources: [] }),
        true
      ).ok
    ).toBe(false);

    const fileInput = screen.getByLabelText('选择备份 JSON 文件');
    const badEmptyFile = new File(['{}'], 'empty.json', {
      type: 'application/json',
    });
    Object.defineProperty(badEmptyFile, 'text', {
      value: async () => '{}',
    });

    await act(async () => {
      fireEvent.change(fileInput, { target: { files: [badEmptyFile] } });
    });

    expect(
      (await screen.findAllByText(/未识别到有效的影盘备份字段/)).length
    ).toBeGreaterThanOrEqual(1);
    expect(restoreCallCount).toBe(0);
  });

  it('5. [R-03 & R-10 & SSE 健壮性] 全源码表单控件零小于 16px 字号类；PosterImage 裂图优雅降级；畸形 done/error SSE 帧安全结束且最多单次报错', async () => {
    // 5A. 静态扫描 src/ 下所有 TSX 文件的 <input / <select / <textarea 标签样式，严禁 text-xs / text-sm / <16px
    const srcDir = path.resolve(__dirname, '..');
    const walkTsx = (dir: string): string[] => {
      const entries = fs.readdirSync(dir, { withFileTypes: true });
      const files: string[] = [];
      for (const entry of entries) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
          if (entry.name !== '__tests__') {
            files.push(...walkTsx(full));
          }
        } else if (entry.name.endsWith('.tsx')) {
          files.push(full);
        }
      }
      return files;
    };

    const tsxFiles = walkTsx(srcDir);
    expect(tsxFiles.length).toBeGreaterThan(8);

    const forbiddenSmallFontRegex =
      /\btext-(xs|sm)\b|text-\[(1[0-5]|[0-9])px\]/;

    const extractJsxControlTags = (source: string): string[] => {
      const results: string[] = [];
      const startRegex = /<(input|select|textarea)\b/g;
      let m: RegExpExecArray | null;
      while ((m = startRegex.exec(source)) !== null) {
        let i = m.index + m[0].length;
        let braceDepth = 0;
        let quote: string | null = null;
        while (i < source.length) {
          const ch = source[i];
          if (quote) {
            if (ch === '\\') {
              i += 2;
              continue;
            }
            if (ch === quote) quote = null;
          } else if (ch === '"' || ch === "'" || ch === '`') {
            quote = ch;
          } else if (ch === '{') {
            braceDepth += 1;
          } else if (ch === '}') {
            braceDepth = Math.max(0, braceDepth - 1);
          } else if (ch === '>' && braceDepth === 0) {
            results.push(source.slice(m.index, i + 1));
            break;
          }
          i += 1;
        }
      }
      return results;
    };

    for (const file of tsxFiles) {
      const rawSource = fs.readFileSync(file, 'utf8');
      const source = rawSource.replace(/\/\*[\s\S]*?\*\//g, '');
      const matches = extractJsxControlTags(source);
      for (const tagSnippet of matches) {
        expect(
          forbiddenSmallFontRegex.test(tagSnippet),
          `发现小于 16px 的表单字号类 (${path.basename(file)}): ${tagSnippet}`
        ).toBe(false);
        expect(
          /\btext-(base|lg|xl)\b/.test(tagSnippet),
          `表单控件必须显式声明 >=16px 字号类 text-base (${path.basename(file)}): ${tagSnippet}`
        ).toBe(true);
      }
    }

    // 5B. PosterImage 节点失败时立即完全卸载 <img> 露出首字精致封面，零碎图图标
    const { container } = render(
      <PosterImage
        url="https://img9.doubanio.com/view/photo/s_ratio_poster/public/p999999.jpg"
        title="黑洞频率"
        year="2000"
      />
    );
    const img = container.querySelector('img');
    expect(img).not.toBeNull();
    expect(img?.getAttribute('src')).toContain('/api/v1/image-proxy?url=');

    fireEvent.error(img!);
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByRole('img', { name: '黑洞频率 封面占位' })).toBeInTheDocument();

    // 5C. SSE 流遇到畸形 error / done 帧时，单次流最多报错 1 次，且必定调用 onDone 安全结束加载态
    vi.spyOn(globalThis, 'fetch').mockImplementationOnce(async () =>
      makeSseResponse(
        [
          'event: error',
          'data: {broken_json_1',
          '',
          'event: error',
          'data: {broken_json_2',
          '',
          'event: done',
          'data: {truncated_done',
          '',
        ].join('\n')
      )
    );

    const onError = vi.fn();
    const onDone = vi.fn();
    await streamSearch({ keyword: '异常帧测试' }, { onError, onDone });

    expect(onError).toHaveBeenCalledTimes(1);
    expect(onDone).toHaveBeenCalledTimes(1);
  });

  it('6. 首页 6 大排行直达、发现页 URL 筛选同步与加载更多、以及顶栏「求片登记」实时刷新片单库', async () => {
    const discoverUrls: string[] = [];
    const hotUrls: string[] = [];

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = resolveFetchUrl(input);
      const method = init?.method || 'GET';

      if (url.startsWith('/api/v1/search/hot')) {
        hotUrls.push(url);
        if (url.includes('window=popular')) {
          return makeJsonResponse({
            window: 'popular',
            items: [{ keyword: '可能的爱', rating: 8.6, count: 12 }],
          });
        }
        return makeJsonResponse({
          window: 'realtime',
          items: [{ keyword: '悲惨世界', rating: 8.4, count: 12 }],
        });
      }
      if (url === '/api/v1/discovery/catalog') {
        return makeJsonResponse({
          categories: [
            {
              id: 'movie_underrated',
              name: '冷门佳片',
              group: 'movie',
              source: 'douban',
              tags: ['全部', '欧美'],
              default_tag: '全部',
              supports_filters: true,
            },
          ],
          default_hide_unrated: false,
        });
      }
      if (url.startsWith('/api/v1/discovery/items')) {
        discoverUrls.push(url);
        const parsed = new URL(url, 'http://localhost');
        const start = Number(parsed.searchParams.get('start') || '0');
        if (start === 0) {
          return makeJsonResponse({
            main: 'movie_underrated',
            tag: parsed.searchParams.get('tag') || '全部',
            items: [
              {
                id: '13001',
                source: 'douban',
                media_type: 'movie',
                title: '十二怒汉',
                year: '1957',
                rating: 9.4,
                poster_url: '',
                subtitle: '西德尼·吕美特',
              },
            ],
            start: 0,
            next_start: 24,
            has_more: true,
          });
        }
        return makeJsonResponse({
          main: 'movie_underrated',
          items: [
            {
              id: '13002',
              source: 'douban',
              media_type: 'movie',
              title: '谜一样的双眼',
              year: '2009',
              rating: 8.3,
              poster_url: '',
              subtitle: '阿根廷悬疑经典',
            },
          ],
          start: 24,
          next_start: 48,
          has_more: false,
        });
      }
      if (url === '/api/v1/library/wishes' && method === 'GET') {
        return makeJsonResponse({ items: [] });
      }
      if (url === '/api/v1/library/wishes' && method === 'POST') {
        const body = JSON.parse(String(init?.body || '{}'));
        return makeJsonResponse({
          item: {
            id: 101,
            title: body.title,
            note: body.note,
            status: 'pending',
            created_at: 1730000200,
          },
        });
      }
      return makeJsonResponse({ items: [] });
    });

    // 6A. 首页全网热点电影双栏切换（实时热榜 / 近期热门）+ 包含「冷门佳片」在内的 6 大豆瓣排行直达入口
    const { unmount } = render(
      <MemoryRouter initialEntries={['/']}>
        <AppShell />
      </MemoryRouter>
    );

    expect(await screen.findByText('全网热点电影')).toBeInTheDocument();
    expect(await screen.findByText('悲惨世界')).toBeInTheDocument();
    expect(screen.getByText('8.4')).toBeInTheDocument();
    expect(hotUrls.some((u) => u.includes('window=realtime'))).toBe(true);

    fireEvent.click(screen.getByRole('button', { name: '近期热门' }));
    expect(await screen.findByText('可能的爱')).toBeInTheDocument();
    expect(screen.getByText('8.6')).toBeInTheDocument();
    expect(hotUrls.some((u) => u.includes('window=popular'))).toBe(true);

    // 验证首页包含周期榜（周/月/半年/年）与豆瓣类型 Top 排行快捷入口
    expect(screen.getByRole('link', { name: '电影半年榜' })).toHaveAttribute(
      'href',
      '/discovery?main=movie_period_rank&tag=%E5%8D%8A%E5%B9%B4%E6%A6%9C'
    );
    expect(screen.getByRole('link', { name: '科幻片 Top' })).toHaveAttribute(
      'href',
      '/discovery?main=movie_genre_rank&tag=%E7%A7%91%E5%B9%BB'
    );

    const underratedLink = await screen.findByRole('link', {
      name: /冷门佳片/,
    });
    fireEvent.click(underratedLink);

    expect(
      await screen.findByRole('heading', { name: '十二怒汉' })
    ).toBeInTheDocument();
    const loadMoreBtn = screen.getByRole('button', { name: '加载更多影片' });
    fireEvent.click(loadMoreBtn);
    expect(
      await screen.findByRole('heading', { name: '谜一样的双眼' })
    ).toBeInTheDocument();
    expect(discoverUrls.some((u) => u.includes('start=24'))).toBe(true);
    unmount();

    // 6B. 在 /library?tab=wishes 页面通过顶栏「求片登记」弹窗新增求片，求片清单实时同步刷新
    let wishesStore: Array<{
      id: number;
      title: string;
      note: string;
      status: 'pending' | 'found';
      created_at: number;
    }> = [];

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = resolveFetchUrl(input);
      const method = init?.method || 'GET';
      if (url === '/api/v1/library/wishes' && method === 'GET') {
        return makeJsonResponse({ items: wishesStore });
      }
      if (url === '/api/v1/library/wishes' && method === 'POST') {
        const body = JSON.parse(String(init?.body || '{}'));
        const created = {
          id: 202,
          title: body.title,
          note: body.note,
          status: 'pending' as const,
          created_at: 1730000500,
        };
        wishesStore = [created, ...wishesStore];
        return makeJsonResponse({ item: created });
      }
      return makeJsonResponse({ items: [] });
    });

    render(
      <MemoryRouter initialEntries={['/library?tab=wishes']}>
        <AppShell />
      </MemoryRouter>
    );

    expect(
      await screen.findByText(/暂无求片记录/)
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '求片登记' }));
    const modalDialog = await screen.findByRole('dialog', { name: '求片登记' });
    const modalTitleInput = within(modalDialog).getByLabelText('影片名称');
    fireEvent.change(modalTitleInput, { target: { value: '窃听风暴 (2006)' } });
    fireEvent.click(
      within(modalDialog).getByRole('button', { name: '登记到求片清单' })
    );

    expect(await screen.findByText('窃听风暴 (2006)')).toBeInTheDocument();
  });

  it('7. 「我的」入口观影统计、快速记录看过日期与 MediaDrawer 已看日期持久化', async () => {
    const watchedRecords: Array<{
      media_id: string;
      source: string;
      media_type: 'movie' | 'tv';
      title: string;
      year: string;
      rating: number;
      poster_url: string;
      subtitle: string;
      status: 'want' | 'watching' | 'watched';
      note: string;
      watched_at?: string;
      personal_rating?: number;
      genres?: string[];
      regions?: string[];
      updated_at: number;
    }> = [
      {
        media_id: '1292052',
        source: 'douban',
        media_type: 'movie',
        title: '肖申克的救赎',
        year: '1994',
        rating: 9.7,
        poster_url: '',
        subtitle: '1994 / 美国 / 剧情 犯罪',
        status: 'watched',
        note: '百看不厌',
        watched_at: '2026-12-10',
        personal_rating: 5,
        genres: ['剧情', '犯罪'],
        regions: ['美国'],
        updated_at: 1730000100,
      },
    ];

    const buildStats = (year: string) => {
      const filtered =
        year === 'all'
          ? watchedRecords
          : watchedRecords.filter((w) => (w.watched_at || '').startsWith(year));
      const months = Array.from({ length: 12 }, (_, idx) => {
        const m = `2026-${String(idx + 1).padStart(2, '0')}`;
        return {
          month: m,
          label: `${idx + 1}月`,
          count: filtered.filter((w) => (w.watched_at || '').startsWith(m))
            .length,
        };
      });
      return {
        selected_year: year,
        available_years: ['2026'],
        total_watched: watchedRecords.length,
        period_watched: filtered.length,
        this_year_watched: watchedRecords.length,
        this_month_watched: watchedRecords.length,
        movie_watched: filtered.filter((w) => w.media_type !== 'tv').length,
        tv_watched: filtered.filter((w) => w.media_type === 'tv').length,
        want_count: 1,
        watching_count: 0,
        saved_count: 2,
        wish_count: 0,
        avg_douban_rating: 9.5,
        avg_personal_rating: 5,
        personal_rated_count: filtered.length,
        monthly_counts: months,
        top_genres: [{ name: '剧情', count: filtered.length }],
        top_regions: [{ name: '美国', count: filtered.length }],
        release_decades: [{ name: '1990年代', count: 1 }],
        timeline: [...filtered].sort((a, b) =>
          (b.watched_at || '').localeCompare(a.watched_at || '')
        ),
      };
    };

    const upsertPayloads: Array<Record<string, unknown>> = [];

    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
      const url = resolveFetchUrl(input);
      const method = init?.method || 'GET';

      if (url.startsWith('/api/v1/library/stats')) {
        const parsed = new URL(url, 'http://localhost');
        return makeJsonResponse(buildStats(parsed.searchParams.get('year') || 'all'));
      }
      if (url.startsWith('/api/v1/library/watchlist') && method === 'POST') {
        const body = JSON.parse(String(init?.body || '{}'));
        upsertPayloads.push(body);
        const saved = {
          media_id: body.media_id || 'manual_1',
          source: body.source || 'manual',
          media_type: body.media_type || 'movie',
          title: body.title,
          year: body.year || '',
          rating: body.rating || 0,
          poster_url: body.poster_url || '',
          subtitle: body.subtitle || '',
          status: body.status || 'watched',
          note: body.note || '',
          watched_at: body.watched_at || '2026-12-22',
          personal_rating: body.personal_rating || 0,
          genres: body.genres || [],
          regions: body.regions || [],
          updated_at: 1730000900,
        };
        const idx = watchedRecords.findIndex(
          (w) => w.source === saved.source && w.media_id === saved.media_id
        );
        if (idx >= 0) {
          watchedRecords[idx] = saved;
        } else {
          watchedRecords.unshift(saved);
        }
        return makeJsonResponse({ item: saved });
      }
      if (url.startsWith('/api/v1/search/suggest')) {
        return makeJsonResponse({ items: [] });
      }
      if (url.startsWith('/api/v1/media/')) {
        return makeJsonResponse({
          id: '1889243',
          source: 'douban',
          media_type: 'movie',
          title: '星际穿越',
          year: '2014',
          rating: 9.4,
          genres: ['科幻', '剧情'],
          regions: ['美国'],
          poster_url: '',
          summary: '虫洞穿越',
        });
      }
      return makeJsonResponse({ items: [] });
    });

    const { unmount } = render(
      <MemoryRouter initialEntries={['/me']}>
        <AppShell />
      </MemoryRouter>
    );

    // 「我的」导航入口与统计面板首屏展示
    expect(
      await screen.findByRole('heading', { level: 1, name: '我的' })
    ).toBeInTheDocument();
    expect(
      (await screen.findAllByText('肖申克的救赎')).length
    ).toBeGreaterThanOrEqual(1);
    expect(screen.getByText('近 12 个月观影频率')).toBeInTheDocument();

    // 点击「记录看过」打开快速登记弹窗并提交自定义影片+日期+评分
    const logBtns = screen.getAllByRole('button', { name: /记录看过/ });
    fireEvent.click(logBtns[0]);
    const dialog = await screen.findByRole('dialog', { name: '记录看过的电影' });
    fireEvent.change(
      within(dialog).getByLabelText(/搜索影片/),
      {
        target: { value: '奥本海默' },
      }
    );
    fireEvent.change(within(dialog).getByLabelText('什么时候看过'), {
      target: { value: '2026-12-18' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '记录打分 5 星' }));
    fireEvent.change(within(dialog).getByLabelText(/一句话观影感受/), {
      target: { value: '诺兰声音设计绝了' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /保存观影记录/ }));

    await waitFor(() => {
      expect(upsertPayloads.length).toBeGreaterThanOrEqual(1);
    });
    expect(upsertPayloads[0]).toMatchObject({
      title: '奥本海默',
      status: 'watched',
      watched_at: '2026-12-18',
      personal_rating: 5,
      note: '诺兰声音设计绝了',
    });
    expect(
      (await screen.findAllByText('奥本海默')).length
    ).toBeGreaterThanOrEqual(1);
    unmount();

    // 验证 MediaDrawer 点「已看」后出现观影日期选择器并提交 watched_at
    const movieTarget: DiscoverItem = {
      id: '1889243',
      source: 'douban',
      media_type: 'movie',
      title: '星际穿越',
      year: '2014',
      rating: 9.4,
      poster_url: '',
    };
    render(
      <MemoryRouter>
        <ToastProvider>
          <UIProvider>
            <MediaDrawer target={movieTarget} onClose={vi.fn()} />
          </UIProvider>
        </ToastProvider>
      </MemoryRouter>
    );

    const watchedBtn = await screen.findByRole('button', { name: '已看' });
    fireEvent.click(watchedBtn);
    const dateInput = await screen.findByLabelText('观影日期');
    fireEvent.change(dateInput, { target: { value: '2026-12-12' } });

    await waitFor(() => {
      expect(
        upsertPayloads.some(
          (p) => p.media_id === '1889243' && p.watched_at === '2026-12-12'
        )
      ).toBe(true);
    });
  });
});
