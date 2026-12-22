import React, { useEffect, useRef, useState } from 'react';
import {
  Calendar,
  CheckCircle2,
  Film,
  Loader2,
  Search,
  Star,
  X,
} from 'lucide-react';
import {
  getMediaDetail,
  getSearchSuggest,
  saveWatchlistItem,
} from '../api';
import { useToast } from '../context/ToastContext';
import { useUI } from '../context/UIContext';
import type { MediaDetail, SuggestItem, WatchlistItem } from '../types';
import { daysAgoDateString, todayDateString } from '../utils/date';
import { stripImageProxyUrl } from '../utils/urlSafety';
import { WATCHLIST_UPDATED_EVENT } from './MediaDrawer';
import { PosterImage } from './PosterImage';

function buildManualMediaId(title: string): string {
  const norm = title.trim().toLowerCase().replace(/\s+/g, '');
  let hash = 2166136261;
  for (let i = 0; i < norm.length; i++) {
    hash ^= norm.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return `manual_${(hash >>> 0).toString(36)}`;
}

/**
 * 全局「记录看过」快捷弹窗：
 * - 支持实时搜索豆瓣/猫眼片库并自动补全海报、年份、类型与地区信息
 * - 也支持手动输入任意片名并选择电影/剧集/动漫直接记录
 * - 支持快捷日期芯片（今天/昨天/前天）与任意过去日期选择、个人 1~5 星评分及观影短评
 * - 严格遵守手机端字号 >= 16px 及中文输入法组词态点按钮零误吞规则
 */
export function LogWatchedModal() {
  const {
    logWatchedModalOpen,
    initialLogWatchedTitle,
    closeLogWatchedModal,
  } = useUI();
  const { showToast } = useToast();

  const [query, setQuery] = useState('');
  const [suggestions, setSuggestions] = useState<SuggestItem[]>([]);
  const [searching, setSearching] = useState(false);

  const [selectedSug, setSelectedSug] = useState<SuggestItem | null>(null);
  const [selectedDetail, setSelectedDetail] = useState<MediaDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);

  const [manualMediaType, setManualMediaType] = useState<
    'movie' | 'tv' | 'anime'
  >('movie');
  const [watchedAt, setWatchedAt] = useState(() => todayDateString());
  const [personalRating, setPersonalRating] = useState(0);
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const queryInputRef = useRef<HTMLInputElement>(null);
  const composingRef = useRef(false);

  useEffect(() => {
    if (!logWatchedModalOpen) return;
    setQuery(initialLogWatchedTitle || '');
    setSuggestions([]);
    setSelectedSug(null);
    setSelectedDetail(null);
    setManualMediaType('movie');
    setWatchedAt(todayDateString());
    setPersonalRating(0);
    setNote('');
    window.setTimeout(() => {
      queryInputRef.current?.focus();
    }, 30);
  }, [logWatchedModalOpen, initialLogWatchedTitle]);

  // Escape 关闭
  useEffect(() => {
    if (!logWatchedModalOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        closeLogWatchedModal();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [logWatchedModalOpen, closeLogWatchedModal]);

  // 防抖实时联想匹配影视
  useEffect(() => {
    if (!logWatchedModalOpen || selectedSug) {
      setSuggestions([]);
      setSearching(false);
      return;
    }
    const clean = query.trim();
    if (!clean) {
      setSuggestions([]);
      setSearching(false);
      return;
    }

    const controller = new AbortController();
    setSearching(true);
    const timer = window.setTimeout(() => {
      getSearchSuggest(clean, 6, controller.signal)
        .then((res) => {
          const mediaOnly = res.items.filter(
            (it) => it.source !== 'history' && Boolean(it.title?.trim())
          );
          setSuggestions(mediaOnly);
        })
        .catch(() => {
          if (!controller.signal.aborted) setSuggestions([]);
        })
        .finally(() => {
          if (!controller.signal.aborted) setSearching(false);
        });
    }, 200);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [logWatchedModalOpen, query, selectedSug]);

  // 选中影视后后台拉取详情补全类型/地区/豆瓣评分
  useEffect(() => {
    if (!selectedSug) {
      setSelectedDetail(null);
      setLoadingDetail(false);
      return;
    }
    const mid = (selectedSug.media_id || selectedSug.id || '').trim();
    const src = (selectedSug.source || 'douban').trim();
    const mt = (selectedSug.media_type || selectedSug.type || 'movie').trim();
    if (!mid || src === 'manual') return;

    const controller = new AbortController();
    setLoadingDetail(true);
    getMediaDetail(src, mt, mid, controller.signal)
      .then((det) => {
        setSelectedDetail(det);
        if (det.watch_status === 'watched' && det.watched_at && !note) {
          setNote(det.watch_note || '');
        }
      })
      .catch(() => {})
      .finally(() => {
        if (!controller.signal.aborted) setLoadingDetail(false);
      });

    return () => {
      controller.abort();
    };
  }, [selectedSug]); // eslint-disable-line react-hooks/exhaustive-deps

  if (!logWatchedModalOpen) return null;

  const handlePickSuggestion = (item: SuggestItem) => {
    setSelectedSug(item);
    setQuery(item.title);
    setSuggestions([]);
  };

  const handleClearSelected = () => {
    setSelectedSug(null);
    setSelectedDetail(null);
    window.setTimeout(() => {
      queryInputRef.current?.focus();
    }, 20);
  };

  const submitNow = async () => {
    const cleanInputTitle = (queryInputRef.current?.value ?? query).trim();
    const finalTitle = selectedDetail?.title || selectedSug?.title || cleanInputTitle;
    if (!finalTitle) {
      showToast('请输入或选择你看过的电影名称', 'info');
      queryInputRef.current?.focus();
      return;
    }
    if (submitting) return;
    setSubmitting(true);

    try {
      const sugId = (selectedSug?.media_id || selectedSug?.id || '').trim();
      const source =
        selectedDetail?.source ||
        (selectedSug && sugId ? selectedSug.source || 'douban' : 'manual');
      const mediaId =
        selectedDetail?.id ||
        selectedDetail?.media_id ||
        (sugId ? sugId : buildManualMediaId(finalTitle));
      const mediaType =
        selectedDetail?.media_type ||
        selectedSug?.media_type ||
        selectedSug?.type ||
        manualMediaType;

      const payload: WatchlistItem = {
        media_id: mediaId,
        source,
        media_type: mediaType,
        title: finalTitle,
        original_title:
          selectedDetail?.original_title || selectedSug?.original_title || '',
        aliases:
          selectedDetail?.aliases?.length
            ? selectedDetail.aliases
            : selectedSug?.aliases || [],
        year: selectedDetail?.year || selectedSug?.year || '',
        rating: selectedDetail?.rating ?? selectedSug?.rating ?? 0,
        poster_url: stripImageProxyUrl(
          selectedDetail?.poster_url || selectedSug?.poster_url || ''
        ),
        subtitle:
          selectedDetail?.subtitle ||
          selectedSug?.subtitle ||
          selectedSug?.sub_title ||
          '',
        status: 'watched',
        note: note.trim(),
        watched_at: watchedAt.trim() || todayDateString(),
        personal_rating: personalRating,
        genres: selectedDetail?.genres || [],
        regions: selectedDetail?.regions || [],
      };

      const res = await saveWatchlistItem(payload);
      const saved = res.item ?? payload;
      window.dispatchEvent(
        new CustomEvent(WATCHLIST_UPDATED_EVENT, { detail: saved })
      );
      showToast(
        `已记录「${finalTitle}」为看过（${saved.watched_at || payload.watched_at}）`,
        'success'
      );
      closeLogWatchedModal();
    } catch (err) {
      showToast(
        err instanceof Error ? err.message : '保存观影记录失败',
        'error'
      );
    } finally {
      setSubmitting(false);
    }
  };

  const handleQueryKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    const isIME =
      composingRef.current || e.nativeEvent.isComposing || e.keyCode === 229;
    if (e.key === 'Enter') {
      e.preventDefault();
      if (isIME) return;
      if (!selectedSug && suggestions.length > 0) {
        handlePickSuggestion(suggestions[0]);
      } else {
        void submitNow();
      }
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="记录看过的电影"
      data-testid="log-watched-backdrop"
      onClick={closeLogWatchedModal}
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="max-h-[90vh] w-full max-w-md overflow-y-auto rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl dark:border-slate-800 dark:bg-[#141821]"
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-base font-semibold text-slate-900 dark:text-slate-100">
            <CheckCircle2 className="h-5 w-5 text-emerald-600 dark:text-emerald-400" />
            <span>记录看过的电影 / 剧集</span>
          </div>
          <button
            type="button"
            onClick={closeLogWatchedModal}
            aria-label="关闭记录看过弹窗"
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            void submitNow();
          }}
          className="mt-4 space-y-4"
        >
          {/* 1. 选片或手动输入片名 */}
          <div>
            <label
              htmlFor="log-watched-movie-input"
              className="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              搜索影片（或直接输入片名手动记录）
            </label>

            {selectedSug ? (
              <div className="flex items-center gap-3 rounded-xl border border-emerald-200 bg-emerald-50/60 p-2.5 dark:border-emerald-500/30 dark:bg-emerald-500/10">
                <PosterImage
                  url={selectedDetail?.poster_url || selectedSug.poster_url || ''}
                  title={selectedSug.title}
                  year={selectedSug.year}
                  className="aspect-[2/3] w-11 shrink-0 rounded-lg"
                />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="truncate text-sm font-bold text-slate-900 dark:text-slate-100">
                      {selectedDetail?.title || selectedSug.title}
                    </span>
                    {selectedDetail?.year || selectedSug.year ? (
                      <span className="shrink-0 font-mono text-xs text-slate-500">
                        ({selectedDetail?.year || selectedSug.year})
                      </span>
                    ) : null}
                  </div>
                  <p className="mt-0.5 truncate text-xs text-slate-500 dark:text-slate-400">
                    {loadingDetail
                      ? '正在补全影片类型与评分…'
                      : selectedDetail?.genres?.length
                        ? `${(selectedDetail.regions || []).slice(0, 2).join(' ')} · ${selectedDetail.genres.slice(0, 3).join(' / ')}`
                        : selectedSug.subtitle || '已匹配影片'}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={handleClearSelected}
                  className="shrink-0 rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
                >
                  重选
                </button>
              </div>
            ) : (
              <div className="space-y-2">
                <div className="relative">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
                  <input
                    id="log-watched-movie-input"
                    ref={queryInputRef}
                    type="text"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    onCompositionStart={() => {
                      composingRef.current = true;
                    }}
                    onCompositionEnd={(e) => {
                      composingRef.current = false;
                      setQuery(e.currentTarget.value);
                    }}
                    onKeyDown={handleQueryKeyDown}
                    placeholder="输入片名或拼音，如：星际穿越"
                    className="w-full rounded-xl border border-slate-300 bg-white py-2.5 pl-9 pr-9 text-base text-slate-900 placeholder:text-slate-400 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-500/20 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                  />
                  {searching ? (
                    <Loader2 className="absolute right-3 top-1/2 h-4 w-4 -translate-y-1/2 animate-spin text-slate-400" />
                  ) : null}
                </div>

                {suggestions.length > 0 ? (
                  <div className="max-h-52 overflow-y-auto rounded-xl border border-slate-200 bg-white p-1 shadow-sm dark:border-slate-700 dark:bg-slate-900">
                    {suggestions.map((sug, idx) => (
                      <button
                        key={`${sug.source || 'db'}:${sug.media_id || sug.id || sug.title}:${idx}`}
                        type="button"
                        onClick={() => handlePickSuggestion(sug)}
                        className="flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left transition-colors hover:bg-slate-100 dark:hover:bg-slate-800"
                      >
                        <PosterImage
                          url={sug.poster_url || ''}
                          title={sug.title}
                          year={sug.year}
                          className="aspect-[2/3] w-8 shrink-0 rounded-md"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate text-sm font-medium text-slate-900 dark:text-slate-100">
                              {sug.title}
                            </span>
                            {sug.year ? (
                              <span className="shrink-0 font-mono text-xs text-slate-400">
                                {sug.year}
                              </span>
                            ) : null}
                          </div>
                          {sug.subtitle ? (
                            <p className="truncate text-xs text-slate-500 dark:text-slate-400">
                              {sug.subtitle}
                            </p>
                          ) : null}
                        </div>
                      </button>
                    ))}
                  </div>
                ) : query.trim() && !searching ? (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-dashed border-slate-200 bg-slate-50/70 px-3 py-2 text-xs text-slate-500 dark:border-slate-700 dark:bg-slate-900/50 dark:text-slate-400">
                    <span className="inline-flex items-center gap-1">
                      <Film className="h-3.5 w-3.5" />
                      直接手动记录为：
                    </span>
                    <div className="flex items-center gap-1">
                      {(
                        [
                          { id: 'movie', label: '电影' },
                          { id: 'tv', label: '剧集' },
                          { id: 'anime', label: '动漫' },
                        ] as const
                      ).map((opt) => (
                        <button
                          key={opt.id}
                          type="button"
                          onClick={() => setManualMediaType(opt.id)}
                          className={`rounded-md px-2 py-0.5 text-xs font-medium ${
                            manualMediaType === opt.id
                              ? 'bg-emerald-600 text-white'
                              : 'bg-white text-slate-600 dark:bg-slate-800 dark:text-slate-300'
                          }`}
                        >
                          {opt.label}
                        </button>
                      ))}
                    </div>
                  </div>
                ) : null}
              </div>
            )}
          </div>

          {/* 2. 什么时候看过（观影日期） */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <label
                htmlFor="log-watched-date-input"
                className="inline-flex items-center gap-1 text-xs font-medium text-slate-700 dark:text-slate-300"
              >
                <Calendar className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                <span>什么时候看过</span>
              </label>
              <div className="flex items-center gap-1">
                {[
                  { label: '今天', val: todayDateString() },
                  { label: '昨天', val: daysAgoDateString(1) },
                  { label: '前天', val: daysAgoDateString(2) },
                ].map((quick) => (
                  <button
                    key={quick.label}
                    type="button"
                    onClick={() => setWatchedAt(quick.val)}
                    className={`rounded-lg px-2 py-0.5 text-xs font-medium transition-colors ${
                      watchedAt === quick.val
                        ? 'bg-emerald-600 text-white'
                        : 'bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-300'
                    }`}
                  >
                    {quick.label}
                  </button>
                ))}
              </div>
            </div>
            <input
              id="log-watched-date-input"
              type="date"
              value={watchedAt}
              max={todayDateString()}
              onChange={(e) => setWatchedAt(e.target.value)}
              className="w-full rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-base text-slate-900 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-500/20 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>

          {/* 3. 个人打星（可选） */}
          <div className="flex items-center justify-between gap-2 rounded-xl border border-slate-200/80 bg-slate-50/70 px-3.5 py-2.5 dark:border-slate-800 dark:bg-slate-900/50">
            <span className="text-xs font-medium text-slate-600 dark:text-slate-300">
              个人打星（可选）
            </span>
            <div className="flex items-center gap-1">
              {[1, 2, 3, 4, 5].map((star) => (
                <button
                  key={star}
                  type="button"
                  aria-label={`记录打分 ${star} 星`}
                  onClick={() =>
                    setPersonalRating((prev) => (prev === star ? 0 : star))
                  }
                  className="rounded-md p-1 transition-transform hover:scale-110"
                >
                  <Star
                    className={`h-5 w-5 ${
                      star <= personalRating
                        ? 'fill-amber-400 text-amber-400'
                        : 'text-slate-300 dark:text-slate-600'
                    }`}
                  />
                </button>
              ))}
            </div>
          </div>

          {/* 4. 一句话观影短评（可选） */}
          <div>
            <label
              htmlFor="log-watched-note-input"
              className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              一句话观影感受（可选）
            </label>
            <textarea
              id="log-watched-note-input"
              rows={2}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="和谁一起看、最喜欢的桥段或重温感想…"
              className="w-full rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-500/20 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>

          <div className="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={closeLogWatchedModal}
              className="rounded-xl border border-slate-200 px-4 py-2 text-sm font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-5 py-2 text-sm font-semibold text-white shadow-sm transition-colors hover:bg-emerald-700 disabled:opacity-60"
            >
              {submitting ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  <span>保存中…</span>
                </>
              ) : (
                <span>保存观影记录</span>
              )}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
