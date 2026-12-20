import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Clock, Loader2, Search, Star, Trash2, X } from 'lucide-react';
import { deleteSearchHistory, getSearchHistory, getSearchSuggest } from '../api';
import { useUI } from '../context/UIContext';
import type { SuggestItem } from '../types';
import { PosterImage } from './PosterImage';

const LOCAL_HISTORY_KEY = 'reelpan_local_history_v1';

function readLocalHistory(): string[] {
  try {
    const raw = localStorage.getItem(LOCAL_HISTORY_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      return parsed.filter((s): s is string => typeof s === 'string' && Boolean(s.trim()));
    }
  } catch {
    // ignore
  }
  return [];
}

function writeLocalHistory(list: string[]) {
  try {
    localStorage.setItem(LOCAL_HISTORY_KEY, JSON.stringify(list.slice(0, 15)));
  } catch {
    // ignore
  }
}

export function pushLocalSearchHistory(keyword: string) {
  const clean = keyword.trim();
  if (!clean) return;
  const prev = readLocalHistory().filter(
    (k) => k.toLowerCase() !== clean.toLowerCase()
  );
  writeLocalHistory([clean, ...prev]);
}

interface SearchBoxProps {
  initialValue?: string;
  placeholder?: string;
  size?: 'sm' | 'md' | 'lg';
  autoFocus?: boolean;
  focusPriority?: number;
  loading?: boolean;
  enableDropdown?: boolean;
  onSubmitSearch: (keyword: string, aliases?: string[]) => void;
}

type DropdownEntry =
  | { kind: 'history'; keyword: string }
  | { kind: 'suggest'; item: SuggestItem };

/**
 * 全站统一搜索框：
 * 1. 永远只有唯一一个「搜索」主按钮，同词再点自动触发实时重搜；
 * 2. 输入框字号强制 text-base (>=16px)，杜绝 iOS Safari 自动放大；
 * 3. isComposing / keyCode===229 仅在 onKeyDown 拦截 Enter/Escape；
 *    鼠标或手指点击「搜索」按钮永远直接读取 inputRef.current?.value 立即提交！
 */
export function SearchBox({
  initialValue = '',
  placeholder = '输入电影、剧集、动漫、演员或拼音缩写…',
  size = 'md',
  autoFocus = false,
  focusPriority = 1,
  loading = false,
  enableDropdown = true,
  onSubmitSearch,
}: SearchBoxProps) {
  const { registerSearchInput } = useUI();
  const [draft, setDraft] = useState(initialValue);
  const [dropdownOpen, setDropdownOpen] = useState(false);
  const [historyList, setHistoryList] = useState<string[]>(readLocalHistory);
  const [suggestions, setSuggestions] = useState<SuggestItem[]>([]);
  const [suggestLoading, setSuggestLoading] = useState(false);
  const [activeIndex, setActiveIndex] = useState(-1);

  const containerRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const composingRef = useRef(false);

  useEffect(() => {
    setDraft(initialValue);
  }, [initialValue]);

  useEffect(() => {
    return registerSearchInput(inputRef.current, focusPriority);
  }, [registerSearchInput, focusPriority]);

  useEffect(() => {
    if (autoFocus) {
      inputRef.current?.focus();
    }
  }, [autoFocus]);

  // 点击外部收起下拉
  useEffect(() => {
    if (!dropdownOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (
        containerRef.current &&
        !containerRef.current.contains(e.target as Node)
      ) {
        setDropdownOpen(false);
        setActiveIndex(-1);
      }
    };
    document.addEventListener('mousedown', onPointerDown);
    return () => document.removeEventListener('mousedown', onPointerDown);
  }, [dropdownOpen]);

  const loadHistory = useCallback(async () => {
    const local = readLocalHistory();
    setHistoryList(local);
    try {
      const remote = await getSearchHistory(12);
      const merged: string[] = [...local];
      const seen = new Set(local.map((s) => s.toLowerCase()));
      for (const h of remote.items) {
        const kw = (h.keyword || '').trim();
        if (kw && !seen.has(kw.toLowerCase())) {
          seen.add(kw.toLowerCase());
          merged.push(kw);
        }
      }
      setHistoryList(merged.slice(0, 12));
    } catch {
      // 离线或静默回退本地历史
    }
  }, []);

  // 实时双语/拼音联想防抖请求
  useEffect(() => {
    if (!enableDropdown || !dropdownOpen) return;
    const q = draft.trim();
    if (!q) {
      setSuggestions([]);
      setSuggestLoading(false);
      return;
    }

    const controller = new AbortController();
    setSuggestLoading(true);
    const timer = window.setTimeout(async () => {
      try {
        const res = await getSearchSuggest(q, 8, controller.signal);
        setSuggestions(res.items);
        setActiveIndex(-1);
      } catch {
        if (!controller.signal.aborted) {
          setSuggestions([]);
        }
      } finally {
        if (!controller.signal.aborted) {
          setSuggestLoading(false);
        }
      }
    }, 180);

    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [draft, dropdownOpen, enableDropdown]);

  const triggerSearchNow = useCallback(
    (explicitKeyword?: string, aliases?: string[]) => {
      // R-04 硬铁律：点击搜索按钮或确认提交时，绝不检查 isComposing / composingRef！
      // 直接从真实 DOM inputRef.current?.value 读取候选词/输入文本立即提交！
      const rawValue =
        explicitKeyword !== undefined
          ? explicitKeyword
          : (inputRef.current?.value ?? draft);
      const clean = rawValue.trim();
      if (!clean) {
        inputRef.current?.focus();
        return;
      }
      composingRef.current = false;
      setDraft(clean);
      setDropdownOpen(false);
      setActiveIndex(-1);
      pushLocalSearchHistory(clean);
      setHistoryList(readLocalHistory());
      onSubmitSearch(clean, aliases);
    },
    [draft, onSubmitSearch]
  );

  const selectSuggestItem = (item: SuggestItem) => {
    const aliasSet = new Set<string>();
    if (item.original_title && item.original_title.trim() !== item.title.trim()) {
      aliasSet.add(item.original_title.trim());
    }
    if (Array.isArray(item.aliases)) {
      for (const a of item.aliases) {
        if (a && a.trim() && a.trim() !== item.title.trim()) {
          aliasSet.add(a.trim());
        }
      }
    }
    triggerSearchNow(item.title, [...aliasSet].slice(0, 4));
  };

  const entries: DropdownEntry[] =
    draft.trim().length > 0
      ? suggestions.map((item) => ({ kind: 'suggest', item }))
      : historyList.map((keyword) => ({ kind: 'history', keyword }));

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    // R-04：isComposing / keyCode === 229 仅用于键盘 onKeyDown 拦截 Enter 与 Escape
    const isIME =
      composingRef.current || e.nativeEvent.isComposing || e.keyCode === 229;

    if (e.key === 'Enter') {
      e.preventDefault();
      if (isIME) {
        return;
      }
      if (dropdownOpen && activeIndex >= 0 && activeIndex < entries.length) {
        const chosen = entries[activeIndex];
        if (chosen.kind === 'history') {
          triggerSearchNow(chosen.keyword);
        } else {
          selectSuggestItem(chosen.item);
        }
        return;
      }
      triggerSearchNow();
      return;
    }

    if (e.key === 'Escape') {
      if (isIME) return;
      if (dropdownOpen) {
        e.preventDefault();
        setDropdownOpen(false);
        setActiveIndex(-1);
      }
      return;
    }

    if (isIME || !enableDropdown) return;

    if (e.key === 'ArrowDown') {
      if (!dropdownOpen) {
        setDropdownOpen(true);
        return;
      }
      if (entries.length > 0) {
        e.preventDefault();
        setActiveIndex((prev) => (prev + 1) % entries.length);
      }
    } else if (e.key === 'ArrowUp') {
      if (dropdownOpen && entries.length > 0) {
        e.preventDefault();
        setActiveIndex((prev) => (prev <= 0 ? entries.length - 1 : prev - 1));
      }
    }
  };

  const handleRemoveHistoryItem = async (
    e: React.MouseEvent,
    keyword: string
  ) => {
    e.preventDefault();
    e.stopPropagation();
    const next = historyList.filter(
      (k) => k.toLowerCase() !== keyword.toLowerCase()
    );
    setHistoryList(next);
    writeLocalHistory(next);
    try {
      await deleteSearchHistory({ keyword });
    } catch {
      // ignore
    }
  };

  const handleClearAllHistory = async (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setHistoryList([]);
    writeLocalHistory([]);
    try {
      await deleteSearchHistory({ all: true });
    } catch {
      // ignore
    }
  };

  const heightClasses =
    size === 'lg'
      ? 'h-13 sm:h-14 pl-4 pr-2'
      : size === 'sm'
        ? 'h-10 pl-3 pr-1.5'
        : 'h-12 pl-3.5 pr-1.5';

  const buttonClasses =
    size === 'lg'
      ? 'h-10 sm:h-10 px-5 text-base'
      : size === 'sm'
        ? 'h-7 px-3 text-sm'
        : 'h-9 px-4 text-sm';

  return (
    <div ref={containerRef} className="relative w-full min-w-0">
      <form
        role="search"
        onSubmit={(e) => {
          e.preventDefault();
          triggerSearchNow();
        }}
        className={`flex w-full min-w-0 items-center gap-1.5 rounded-2xl border border-slate-300/90 bg-white shadow-xs transition-all focus-within:border-brand-500 focus-within:ring-3 focus-within:ring-brand-500/15 dark:border-slate-700/90 dark:bg-[#141821] dark:focus-within:border-brand-400 ${heightClasses}`}
      >
        <Search className="h-4 w-4 shrink-0 text-slate-400 dark:text-slate-500" />
        <input
          ref={inputRef}
          type="text"
          enterKeyHint="search"
          autoComplete="off"
          spellCheck={false}
          value={draft}
          placeholder={placeholder}
          aria-label="搜索影视或网盘资源"
          onFocus={() => {
            if (enableDropdown) {
              setDropdownOpen(true);
              if (!draft.trim()) {
                void loadHistory();
              }
            }
          }}
          onChange={(e) => {
            setDraft(e.target.value);
            if (enableDropdown && !dropdownOpen) {
              setDropdownOpen(true);
            }
          }}
          onCompositionStart={() => {
            composingRef.current = true;
          }}
          onCompositionEnd={(e) => {
            composingRef.current = false;
            setDraft(e.currentTarget.value);
          }}
          onKeyDown={handleKeyDown}
          className="min-w-0 flex-1 bg-transparent py-1 text-base text-slate-900 placeholder:text-slate-400 focus:outline-none dark:text-slate-100 dark:placeholder:text-slate-500"
        />

        {draft ? (
          <button
            type="button"
            onClick={() => {
              setDraft('');
              setSuggestions([]);
              setActiveIndex(-1);
              inputRef.current?.focus();
            }}
            aria-label="清空输入"
            className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-slate-400 hover:bg-slate-100 hover:text-slate-600 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          >
            <X className="h-4 w-4" />
          </button>
        ) : null}

        <button
          type="submit"
          className={`inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-brand-600 font-semibold text-white shadow-2xs transition-colors hover:bg-brand-700 active:bg-brand-800 ${buttonClasses}`}
        >
          {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : null}
          <span>搜索</span>
        </button>
      </form>

      {enableDropdown &&
      dropdownOpen &&
      (entries.length > 0 || suggestLoading) ? (
        <div
          role="listbox"
          aria-label="搜索联想与历史"
          className="absolute left-0 right-0 top-[calc(100%+0.4rem)] z-40 max-h-96 overflow-y-auto rounded-2xl border border-slate-200 bg-white p-2 shadow-xl dark:border-slate-800 dark:bg-[#161b26]"
        >
          {draft.trim().length === 0 ? (
            <div>
              <div className="flex items-center justify-between px-2.5 py-1.5 text-xs text-slate-500 dark:text-slate-400">
                <span className="flex items-center gap-1.5 font-medium">
                  <Clock className="h-3.5 w-3.5" />
                  最近搜索
                </span>
                <button
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={handleClearAllHistory}
                  className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs text-slate-400 hover:bg-slate-100 hover:text-rose-600 dark:hover:bg-slate-800 dark:hover:text-rose-400"
                >
                  <Trash2 className="h-3 w-3" />
                  清空历史
                </button>
              </div>
              <div className="mt-0.5 space-y-0.5">
                {entries.map((entry, idx) =>
                  entry.kind === 'history' ? (
                    <div
                      key={entry.keyword}
                      role="option"
                      aria-selected={activeIndex === idx}
                      onMouseEnter={() => setActiveIndex(idx)}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => triggerSearchNow(entry.keyword)}
                      className={`flex cursor-pointer items-center justify-between gap-2 rounded-xl px-3 py-2 text-sm transition-colors ${
                        activeIndex === idx
                          ? 'bg-brand-50 text-brand-700 dark:bg-brand-500/15 dark:text-brand-300'
                          : 'text-slate-700 hover:bg-slate-50 dark:text-slate-200 dark:hover:bg-slate-800/70'
                      }`}
                    >
                      <span className="min-w-0 truncate">{entry.keyword}</span>
                      <button
                        type="button"
                        aria-label={`删除历史 ${entry.keyword}`}
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={(e) => handleRemoveHistoryItem(e, entry.keyword)}
                        className="rounded-md p-1 text-slate-400 hover:bg-slate-200/70 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ) : null
                )}
              </div>
            </div>
          ) : (
            <div>
              <div className="flex items-center justify-between px-2.5 py-1 text-xs text-slate-500 dark:text-slate-400">
                <span>影视双语 / 拼音联想</span>
                {suggestLoading ? (
                  <span className="inline-flex items-center gap-1">
                    <Loader2 className="h-3 w-3 animate-spin" />
                    匹配中
                  </span>
                ) : null}
              </div>
              <div className="mt-0.5 space-y-1">
                {entries.map((entry, idx) =>
                  entry.kind === 'suggest' ? (
                    <div
                      key={`${entry.item.source || 'db'}-${entry.item.id}-${idx}`}
                      role="option"
                      aria-selected={activeIndex === idx}
                      onMouseEnter={() => setActiveIndex(idx)}
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => selectSuggestItem(entry.item)}
                      className={`flex cursor-pointer items-center gap-3 rounded-xl p-2 transition-colors ${
                        activeIndex === idx
                          ? 'bg-brand-50 dark:bg-brand-500/15'
                          : 'hover:bg-slate-50 dark:hover:bg-slate-800/70'
                      }`}
                    >
                      <PosterImage
                        url={entry.item.poster_url}
                        title={entry.item.title}
                        year={entry.item.year}
                        className="h-12 w-9 shrink-0 rounded-md"
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                            {entry.item.title}
                          </span>
                          {entry.item.year ? (
                            <span className="shrink-0 text-xs font-mono text-slate-400">
                              {entry.item.year}
                            </span>
                          ) : null}
                        </div>
                        {entry.item.original_title ||
                        entry.item.sub_title ||
                        entry.item.subtitle ? (
                          <p className="truncate text-xs text-slate-500 dark:text-slate-400">
                            {entry.item.original_title ||
                              entry.item.sub_title ||
                              entry.item.subtitle}
                          </p>
                        ) : null}
                      </div>
                      {entry.item.rating && entry.item.rating > 0 ? (
                        <span className="inline-flex shrink-0 items-center gap-1 rounded-md border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-xs font-semibold text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300">
                          <Star className="h-3 w-3 fill-amber-400 text-amber-500" />
                          {entry.item.rating.toFixed(1)}
                        </span>
                      ) : null}
                    </div>
                  ) : null
                )}
              </div>
            </div>
          )}
        </div>
      ) : null}
    </div>
  );
}
