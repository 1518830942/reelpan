import { useCallback, useEffect, useRef, useState } from 'react';
import {
  BookmarkCheck,
  Check,
  Loader2,
  Search,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import {
  deleteWatchlistItem,
  getMediaDetail,
  saveWatchlistItem,
} from '../api';
import { useToast } from '../context/ToastContext';
import { useModalRegistration } from '../context/UIContext';
import type {
  DiscoverItem,
  MediaDetail,
  WatchlistItem,
  WatchStatus,
} from '../types';
import { stripImageProxyUrl } from '../utils/urlSafety';
import { PosterImage } from './PosterImage';

export type MediaDrawerTarget = DiscoverItem | WatchlistItem;

interface MediaDrawerProps {
  target: MediaDrawerTarget | null;
  initialWatchItem?: WatchlistItem | null;
  onClose: () => void;
  onWatchlistUpdated?: (
    item: WatchlistItem | null,
    mediaId: string,
    source: string
  ) => void;
}

const STATUS_OPTIONS: Array<{ value: WatchStatus; label: string }> = [
  { value: 'want', label: '想看' },
  { value: 'watching', label: '在看' },
  { value: 'watched', label: '已看' },
];

function extractMediaId(target: MediaDrawerTarget): string {
  if ('id' in target && target.id) return target.id;
  return target.media_id || '';
}

/**
 * 站内影片详情抽屉（严格落实 R-11）：
 * - 展示简介、导演、主演、外文原名与别名
 * - 修改「想看/在看/已看」与个人备注时：输入防抖自动保存 + 关闭抽屉（Esc/点遮罩/×）若有未保存备注立即自动落盘
 * - 递增请求序号 saveSeqRef 防止旧响应覆盖用户后续新输入
 * - 保存入库时自动还原原始 poster_url（剥离 image-proxy 前缀）
 */
export function MediaDrawer({
  target,
  initialWatchItem,
  onClose,
  onWatchlistUpdated,
}: MediaDrawerProps) {
  const open = Boolean(target);
  useModalRegistration(open);
  const navigate = useNavigate();
  const { showToast } = useToast();

  const [detail, setDetail] = useState<MediaDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);

  const [watchStatus, setWatchStatus] = useState<WatchStatus | null>(null);
  const [note, setNote] = useState('');
  const [saveHint, setSaveHint] = useState<'idle' | 'saving' | 'saved'>('idle');

  const dirtyRef = useRef(false);
  const debounceTimerRef = useRef<number | null>(null);
  const saveSeqRef = useRef(0);

  // 用 ref 始终持有最新草稿快照，供关闭抽屉或卸载时同步落盘
  const latestPayloadRef = useRef<WatchlistItem | null>(null);

  const mediaId = target ? extractMediaId(target) : '';
  const source = target?.source || 'douban';
  const mediaType = target?.media_type || 'movie';

  const buildPayload = useCallback(
    (status: WatchStatus, noteValue: string): WatchlistItem | null => {
      if (!target || !mediaId) return null;
      const mergedAliases = detail?.aliases?.length
        ? detail.aliases
        : target.aliases || [];
      return {
        media_id: mediaId,
        source,
        media_type: mediaType,
        title: detail?.title || target.title,
        original_title: detail?.original_title || target.original_title || '',
        aliases: mergedAliases,
        year: detail?.year || target.year || '',
        rating: detail?.rating ?? target.rating ?? 0,
        poster_url: stripImageProxyUrl(detail?.poster_url || target.poster_url),
        subtitle:
          detail?.subtitle ||
          target.subtitle ||
          [...(detail?.regions || []), ...(detail?.genres || [])]
            .slice(0, 4)
            .join(' / '),
        status,
        note: noteValue,
      };
    },
    [target, mediaId, source, mediaType, detail]
  );

  useEffect(() => {
    if (watchStatus) {
      latestPayloadRef.current = buildPayload(watchStatus, note);
    } else {
      latestPayloadRef.current = null;
    }
  }, [watchStatus, note, buildPayload]);

  // 初始化抽屉目标与片单状态
  useEffect(() => {
    if (!target) {
      setDetail(null);
      setWatchStatus(null);
      setNote('');
      setSaveHint('idle');
      dirtyRef.current = false;
      return;
    }

    if (initialWatchItem) {
      setWatchStatus(initialWatchItem.status);
      setNote(initialWatchItem.note || '');
    } else if ('status' in target && target.status) {
      setWatchStatus(target.status);
      setNote(target.note || '');
    } else {
      setWatchStatus(null);
      setNote('');
    }
    setSaveHint('idle');
    dirtyRef.current = false;

    const id = extractMediaId(target);
    if (!id) return;

    const controller = new AbortController();
    setLoadingDetail(true);
    getMediaDetail(target.source || 'douban', target.media_type || 'movie', id, controller.signal)
      .then((res) => {
        setDetail(res);
      })
      .catch(() => {
        // 即使上游详情偶发慢，也保留卡片信息正常展示与加片单搜资源
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoadingDetail(false);
        }
      });

    return () => {
      controller.abort();
    };
  }, [target, initialWatchItem]);

  const persistWatchlist = useCallback(
    async (payload: WatchlistItem, silent = false) => {
      const seq = ++saveSeqRef.current;
      dirtyRef.current = false;
      setSaveHint('saving');
      try {
        const res = await saveWatchlistItem(payload);
        if (seq === saveSeqRef.current) {
          setSaveHint('saved');
          onWatchlistUpdated?.(res.item ?? payload, payload.media_id, payload.source);
        }
      } catch (err) {
        if (seq === saveSeqRef.current) {
          setSaveHint('idle');
          if (!silent) {
            showToast(
              err instanceof Error ? err.message : '保存片单失败',
              'error'
            );
          }
        }
      }
    },
    [onWatchlistUpdated, showToast]
  );

  const flushPendingAndClose = useCallback(() => {
    if (debounceTimerRef.current) {
      window.clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    if (dirtyRef.current && latestPayloadRef.current) {
      void persistWatchlist(latestPayloadRef.current, true);
    }
    onClose();
  }, [onClose, persistWatchlist]);

  // 组件卸载兜底自动落盘
  useEffect(() => {
    return () => {
      if (debounceTimerRef.current) {
        window.clearTimeout(debounceTimerRef.current);
      }
      if (dirtyRef.current && latestPayloadRef.current) {
        void saveWatchlistItem(latestPayloadRef.current).catch(() => {});
      }
    };
  }, []);

  // Escape 关闭并同步兜底落盘
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        flushPendingAndClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, flushPendingAndClose]);

  if (!target) return null;

  const displayTitle = detail?.title || target.title;
  const displayOriginal = detail?.original_title || target.original_title || '';
  const displayYear = detail?.year || target.year || '';
  const displayRating = detail?.rating ?? target.rating ?? 0;
  const displayPoster = detail?.poster_url || target.poster_url || '';
  const displayAliases = detail?.aliases?.length
    ? detail.aliases
    : target.aliases || [];

  const handleSelectStatus = (nextStatus: WatchStatus) => {
    if (debounceTimerRef.current) {
      window.clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    setWatchStatus(nextStatus);
    const payload = buildPayload(nextStatus, note);
    if (payload) {
      latestPayloadRef.current = payload;
      void persistWatchlist(payload);
    }
  };

  const handleRemoveFromWatchlist = async () => {
    if (!mediaId) return;
    if (debounceTimerRef.current) {
      window.clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
    dirtyRef.current = false;
    const seq = ++saveSeqRef.current;
    try {
      await deleteWatchlistItem(source, mediaId);
      if (seq === saveSeqRef.current) {
        setWatchStatus(null);
        setNote('');
        setSaveHint('idle');
        latestPayloadRef.current = null;
        onWatchlistUpdated?.(null, mediaId, source);
        showToast('已从我的片单移除', 'info');
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '移除失败', 'error');
    }
  };

  const handleNoteChange = (nextNote: string) => {
    setNote(nextNote);
    const activeStatus: WatchStatus = watchStatus || 'want';
    if (!watchStatus) {
      setWatchStatus('want');
    }
    const payload = buildPayload(activeStatus, nextNote);
    latestPayloadRef.current = payload;
    dirtyRef.current = true;
    setSaveHint('saving');

    if (debounceTimerRef.current) {
      window.clearTimeout(debounceTimerRef.current);
    }
    debounceTimerRef.current = window.setTimeout(() => {
      debounceTimerRef.current = null;
      if (latestPayloadRef.current) {
        void persistWatchlist(latestPayloadRef.current);
      }
    }, 420);
  };

  const handleSearchResources = () => {
    if (dirtyRef.current && latestPayloadRef.current) {
      void persistWatchlist(latestPayloadRef.current, true);
    }
    const aliasSet = new Set<string>();
    if (displayOriginal && displayOriginal.trim() !== displayTitle.trim()) {
      aliasSet.add(displayOriginal.trim());
    }
    for (const a of displayAliases) {
      if (a && a.trim() && a.trim() !== displayTitle.trim()) {
        aliasSet.add(a.trim());
      }
    }
    const qs = new URLSearchParams();
    qs.set('q', displayTitle);
    const pickedAliases = [...aliasSet].slice(0, 4);
    if (pickedAliases.length > 0) {
      qs.set('aliases', pickedAliases.join(','));
    }
    onClose();
    navigate(`/search?${qs.toString()}`);
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`${displayTitle} 影片详情`}
      data-testid="media-drawer-backdrop"
      onClick={flushPendingAndClose}
      className="fixed inset-0 z-50 flex justify-end bg-slate-950/60 backdrop-blur-sm"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="flex h-full w-full max-w-lg flex-col overflow-y-auto border-l border-slate-200 bg-white shadow-2xl dark:border-slate-800 dark:bg-[#121620]"
      >
        {/* 顶部栏 */}
        <div className="flex items-center justify-between border-b border-slate-200/80 px-5 py-3.5 dark:border-slate-800">
          <span className="text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
            影片详情与片单笔记
          </span>
          <button
            type="button"
            onClick={flushPendingAndClose}
            aria-label="关闭影片详情抽屉"
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 space-y-5 p-5">
          {/* 头部海报与基础元数据 */}
          <div className="flex gap-4">
            <PosterImage
              url={displayPoster}
              title={displayTitle}
              year={displayYear}
              className="aspect-[2/3] w-28 shrink-0 rounded-xl shadow-sm sm:w-32"
            />
            <div className="min-w-0 flex-1 space-y-2">
              <h2 className="text-lg font-bold leading-snug text-slate-900 dark:text-slate-100 break-words">
                {displayTitle}
              </h2>
              {displayOriginal && displayOriginal !== displayTitle ? (
                <p className="text-xs text-slate-500 dark:text-slate-400 break-words">
                  {displayOriginal}
                </p>
              ) : null}

              <div className="flex flex-wrap items-center gap-2">
                {displayRating > 0 ? (
                  <span className="inline-flex items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2 py-0.5 text-xs font-bold text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300">
                    <Star className="h-3.5 w-3.5 fill-amber-400 text-amber-500" />
                    {displayRating.toFixed(1)}
                  </span>
                ) : (
                  <span className="rounded-lg bg-slate-100 px-2 py-0.5 text-xs text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                    暂无评分
                  </span>
                )}
                {displayYear ? (
                  <span className="rounded-lg bg-slate-100 px-2 py-0.5 text-xs font-mono text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                    {displayYear}
                  </span>
                ) : null}
                {detail?.duration ? (
                  <span className="rounded-lg bg-slate-100 px-2 py-0.5 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                    {detail.duration}
                  </span>
                ) : null}
                {detail?.episodes ? (
                  <span className="rounded-lg bg-slate-100 px-2 py-0.5 text-xs text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                    {detail.episodes} 集
                  </span>
                ) : null}
              </div>

              {detail?.genres?.length || detail?.regions?.length ? (
                <p className="text-xs text-slate-600 dark:text-slate-400 break-words">
                  {[...(detail?.regions || []), ...(detail?.genres || [])].join(
                    ' · '
                  )}
                </p>
              ) : target.subtitle ? (
                <p className="text-xs text-slate-600 dark:text-slate-400 break-words">
                  {target.subtitle}
                </p>
              ) : null}

              <div className="pt-1">
                <button
                  type="button"
                  onClick={handleSearchResources}
                  className="inline-flex w-full items-center justify-center gap-2 rounded-xl bg-brand-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-brand-700"
                >
                  <Search className="h-4 w-4" />
                  <span>一键携带别名搜网盘资源</span>
                </button>
              </div>
            </div>
          </div>

          {/* 片单状态与防抖自动保存备注 */}
          <div className="rounded-2xl border border-slate-200/90 bg-slate-50/70 p-4 dark:border-slate-800 dark:bg-slate-900/50">
            <div className="flex items-center justify-between gap-2">
              <span className="flex items-center gap-1.5 text-xs font-semibold text-slate-700 dark:text-slate-200">
                <BookmarkCheck className="h-4 w-4 text-brand-600 dark:text-brand-400" />
                加入我的片单
              </span>
              <div className="flex items-center gap-2">
                {saveHint === 'saving' ? (
                  <span className="inline-flex items-center gap-1 text-xs text-slate-400">
                    <Loader2 className="h-3 w-3 animate-spin" />
                    自动保存中…
                  </span>
                ) : saveHint === 'saved' ? (
                  <span className="inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400">
                    <Check className="h-3 w-3" />
                    已自动保存
                  </span>
                ) : null}

                {watchStatus ? (
                  <button
                    type="button"
                    onClick={handleRemoveFromWatchlist}
                    className="inline-flex items-center gap-1 rounded-lg px-2 py-0.5 text-xs text-slate-400 hover:bg-rose-50 hover:text-rose-600 dark:hover:bg-rose-950/50 dark:hover:text-rose-400"
                  >
                    <Trash2 className="h-3 w-3" />
                    移出
                  </button>
                ) : null}
              </div>
            </div>

            <div className="mt-2.5 grid grid-cols-3 gap-2">
              {STATUS_OPTIONS.map((opt) => {
                const active = watchStatus === opt.value;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => handleSelectStatus(opt.value)}
                    aria-pressed={active}
                    className={`rounded-xl border py-2 text-sm font-medium transition-all ${
                      active
                        ? 'border-brand-600 bg-brand-600 text-white shadow-sm dark:border-brand-500 dark:bg-brand-600'
                        : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300 dark:border-slate-700 dark:bg-[#141821] dark:text-slate-300'
                    }`}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>

            <div className="mt-3">
              <label
                htmlFor="drawer-watch-note"
                className="mb-1 block text-xs text-slate-500 dark:text-slate-400"
              >
                个人观影备注（输入自动保存，关闭抽屉不丢失）
              </label>
              <textarea
                id="drawer-watch-note"
                rows={2}
                value={note}
                onChange={(e) => handleNoteChange(e.target.value)}
                placeholder="记录看到第几集、推荐人或想找的版本…"
                className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none focus:ring-2 focus:ring-brand-500/20 dark:border-slate-700 dark:bg-[#141821] dark:text-slate-100"
              />
            </div>
          </div>

          {/* 演职员与别名 */}
          {loadingDetail && !detail ? (
            <div className="flex items-center gap-2 py-4 text-sm text-slate-500">
              <Loader2 className="h-4 w-4 animate-spin" />
              <span>正在加载详细资料…</span>
            </div>
          ) : null}

          {detail?.directors?.length || detail?.actors?.length ? (
            <div className="space-y-2 text-sm">
              {detail.directors?.length ? (
                <div className="flex gap-2">
                  <span className="shrink-0 font-medium text-slate-500 dark:text-slate-400">
                    导演：
                  </span>
                  <span className="min-w-0 text-slate-800 dark:text-slate-200 break-words">
                    {detail.directors.join(' / ')}
                  </span>
                </div>
              ) : null}
              {detail.actors?.length ? (
                <div className="flex gap-2">
                  <span className="shrink-0 font-medium text-slate-500 dark:text-slate-400">
                    主演：
                  </span>
                  <span className="min-w-0 text-slate-800 dark:text-slate-200 break-words">
                    {detail.actors.slice(0, 12).join(' / ')}
                  </span>
                </div>
              ) : null}
            </div>
          ) : null}

          {displayAliases.length > 0 ? (
            <div>
              <h3 className="mb-1.5 text-xs font-semibold text-slate-500 dark:text-slate-400">
                外文名与常用译名（搜资源时自动联动匹配）
              </h3>
              <div className="flex flex-wrap gap-1.5">
                {displayAliases.map((alias) => (
                  <span
                    key={alias}
                    className="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-600 dark:border-slate-700/80 dark:bg-slate-800/70 dark:text-slate-300 break-words"
                  >
                    {alias}
                  </span>
                ))}
              </div>
            </div>
          ) : null}

          {detail?.summary ? (
            <div>
              <h3 className="mb-1.5 text-xs font-semibold text-slate-500 dark:text-slate-400">
                剧情简介
              </h3>
              <p className="whitespace-pre-line text-sm leading-relaxed text-slate-700 dark:text-slate-300 break-words">
                {detail.summary}
              </p>
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
}
