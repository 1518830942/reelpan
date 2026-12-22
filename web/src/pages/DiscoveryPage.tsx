import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowLeftRight,
  BookmarkCheck,
  Loader2,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Star,
} from 'lucide-react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  getDiscoveryCatalog,
  getDiscoveryItems,
  getWatchlist,
} from '../api';
import { MediaDrawer, type MediaDrawerTarget } from '../components/MediaDrawer';
import { PosterImage } from '../components/PosterImage';
import type {
  CatalogCategory,
  DiscoverItem,
  WatchlistItem,
} from '../types';
import {
  DEFAULT_GENRES,
  DEFAULT_REGIONS,
  DEFAULT_SORTS,
  DEFAULT_YEARS,
  FALLBACK_CATALOG_CATEGORIES,
} from '../utils/catalogFallback';

export default function DiscoveryPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();

  const [categories, setCategories] = useState<CatalogCategory[]>(
    FALLBACK_CATALOG_CATEGORIES
  );
  const [defaultHideUnrated, setDefaultHideUnrated] = useState(false);
  const [catalogLoaded, setCatalogLoaded] = useState(false);

  const [items, setItems] = useState<DiscoverItem[]>([]);
  const [nextStart, setNextStart] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [warning, setWarning] = useState('');
  const [refreshNonce, setRefreshNonce] = useState(0);

  const [watchlistMap, setWatchlistMap] = useState<Map<string, WatchlistItem>>(
    new Map()
  );
  const [drawerTarget, setDrawerTarget] = useState<MediaDrawerTarget | null>(
    null
  );

  // 加载服务端榜单目录配置
  useEffect(() => {
    let cancelled = false;
    getDiscoveryCatalog()
      .then((res) => {
        if (cancelled) return;
        if (res.categories.length > 0) {
          setCategories(res.categories);
        }
        setDefaultHideUnrated(res.default_hide_unrated);
      })
      .catch(() => {})
      .finally(() => {
        if (!cancelled) {
          setCatalogLoaded(true);
        }
      });

    getWatchlist('all')
      .then((res) => {
        if (cancelled) return;
        const map = new Map<string, WatchlistItem>();
        for (const w of res.items) {
          map.set(`${w.source}:${w.media_id}`, w);
        }
        setWatchlistMap(map);
      })
      .catch(() => {});

    return () => {
      cancelled = true;
    };
  }, []);

  // 从 URL 读取当前筛选状态（与 URL 双向同步，刷新不丢；旧版 movie_weekly 自动平滑升级到电影周期榜·周榜）
  const rawMainParam = searchParams.get('main') || '';
  const activeMain =
    rawMainParam === 'movie_weekly' &&
    categories.some((c) => c.id === 'movie_period_rank')
      ? 'movie_period_rank'
      : rawMainParam || categories[0]?.id || 'movie_period_rank';
  const activeCategory = useMemo(
    () =>
      categories.find((c) => c.id === activeMain) ||
      categories[0] ||
      FALLBACK_CATALOG_CATEGORIES[0],
    [categories, activeMain]
  );

  const mainTabListRef = useRef<HTMLDivElement | null>(null);
  const subTagListRef = useRef<HTMLDivElement | null>(null);

  const rawTag = searchParams.get('tag') || '';
  const activeTag = useMemo(() => {
    if (rawTag && activeCategory.tags.some((t) => t.id === rawTag)) {
      return rawTag;
    }
    return (
      activeCategory.default_tag ||
      (activeCategory.tags[0] ? activeCategory.tags[0].id : '')
    );
  }, [rawTag, activeCategory]);

  // 手机端横向滚动栏自动将当前激活的榜单/子标签滚入视野中央
  useEffect(() => {
    const activeTabEl = mainTabListRef.current?.querySelector(
      '[aria-selected="true"]'
    ) as HTMLElement | null;
    if (activeTabEl && typeof activeTabEl.scrollIntoView === 'function') {
      activeTabEl.scrollIntoView({ block: 'nearest', inline: 'center' });
    }
  }, [activeCategory.id]);

  useEffect(() => {
    const activeSubEl = subTagListRef.current?.querySelector(
      '[aria-pressed="true"]'
    ) as HTMLElement | null;
    if (activeSubEl && typeof activeSubEl.scrollIntoView === 'function') {
      activeSubEl.scrollIntoView({ block: 'nearest', inline: 'center' });
    }
  }, [activeCategory.id, activeTag]);
  const activeGenre = searchParams.get('genre') || '全部';
  const activeRegion = searchParams.get('region') || '全部';
  const activeYear = searchParams.get('year') || '全部';
  const activeSort = searchParams.get('sort') || 'T';
  const hideUnratedParam = searchParams.get('hide_unrated');
  const activeHideUnrated =
    hideUnratedParam !== null
      ? hideUnratedParam === 'true' || hideUnratedParam === '1'
      : defaultHideUnrated;

  const updateParams = useCallback(
    (patch: Record<string, string | null>, resetSubFilters = false) => {
      const next = new URLSearchParams(
        resetSubFilters ? {} : searchParams.toString()
      );
      for (const [k, v] of Object.entries(patch)) {
        if (!v || v === '全部') {
          next.delete(k);
        } else {
          next.set(k, v);
        }
      }
      setSearchParams(next, { replace: false });
    },
    [searchParams, setSearchParams]
  );

  // 拉取首屏榜单数据
  useEffect(() => {
    if (!catalogLoaded) return;
    const controller = new AbortController();
    setLoading(true);
    setWarning('');

    getDiscoveryItems(
      {
        main: activeCategory.id,
        tag: activeTag || undefined,
        genre: activeCategory.supports_filters ? activeGenre : undefined,
        region: activeCategory.supports_filters ? activeRegion : undefined,
        year: activeCategory.supports_filters ? activeYear : undefined,
        sort: activeCategory.supports_filters ? activeSort : undefined,
        start: 0,
        limit: 24,
        hide_unrated: activeHideUnrated,
        refresh: refreshNonce > 0,
      },
      controller.signal
    )
      .then((page) => {
        setItems(page.items);
        setNextStart(page.next_start);
        setHasMore(page.has_more);
        setWarning(page.warning || '');
      })
      .catch((err) => {
        if (controller.signal.aborted) return;
        setItems([]);
        setHasMore(false);
        setWarning(err instanceof Error ? err.message : '加载榜单失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoading(false);
        }
      });

    return () => {
      controller.abort();
    };
  }, [
    catalogLoaded,
    activeCategory.id,
    activeCategory.supports_filters,
    activeTag,
    activeGenre,
    activeRegion,
    activeYear,
    activeSort,
    activeHideUnrated,
    refreshNonce,
  ]);

  const handleLoadMore = async () => {
    if (loadingMore || !hasMore) return;
    setLoadingMore(true);
    try {
      const page = await getDiscoveryItems({
        main: activeCategory.id,
        tag: activeTag || undefined,
        genre: activeCategory.supports_filters ? activeGenre : undefined,
        region: activeCategory.supports_filters ? activeRegion : undefined,
        year: activeCategory.supports_filters ? activeYear : undefined,
        sort: activeCategory.supports_filters ? activeSort : undefined,
        start: nextStart,
        limit: 24,
        hide_unrated: activeHideUnrated,
      });

      setItems((prev) => {
        const seen = new Set(prev.map((p) => `${p.source}:${p.id}`));
        const merged = [...prev];
        for (const it of page.items) {
          const key = `${it.source}:${it.id}`;
          if (!seen.has(key)) {
            seen.add(key);
            merged.push(it);
          }
        }
        return merged;
      });
      setNextStart(page.next_start);
      setHasMore(page.has_more);
    } catch (err) {
      setWarning(err instanceof Error ? err.message : '加载更多失败');
    } finally {
      setLoadingMore(false);
    }
  };

  const handleDirectSearch = (item: DiscoverItem) => {
    const aliasSet = new Set<string>();
    if (item.original_title && item.original_title.trim() !== item.title.trim()) {
      aliasSet.add(item.original_title.trim());
    }
    if (item.aliases) {
      for (const a of item.aliases) {
        if (a && a.trim() && a.trim() !== item.title.trim()) {
          aliasSet.add(a.trim());
        }
      }
    }
    const qs = new URLSearchParams();
    qs.set('q', item.title);
    if (aliasSet.size > 0) {
      qs.set('aliases', [...aliasSet].slice(0, 4).join(','));
    }
    navigate(`/search?${qs.toString()}`);
  };

  const handleWatchlistUpdated = (
    updated: WatchlistItem | null,
    mediaId: string,
    source: string
  ) => {
    setWatchlistMap((prev) => {
      const next = new Map(prev);
      const key = `${source}:${mediaId}`;
      if (updated) {
        next.set(key, updated);
      } else {
        next.delete(key);
      }
      return next;
    });
  };

  const genreOptions = activeCategory.genres?.length
    ? activeCategory.genres
    : DEFAULT_GENRES;
  const regionOptions = activeCategory.regions?.length
    ? activeCategory.regions
    : DEFAULT_REGIONS;
  const yearOptions = activeCategory.years?.length
    ? activeCategory.years
    : DEFAULT_YEARS;
  const sortOptions = activeCategory.sorts?.length
    ? activeCategory.sorts
    : DEFAULT_SORTS;

  // 电影 ⇄ 剧集同维度榜单快捷互切（例如「电影半年榜 ⇄ 剧集半年榜」「电影悬疑榜 ⇄ 剧集悬疑榜」）
  const peerRankSwitch = useMemo(() => {
    let targetId = '';
    let buttonText = '';
    if (activeCategory.id === 'movie_period_rank') {
      targetId = 'tv_period_rank';
      buttonText = `切到剧集 · ${activeTag}`;
    } else if (activeCategory.id === 'tv_period_rank') {
      targetId = 'movie_period_rank';
      buttonText = `切到电影 · ${activeTag}`;
    } else if (activeCategory.id === 'movie_genre_rank') {
      targetId = 'tv_genre_rank';
      buttonText = '切到剧集类型榜';
    } else if (activeCategory.id === 'tv_genre_rank') {
      targetId = 'movie_genre_rank';
      buttonText = '切到电影类型榜';
    }
    if (!targetId) return null;
    const peerCat = categories.find((c) => c.id === targetId);
    if (!peerCat) return null;
    const keepTag = peerCat.tags.some((t) => t.id === activeTag)
      ? activeTag
      : peerCat.default_tag || peerCat.tags[0]?.id || null;
    return { targetId, keepTag, buttonText };
  }, [activeCategory.id, activeTag, categories]);

  const subTagPrefix =
    activeCategory.id === 'movie_period_rank' ||
    activeCategory.id === 'tv_period_rank'
      ? '周期：'
      : activeCategory.id === 'movie_genre_rank' ||
          activeCategory.id === 'tv_genre_rank'
        ? '类型：'
        : '分类：';

  return (
    <div className="mx-auto max-w-7xl space-y-5 px-3.5 py-6 sm:px-6">
      {/* 标题栏 */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold tracking-tight text-slate-900 sm:text-2xl dark:text-slate-100">
            片库发现
          </h1>
          <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
            周期榜（周/月/半年/年）、豆瓣分类 Top 排行与新番日历 · 点卡片看详情一键标「已看」，点左上角放大镜直接搜盘
          </p>
        </div>

        <div className="flex items-center gap-2.5">
          <label className="inline-flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300">
            <input
              type="checkbox"
              checked={activeHideUnrated}
              onChange={(e) =>
                updateParams({
                  hide_unrated: e.target.checked ? 'true' : 'false',
                })
              }
              className="h-4 w-4 rounded border-slate-300 text-base text-brand-600 focus:ring-brand-500"
            />
            <span>隐藏无评分/待播</span>
          </label>

          <button
            type="button"
            onClick={() => setRefreshNonce((n) => n + 1)}
            disabled={loading}
            title="强制刷新当前榜单"
            className="inline-flex h-8 items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-50 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300 dark:hover:bg-slate-800"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>刷新榜单</span>
          </button>
        </div>
      </div>

      {/* 14 大主榜单切换面板（手机端单行顺滑横滑不堆叠，桌面端自动折行全览） */}
      <div className="rounded-2xl border border-slate-200/90 bg-white p-3.5 shadow-sm space-y-2.5 dark:border-slate-800 dark:bg-[#141821]">
        <div
          ref={mainTabListRef}
          role="tablist"
          aria-label="发现主榜单"
          className="no-scrollbar -mx-1 flex flex-nowrap gap-1.5 overflow-x-auto px-1 pb-0.5 sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0"
        >
          {categories.map((cat) => {
            const active = cat.id === activeCategory.id;
            return (
              <button
                key={cat.id}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() =>
                  updateParams(
                    {
                      main: cat.id,
                      hide_unrated:
                        hideUnratedParam !== null ? hideUnratedParam : null,
                    },
                    true
                  )
                }
                className={`shrink-0 rounded-xl px-3 py-1.5 text-xs font-semibold transition-all sm:text-sm ${
                  active
                    ? 'bg-brand-600 text-white shadow-sm'
                    : 'bg-slate-100/80 text-slate-700 hover:bg-slate-200/70 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-700/80'
                }`}
              >
                {cat.label}
              </button>
            );
          })}
        </div>

        {/* 子标签切换（周期：周/月/半年/年；类型：科幻/悬疑/喜剧…；或地区分类） */}
        {activeCategory.tags.length > 1 || peerRankSwitch ? (
          <div className="flex flex-col gap-2 border-t border-slate-100 pt-2.5 sm:flex-row sm:items-center sm:justify-between dark:border-slate-800/80">
            {activeCategory.tags.length > 0 ? (
              <div
                ref={subTagListRef}
                className="no-scrollbar -mx-1 flex min-w-0 flex-1 flex-nowrap items-center gap-1.5 overflow-x-auto px-1 pb-0.5 sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0"
              >
                <span className="mr-0.5 shrink-0 text-xs font-medium text-slate-400">
                  {subTagPrefix}
                </span>
                {activeCategory.tags.map((sub) => {
                  const selected = sub.id === activeTag;
                  return (
                    <button
                      key={sub.id}
                      type="button"
                      aria-pressed={selected}
                      onClick={() => updateParams({ tag: sub.id })}
                      className={`shrink-0 rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                        selected
                          ? 'bg-brand-50 text-brand-700 ring-1 ring-brand-500/30 dark:bg-brand-500/15 dark:text-brand-300'
                          : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'
                      }`}
                    >
                      {sub.label}
                    </button>
                  );
                })}
              </div>
            ) : null}

            {peerRankSwitch ? (
              <button
                type="button"
                onClick={() =>
                  updateParams(
                    {
                      main: peerRankSwitch.targetId,
                      tag: peerRankSwitch.keepTag,
                      hide_unrated:
                        hideUnratedParam !== null ? hideUnratedParam : null,
                    },
                    true
                  )
                }
                className="inline-flex shrink-0 self-start items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-semibold text-slate-700 transition-colors hover:border-brand-300 hover:bg-brand-50 hover:text-brand-700 sm:self-auto dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-200 dark:hover:border-brand-500/40 dark:hover:text-brand-300"
              >
                <ArrowLeftRight className="h-3 w-3" />
                <span>{peerRankSwitch.buttonText}</span>
              </button>
            ) : null}
          </div>
        ) : null}

        {/* 多维筛选器（所有 <select> 严格 text-base >= 16px 防 iOS 放大） */}
        {activeCategory.supports_filters ? (
          <div className="grid grid-cols-2 gap-2.5 border-t border-slate-100 pt-3 sm:grid-cols-4 dark:border-slate-800/80">
            <div className="min-w-0">
              <label
                htmlFor="filter-genre"
                className="mb-1 flex items-center gap-1 text-xs text-slate-500 dark:text-slate-400"
              >
                <SlidersHorizontal className="h-3 w-3" />
                类型
              </label>
              <select
                id="filter-genre"
                value={activeGenre}
                onChange={(e) => updateParams({ genre: e.target.value })}
                className="w-full rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-base text-slate-800 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              >
                {genreOptions.map((g) => (
                  <option key={g} value={g}>
                    {g === '全部' ? '全部类型' : g}
                  </option>
                ))}
              </select>
            </div>

            <div className="min-w-0">
              <label
                htmlFor="filter-region"
                className="mb-1 block text-xs text-slate-500 dark:text-slate-400"
              >
                地区
              </label>
              <select
                id="filter-region"
                value={activeRegion}
                onChange={(e) => updateParams({ region: e.target.value })}
                className="w-full rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-base text-slate-800 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              >
                {regionOptions.map((r) => (
                  <option key={r} value={r}>
                    {r === '全部' ? '全部地区' : r}
                  </option>
                ))}
              </select>
            </div>

            <div className="min-w-0">
              <label
                htmlFor="filter-year"
                className="mb-1 block text-xs text-slate-500 dark:text-slate-400"
              >
                年代
              </label>
              <select
                id="filter-year"
                value={activeYear}
                onChange={(e) => updateParams({ year: e.target.value })}
                className="w-full rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-base text-slate-800 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              >
                {yearOptions.map((y) => (
                  <option key={y} value={y}>
                    {y === '全部' ? '全部年份' : y}
                  </option>
                ))}
              </select>
            </div>

            <div className="min-w-0">
              <label
                htmlFor="filter-sort"
                className="mb-1 block text-xs text-slate-500 dark:text-slate-400"
              >
                排序方式
              </label>
              <select
                id="filter-sort"
                value={activeSort}
                onChange={(e) => updateParams({ sort: e.target.value })}
                className="w-full rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-base text-slate-800 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              >
                {sortOptions.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.label}
                  </option>
                ))}
              </select>
            </div>
          </div>
        ) : null}
      </div>

      {warning ? (
        <div className="flex items-center justify-between gap-2 rounded-xl border border-amber-200 bg-amber-50 px-3.5 py-2.5 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
          <span className="flex items-center gap-2 min-w-0 break-words">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            {warning}
          </span>
          <button
            type="button"
            onClick={() => setRefreshNonce((n) => n + 1)}
            className="shrink-0 font-semibold underline"
          >
            重试
          </button>
        </div>
      ) : null}

      {/* 影片海报网格 */}
      {loading ? (
        <div className="grid grid-cols-2 gap-3.5 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6">
          {Array.from({ length: 12 }).map((_, idx) => (
            <div key={idx} className="space-y-2">
              <div className="aspect-[2/3] w-full animate-pulse rounded-xl bg-slate-200/80 dark:bg-slate-800/80" />
              <div className="h-4 w-3/4 animate-pulse rounded bg-slate-200/80 dark:bg-slate-800/80" />
            </div>
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-200 bg-white py-14 text-center dark:border-slate-800 dark:bg-[#141821]">
          <p className="text-sm font-medium text-slate-700 dark:text-slate-300">
            当前筛选条件下暂无影视条目
          </p>
          <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
            可尝试放宽类型/年份筛选，或取消「隐藏无评分/待播」
          </p>
        </div>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-3.5 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6">
            {items.map((item) => {
              const mediaKey = `${item.source}:${item.id}`;
              const watchedInfo = watchlistMap.get(mediaKey);
              return (
                <div
                  key={mediaKey}
                  className="group relative flex min-w-0 flex-col"
                >
                  <div
                    role="button"
                    tabIndex={0}
                    onClick={() => setDrawerTarget(item)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        setDrawerTarget(item);
                      }
                    }}
                    className="cursor-pointer min-w-0"
                  >
                    <div className="relative aspect-[2/3] w-full overflow-hidden rounded-xl border border-slate-200/80 bg-slate-100 shadow-sm transition-shadow group-hover:shadow-md dark:border-slate-800 dark:bg-slate-900">
                      <PosterImage
                        url={item.poster_url}
                        title={item.title}
                        year={item.year}
                        className="h-full w-full"
                        imgClassName="group-hover:scale-105"
                      />

                      {item.badge ? (
                        <span
                          className={`absolute right-1.5 top-1.5 max-w-[68%] truncate rounded-md px-1.5 py-0.5 text-[11px] backdrop-blur-sm ${
                            item.badge === 'TOP 1' ||
                            item.badge === 'TOP 2' ||
                            item.badge === 'TOP 3'
                              ? 'bg-amber-400 font-extrabold text-slate-950 shadow-sm ring-1 ring-amber-200/70'
                              : 'bg-slate-950/80 font-semibold text-amber-300'
                          }`}
                        >
                          {item.badge}
                        </span>
                      ) : null}

                      {watchedInfo ? (
                        <span
                          className={`absolute bottom-1.5 left-1.5 inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 text-[11px] font-semibold shadow-sm backdrop-blur-sm ${
                            watchedInfo.status === 'watched'
                              ? 'bg-emerald-600/95 text-white'
                              : watchedInfo.status === 'watching'
                                ? 'bg-amber-500/95 text-slate-950'
                                : 'bg-brand-600/95 text-white'
                          }`}
                        >
                          <BookmarkCheck className="h-3 w-3" />
                          {watchedInfo.status === 'watching'
                            ? '在看'
                            : watchedInfo.status === 'watched'
                              ? '已看'
                              : '想看'}
                        </span>
                      ) : null}

                      {item.rating && item.rating > 0 ? (
                        <span className="absolute bottom-1.5 right-1.5 inline-flex items-center gap-0.5 rounded-md border border-amber-400/30 bg-slate-950/85 px-1.5 py-0.5 text-xs font-bold text-amber-300 backdrop-blur-sm">
                          <Star className="h-3 w-3 fill-amber-400 text-amber-400" />
                          {item.rating.toFixed(1)}
                        </span>
                      ) : (
                        <span className="absolute bottom-1.5 right-1.5 rounded-md bg-slate-950/75 px-1.5 py-0.5 text-[11px] text-slate-300">
                          暂无评分
                        </span>
                      )}
                    </div>

                    <h2 className="mt-2 line-clamp-1 text-sm font-semibold text-slate-900 group-hover:text-brand-600 dark:text-slate-100 dark:group-hover:text-brand-400 break-words">
                      {item.title}
                    </h2>
                    <p className="mt-0.5 line-clamp-1 text-xs text-slate-500 dark:text-slate-400 break-words">
                      {(() => {
                        const sub = (item.episodes_info || item.subtitle || '').trim();
                        if (item.year && sub && !sub.startsWith(item.year)) {
                          return `${item.year} · ${sub}`;
                        }
                        return sub || item.year || '点击查看详情';
                      })()}
                    </p>
                  </div>

                  {/* 左上角一键直搜快捷按钮 */}
                  <button
                    type="button"
                    aria-label={`直接搜索 ${item.title} 网盘资源`}
                    title={`一键搜「${item.title}」网盘资源`}
                    onClick={(e) => {
                      e.stopPropagation();
                      handleDirectSearch(item);
                    }}
                    className="absolute left-1.5 top-1.5 inline-flex h-8 w-8 items-center justify-center rounded-lg border border-white/20 bg-slate-950/80 text-white shadow-sm backdrop-blur-sm transition-colors hover:bg-brand-600"
                  >
                    <Search className="h-4 w-4" />
                  </button>
                </div>
              );
            })}
          </div>

          {/* 真正的游标分页加载更多 */}
          <div className="flex justify-center pt-4">
            {hasMore ? (
              <button
                type="button"
                onClick={handleLoadMore}
                disabled={loadingMore}
                className="inline-flex items-center gap-2 rounded-2xl border border-slate-200 bg-white px-6 py-2.5 text-sm font-semibold text-slate-800 shadow-sm transition-colors hover:bg-slate-50 disabled:opacity-60 dark:border-slate-700 dark:bg-[#141821] dark:text-slate-100 dark:hover:bg-slate-800"
              >
                {loadingMore ? (
                  <>
                    <Loader2 className="h-4 w-4 animate-spin" />
                    <span>正在加载下一页…</span>
                  </>
                ) : (
                  <span>加载更多影片</span>
                )}
              </button>
            ) : (
              <span className="text-xs text-slate-400 dark:text-slate-500">
                已展示当前榜单全部 {items.length} 部影视
              </span>
            )}
          </div>
        </>
      )}

      <MediaDrawer
        target={drawerTarget}
        initialWatchItem={
          drawerTarget
            ? watchlistMap.get(
                `${drawerTarget.source}:${'id' in drawerTarget && drawerTarget.id ? drawerTarget.id : drawerTarget.media_id}`
              ) || null
            : null
        }
        onClose={() => setDrawerTarget(null)}
        onWatchlistUpdated={handleWatchlistUpdated}
      />
    </div>
  );
}
