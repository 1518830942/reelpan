import { useCallback, useEffect, useState } from 'react';
import {
  ArrowRight,
  BookmarkCheck,
  Compass,
  Flame,
  Plus,
  Search,
  Sparkles,
  Star,
  Trophy,
} from 'lucide-react';
import { Link, useNavigate } from 'react-router-dom';
import { getHotSearches, getWatchlist } from '../api';
import {
  MediaDrawer,
  type MediaDrawerTarget,
  WATCHLIST_UPDATED_EVENT,
} from '../components/MediaDrawer';
import { PosterImage } from '../components/PosterImage';
import { SearchBox } from '../components/SearchBox';
import { useUI } from '../context/UIContext';
import type { HotKeywordItem, WatchlistItem } from '../types';
import {
  CLASSIC_DOUBAN_SHORTCUTS,
  GENRE_RANK_SHORTCUTS,
  PERIOD_RANK_SHORTCUTS,
} from '../utils/catalogFallback';
import { formatWatchedDateFriendly } from '../utils/date';

const STATUS_BADGE: Record<string, { label: string; cls: string }> = {
  want: {
    label: '想看',
    cls: 'bg-brand-600/90 text-white',
  },
  watching: {
    label: '在看',
    cls: 'bg-amber-500/95 text-slate-950',
  },
  watched: {
    label: '已看',
    cls: 'bg-emerald-600/90 text-white',
  },
};

export default function HomePage() {
  const navigate = useNavigate();
  const { openLogWatchedModal } = useUI();
  const [hotWindow, setHotWindow] = useState<'realtime' | 'popular'>(
    'realtime'
  );
  const [hotItems, setHotItems] = useState<HotKeywordItem[]>([]);
  const [hotLoading, setHotLoading] = useState(true);

  const [watchlist, setWatchlist] = useState<WatchlistItem[]>([]);
  const [drawerTarget, setDrawerTarget] = useState<MediaDrawerTarget | null>(
    null
  );

  useEffect(() => {
    let cancelled = false;
    setHotLoading(true);
    getHotSearches(hotWindow, 12)
      .then((res) => {
        if (!cancelled) {
          setHotItems(res.items);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setHotItems([]);
        }
      })
      .finally(() => {
        if (!cancelled) {
          setHotLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [hotWindow]);

  const loadWatchlist = useCallback(() => {
    getWatchlist('all')
      .then((res) => {
        setWatchlist(res.items.slice(0, 12));
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    loadWatchlist();
    const onUpdated = () => loadWatchlist();
    window.addEventListener(WATCHLIST_UPDATED_EVENT, onUpdated);
    return () => window.removeEventListener(WATCHLIST_UPDATED_EVENT, onUpdated);
  }, [loadWatchlist]);

  const handleSubmitSearch = (keyword: string, aliases?: string[]) => {
    const qs = new URLSearchParams();
    qs.set('q', keyword);
    if (aliases && aliases.length > 0) {
      qs.set('aliases', aliases.join(','));
    }
    navigate(`/search?${qs.toString()}`);
  };

  const handleWatchlistUpdated = (
    updated: WatchlistItem | null,
    mediaId: string,
    source: string
  ) => {
    setWatchlist((prev) => {
      const rest = prev.filter(
        (w) => !(w.media_id === mediaId && w.source === source)
      );
      return updated ? [updated, ...rest] : rest;
    });
  };

  return (
    <div className="mx-auto max-w-5xl space-y-10 px-4 py-8 sm:px-6 sm:py-12">
      {/* 英雄主搜索区 */}
      <section className="mx-auto max-w-2xl text-center">
        <div className="inline-flex items-center gap-1.5 rounded-full border border-slate-200/90 bg-white px-3 py-1 text-xs font-medium text-slate-600 shadow-sm dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300">
          <Sparkles className="h-3.5 w-3.5 text-amber-500" />
          <span>多网盘直出原始链接 · 免中转零过期 · 9 大网盘实时验活</span>
        </div>

        <h1 className="mt-4 text-2xl font-extrabold tracking-tight text-slate-900 sm:text-4xl dark:text-slate-50">
          影盘 ReelPan
        </h1>
        <p className="mt-2 text-sm text-slate-600 sm:text-base dark:text-slate-400">
          一站发现豆瓣高分与冷门佳片，聚合百度、夸克、阿里、123、天翼、迅雷、115 等全网网盘资源
        </p>

        <div className="mt-6 text-left">
          <SearchBox
            size="lg"
            focusPriority={10}
            placeholder="搜索电影、剧集、动漫或拼音…"
            onSubmitSearch={handleSubmitSearch}
          />
        </div>
      </section>

      {/* 全网实时热点电影药丸（纯网络热度，不混入个人本地搜索历史） */}
      <section
        aria-labelledby="home-hot-heading"
        className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm sm:p-5 dark:border-slate-800 dark:bg-[#141821]"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2
            id="home-hot-heading"
            className="flex items-center gap-2 text-sm font-bold text-slate-900 dark:text-slate-100"
          >
            <Flame className="h-4 w-4 text-amber-500" />
            <span>全网热点电影</span>
          </h2>

          <div className="inline-flex rounded-xl border border-slate-200 bg-slate-50 p-0.5 dark:border-slate-800 dark:bg-slate-900">
            <button
              type="button"
              onClick={() => setHotWindow('realtime')}
              aria-pressed={hotWindow === 'realtime'}
              className={`rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                hotWindow === 'realtime'
                  ? 'bg-white text-slate-900 shadow-sm dark:bg-slate-800 dark:text-slate-100'
                  : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              实时热榜
            </button>
            <button
              type="button"
              onClick={() => setHotWindow('popular')}
              aria-pressed={hotWindow === 'popular'}
              className={`rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                hotWindow === 'popular'
                  ? 'bg-white text-slate-900 shadow-sm dark:bg-slate-800 dark:text-slate-100'
                  : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              近期热门
            </button>
          </div>
        </div>

        <div className="mt-3.5 flex flex-wrap gap-2">
          {hotLoading ? (
            Array.from({ length: 8 }).map((_, idx) => (
              <span
                key={idx}
                className="h-8 w-24 animate-pulse rounded-xl bg-slate-100 dark:bg-slate-800/80"
              />
            ))
          ) : hotItems.length > 0 ? (
            hotItems.map((item, idx) => (
              <Link
                key={item.keyword}
                to={`/search?q=${encodeURIComponent(item.keyword)}`}
                className="inline-flex max-w-full items-center gap-1.5 rounded-xl border border-slate-200/80 bg-slate-50/80 px-3 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:border-brand-300 hover:bg-brand-50 hover:text-brand-700 dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-200 dark:hover:border-brand-500/40 dark:hover:bg-brand-500/10 dark:hover:text-brand-300"
              >
                <span
                  className={`font-mono text-[11px] font-bold ${
                    idx < 3
                      ? 'text-amber-600 dark:text-amber-400'
                      : 'text-slate-400 dark:text-slate-500'
                  }`}
                >
                  {idx + 1}
                </span>
                <span className="truncate">{item.keyword}</span>
                {item.rating && item.rating > 0 ? (
                  <span className="shrink-0 font-mono text-[11px] font-semibold text-amber-600/90 dark:text-amber-400/90">
                    {item.rating.toFixed(1)}
                  </span>
                ) : null}
              </Link>
            ))
          ) : (
            <span className="text-xs text-slate-500 dark:text-slate-400">
              暂未获取到网络热点电影，可直接输入片名检索或前往「片库发现」挑片
            </span>
          )}
        </div>
      </section>

      {/* 周期口碑榜（周/月/半年/年）与豆瓣分类 Top 排行直达 */}
      <section
        aria-labelledby="home-ranks-heading"
        className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm sm:p-5 space-y-3.5 dark:border-slate-800 dark:bg-[#141821]"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2
            id="home-ranks-heading"
            className="flex items-center gap-2 text-sm font-bold text-slate-900 dark:text-slate-100"
          >
            <Trophy className="h-4 w-4 text-amber-500" />
            <span>周期榜与类型 Top 排行</span>
          </h2>
          <Link
            to="/discovery?main=movie_period_rank"
            className="inline-flex items-center gap-1 text-xs font-semibold text-brand-600 hover:text-brand-700 dark:text-brand-400 dark:hover:text-brand-300"
          >
            <span>进入完整排行</span>
            <ArrowRight className="h-3.5 w-3.5" />
          </Link>
        </div>

        <div className="space-y-2.5">
          <div className="no-scrollbar -mx-1 flex flex-nowrap items-center gap-1.5 overflow-x-auto px-1 pb-0.5 sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0">
            <span className="mr-0.5 shrink-0 text-xs font-medium text-slate-400">
              周期榜：
            </span>
            {PERIOD_RANK_SHORTCUTS.map((p) => (
              <Link
                key={`${p.main}:${p.tag}`}
                to={`/discovery?main=${encodeURIComponent(p.main)}&tag=${encodeURIComponent(p.tag)}`}
                className="shrink-0 rounded-xl border border-amber-200/80 bg-amber-50/70 px-2.5 py-1 text-xs font-semibold text-amber-900 transition-colors hover:border-amber-300 hover:bg-amber-100/80 dark:border-amber-500/25 dark:bg-amber-500/10 dark:text-amber-300 dark:hover:border-amber-400/40 dark:hover:bg-amber-500/20"
              >
                {p.label}
              </Link>
            ))}
          </div>

          <div className="no-scrollbar -mx-1 flex flex-nowrap items-center gap-1.5 overflow-x-auto border-t border-slate-100 px-1 pt-2.5 pb-0.5 sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0 dark:border-slate-800/80">
            <span className="mr-0.5 shrink-0 text-xs font-medium text-slate-400">
              类型榜：
            </span>
            {GENRE_RANK_SHORTCUTS.map((g) => (
              <Link
                key={`${g.main}:${g.tag}`}
                to={`/discovery?main=${encodeURIComponent(g.main)}&tag=${encodeURIComponent(g.tag)}`}
                className="shrink-0 rounded-xl border border-slate-200/80 bg-slate-50/80 px-2.5 py-1 text-xs font-medium text-slate-700 transition-colors hover:border-brand-300 hover:bg-brand-50 hover:text-brand-700 dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-200 dark:hover:border-brand-500/40 dark:hover:bg-brand-500/10 dark:hover:text-brand-300"
              >
                {g.label}
              </Link>
            ))}
          </div>
        </div>
      </section>

      {/* 6 大豆瓣经典排行直达药丸（含冷门佳片 movie_underrated） */}
      <section aria-labelledby="home-shortcuts-heading" className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h2
            id="home-shortcuts-heading"
            className="flex items-center gap-2 text-sm font-bold text-slate-900 dark:text-slate-100"
          >
            <Compass className="h-4 w-4 text-brand-600 dark:text-brand-400" />
            <span>经典豆瓣频道直达</span>
          </h2>
          <Link
            to="/discovery"
            className="inline-flex items-center gap-1 text-xs font-semibold text-brand-600 hover:text-brand-700 dark:text-brand-400 dark:hover:text-brand-300"
          >
            <span>查看全部 14 大榜单</span>
            <ArrowRight className="h-3.5 w-3.5" />
          </Link>
        </div>

        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
          {CLASSIC_DOUBAN_SHORTCUTS.map((sc) => (
            <Link
              key={sc.main}
              to={`/discovery?main=${encodeURIComponent(sc.main)}`}
              className="group flex min-w-0 flex-col justify-between rounded-2xl border border-slate-200/90 bg-white p-3.5 shadow-sm transition-all hover:border-brand-300 hover:shadow-sm dark:border-slate-800 dark:bg-[#141821] dark:hover:border-brand-500/40"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-sm font-bold text-slate-900 group-hover:text-brand-600 dark:text-slate-100 dark:group-hover:text-brand-400">
                  {sc.label}
                </span>
                <ArrowRight className="h-3.5 w-3.5 shrink-0 text-slate-400 transition-transform group-hover:translate-x-0.5 group-hover:text-brand-500" />
              </div>
              <p className="mt-1 line-clamp-1 text-xs text-slate-500 dark:text-slate-400">
                {sc.subtitle}
              </p>
            </Link>
          ))}
        </div>
      </section>

      {/* 我的观影与片单速览条 */}
      <section aria-labelledby="home-watchlist-heading" className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2
            id="home-watchlist-heading"
            className="flex items-center gap-2 text-sm font-bold text-slate-900 dark:text-slate-100"
          >
            <BookmarkCheck className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
            <span>我的观影与片单速览</span>
          </h2>
          <div className="flex items-center gap-3">
            <button
              type="button"
              onClick={() => openLogWatchedModal()}
              className="inline-flex items-center gap-1 rounded-lg border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-xs font-semibold text-emerald-700 hover:bg-emerald-100 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300"
            >
              <Plus className="h-3.5 w-3.5" />
              <span>记录看过</span>
            </button>
            <Link
              to="/me"
              className="inline-flex items-center gap-1 text-xs font-semibold text-brand-600 hover:text-brand-700 dark:text-brand-400 dark:hover:text-brand-300"
            >
              <span>观影统计与我的</span>
              <ArrowRight className="h-3.5 w-3.5" />
            </Link>
          </div>
        </div>

        {watchlist.length > 0 ? (
          <div className="no-scrollbar flex gap-3 overflow-x-auto pb-2">
            {watchlist.map((item) => {
              const st = STATUS_BADGE[item.status] || STATUS_BADGE.want;
              return (
                <div
                  key={`${item.source}-${item.media_id}`}
                  className="group relative w-32 shrink-0 sm:w-36"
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
                    className="cursor-pointer"
                  >
                    <div className="relative aspect-[2/3] w-full overflow-hidden rounded-xl border border-slate-200/80 shadow-sm dark:border-slate-800">
                      <PosterImage
                        url={item.poster_url}
                        title={item.title}
                        year={item.year}
                        className="h-full w-full"
                        imgClassName="group-hover:scale-105"
                      />
                      <span
                        className={`absolute right-1.5 top-1.5 rounded-md px-1.5 py-0.5 text-[11px] font-semibold shadow-sm ${st.cls}`}
                      >
                        {st.label}
                      </span>
                      {item.rating > 0 ? (
                        <span className="absolute bottom-1.5 right-1.5 inline-flex items-center gap-0.5 rounded-md bg-slate-950/80 px-1.5 py-0.5 text-[11px] font-bold text-amber-300 backdrop-blur-sm">
                          <Star className="h-2.5 w-2.5 fill-amber-400 text-amber-400" />
                          {item.rating.toFixed(1)}
                        </span>
                      ) : null}
                    </div>
                    <p className="mt-1.5 line-clamp-1 text-xs font-semibold text-slate-800 group-hover:text-brand-600 dark:text-slate-200 dark:group-hover:text-brand-400">
                      {item.title}
                    </p>
                    {item.status === 'watched' && item.watched_at ? (
                      <p className="mt-0.5 line-clamp-1 font-mono text-[11px] text-emerald-600 dark:text-emerald-400">
                        {formatWatchedDateFriendly(item.watched_at)}看过
                      </p>
                    ) : null}
                  </div>

                  <button
                    type="button"
                    aria-label={`直接搜 ${item.title} 网盘资源`}
                    title="直接搜网盘资源"
                    onClick={(e) => {
                      e.stopPropagation();
                      handleSubmitSearch(item.title, item.aliases);
                    }}
                    className="absolute left-1.5 top-1.5 inline-flex h-7 w-7 items-center justify-center rounded-lg bg-slate-950/75 text-white backdrop-blur-sm transition-colors hover:bg-brand-600"
                  >
                    <Search className="h-3.5 w-3.5" />
                  </button>
                </div>
              );
            })}
          </div>
        ) : (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-dashed border-slate-200 bg-white/60 px-4 py-4 dark:border-slate-800 dark:bg-[#141821]/60">
            <p className="text-xs text-slate-500 dark:text-slate-400">
              还没有观影记录。可以点「记录看过」快速记下最近看过的电影与日期，或去「片库发现」点开影片卡片标记想看/已看。
            </p>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => openLogWatchedModal()}
                className="rounded-xl bg-emerald-600 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-emerald-700"
              >
                + 记录看过
              </button>
              <Link
                to="/discovery"
                className="rounded-xl bg-slate-900 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-slate-800 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-white"
              >
                去逛逛片库
              </Link>
            </div>
          </div>
        )}
      </section>

      <MediaDrawer
        target={drawerTarget}
        initialWatchItem={
          drawerTarget && 'status' in drawerTarget ? drawerTarget : null
        }
        onClose={() => setDrawerTarget(null)}
        onWatchlistUpdated={handleWatchlistUpdated}
      />
    </div>
  );
}
