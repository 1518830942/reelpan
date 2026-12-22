import type {
  AppSettings,
  CatalogCategory,
  CheckOutcome,
  DiagnosticsReport,
  DiscoverItem,
  DiscoverPage,
  FileNode,
  HealthResponse,
  HotKeywordItem,
  HotWindowMode,
  MediaDetail,
  Resource,
  ResourceDetailResponse,
  ResourceFilesResponse,
  RouteProbeResult,
  SavedResource,
  SearchHistoryItem,
  SearchResponse,
  SearchStats,
  SettingsResponse,
  StreamEvent,
  SuggestItem,
  WatchlistItem,
  WatchStats,
  WishItem,
} from './types';
import { normalizeCatalogCategories } from './utils/catalogFallback';
import {
  formatFriendlySource,
  stripImageProxyUrl,
  validateBackupJsonText,
} from './utils/urlSafety';

export class ApiError extends Error {
  status: number;
  constructor(message: string, status = 500) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export function sanitizeUserMessage(raw: string): string {
  if (!raw) return '请求暂时未能完成，请稍后重试';
  return raw.replace(/pansou:?/gi, '聚合引擎').trim();
}

async function requestJson<T>(
  url: string,
  init?: RequestInit
): Promise<T> {
  const headers = new Headers(init?.headers || {});
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  if (!headers.has('Accept')) {
    headers.set('Accept', 'application/json');
  }

  let resp: Response;
  try {
    resp = await fetch(url, {
      ...init,
      headers,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      throw err;
    }
    throw new ApiError('网络连接异常，请确认服务正在运行', 0);
  }

  if (!resp.ok) {
    let errMsg = `请求失败 (HTTP ${resp.status})`;
    try {
      const text = await resp.text();
      if (text) {
        try {
          const parsed = JSON.parse(text) as Record<string, unknown>;
          const candidate =
            parsed.error ?? parsed.message ?? parsed.detail ?? '';
          if (typeof candidate === 'string' && candidate.trim()) {
            errMsg = candidate.trim();
          }
        } catch {
          if (text.length < 200) {
            errMsg = text.trim();
          }
        }
      }
    } catch {
      // ignore
    }
    throw new ApiError(sanitizeUserMessage(errMsg), resp.status);
  }

  const text = await resp.text();
  if (!text.trim()) {
    return {} as T;
  }
  return JSON.parse(text) as T;
}

export function normalizeCheckStatusValue(raw?: unknown): string {
  const s = String(raw ?? '').trim().toLowerCase();
  if (!s || s === 'unchecked') return '';
  if (s === 'ok' || s === 'valid') return 'valid';
  if (s === 'bad' || s === 'invalid' || s === 'expired') return 'invalid';
  if (s === 'locked' || s === 'need_passcode' || s === 'passcode_required') {
    return 'need_passcode';
  }
  if (s === 'unsupported') return 'unsupported';
  return 'unknown';
}

export function normalizeResource(raw: Partial<Resource> & Record<string, unknown>): Resource {
  const qualityTags = Array.isArray(raw.quality_tags)
    ? (raw.quality_tags as string[]).filter(Boolean)
    : [];

  let fileTree: FileNode[] | undefined;
  if (Array.isArray(raw.file_tree)) {
    fileTree = raw.file_tree as FileNode[];
  }

  const source = typeof raw.source === 'string' ? raw.source : '';
  const sourceDisplay = formatFriendlySource(
    source,
    typeof raw.source_display === 'string' ? raw.source_display : undefined
  );

  return {
    id: String(raw.id ?? ''),
    canonical_key: String(raw.canonical_key ?? ''),
    title: String(raw.title ?? '未命名网盘资源'),
    description: String(raw.description ?? ''),
    drive_type: String(raw.drive_type ?? 'other'),
    drive_label: typeof raw.drive_label === 'string' ? raw.drive_label : undefined,
    share_url: String(raw.share_url ?? ''),
    passcode: String(raw.passcode ?? ''),
    file_size_bytes: Number(raw.file_size_bytes ?? 0) || 0,
    size_label: String(raw.size_label ?? ''),
    quality_tags: qualityTags,
    source,
    source_display: sourceDisplay,
    poster_url: String(raw.poster_url ?? ''),
    check_status: normalizeCheckStatusValue(raw.check_status),
    check_summary: String(raw.check_summary ?? ''),
    checked_at: Number(raw.checked_at ?? 0) || 0,
    file_tree: fileTree,
    published_at: String(raw.published_at ?? ''),
    clicks: Number(raw.clicks ?? 0) || 0,
    updated_at: Number(raw.updated_at ?? 0) || 0,
    score: typeof raw.score === 'number' ? raw.score : undefined,
    match_level: typeof raw.match_level === 'string' ? raw.match_level : 'primary',
    saved: Boolean(raw.saved),
  };
}

export function normalizeSearchStats(raw: unknown, fallbackCount = 0): SearchStats {
  if (!raw || typeof raw !== 'object') {
    return { total: fallbackCount };
  }
  const rec = raw as Record<string, unknown>;
  const byDrive = (rec.by_drive ?? rec.drive_counts ?? rec.drives) as
    | Record<string, number>
    | undefined;
  return {
    total: typeof rec.total === 'number' ? rec.total : fallbackCount,
    primary_count:
      typeof rec.primary_count === 'number' ? rec.primary_count : undefined,
    mention_count:
      typeof rec.mention_count === 'number' ? rec.mention_count : undefined,
    by_drive: byDrive && typeof byDrive === 'object' ? byDrive : undefined,
    sources_done:
      typeof rec.sources_done === 'number' ? rec.sources_done : undefined,
    sources_total:
      typeof rec.sources_total === 'number' ? rec.sources_total : undefined,
    sources_queried:
      typeof rec.sources_queried === 'number'
        ? rec.sources_queried
        : typeof rec.sources_done === 'number'
          ? rec.sources_done
          : undefined,
    elapsed_ms:
      typeof rec.elapsed_ms === 'number'
        ? rec.elapsed_ms
        : typeof rec.duration_ms === 'number'
          ? rec.duration_ms
          : undefined,
    cached: Boolean(rec.cached ?? rec.from_cache),
    warnings: Array.isArray(rec.warnings)
      ? (rec.warnings as string[]).map(sanitizeUserMessage)
      : undefined,
  };
}

// 1. Health
export async function getHealth(): Promise<HealthResponse> {
  return requestJson<HealthResponse>('/api/v1/health');
}

// 2. Search Suggest
export async function getSearchSuggest(
  q: string,
  limit = 10,
  signal?: AbortSignal
): Promise<{ items: SuggestItem[] }> {
  const trimmed = q.trim();
  if (!trimmed) return { items: [] };
  const params = new URLSearchParams({
    q: trimmed,
    limit: String(limit),
  });
  const data = await requestJson<{ items?: SuggestItem[] }>(
    `/api/v1/search/suggest?${params.toString()}`,
    { signal }
  );
  return { items: Array.isArray(data.items) ? data.items : [] };
}

// 3. Hot Search (Pure Network Trending Movies)
export async function getHotSearches(
  window: HotWindowMode = 'realtime',
  limit = 12
): Promise<{ items: HotKeywordItem[] }> {
  const params = new URLSearchParams({
    window,
    limit: String(limit),
  });
  const data = await requestJson<{ items?: HotKeywordItem[] }>(
    `/api/v1/search/hot?${params.toString()}`
  );
  return { items: Array.isArray(data.items) ? data.items : [] };
}

// 4. Discovery Catalog
export async function getDiscoveryCatalog(): Promise<{
  categories: CatalogCategory[];
  default_hide_unrated: boolean;
}> {
  const data = await requestJson<{
    categories?: unknown;
    default_hide_unrated?: boolean;
  }>('/api/v1/discovery/catalog');
  return {
    categories: normalizeCatalogCategories(data.categories),
    default_hide_unrated: Boolean(data.default_hide_unrated),
  };
}

// 5. Discovery Items
export interface DiscoverQueryParams {
  main: string;
  tag?: string;
  genre?: string;
  region?: string;
  year?: string;
  sort?: string;
  start?: number;
  limit?: number;
  hide_unrated?: boolean;
  refresh?: boolean;
}

export async function getDiscoveryItems(
  query: DiscoverQueryParams,
  signal?: AbortSignal
): Promise<DiscoverPage> {
  const start = query.start ?? 0;
  const limit = query.limit ?? 24;
  const params = new URLSearchParams();
  params.set('main', query.main);
  if (query.tag) params.set('tag', query.tag);
  if (query.genre && query.genre !== '全部') params.set('genre', query.genre);
  if (query.region && query.region !== '全部') params.set('region', query.region);
  if (query.year && query.year !== '全部') params.set('year', query.year);
  if (query.sort) params.set('sort', query.sort);
  params.set('start', String(start));
  params.set('limit', String(limit));
  if (query.hide_unrated !== undefined) {
    params.set('hide_unrated', query.hide_unrated ? 'true' : 'false');
  }
  if (query.refresh) {
    params.set('refresh', 'true');
  }

  const raw = await requestJson<Record<string, unknown>>(
    `/api/v1/discovery/items?${params.toString()}`,
    { signal }
  );
  const rawItems = Array.isArray(raw.items) ? raw.items : [];
  const items: DiscoverItem[] = rawItems.map((it) => {
    const rec = (it || {}) as Record<string, unknown>;
    const id = String(rec.id ?? rec.media_id ?? '');
    return {
      id,
      media_id: String(rec.media_id ?? id),
      source: String(rec.source ?? 'douban'),
      media_type: String(rec.media_type ?? rec.type ?? 'movie'),
      title: String(rec.title ?? ''),
      original_title:
        typeof rec.original_title === 'string' ? rec.original_title : undefined,
      aliases: Array.isArray(rec.aliases) ? (rec.aliases as string[]) : undefined,
      year: typeof rec.year === 'string' || typeof rec.year === 'number' ? String(rec.year) : '',
      rating: typeof rec.rating === 'number' ? rec.rating : 0,
      rating_count:
        typeof rec.rating_count === 'number' ? rec.rating_count : undefined,
      poster_url: typeof rec.poster_url === 'string' ? rec.poster_url : '',
      subtitle: String(rec.subtitle ?? rec.card_subtitle ?? rec.info ?? ''),
      badge: typeof rec.badge === 'string' ? rec.badge : undefined,
      episodes_info:
        typeof rec.episodes_info === 'string' ? rec.episodes_info : undefined,
    };
  });

  const nextStart =
    typeof raw.next_start === 'number' ? raw.next_start : start + items.length;
  return {
    main: typeof raw.main === 'string' ? raw.main : query.main,
    tag: typeof raw.tag === 'string' ? raw.tag : query.tag,
    items,
    start,
    limit,
    next_start: nextStart,
    total: typeof raw.total === 'number' ? raw.total : undefined,
    has_more: Boolean(raw.has_more),
    warning:
      typeof raw.warning === 'string' && raw.warning
        ? sanitizeUserMessage(raw.warning)
        : undefined,
  };
}

// 6. Media Detail
export async function getMediaDetail(
  source: string,
  mediaType: string,
  id: string,
  signal?: AbortSignal
): Promise<MediaDetail> {
  const raw = await requestJson<Record<string, unknown>>(
    `/api/v1/media/${encodeURIComponent(source)}/${encodeURIComponent(mediaType)}/${encodeURIComponent(id)}`,
    { signal }
  );

  const mergeStringArrays = (...lists: unknown[]): string[] => {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const l of lists) {
      if (!Array.isArray(l)) continue;
      for (const v of l) {
        const s = String(v ?? '').trim();
        if (s && !seen.has(s)) {
          seen.add(s);
          out.push(s);
        }
      }
    }
    return out;
  };

  const resolvedId = String(raw.id ?? raw.media_id ?? id);
  return {
    id: resolvedId,
    media_id: resolvedId,
    source: String(raw.source ?? source),
    media_type: String(raw.media_type ?? mediaType),
    title: String(raw.title ?? ''),
    original_title:
      typeof raw.original_title === 'string' ? raw.original_title : undefined,
    aliases: mergeStringArrays(raw.aliases, raw.aka),
    year:
      typeof raw.year === 'string' || typeof raw.year === 'number'
        ? String(raw.year)
        : '',
    rating: typeof raw.rating === 'number' ? raw.rating : 0,
    rating_count:
      typeof raw.rating_count === 'number' ? raw.rating_count : undefined,
    poster_url: typeof raw.poster_url === 'string' ? raw.poster_url : '',
    subtitle: typeof raw.subtitle === 'string' ? raw.subtitle : '',
    summary: String(raw.summary ?? raw.description ?? raw.intro ?? ''),
    genres: mergeStringArrays(raw.genres),
    regions: mergeStringArrays(raw.regions, raw.countries),
    directors: mergeStringArrays(raw.directors),
    actors: mergeStringArrays(raw.actors, raw.casts),
    duration: typeof raw.duration === 'string' ? raw.duration : undefined,
    episodes:
      typeof raw.episodes === 'string' || typeof raw.episodes === 'number'
        ? String(raw.episodes)
        : undefined,
    pubdate: typeof raw.pubdate === 'string' ? raw.pubdate : undefined,
    external_url:
      typeof raw.external_url === 'string' ? raw.external_url : undefined,
    watch_status:
      raw.watch_status === 'want' ||
      raw.watch_status === 'watching' ||
      raw.watch_status === 'watched'
        ? raw.watch_status
        : '',
    watched_at: typeof raw.watched_at === 'string' ? raw.watched_at : '',
    personal_rating:
      typeof raw.personal_rating === 'number' ? raw.personal_rating : 0,
    watch_note: typeof raw.watch_note === 'string' ? raw.watch_note : '',
  };
}

// 7. Standard HTTP Search
export async function searchResources(params: {
  keyword: string;
  aliases?: string[];
  drive?: string;
  refresh?: boolean;
  signal?: AbortSignal;
}): Promise<SearchResponse> {
  const qs = new URLSearchParams();
  qs.set('keyword', params.keyword);
  if (params.aliases && params.aliases.length > 0) {
    qs.set('aliases', params.aliases.join(','));
  }
  if (params.drive && params.drive !== 'all') {
    qs.set('drive', params.drive);
  }
  if (params.refresh) {
    qs.set('refresh', 'true');
  }
  const raw = await requestJson<Record<string, unknown>>(
    `/api/v1/search?${qs.toString()}`,
    { signal: params.signal }
  );
  const items = Array.isArray(raw.items)
    ? raw.items.map((it) =>
        normalizeResource(it as Partial<Resource> & Record<string, unknown>)
      )
    : [];
  return {
    keyword: typeof raw.keyword === 'string' ? raw.keyword : params.keyword,
    items,
    stats: normalizeSearchStats(raw.stats, items.length),
  };
}

// 8. SSE Stream Search
export interface StreamSearchHandlers {
  onProgress?: (phaseText: string) => void;
  onItems?: (items: Resource[], replace: boolean, stats?: SearchStats) => void;
  onWarning?: (warning: string) => void;
  onError?: (errorMessage: string) => void;
  onDone?: (finalStats?: SearchStats) => void;
}

export function mergeResourceBatch(
  existing: Resource[],
  incoming: Resource[],
  replace: boolean
): Resource[] {
  if (replace || existing.length === 0) {
    const seen = new Set<string>();
    const deduped: Resource[] = [];
    for (const r of incoming) {
      const key = r.id || r.canonical_key || r.share_url;
      if (!key || seen.has(key)) continue;
      seen.add(key);
      deduped.push(r);
    }
    return deduped;
  }

  const map = new Map<string, Resource>();
  for (const r of existing) {
    const key = r.id || r.canonical_key || r.share_url;
    if (key) map.set(key, r);
  }
  for (const r of incoming) {
    const key = r.id || r.canonical_key || r.share_url;
    if (!key) continue;
    const prev = map.get(key);
    if (prev) {
      map.set(key, {
        ...prev,
        ...r,
        passcode: r.passcode || prev.passcode,
        check_status: r.check_status || prev.check_status,
        saved: r.saved || prev.saved,
      });
    } else {
      map.set(key, r);
    }
  }
  return [...map.values()].sort((a, b) => (b.score ?? 0) - (a.score ?? 0));
}

/**
 * 流式检索解析器：
 * - 解析 event: 与多行 data: 帧，无缝处理任意分块 JSON
 * - 畸形 done / error 帧也必须安全结束加载态
 * - 单次流最多触发一次错误回调（hasReportedError 布尔锁）
 */
export async function streamSearch(
  params: {
    keyword: string;
    aliases?: string[];
    refresh?: boolean;
    signal?: AbortSignal;
  },
  handlers: StreamSearchHandlers
): Promise<void> {
  const qs = new URLSearchParams();
  qs.set('keyword', params.keyword);
  if (params.aliases && params.aliases.length > 0) {
    qs.set('aliases', params.aliases.join(','));
  }
  if (params.refresh) {
    qs.set('refresh', 'true');
  }

  let finished = false;
  let hasReportedError = false;
  let latestStats: SearchStats | undefined;

  const finishOnce = (stats?: SearchStats) => {
    if (finished) return;
    finished = true;
    handlers.onDone?.(stats ?? latestStats);
  };

  const reportErrorOnce = (msg: string) => {
    if (hasReportedError) return;
    hasReportedError = true;
    handlers.onError?.(sanitizeUserMessage(msg));
  };

  const processFrame = (rawEventName: string, dataLines: string[]) => {
    if (finished) return;
    const eventName = (rawEventName || 'message').trim().toLowerCase();
    const rawData = dataLines.join('\n').trim();

    if (!rawData) {
      if (eventName === 'done') {
        finishOnce();
      } else if (eventName === 'error') {
        reportErrorOnce('部分检索源响应异常，已展示当前可用结果');
        finishOnce();
      }
      return;
    }

    let parsed: Record<string, unknown> | null = null;
    try {
      const candidate = JSON.parse(rawData);
      if (candidate && typeof candidate === 'object') {
        parsed = candidate as Record<string, unknown>;
      }
    } catch {
      // 畸形 JSON 帧安全处理：done 与 error 帧必须安全结束加载态！
      if (eventName === 'done') {
        finishOnce();
        return;
      }
      if (eventName === 'error') {
        const readable =
          rawData.length < 120 && !rawData.startsWith('{')
            ? rawData
            : '检索流返回异常帧，已安全结束';
        reportErrorOnce(readable);
        finishOnce();
        return;
      }
      return;
    }

    if (!parsed) {
      if (eventName === 'done') finishOnce();
      if (eventName === 'error') {
        reportErrorOnce('检索流响应异常');
        finishOnce();
      }
      return;
    }

    const effectiveType = String(
      eventName !== 'message' ? eventName : (parsed.type ?? parsed.event ?? 'message')
    ).toLowerCase();

    if (parsed.stats) {
      latestStats = normalizeSearchStats(parsed.stats);
      if (latestStats.warnings && latestStats.warnings.length > 0) {
        for (const w of latestStats.warnings) {
          handlers.onWarning?.(w);
        }
      }
    }

    if (typeof parsed.warning === 'string' && parsed.warning.trim()) {
      handlers.onWarning?.(sanitizeUserMessage(parsed.warning));
    }

    if (Array.isArray(parsed.items)) {
      const normalized = parsed.items.map((it) =>
        normalizeResource(it as Partial<Resource> & Record<string, unknown>)
      );
      const shouldReplace = Boolean(
        parsed.replace ??
          parsed.full ??
          (effectiveType === 'snapshot' || effectiveType === 'done')
      );
      handlers.onItems?.(normalized, shouldReplace, latestStats);
    }

    if (effectiveType === 'progress' || effectiveType === 'phase' || parsed.phase) {
      const msg = String(parsed.message ?? parsed.phase ?? '').trim();
      if (msg) {
        handlers.onProgress?.(sanitizeUserMessage(msg));
      } else if (
        latestStats?.sources_total &&
        latestStats.sources_done !== undefined
      ) {
        handlers.onProgress?.(
          `正在并发检索多路聚合源 (${latestStats.sources_done}/${latestStats.sources_total})…`
        );
      }
    } else if (
      typeof parsed.message === 'string' &&
      parsed.message.trim() &&
      effectiveType !== 'error'
    ) {
      handlers.onProgress?.(sanitizeUserMessage(parsed.message));
    }

    if (effectiveType === 'error' || (typeof parsed.error === 'string' && parsed.error)) {
      const errMsg = String(
        parsed.error ?? parsed.message ?? '部分上游检索源暂时不可用'
      );
      reportErrorOnce(errMsg);
      if (effectiveType === 'error') {
        finishOnce(latestStats);
        return;
      }
    }

    if (effectiveType === 'done') {
      finishOnce(latestStats);
    }
  };

  let resp: Response;
  try {
    resp = await fetch(`/api/v1/search/stream?${qs.toString()}`, {
      method: 'GET',
      headers: {
        Accept: 'text/event-stream',
      },
      signal: params.signal,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return;
    }
    reportErrorOnce('实时检索连接中断，请检查网络或重试');
    finishOnce();
    return;
  }

  if (!resp.ok) {
    reportErrorOnce(`检索接口返回异常状态 (HTTP ${resp.status})`);
    finishOnce();
    return;
  }

  let currentEvent = '';
  let currentDataLines: string[] = [];
  let lineBuffer = '';

  const consumeChunkText = (chunk: string, isFinal: boolean) => {
    lineBuffer += chunk;
    let newlineIdx = lineBuffer.indexOf('\n');
    while (newlineIdx >= 0) {
      let line = lineBuffer.slice(0, newlineIdx);
      lineBuffer = lineBuffer.slice(newlineIdx + 1);
      if (line.endsWith('\r')) {
        line = line.slice(0, -1);
      }

      if (line === '') {
        if (currentEvent || currentDataLines.length > 0) {
          processFrame(currentEvent, currentDataLines);
          currentEvent = '';
          currentDataLines = [];
        }
      } else if (line.startsWith(':')) {
        // SSE 心跳注释行忽略
      } else if (line.startsWith('event:')) {
        currentEvent = line.slice(6).trim();
      } else if (line.startsWith('data:')) {
        const payload = line.slice(5);
        currentDataLines.push(payload.startsWith(' ') ? payload.slice(1) : payload);
      }

      newlineIdx = lineBuffer.indexOf('\n');
    }

    if (isFinal) {
      const tail = lineBuffer.replace(/\r$/, '');
      lineBuffer = '';
      if (tail) {
        if (tail.startsWith('event:')) {
          currentEvent = tail.slice(6).trim();
        } else if (tail.startsWith('data:')) {
          const payload = tail.slice(5);
          currentDataLines.push(payload.startsWith(' ') ? payload.slice(1) : payload);
        }
      }
      if (currentEvent || currentDataLines.length > 0) {
        processFrame(currentEvent, currentDataLines);
        currentEvent = '';
        currentDataLines = [];
      }
    }
  };

  try {
    if (resp.body && typeof resp.body.getReader === 'function') {
      const reader = resp.body.getReader();
      const decoder = new TextDecoder('utf-8');
      while (!finished) {
        const { done, value } = await reader.read();
        if (done) {
          const rest = decoder.decode();
          consumeChunkText(rest, true);
          break;
        }
        const textChunk = decoder.decode(value, { stream: true });
        consumeChunkText(textChunk, false);
      }
      if (!finished) {
        try {
          await reader.cancel();
        } catch {
          // ignore
        }
      }
    } else {
      const fullText = await resp.text();
      consumeChunkText(fullText, true);
    }
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return;
    }
    reportErrorOnce('读取检索流时连接中断');
  } finally {
    if (!params.signal?.aborted) {
      finishOnce();
    }
  }
}

export type { StreamEvent };

// 9. Resource Detail
export async function getResourceDetail(
  id: string,
  keyword?: string,
  signal?: AbortSignal
): Promise<ResourceDetailResponse> {
  const qs = new URLSearchParams();
  if (keyword && keyword.trim()) {
    qs.set('keyword', keyword.trim());
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : '';
  const raw = await requestJson<Record<string, unknown>>(
    `/api/v1/resources/${encodeURIComponent(id)}${suffix}`,
    { signal }
  );

  const resource = normalizeResource(
    (raw.resource || {}) as Partial<Resource> & Record<string, unknown>
  );

  let savedInfo: SavedResource | null = null;
  if (raw.saved_info && typeof raw.saved_info === 'object') {
    const si = raw.saved_info as Record<string, unknown>;
    savedInfo = {
      resource_id: String(si.resource_id ?? resource.id),
      tags: Array.isArray(si.tags) ? (si.tags as string[]) : [],
      note: String(si.note ?? ''),
      updated_at: Number(si.updated_at ?? 0) || 0,
    };
  }

  const related = Array.isArray(raw.related)
    ? raw.related.map((it) =>
        normalizeResource(it as Partial<Resource> & Record<string, unknown>)
      )
    : [];

  return {
    resource,
    saved_info: savedInfo,
    related,
  };
}

// 10. Check Resources Validity
export async function checkResources(
  ids: string[],
  passcode?: string
): Promise<{ results: CheckOutcome[] }> {
  const payload: { ids: string[]; passcode?: string } = { ids };
  if (passcode !== undefined && passcode.trim() !== '') {
    payload.passcode = passcode.trim();
  }
  const raw = await requestJson<{ results?: unknown[] }>(
    '/api/v1/resources/check',
    {
      method: 'POST',
      body: JSON.stringify(payload),
    }
  );
  const results: CheckOutcome[] = Array.isArray(raw.results)
    ? raw.results.map((r) => {
        const rec = (r || {}) as Record<string, unknown>;
        return {
          id: String(rec.id ?? rec.resource_id ?? ''),
          status:
            normalizeCheckStatusValue(rec.status ?? rec.check_status) ||
            'unknown',
          summary: sanitizeUserMessage(
            String(rec.summary ?? rec.check_summary ?? rec.message ?? '')
          ),
          checked_at:
            typeof rec.checked_at === 'number' ? rec.checked_at : undefined,
        };
      })
    : [];
  return { results };
}

// 11. Resource File Tree
export async function getResourceFiles(
  id: string,
  options?: { passcode?: string; refresh?: boolean }
): Promise<ResourceFilesResponse> {
  const qs = new URLSearchParams();
  if (options?.passcode && options.passcode.trim()) {
    qs.set('passcode', options.passcode.trim());
  }
  if (options?.refresh) {
    qs.set('refresh', 'true');
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : '';
  const raw = await requestJson<Record<string, unknown>>(
    `/api/v1/resources/${encodeURIComponent(id)}/files${suffix}`
  );
  return {
    supported: Boolean(raw.supported),
    message: sanitizeUserMessage(String(raw.message ?? '')),
    files: Array.isArray(raw.files) ? (raw.files as FileNode[]) : [],
  };
}

// 12-14. Library Watchlist & Watch Stats
export async function getWatchStats(
  year = 'all'
): Promise<WatchStats> {
  const qs = new URLSearchParams();
  if (year && year !== 'all') {
    qs.set('year', year);
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : '';
  return requestJson<WatchStats>(`/api/v1/library/stats${suffix}`);
}

export async function getWatchlist(
  status: 'all' | 'want' | 'watching' | 'watched' = 'all'
): Promise<{ items: WatchlistItem[] }> {
  const qs = new URLSearchParams({ status });
  const raw = await requestJson<{ items?: WatchlistItem[] }>(
    `/api/v1/library/watchlist?${qs.toString()}`
  );
  return { items: Array.isArray(raw.items) ? raw.items : [] };
}

export async function saveWatchlistItem(
  item: WatchlistItem
): Promise<{ item: WatchlistItem }> {
  const cleanPayload: WatchlistItem = {
    ...item,
    poster_url: stripImageProxyUrl(item.poster_url),
  };
  return requestJson<{ item: WatchlistItem }>('/api/v1/library/watchlist', {
    method: 'POST',
    body: JSON.stringify(cleanPayload),
  });
}

export async function deleteWatchlistItem(
  source: string,
  mediaId: string
): Promise<{ ok: boolean }> {
  const qs = new URLSearchParams({
    source,
    media_id: mediaId,
  });
  return requestJson<{ ok: boolean }>(
    `/api/v1/library/watchlist?${qs.toString()}`,
    { method: 'DELETE' }
  );
}

// 15-17. Library Saved Resources
export async function getSavedResources(): Promise<{ items: SavedResource[] }> {
  const raw = await requestJson<{ items?: SavedResource[] }>(
    '/api/v1/library/saved'
  );
  const items = Array.isArray(raw.items)
    ? raw.items.map((s) => ({
        ...s,
        tags: Array.isArray(s.tags) ? s.tags : [],
        note: s.note || '',
        resource: s.resource
          ? normalizeResource(
              s.resource as unknown as Partial<Resource> & Record<string, unknown>
            )
          : undefined,
      }))
    : [];
  return { items };
}

export async function saveResourceBookmark(payload: {
  resource_id: string;
  tags: string[];
  note: string;
}): Promise<{ item: SavedResource }> {
  return requestJson<{ item: SavedResource }>('/api/v1/library/saved', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function deleteSavedResource(id: string): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/library/saved/${encodeURIComponent(id)}`,
    { method: 'DELETE' }
  );
}

// 18-19. Library History
export async function getSearchHistory(
  limit = 30
): Promise<{ items: SearchHistoryItem[] }> {
  const raw = await requestJson<{ items?: SearchHistoryItem[] }>(
    `/api/v1/library/history?limit=${limit}`
  );
  return { items: Array.isArray(raw.items) ? raw.items : [] };
}

export async function deleteSearchHistory(options: {
  keyword?: string;
  all?: boolean;
}): Promise<{ ok: boolean }> {
  const qs = new URLSearchParams();
  if (options.keyword) qs.set('keyword', options.keyword);
  if (options.all) qs.set('all', 'true');
  return requestJson<{ ok: boolean }>(
    `/api/v1/library/history?${qs.toString()}`,
    { method: 'DELETE' }
  );
}

// 20-23. Library Wishes
export async function getWishes(): Promise<{ items: WishItem[] }> {
  const raw = await requestJson<{ items?: WishItem[] }>('/api/v1/library/wishes');
  return { items: Array.isArray(raw.items) ? raw.items : [] };
}

export async function createWish(payload: {
  title: string;
  note: string;
}): Promise<{ item: WishItem }> {
  return requestJson<{ item: WishItem }>('/api/v1/library/wishes', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function updateWishStatus(
  id: number,
  status: 'pending' | 'found'
): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/library/wishes/${encodeURIComponent(String(id))}`,
    {
      method: 'PATCH',
      body: JSON.stringify({ status }),
    }
  );
}

export async function deleteWish(id: number): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>(
    `/api/v1/library/wishes/${encodeURIComponent(String(id))}`,
    { method: 'DELETE' }
  );
}

// 24-30. Settings, Diagnostics, Cache & Backup
export async function getSettings(): Promise<SettingsResponse> {
  const raw = await requestJson<SettingsResponse>('/api/v1/settings');
  return {
    ...raw,
    settings: {
      ...raw.settings,
      telegram_channels: Array.isArray(raw.settings?.telegram_channels)
        ? raw.settings.telegram_channels
        : [],
      external_pansou: raw.settings?.external_pansou ?? {
        enabled: false,
        base_url: '',
      },
      custom_webhook: raw.settings?.custom_webhook ?? {
        enabled: false,
        name: '',
        url_template: '',
      },
    },
  };
}

export async function updateSettings(
  settings: AppSettings
): Promise<SettingsResponse> {
  return requestJson<SettingsResponse>('/api/v1/settings', {
    method: 'PUT',
    body: JSON.stringify(settings),
  });
}

export async function diagnoseNetwork(payload: {
  proxy_url?: string;
}): Promise<DiagnosticsReport> {
  return requestJson<DiagnosticsReport>('/api/v1/settings/diagnose', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function testTelegramChannel(payload: {
  channel_id: string;
  proxy_url?: string;
}): Promise<RouteProbeResult> {
  return requestJson<RouteProbeResult>('/api/v1/settings/test-channel', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function clearServerCache(): Promise<{ ok: boolean }> {
  return requestJson<{ ok: boolean }>('/api/v1/settings/clear-cache', {
    method: 'POST',
  });
}

export async function downloadBackupFile(): Promise<void> {
  const resp = await fetch('/api/v1/settings/backup', {
    method: 'GET',
    headers: { Accept: 'application/json' },
  });
  if (!resp.ok) {
    throw new ApiError(`导出备份失败 (HTTP ${resp.status})`, resp.status);
  }
  const blob = await resp.blob();
  const disposition = resp.headers.get('Content-Disposition') || '';
  const match = disposition.match(/filename="?([^";]+)"?/i);
  const datePart = new Date().toISOString().slice(0, 10);
  const filename = match?.[1] || `reelpan-backup-${datePart}.json`;

  const objectUrl = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = objectUrl;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
}

export async function restoreBackupJson(
  rawJsonText: string,
  replace: boolean
): Promise<{ ok: boolean; imported: Record<string, number> }> {
  const check = validateBackupJsonText(rawJsonText, replace);
  if (!check.ok) {
    throw new ApiError(check.error, 400);
  }
  return requestJson<{ ok: boolean; imported: Record<string, number> }>(
    `/api/v1/settings/restore?replace=${replace ? 'true' : 'false'}`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: rawJsonText,
    }
  );
}
