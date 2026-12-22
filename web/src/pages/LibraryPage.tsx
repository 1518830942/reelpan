import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  BarChart3,
  Bookmark,
  Calendar,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  ExternalLink,
  FileText,
  Film,
  Loader2,
  MessageSquarePlus,
  Plus,
  Search,
  Star,
  Tag,
  Trash2,
  User,
} from 'lucide-react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import {
  checkResources,
  createWish,
  deleteSavedResource,
  deleteSearchHistory,
  deleteWatchlistItem,
  deleteWish,
  getSavedResources,
  getSearchHistory,
  getWatchlist,
  getWatchStats,
  getWishes,
  saveWatchlistItem,
  updateWishStatus,
} from '../api';
import {
  MediaDrawer,
  WATCHLIST_UPDATED_EVENT,
  type MediaDrawerTarget,
} from '../components/MediaDrawer';
import { PosterImage } from '../components/PosterImage';
import { CheckStatusBadge } from '../components/ResourceCard';
import { WatchStatsPanel } from '../components/WatchStatsPanel';
import { WISH_CREATED_EVENT } from '../components/WishModal';
import { useToast } from '../context/ToastContext';
import { useUI } from '../context/UIContext';
import type {
  SavedResource,
  SearchHistoryItem,
  WatchlistItem,
  WatchStats,
  WatchStatus,
  WishItem,
} from '../types';
import { copyTextToClipboard, formatShareCopyText } from '../utils/clipboard';
import { formatWatchedDateFriendly, todayDateString } from '../utils/date';
import { formatBytes, getDriveMeta } from '../utils/drives';
import { isSafeShareUrl, openSafeExternalUrl } from '../utils/urlSafety';

type LibraryTab = 'stats' | 'watchlist' | 'saved' | 'history' | 'wishes';

const TABS: Array<{
  id: LibraryTab;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
}> = [
  { id: 'stats', label: '观影统计', icon: BarChart3 },
  { id: 'watchlist', label: '我的片单', icon: Film },
  { id: 'saved', label: '收藏资源', icon: Bookmark },
  { id: 'history', label: '搜索足迹', icon: Clock },
  { id: 'wishes', label: '求片清单', icon: MessageSquarePlus },
];

export default function LibraryPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const { showToast } = useToast();
  const { openLogWatchedModal } = useUI();

  const rawTab = searchParams.get('tab') as LibraryTab | null;
  const activeTab: LibraryTab =
    rawTab && ['stats', 'watchlist', 'saved', 'history', 'wishes'].includes(rawTab)
      ? rawTab
      : 'stats';

  // 0. Watch stats state
  const [statsYear, setStatsYear] = useState<string>('all');
  const [watchStats, setWatchStats] = useState<WatchStats | null>(null);
  const [statsLoading, setStatsLoading] = useState(false);

  // 1. Watchlist state
  const [watchFilter, setWatchFilter] = useState<'all' | WatchStatus>('all');
  const [watchlist, setWatchlist] = useState<WatchlistItem[]>([]);
  const [watchLoading, setWatchLoading] = useState(false);
  const [drawerTarget, setDrawerTarget] = useState<MediaDrawerTarget | null>(
    null
  );
  const noteTimersRef = useRef<Map<string, number>>(new Map());

  // 2. Saved resources state
  const [savedItems, setSavedItems] = useState<SavedResource[]>([]);
  const [savedLoading, setSavedLoading] = useState(false);
  const [selectedTag, setSelectedTag] = useState<string>('all');
  const [recheckingIds, setRecheckingIds] = useState<Set<string>>(new Set());

  // 3. Search history state
  const [historyItems, setHistoryItems] = useState<SearchHistoryItem[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);

  // 4. Wishes state
  const [wishes, setWishes] = useState<WishItem[]>([]);
  const [wishesLoading, setWishesLoading] = useState(false);
  const [newWishTitle, setNewWishTitle] = useState('');
  const [newWishNote, setNewWishNote] = useState('');
  const [addingWish, setAddingWish] = useState(false);
  const wishTitleInputRef = useRef<HTMLInputElement>(null);
  const wishComposingRef = useRef(false);

  const loadStats = useCallback(async (year: string) => {
    setStatsLoading(true);
    try {
      const res = await getWatchStats(year);
      setWatchStats(res);
    } catch (err) {
      showToast(err instanceof Error ? err.message : '加载观影统计失败', 'error');
    } finally {
      setStatsLoading(false);
    }
  }, [showToast]);

  const loadWatchlist = useCallback(async (status: 'all' | WatchStatus) => {
    setWatchLoading(true);
    try {
      const res = await getWatchlist(status);
      setWatchlist(res.items);
    } catch (err) {
      showToast(err instanceof Error ? err.message : '加载片单失败', 'error');
    } finally {
      setWatchLoading(false);
    }
  }, [showToast]);

  const loadSaved = useCallback(async () => {
    setSavedLoading(true);
    try {
      const res = await getSavedResources();
      setSavedItems(res.items);
    } catch (err) {
      showToast(err instanceof Error ? err.message : '加载收藏资源失败', 'error');
    } finally {
      setSavedLoading(false);
    }
  }, [showToast]);

  const loadHistory = useCallback(async () => {
    setHistoryLoading(true);
    try {
      const res = await getSearchHistory(40);
      setHistoryItems(res.items);
    } catch (err) {
      showToast(err instanceof Error ? err.message : '加载搜索历史失败', 'error');
    } finally {
      setHistoryLoading(false);
    }
  }, [showToast]);

  const loadWishes = useCallback(async () => {
    setWishesLoading(true);
    try {
      const res = await getWishes();
      setWishes(res.items);
    } catch (err) {
      showToast(err instanceof Error ? err.message : '加载求片清单失败', 'error');
    } finally {
      setWishesLoading(false);
    }
  }, [showToast]);

  useEffect(() => {
    if (activeTab === 'stats') {
      void loadStats(statsYear);
    } else if (activeTab === 'watchlist') {
      void loadWatchlist(watchFilter);
    } else if (activeTab === 'saved') {
      void loadSaved();
    } else if (activeTab === 'history') {
      void loadHistory();
    } else if (activeTab === 'wishes') {
      void loadWishes();
    }
  }, [
    activeTab,
    statsYear,
    watchFilter,
    loadStats,
    loadWatchlist,
    loadSaved,
    loadHistory,
    loadWishes,
  ]);

  // 监听顶栏「求片登记」弹窗新增事件，实时同步刷新
  useEffect(() => {
    const onWishCreated = () => {
      void loadWishes();
    };
    window.addEventListener(WISH_CREATED_EVENT, onWishCreated);
    return () => window.removeEventListener(WISH_CREATED_EVENT, onWishCreated);
  }, [loadWishes]);

  // 监听全局「记录看过」或片单变更事件，实时刷新观影统计与片单
  useEffect(() => {
    const onWatchlistUpdated = () => {
      if (activeTab === 'stats') {
        void loadStats(statsYear);
      } else if (activeTab === 'watchlist') {
        void loadWatchlist(watchFilter);
      }
    };
    window.addEventListener(WATCHLIST_UPDATED_EVENT, onWatchlistUpdated);
    return () =>
      window.removeEventListener(WATCHLIST_UPDATED_EVENT, onWatchlistUpdated);
  }, [activeTab, statsYear, watchFilter, loadStats, loadWatchlist]);

  useEffect(() => {
    const timers = noteTimersRef.current;
    return () => {
      for (const t of timers.values()) {
        window.clearTimeout(t);
      }
    };
  }, []);

  const switchTab = (tab: LibraryTab) => {
    setSearchParams({ tab }, { replace: false });
  };

  // 片单状态、观影日期与内联备注自动保存
  const handleInlineWatchStatusChange = async (
    item: WatchlistItem,
    nextStatus: WatchStatus
  ) => {
    const updated: WatchlistItem = {
      ...item,
      status: nextStatus,
      watched_at:
        nextStatus === 'watched'
          ? item.watched_at || todayDateString()
          : item.watched_at,
    };
    setWatchlist((prev) =>
      prev
        .map((w) =>
          w.source === item.source && w.media_id === item.media_id ? updated : w
        )
        .filter((w) => watchFilter === 'all' || w.status === watchFilter)
    );
    try {
      await saveWatchlistItem(updated);
      showToast(
        nextStatus === 'watched'
          ? `已标记看过（${updated.watched_at}）`
          : '已更新片单状态',
        'success'
      );
      if (activeTab === 'stats') {
        void loadStats(statsYear);
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '更新失败', 'error');
    }
  };

  const handleInlineWatchedDateChange = async (
    item: WatchlistItem,
    nextDate: string
  ) => {
    const cleanDate = nextDate.trim();
    if (!cleanDate) return;
    const updated: WatchlistItem = {
      ...item,
      status: 'watched',
      watched_at: cleanDate,
    };
    setWatchlist((prev) =>
      prev.map((w) =>
        w.source === item.source && w.media_id === item.media_id ? updated : w
      )
    );
    try {
      await saveWatchlistItem(updated);
      showToast(`已更新看过日期为 ${cleanDate}`, 'success');
      if (activeTab === 'stats') {
        void loadStats(statsYear);
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '更新日期失败', 'error');
    }
  };

  const handleInlineWatchNoteChange = (item: WatchlistItem, nextNote: string) => {
    const key = `${item.source}:${item.media_id}`;
    const updated: WatchlistItem = { ...item, note: nextNote };
    setWatchlist((prev) =>
      prev.map((w) =>
        w.source === item.source && w.media_id === item.media_id ? updated : w
      )
    );
    const oldTimer = noteTimersRef.current.get(key);
    if (oldTimer) {
      window.clearTimeout(oldTimer);
    }
    const timer = window.setTimeout(() => {
      noteTimersRef.current.delete(key);
      void saveWatchlistItem(updated).catch(() => {});
    }, 450);
    noteTimersRef.current.set(key, timer);
  };

  const handleDeleteWatchItem = async (item: WatchlistItem) => {
    try {
      await deleteWatchlistItem(item.source, item.media_id);
      setWatchlist((prev) =>
        prev.filter(
          (w) => !(w.source === item.source && w.media_id === item.media_id)
        )
      );
      showToast(`已移除「${item.title}」`, 'info');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '移除失败', 'error');
    }
  };

  // 收藏资源所有标签汇总
  const allSavedTags = useMemo(() => {
    const set = new Set<string>();
    for (const s of savedItems) {
      for (const t of s.tags || []) {
        if (t.trim()) set.add(t.trim());
      }
    }
    return [...set];
  }, [savedItems]);

  const filteredSavedItems = useMemo(() => {
    if (selectedTag === 'all') return savedItems;
    return savedItems.filter((s) => s.tags?.includes(selectedTag));
  }, [savedItems, selectedTag]);

  const handleRecheckSaved = async (saved: SavedResource) => {
    const res = saved.resource;
    if (!res) return;
    setRecheckingIds((prev) => new Set(prev).add(saved.resource_id));
    try {
      const checkRes = await checkResources(
        [saved.resource_id],
        res.passcode || undefined
      );
      const outcome =
        checkRes.results.find((o) => o.id === saved.resource_id) ||
        checkRes.results[0];
      if (outcome) {
        setSavedItems((prev) =>
          prev.map((item) =>
            item.resource_id === saved.resource_id && item.resource
              ? {
                  ...item,
                  resource: {
                    ...item.resource,
                    check_status: outcome.status,
                    check_summary: outcome.summary,
                  },
                }
              : item
          )
        );
        showToast(
          outcome.status === 'valid'
            ? '复测结果：链接有效'
            : outcome.status === 'invalid'
              ? '复测结果：链接已失效'
              : outcome.summary || '复测完成',
          outcome.status === 'invalid' ? 'error' : 'success'
        );
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '复测失败', 'error');
    } finally {
      setRecheckingIds((prev) => {
        const next = new Set(prev);
        next.delete(saved.resource_id);
        return next;
      });
    }
  };

  const handleRemoveSaved = async (resourceId: string) => {
    try {
      await deleteSavedResource(resourceId);
      setSavedItems((prev) => prev.filter((s) => s.resource_id !== resourceId));
      showToast('已取消收藏', 'info');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '移除收藏失败', 'error');
    }
  };

  // 搜索历史操作
  const handleRemoveSingleHistory = async (keyword: string) => {
    try {
      await deleteSearchHistory({ keyword });
      setHistoryItems((prev) => prev.filter((h) => h.keyword !== keyword));
    } catch (err) {
      showToast(err instanceof Error ? err.message : '删除记录失败', 'error');
    }
  };

  const handleClearHistory = async () => {
    try {
      await deleteSearchHistory({ all: true });
      setHistoryItems([]);
      showToast('已清空全部搜索足迹', 'info');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '清空失败', 'error');
    }
  };

  // 求片清单操作（R-04：按钮点击不检查 isComposing，直接读 inputRef）
  const submitInlineWish = async () => {
    const cleanTitle = (
      wishTitleInputRef.current?.value ?? newWishTitle
    ).trim();
    if (!cleanTitle) {
      wishTitleInputRef.current?.focus();
      return;
    }
    if (addingWish) return;
    setAddingWish(true);
    try {
      const res = await createWish({
        title: cleanTitle,
        note: newWishNote.trim(),
      });
      setWishes((prev) => [res.item, ...prev]);
      setNewWishTitle('');
      setNewWishNote('');
      showToast(`已添加求片「${cleanTitle}」`, 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '添加求片失败', 'error');
    } finally {
      setAddingWish(false);
    }
  };

  const handleToggleWishStatus = async (wish: WishItem) => {
    const nextStatus = wish.status === 'found' ? 'pending' : 'found';
    try {
      await updateWishStatus(wish.id, nextStatus);
      setWishes((prev) =>
        prev.map((w) => (w.id === wish.id ? { ...w, status: nextStatus } : w))
      );
    } catch (err) {
      showToast(err instanceof Error ? err.message : '更新状态失败', 'error');
    }
  };

  const handleDeleteWishItem = async (id: number) => {
    try {
      await deleteWish(id);
      setWishes((prev) => prev.filter((w) => w.id !== id));
      showToast('已删除求片记录', 'info');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '删除失败', 'error');
    }
  };

  return (
    <div className="mx-auto max-w-5xl space-y-5 px-3.5 py-6 sm:px-6">
      <div className="space-y-1">
        <div className="flex items-center justify-between gap-3">
          <h1 className="flex items-center gap-2 text-xl font-bold tracking-tight text-slate-900 sm:text-2xl dark:text-slate-100">
            <span className="inline-flex h-8 w-8 items-center justify-center rounded-xl bg-brand-600 text-white shadow-sm">
              <User className="h-4 w-4" />
            </span>
            <span>我的</span>
          </h1>

          <button
            type="button"
            onClick={() => openLogWatchedModal()}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-emerald-600 px-3.5 py-2 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-emerald-700 sm:text-sm"
          >
            <Plus className="h-4 w-4" />
            <span>记录看过</span>
          </button>
        </div>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          个人观影统计与记录时间线 · 片单、收藏、足迹与求片均持久化保存在本地
        </p>
      </div>

      {/* 5 大分区 Tab（手机端单行横向可滑） */}
      <div
        role="tablist"
        aria-label="我的个人中心分区"
        className="no-scrollbar flex flex-nowrap gap-1.5 overflow-x-auto rounded-2xl border border-slate-200/90 bg-white p-1.5 shadow-sm sm:flex-wrap dark:border-slate-800 dark:bg-[#141821]"
      >
        {TABS.map((t) => {
          const Icon = t.icon;
          const active = activeTab === t.id;
          return (
            <button
              key={t.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => switchTab(t.id)}
              className={`inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-xl px-3.5 py-2 text-xs font-semibold transition-colors sm:px-4 sm:text-sm ${
                active
                  ? 'bg-brand-600 text-white shadow-sm'
                  : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'
              }`}
            >
              <Icon className="h-4 w-4 shrink-0" />
              <span>{t.label}</span>
            </button>
          );
        })}
      </div>

      {/* Tab 0: 观影统计与时间线 */}
      {activeTab === 'stats' ? (
        <WatchStatsPanel
          stats={watchStats}
          loading={statsLoading}
          selectedYear={statsYear}
          onSelectYear={(nextYear) => setStatsYear(nextYear)}
          onOpenLogWatched={() => openLogWatchedModal()}
          onOpenDetail={(item) => setDrawerTarget(item)}
          onUpdateWatchedDate={(item, nextDate) => {
            void handleInlineWatchedDateChange(item, nextDate);
          }}
          onSearchItem={(item) => {
            const qs = new URLSearchParams({ q: item.title });
            if (item.aliases && item.aliases.length > 0) {
              qs.set('aliases', item.aliases.join(','));
            }
            navigate(`/search?${qs.toString()}`);
          }}
        />
      ) : null}

      {/* Tab 1: 我的片单 */}
      {activeTab === 'watchlist' ? (
        <section className="space-y-4">
          <div className="flex flex-wrap items-center gap-1.5">
            {(
              [
                { id: 'all', label: '全部' },
                { id: 'want', label: '想看' },
                { id: 'watching', label: '在看' },
                { id: 'watched', label: '已看' },
              ] as const
            ).map((st) => (
              <button
                key={st.id}
                type="button"
                aria-pressed={watchFilter === st.id}
                onClick={() => setWatchFilter(st.id)}
                className={`rounded-xl px-3 py-1.5 text-xs font-semibold transition-colors ${
                  watchFilter === st.id
                    ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                    : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300'
                }`}
              >
                {st.label}
              </button>
            ))}
          </div>

          {watchLoading ? (
            <div className="py-10 text-center text-sm text-slate-500">
              正在读取片单…
            </div>
          ) : watchlist.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-slate-200 bg-white py-12 text-center dark:border-slate-800 dark:bg-[#141821]">
              <p className="text-sm font-medium text-slate-700 dark:text-slate-300">
                当前分类下暂无片单记录
              </p>
              <Link
                to="/discovery"
                className="mt-3 inline-flex rounded-xl bg-brand-600 px-4 py-2 text-xs font-semibold text-white hover:bg-brand-700"
              >
                去片库发现挑片
              </Link>
            </div>
          ) : (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              {watchlist.map((item) => (
                <div
                  key={`${item.source}:${item.media_id}`}
                  className="flex min-w-0 gap-3.5 rounded-2xl border border-slate-200/90 bg-white p-3.5 shadow-sm dark:border-slate-800 dark:bg-[#141821]"
                >
                  <div
                    role="button"
                    tabIndex={0}
                    onClick={() => setDrawerTarget(item)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') setDrawerTarget(item);
                    }}
                    className="shrink-0 cursor-pointer"
                  >
                    <PosterImage
                      url={item.poster_url}
                      title={item.title}
                      year={item.year}
                      className="aspect-[2/3] w-20 rounded-xl"
                    />
                  </div>

                  <div className="min-w-0 flex-1 space-y-2">
                    <div className="flex items-start justify-between gap-2">
                      <button
                        type="button"
                        onClick={() => setDrawerTarget(item)}
                        className="min-w-0 text-left text-sm font-bold text-slate-900 hover:text-brand-600 dark:text-slate-100 dark:hover:text-brand-400 break-words"
                      >
                        {item.title}
                        {item.year ? (
                          <span className="ml-1.5 font-mono text-xs font-normal text-slate-400">
                            ({item.year})
                          </span>
                        ) : null}
                      </button>

                      {item.rating > 0 ? (
                        <span className="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-xs font-bold text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300">
                          <Star className="h-3 w-3 fill-amber-400 text-amber-500" />
                          {item.rating.toFixed(1)}
                        </span>
                      ) : null}
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5">
                      {(
                        [
                          { v: 'want', l: '想看' },
                          { v: 'watching', l: '在看' },
                          { v: 'watched', l: '已看' },
                        ] as const
                      ).map((opt) => (
                        <button
                          key={opt.v}
                          type="button"
                          onClick={() =>
                            handleInlineWatchStatusChange(item, opt.v)
                          }
                          className={`rounded-lg px-2 py-0.5 text-xs font-medium ${
                            item.status === opt.v
                              ? 'bg-brand-600 text-white'
                              : 'bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-300'
                          }`}
                        >
                          {opt.l}
                        </button>
                      ))}

                      <button
                        type="button"
                        onClick={() => {
                          const qs = new URLSearchParams({ q: item.title });
                          if (item.aliases && item.aliases.length > 0) {
                            qs.set('aliases', item.aliases.join(','));
                          }
                          navigate(`/search?${qs.toString()}`);
                        }}
                        className="ml-auto inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2 py-0.5 text-xs font-medium text-brand-600 hover:bg-brand-50 dark:border-slate-700 dark:text-brand-400 dark:hover:bg-brand-500/10"
                      >
                        <Search className="h-3 w-3" />
                        搜资源
                      </button>

                      <button
                        type="button"
                        aria-label={`移除片单 ${item.title}`}
                        onClick={() => handleDeleteWatchItem(item)}
                        className="rounded-lg p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>

                    {item.status === 'watched' ? (
                      <div className="flex flex-wrap items-center gap-2 rounded-xl bg-emerald-50/80 px-2.5 py-1.5 dark:bg-emerald-500/10">
                        <label className="inline-flex items-center gap-1 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300">
                          <Calendar className="h-3 w-3 shrink-0" />
                          <span>看过日期</span>
                        </label>
                        <input
                          type="date"
                          aria-label={`${item.title} 看过日期`}
                          value={item.watched_at || todayDateString()}
                          max={todayDateString()}
                          onChange={(e) =>
                            handleInlineWatchedDateChange(item, e.target.value)
                          }
                          className="min-w-0 rounded-lg border border-emerald-200 bg-white px-2 py-0.5 font-mono text-base text-slate-800 focus:border-emerald-500 focus:outline-none dark:border-emerald-500/30 dark:bg-slate-900 dark:text-slate-100"
                        />
                        {item.watched_at ? (
                          <span className="text-[11px] text-emerald-700/80 dark:text-emerald-300/80">
                            {formatWatchedDateFriendly(item.watched_at)}
                          </span>
                        ) : null}
                        {item.personal_rating && item.personal_rating > 0 ? (
                          <span className="ml-auto inline-flex items-center gap-0.5 text-xs font-semibold text-amber-600 dark:text-amber-300">
                            <Star className="h-3 w-3 fill-amber-400 text-amber-400" />
                            我的 {item.personal_rating} 星
                          </span>
                        ) : null}
                      </div>
                    ) : null}

                    <input
                      type="text"
                      value={item.note || ''}
                      onChange={(e) =>
                        handleInlineWatchNoteChange(item, e.target.value)
                      }
                      placeholder="添加观影进度或版本备注（自动保存）…"
                      aria-label={`${item.title} 备注`}
                      className="w-full rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-base text-slate-800 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                    />
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      ) : null}

      {/* Tab 2: 收藏资源 */}
      {activeTab === 'saved' ? (
        <section className="space-y-4">
          {allSavedTags.length > 0 ? (
            <div className="flex flex-wrap items-center gap-1.5">
              <Tag className="h-3.5 w-3.5 text-slate-400" />
              <button
                type="button"
                onClick={() => setSelectedTag('all')}
                className={`rounded-xl px-3 py-1 text-xs font-semibold ${
                  selectedTag === 'all'
                    ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                    : 'border border-slate-200 bg-white text-slate-600 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300'
                }`}
              >
                全部标签 ({savedItems.length})
              </button>
              {allSavedTags.map((tag) => (
                <button
                  key={tag}
                  type="button"
                  onClick={() => setSelectedTag(tag)}
                  className={`rounded-xl px-3 py-1 text-xs font-semibold ${
                    selectedTag === tag
                      ? 'bg-brand-600 text-white'
                      : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300'
                  }`}
                >
                  #{tag}
                </button>
              ))}
            </div>
          ) : null}

          {savedLoading ? (
            <div className="py-10 text-center text-sm text-slate-500">
              正在读取收藏资源…
            </div>
          ) : filteredSavedItems.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-slate-200 bg-white py-12 text-center dark:border-slate-800 dark:bg-[#141821]">
              <p className="text-sm font-medium text-slate-700 dark:text-slate-300">
                暂无收藏的网盘资源
              </p>
              <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                在搜索结果或资源详情页点「收藏」即可永久归档在本地
              </p>
            </div>
          ) : (
            <div className="space-y-3">
              {filteredSavedItems.map((saved) => {
                const res = saved.resource;
                const drive = getDriveMeta(res?.drive_type, res?.drive_label);
                const safe = isSafeShareUrl(res?.share_url);
                const sizeText = formatBytes(
                  res?.file_size_bytes,
                  res?.size_label
                );
                return (
                  <div
                    key={saved.resource_id}
                    className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm space-y-2.5 dark:border-slate-800 dark:bg-[#141821]"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="flex min-w-0 flex-1 items-start gap-2">
                        <span
                          className={`mt-0.5 inline-flex shrink-0 items-center gap-1 rounded-lg border px-2 py-0.5 text-xs font-semibold ${drive.badgeClass}`}
                        >
                          {drive.fullLabel}
                        </span>
                        <Link
                          to={`/res/${encodeURIComponent(saved.resource_id)}`}
                          className="min-w-0 flex-1 text-sm font-bold text-slate-900 hover:text-brand-600 dark:text-slate-100 dark:hover:text-brand-400 break-words"
                        >
                          {res?.title || `资源 #${saved.resource_id}`}
                        </Link>
                      </div>
                      <div className="flex items-center gap-1.5">
                        <CheckStatusBadge status={res?.check_status} />
                        {sizeText ? (
                          <span className="font-mono text-xs text-slate-500">
                            {sizeText}
                          </span>
                        ) : null}
                      </div>
                    </div>

                    {saved.tags?.length || saved.note ? (
                      <div className="flex flex-wrap items-center gap-1.5 text-xs">
                        {saved.tags?.map((t) => (
                          <span
                            key={t}
                            className="rounded-md bg-brand-50 px-2 py-0.5 font-medium text-brand-700 dark:bg-brand-500/15 dark:text-brand-300"
                          >
                            #{t}
                          </span>
                        ))}
                        {saved.note ? (
                          <span className="text-slate-600 dark:text-slate-400 break-words">
                            备注：{saved.note}
                          </span>
                        ) : null}
                      </div>
                    ) : null}

                    {res?.share_url ? (
                      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-slate-50 px-3 py-2 text-xs dark:bg-slate-900/70">
                        <code className="min-w-0 flex-1 font-mono text-slate-700 dark:text-slate-300 break-all">
                          {safe ? res.share_url : '已拦截异常协议链接'}
                        </code>
                        {res.passcode ? (
                          <span className="font-mono font-semibold text-amber-700 dark:text-amber-300">
                            提取码: {res.passcode}
                          </span>
                        ) : null}
                      </div>
                    ) : null}

                    <div className="flex flex-wrap items-center gap-2 pt-0.5">
                      {res?.share_url && safe ? (
                        <>
                          <button
                            type="button"
                            onClick={async () => {
                              const ok = await copyTextToClipboard(
                                formatShareCopyText(res.share_url, res.passcode)
                              );
                              showToast(
                                ok ? '已复制链接与提取码' : '复制失败',
                                ok ? 'success' : 'error'
                              );
                            }}
                            className="inline-flex items-center gap-1 rounded-xl bg-brand-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-brand-700"
                          >
                            <Copy className="h-3.5 w-3.5" />
                            <span>复制链接+码</span>
                          </button>

                          <button
                            type="button"
                            onClick={() => {
                              if (!openSafeExternalUrl(res.share_url)) {
                                showToast('已拦截不安全的链接协议', 'error');
                              }
                            }}
                            className="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-200"
                          >
                            <ExternalLink className="h-3.5 w-3.5" />
                            <span>直达打开</span>
                          </button>
                        </>
                      ) : null}

                      {drive.supportsCheck ? (
                        <button
                          type="button"
                          disabled={recheckingIds.has(saved.resource_id)}
                          onClick={() => handleRecheckSaved(saved)}
                          className="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:text-slate-200"
                        >
                          {recheckingIds.has(saved.resource_id) ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <Activity className="h-3.5 w-3.5" />
                          )}
                          <span>复测有效性</span>
                        </button>
                      ) : null}

                      <Link
                        to={`/res/${encodeURIComponent(saved.resource_id)}`}
                        className="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-200"
                      >
                        <FileText className="h-3.5 w-3.5" />
                        <span>编辑标签</span>
                      </Link>

                      <button
                        type="button"
                        onClick={() => handleRemoveSaved(saved.resource_id)}
                        className="ml-auto inline-flex items-center gap-1 rounded-xl px-2.5 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-950/40"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                        <span>移除</span>
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      ) : null}

      {/* Tab 3: 搜索足迹 */}
      {activeTab === 'history' ? (
        <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-sm space-y-4 dark:border-slate-800 dark:bg-[#141821]">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
              最近检索记录
            </h2>
            {historyItems.length > 0 ? (
              <button
                type="button"
                onClick={handleClearHistory}
                className="inline-flex items-center gap-1 rounded-xl border border-rose-200 px-3 py-1 text-xs font-medium text-rose-600 hover:bg-rose-50 dark:border-rose-900 dark:text-rose-400 dark:hover:bg-rose-950/40"
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>清空全部历史</span>
              </button>
            ) : null}
          </div>

          {historyLoading ? (
            <p className="py-8 text-center text-sm text-slate-500">
              正在加载历史记录…
            </p>
          ) : historyItems.length === 0 ? (
            <p className="py-8 text-center text-xs text-slate-500 dark:text-slate-400">
              暂无检索历史记录
            </p>
          ) : (
            <div className="divide-y divide-slate-100 dark:divide-slate-800/80">
              {historyItems.map((h) => (
                <div
                  key={h.keyword}
                  className="flex items-center justify-between gap-3 py-2.5"
                >
                  <Link
                    to={`/search?q=${encodeURIComponent(h.keyword)}`}
                    className="min-w-0 flex-1 text-sm font-semibold text-slate-800 hover:text-brand-600 dark:text-slate-200 dark:hover:text-brand-400 break-words"
                  >
                    {h.keyword}
                  </Link>
                  <div className="flex shrink-0 items-center gap-3 text-xs text-slate-400">
                    <span>搜过 {h.count} 次</span>
                    {h.last_result_count > 0 ? (
                      <span>{h.last_result_count} 条资源</span>
                    ) : null}
                    <button
                      type="button"
                      aria-label={`删除搜索记录 ${h.keyword}`}
                      onClick={() => handleRemoveSingleHistory(h.keyword)}
                      className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-rose-600 dark:hover:bg-slate-800 dark:hover:text-rose-400"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      ) : null}

      {/* Tab 4: 求片清单 */}
      {activeTab === 'wishes' ? (
        <section className="space-y-4">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void submitInlineWish();
            }}
            className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm space-y-3 dark:border-slate-800 dark:bg-[#141821]"
          >
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
              新增待找影片
            </h2>
            <div className="flex flex-col gap-2.5 sm:flex-row">
              <input
                ref={wishTitleInputRef}
                type="text"
                value={newWishTitle}
                onChange={(e) => setNewWishTitle(e.target.value)}
                onCompositionStart={() => {
                  wishComposingRef.current = true;
                }}
                onCompositionEnd={(e) => {
                  wishComposingRef.current = false;
                  setNewWishTitle(e.currentTarget.value);
                }}
                onKeyDown={(e) => {
                  const isIME =
                    wishComposingRef.current ||
                    e.nativeEvent.isComposing ||
                    e.keyCode === 229;
                  if (e.key === 'Enter') {
                    e.preventDefault();
                    if (isIME) return;
                    void submitInlineWish();
                  }
                }}
                placeholder="想找的影片名称…"
                aria-label="求片影片名称"
                className="min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              />
              <input
                type="text"
                value={newWishNote}
                onChange={(e) => setNewWishNote(e.target.value)}
                placeholder="期望画质或网盘备注（可选）"
                aria-label="求片备注"
                className="min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              />
              <button
                type="submit"
                disabled={addingWish}
                className="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-brand-600 px-4 py-2 text-xs font-semibold text-white hover:bg-brand-700 disabled:opacity-60"
              >
                <Plus className="h-4 w-4" />
                <span>添加记录</span>
              </button>
            </div>
          </form>

          {wishesLoading ? (
            <div className="py-8 text-center text-sm text-slate-500">
              正在读取求片清单…
            </div>
          ) : wishes.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-slate-200 bg-white py-12 text-center text-xs text-slate-500 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-400">
              暂无求片记录，随时可通过上方表单或顶栏「求片登记」添加
            </div>
          ) : (
            <div className="space-y-2.5">
              {wishes.map((w) => {
                const isFound = w.status === 'found';
                return (
                  <div
                    key={w.id}
                    className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-[#141821]"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span
                          className={`text-sm font-bold break-words ${
                            isFound
                              ? 'line-through text-slate-400 dark:text-slate-500'
                              : 'text-slate-900 dark:text-slate-100'
                          }`}
                        >
                          {w.title}
                        </span>
                        <span
                          className={`rounded-md px-2 py-0.5 text-[11px] font-semibold ${
                            isFound
                              ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                              : 'bg-amber-50 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300'
                          }`}
                        >
                          {isFound ? '已找到' : '待找资源'}
                        </span>
                      </div>
                      {w.note ? (
                        <p className="mt-1 text-xs text-slate-500 dark:text-slate-400 break-words">
                          {w.note}
                        </p>
                      ) : null}
                    </div>

                    <div className="flex shrink-0 items-center gap-2">
                      <Link
                        to={`/search?q=${encodeURIComponent(w.title)}`}
                        className="inline-flex items-center gap-1 rounded-xl bg-brand-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-brand-700"
                      >
                        <Search className="h-3.5 w-3.5" />
                        <span>立即搜盘</span>
                      </Link>
                      <button
                        type="button"
                        onClick={() => handleToggleWishStatus(w)}
                        className="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-200"
                      >
                        {isFound ? (
                          <span>标为待找</span>
                        ) : (
                          <>
                            <Check className="h-3.5 w-3.5 text-emerald-600" />
                            <span>标为已找到</span>
                          </>
                        )}
                      </button>
                      <button
                        type="button"
                        aria-label={`删除求片 ${w.title}`}
                        onClick={() => handleDeleteWishItem(w.id)}
                        className="rounded-xl p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      ) : null}

      <MediaDrawer
        target={drawerTarget}
        initialWatchItem={
          drawerTarget && 'status' in drawerTarget ? drawerTarget : null
        }
        onClose={() => setDrawerTarget(null)}
        onWatchlistUpdated={(updated, mediaId, source) => {
          setWatchlist((prev) => {
            const rest = prev.filter(
              (w) => !(w.media_id === mediaId && w.source === source)
            );
            if (!updated) return rest;
            if (watchFilter !== 'all' && updated.status !== watchFilter) {
              return rest;
            }
            return [updated, ...rest];
          });
          if (activeTab === 'stats') {
            void loadStats(statsYear);
          }
        }}
      />
    </div>
  );
}

export { CheckCircle2 };
