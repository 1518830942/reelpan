import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  HardDrive,
  Loader2,
  MessageSquarePlus,
  Sparkles,
  X,
} from 'lucide-react';
import { useLocation, useSearchParams } from 'react-router-dom';
import {
  checkResources,
  deleteSavedResource,
  mergeResourceBatch,
  saveResourceBookmark,
  streamSearch,
} from '../api';
import { QrModal } from '../components/QrModal';
import { ResourceCard } from '../components/ResourceCard';
import { SearchBox } from '../components/SearchBox';
import { useToast } from '../context/ToastContext';
import { useUI } from '../context/UIContext';
import type {
  QualityFilter,
  Resource,
  SearchStats,
  SortMode,
} from '../types';
import {
  DRIVE_TABS,
  getDriveMeta,
  hasSubtitleSignal,
  matchesDriveTab,
  matchesQualityFilter,
  normalizeDriveId,
  sortResources,
} from '../utils/drives';
import {
  buildSearchOwnerKey,
  DEFAULT_SEARCH_UI,
  getSearchSnapshot,
  normalizeKeyword,
  parseAliasesParam,
  saveSearchSnapshot,
  type SearchFilterState,
  updateResourceInSnapshots,
  updateSearchSnapshotUI,
} from '../utils/searchSession';

interface SearchViewState {
  ownerKey: string;
  keyword: string;
  aliases: string[];
  items: Resource[];
  stats: SearchStats | null;
  warnings: string[];
  loading: boolean;
  phaseText: string;
  fromSnapshot: boolean;
}

const QUALITY_PILLS: Array<{ id: QualityFilter; label: string }> = [
  { id: 'all', label: '全部画质' },
  { id: '4k', label: '4K / 2160P' },
  { id: 'remux', label: 'REMUX / 原盘' },
  { id: '1080p', label: '1080P' },
  { id: 'hdr', label: 'HDR / 杜比' },
];

const SORT_OPTIONS: Array<{ id: SortMode; label: string }> = [
  { id: 'relevance', label: '综合相关度' },
  { id: 'quality', label: '画质规格优先' },
  { id: 'size', label: '文件体积从大到小' },
  { id: 'latest', label: '最新发布优先' },
  { id: 'valid', label: '已验有效优先' },
];

function readFiltersFromUrlOrSnapshot(
  params: URLSearchParams,
  snapUi?: SearchFilterState
): SearchFilterState {
  const base = snapUi ? { ...DEFAULT_SEARCH_UI, ...snapUi } : { ...DEFAULT_SEARCH_UI };
  const urlDrive = params.get('drive');
  const urlQuality = params.get('quality') as QualityFilter | null;
  const urlSort = params.get('sort') as SortMode | null;
  const urlOnlyValid = params.get('onlyValid');
  const urlSub = params.get('sub');

  return {
    ...base,
    drive: urlDrive || base.drive || 'all',
    quality:
      urlQuality && ['all', '4k', 'remux', '1080p', 'hdr'].includes(urlQuality)
        ? urlQuality
        : base.quality,
    sort:
      urlSort &&
      ['relevance', 'quality', 'size', 'latest', 'valid'].includes(urlSort)
        ? urlSort
        : base.sort,
    onlyValid:
      urlOnlyValid !== null
        ? urlOnlyValid === '1' || urlOnlyValid === 'true'
        : base.onlyValid,
    subtitleOnly:
      urlSub !== null ? urlSub === '1' || urlSub === 'true' : base.subtitleOnly,
  };
}

export default function SearchPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const { showToast } = useToast();
  const { openWishModal, openLogWatchedModal } = useUI();

  const currentKeyword = normalizeKeyword(
    searchParams.get('q') || searchParams.get('keyword') || ''
  );
  const currentAliases = useMemo(
    () => parseAliasesParam(searchParams.get('aliases')),
    [searchParams]
  );
  const currentOwnerKey = useMemo(
    () => buildSearchOwnerKey(currentKeyword, currentAliases),
    [currentKeyword, currentAliases]
  );

  // R-05：首帧同步读取会话缓存，实现详情页后退 <50ms 零闪烁原位秒恢复
  const initialSnapshot = useMemo(
    () => getSearchSnapshot(currentOwnerKey),
    // 仅在首屏挂载时读取用于初始化 state
    // eslint-disable-next-line react-hooks/exhaustive-deps
    []
  );

  const [view, setView] = useState<SearchViewState>(() => {
    if (
      currentOwnerKey &&
      initialSnapshot &&
      initialSnapshot.ownerKey === currentOwnerKey &&
      (initialSnapshot.items.length > 0 || initialSnapshot.completed)
    ) {
      return {
        ownerKey: currentOwnerKey,
        keyword: currentKeyword,
        aliases: currentAliases,
        items: initialSnapshot.items,
        stats: initialSnapshot.stats,
        warnings: initialSnapshot.warnings || [],
        loading: false,
        phaseText: '',
        fromSnapshot: true,
      };
    }
    return {
      ownerKey: currentOwnerKey,
      keyword: currentKeyword,
      aliases: currentAliases,
      items: [],
      stats: null,
      warnings: [],
      loading: Boolean(currentKeyword),
      phaseText: currentKeyword ? '正在连接多源聚合检索引擎…' : '',
      fromSnapshot: false,
    };
  });

  const [filters, setFilters] = useState<SearchFilterState>(() =>
    readFiltersFromUrlOrSnapshot(searchParams, initialSnapshot?.ui)
  );

  const [checkingIds, setCheckingIds] = useState<Set<string>>(new Set());
  const [batchChecking, setBatchChecking] = useState(false);
  const [qrResource, setQrResource] = useState<Resource | null>(null);

  const activeOwnerKeyRef = useRef(currentOwnerKey);
  activeOwnerKeyRef.current = currentOwnerKey;

  const filtersRef = useRef(filters);
  filtersRef.current = filters;

  const abortRef = useRef<AbortController | null>(null);
  const runSeqRef = useRef(0);
  const pendingScrollRestoreRef = useRef<number | null>(
    initialSnapshot && initialSnapshot.ownerKey === currentOwnerKey
      ? initialSnapshot.ui.scrollY
      : null
  );

  // 首帧同步恢复原滚动位置 scrollY
  useLayoutEffect(() => {
    if (
      pendingScrollRestoreRef.current !== null &&
      pendingScrollRestoreRef.current > 0
    ) {
      const targetY = pendingScrollRestoreRef.current;
      pendingScrollRestoreRef.current = null;
      window.scrollTo(0, targetY);
    }
  }, [view.ownerKey]);

  const executeStreamSearch = useCallback(
    (reqKeyword: string, reqAliases: string[], forceRefresh: boolean) => {
      const reqOwnerKey = buildSearchOwnerKey(reqKeyword, reqAliases);
      if (!reqOwnerKey) return;

      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      const seq = ++runSeqRef.current;

      let accItems: Resource[] = [];
      let accStats: SearchStats | null = null;
      const accWarnings: string[] = [];

      const uiForKey = forceRefresh
        ? { ...filtersRef.current, scrollY: 0 }
        : DEFAULT_SEARCH_UI;

      setView({
        ownerKey: reqOwnerKey,
        keyword: reqKeyword,
        aliases: reqAliases,
        items: [],
        stats: null,
        warnings: [],
        loading: true,
        phaseText: forceRefresh
          ? '正在跳过缓存实时重新检索全网源…'
          : '正在并发检索公开频道与全网聚合源…',
        fromSnapshot: false,
      });

      const commitIfActive = (completed: boolean, phaseText: string) => {
        // R-05 铁律：仅往当前请求自身的不可变 reqOwnerKey 写快照，绝不跨词污染！
        saveSearchSnapshot({
          ownerKey: reqOwnerKey,
          keyword: reqKeyword,
          aliases: reqAliases,
          items: accItems,
          stats: accStats,
          warnings: [...accWarnings],
          completed,
          updatedAt: Date.now(),
          ui: {
            ...uiForKey,
            ...(activeOwnerKeyRef.current === reqOwnerKey
              ? filtersRef.current
              : {}),
          },
        });

        if (
          activeOwnerKeyRef.current === reqOwnerKey &&
          runSeqRef.current === seq &&
          !controller.signal.aborted
        ) {
          setView({
            ownerKey: reqOwnerKey,
            keyword: reqKeyword,
            aliases: reqAliases,
            items: [...accItems],
            stats: accStats,
            warnings: [...accWarnings],
            loading: !completed,
            phaseText,
            fromSnapshot: false,
          });
        }
      };

      void streamSearch(
        {
          keyword: reqKeyword,
          aliases: reqAliases,
          refresh: forceRefresh,
          signal: controller.signal,
        },
        {
          onProgress: (msg) => {
            if (
              activeOwnerKeyRef.current === reqOwnerKey &&
              runSeqRef.current === seq &&
              !controller.signal.aborted
            ) {
              setView((prev) =>
                prev.ownerKey === reqOwnerKey
                  ? { ...prev, phaseText: msg }
                  : prev
              );
            }
          },
          onItems: (incoming, replace, stats) => {
            if (controller.signal.aborted) return;
            accItems = mergeResourceBatch(accItems, incoming, replace);
            if (stats) accStats = stats;
            commitIfActive(
              false,
              `已聚合 ${accItems.length} 条去重资源，正在继续合流…`
            );
          },
          onWarning: (warn) => {
            if (controller.signal.aborted) return;
            if (!accWarnings.includes(warn)) {
              accWarnings.push(warn);
              commitIfActive(false, '部分上游响应较慢，已优先展示可用结果');
            }
          },
          onError: (errMsg) => {
            if (controller.signal.aborted) return;
            if (!accWarnings.includes(errMsg)) {
              accWarnings.push(errMsg);
            }
            commitIfActive(true, '');
          },
          onDone: (finalStats) => {
            if (controller.signal.aborted) return;
            if (finalStats) {
              accStats = finalStats;
            } else if (!accStats) {
              accStats = { total: accItems.length };
            }
            commitIfActive(true, '');
          },
        }
      );
    },
    []
  );

  // 监听 URL 关键词/别名变化（新词优先命中 5 分钟内有效快照，否则拉起 SSE 流）
  useEffect(() => {
    if (!currentKeyword || !currentOwnerKey) {
      abortRef.current?.abort();
      setView({
        ownerKey: '',
        keyword: '',
        aliases: [],
        items: [],
        stats: null,
        warnings: [],
        loading: false,
        phaseText: '',
        fromSnapshot: false,
      });
      return;
    }

    // 若当前视图已经是该 ownerKey（例如首屏已同步从快照恢复，或刚由按钮触发），避免重复请求
    if (
      view.ownerKey === currentOwnerKey &&
      (view.fromSnapshot || view.items.length > 0 || !view.loading)
    ) {
      // 检查首屏无快照、尚未发起流的情况
      const snap = getSearchSnapshot(currentOwnerKey);
      if (snap && (snap.items.length > 0 || snap.completed)) {
        return;
      }
    }

    const cached = getSearchSnapshot(currentOwnerKey);
    if (cached && cached.ownerKey === currentOwnerKey && cached.items.length > 0) {
      abortRef.current?.abort();
      const restoredFilters = readFiltersFromUrlOrSnapshot(
        searchParams,
        cached.ui
      );
      setFilters(restoredFilters);
      pendingScrollRestoreRef.current = cached.ui.scrollY;
      setView({
        ownerKey: currentOwnerKey,
        keyword: currentKeyword,
        aliases: currentAliases,
        items: cached.items,
        stats: cached.stats,
        warnings: cached.warnings || [],
        loading: false,
        phaseText: '',
        fromSnapshot: true,
      });
      return;
    }

    setFilters(readFiltersFromUrlOrSnapshot(searchParams));
    executeStreamSearch(currentKeyword, currentAliases, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [currentOwnerKey]);

  // 组件卸载时中止未完成流
  useEffect(() => {
    return () => {
      abortRef.current?.abort();
    };
  }, []);

  const syncFiltersToStateAndCache = useCallback(
    (patch: Partial<SearchFilterState>, syncUrl = true) => {
      setFilters((prev) => {
        const next = { ...prev, ...patch };
        filtersRef.current = next;
        if (currentOwnerKey) {
          updateSearchSnapshotUI(currentOwnerKey, next);
        }
        if (syncUrl && currentKeyword) {
          const nextParams = new URLSearchParams(searchParams.toString());
          if (next.drive && next.drive !== 'all') {
            nextParams.set('drive', next.drive);
          } else {
            nextParams.delete('drive');
          }
          if (next.quality && next.quality !== 'all') {
            nextParams.set('quality', next.quality);
          } else {
            nextParams.delete('quality');
          }
          if (next.sort && next.sort !== 'relevance') {
            nextParams.set('sort', next.sort);
          } else {
            nextParams.delete('sort');
          }
          if (next.onlyValid) {
            nextParams.set('onlyValid', '1');
          } else {
            nextParams.delete('onlyValid');
          }
          if (next.subtitleOnly) {
            nextParams.set('sub', '1');
          } else {
            nextParams.delete('sub');
          }
          setSearchParams(nextParams, { replace: true });
        }
        return next;
      });
    },
    [currentOwnerKey, currentKeyword, searchParams, setSearchParams]
  );

  /**
   * R-02 & R-05 搜索提交处理：
   * - 若关键词未变（同词再点「搜索」或按回车）：自动以 refresh=true 触发实时重搜！
   * - 若输入了新关键词：切换 URL 参数（新片名若有 5 分钟内快照则秒出，否则拉新流，绝不串入旧片缓存！）
   */
  const handleSearchBoxSubmit = (rawInput: string, incomingAliases?: string[]) => {
    const nextKw = normalizeKeyword(rawInput);
    if (!nextKw) return;

    const isSameKeyword =
      nextKw.toLowerCase() === currentKeyword.toLowerCase();

    if (isSameKeyword && (!incomingAliases || incomingAliases.length === 0)) {
      // 同词再点唯一「搜索」按钮 -> 自动以 refresh=true 触发实时重搜！
      executeStreamSearch(currentKeyword, currentAliases, true);
      return;
    }

    const nextAliases =
      incomingAliases && incomingAliases.length > 0 ? incomingAliases : [];
    const nextOwnerKey = buildSearchOwnerKey(nextKw, nextAliases);

    const qs = new URLSearchParams();
    qs.set('q', nextKw);
    if (nextAliases.length > 0) {
      qs.set('aliases', nextAliases.join(','));
    }

    if (nextOwnerKey === currentOwnerKey) {
      executeStreamSearch(nextKw, nextAliases, true);
      return;
    }

    setSearchParams(qs, { replace: false });
  };

  const handleRemoveAliases = () => {
    if (!currentKeyword) return;
    const qs = new URLSearchParams(searchParams.toString());
    qs.delete('aliases');
    setSearchParams(qs, { replace: false });
  };

  // R-05 双保险：仅渲染 ownerKey 与当前 URL 完全一致的结果，彻底消灭一帧残留
  const rawActiveItems = useMemo(
    () => (view.ownerKey === currentOwnerKey ? view.items : []),
    [view.ownerKey, view.items, currentOwnerKey]
  );

  // 区分主匹配与底部折叠的弱相关仅简介提及结果
  const allPrimaryItems = useMemo(
    () => rawActiveItems.filter((r) => r.match_level !== 'mention'),
    [rawActiveItems]
  );
  const allMentionItems = useMemo(
    () => rawActiveItems.filter((r) => r.match_level === 'mention'),
    [rawActiveItems]
  );

  // 各网盘实时计数（基于主匹配列表；若主匹配为 0 而提及列表有，则合并统计避免全 0）
  const countingBase =
    allPrimaryItems.length > 0 ? allPrimaryItems : rawActiveItems;

  const driveCounts = useMemo(() => {
    const counts: Record<string, number> = { all: countingBase.length };
    for (const tab of DRIVE_TABS) {
      if (tab.id !== 'all') counts[tab.id] = 0;
    }
    for (const item of countingBase) {
      const norm = normalizeDriveId(item.drive_type);
      counts[norm] = (counts[norm] || 0) + 1;
    }
    return counts;
  }, [countingBase]);

  const applyFilterAndSort = useCallback(
    (sourceList: Resource[]) => {
      const filtered = sourceList.filter((item) => {
        if (!matchesDriveTab(item, filters.drive)) return false;
        if (!matchesQualityFilter(item, filters.quality)) return false;
        if (filters.subtitleOnly && !hasSubtitleSignal(item)) return false;
        if (
          filters.onlyValid &&
          item.check_status?.toLowerCase() !== 'valid'
        ) {
          return false;
        }
        return true;
      });
      return sortResources(filtered, filters.sort);
    },
    [filters]
  );

  const visiblePrimaryItems = useMemo(
    () => applyFilterAndSort(allPrimaryItems),
    [allPrimaryItems, applyFilterAndSort]
  );

  const visibleMentionItems = useMemo(
    () => applyFilterAndSort(allMentionItems),
    [allMentionItems, applyFilterAndSort]
  );

  // 网盘分栏按「全部 -> 有结果网盘（按数量降序）-> 0 结果网盘」排布，手机端单行顺滑横滑即可首屏直达所有有效网盘
  const orderedDriveTabs = useMemo(() => {
    const [allTab, ...rest] = DRIVE_TABS;
    const sortedRest = [...rest].sort((a, b) => {
      const ca = driveCounts[a.id] || 0;
      const cb = driveCounts[b.id] || 0;
      const aHas = ca > 0 || filters.drive === a.id ? 1 : 0;
      const bHas = cb > 0 || filters.drive === b.id ? 1 : 0;
      if (aHas !== bHas) return bHas - aHas;
      if (cb !== ca) return cb - ca;
      return 0;
    });
    return allTab ? [allTab, ...sortedRest] : sortedRest;
  }, [driveCounts, filters.drive]);

  // 其他有资源的网盘列表（供当前选中网盘为 0 条时一键切换）
  const availableOtherDrives = useMemo(
    () =>
      DRIVE_TABS.filter(
        (t) =>
          t.id !== 'all' &&
          t.id !== filters.drive &&
          (driveCounts[t.id] || 0) > 0
      ).sort((a, b) => (driveCounts[b.id] || 0) - (driveCounts[a.id] || 0)),
    [filters.drive, driveCounts]
  );

  const applyLocalResourcePatch = useCallback(
    (id: string, updater: (r: Resource) => Resource) => {
      updateResourceInSnapshots(id, updater);
      setView((prev) => ({
        ...prev,
        items: prev.items.map((it) => (it.id === id ? updater(it) : it)),
      }));
    },
    []
  );

  const handleCheckSingle = async (resource: Resource) => {
    setCheckingIds((prev) => new Set(prev).add(resource.id));
    try {
      const res = await checkResources(
        [resource.id],
        resource.passcode || undefined
      );
      const outcome = res.results.find((o) => o.id === resource.id) || res.results[0];
      if (outcome) {
        applyLocalResourcePatch(resource.id, (r) => ({
          ...r,
          check_status: outcome.status,
          check_summary: outcome.summary,
          checked_at: outcome.checked_at || Math.floor(Date.now() / 1000),
        }));
        const label =
          outcome.status === 'valid'
            ? '链接有效'
            : outcome.status === 'invalid'
              ? '链接已失效'
              : outcome.summary || '检测完成';
        showToast(label, outcome.status === 'invalid' ? 'error' : 'success');
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '测活请求失败', 'error');
    } finally {
      setCheckingIds((prev) => {
        const next = new Set(prev);
        next.delete(resource.id);
        return next;
      });
    }
  };

  const handleBatchCheck = async () => {
    const candidates = rawActiveItems
      .filter((r) => {
        if (!matchesDriveTab(r, filters.drive)) return false;
        const meta = getDriveMeta(r.drive_type);
        if (!meta.supportsCheck) return false;
        return !r.check_status || r.check_status === 'unchecked' || r.check_status === 'unknown';
      })
      .slice(0, 8);

    if (candidates.length === 0) {
      showToast('当前列表前排支持验活的资源均已检测', 'info');
      return;
    }

    setBatchChecking(true);
    try {
      const res = await checkResources(candidates.map((c) => c.id));
      const outcomeMap = new Map(res.results.map((o) => [o.id, o]));
      for (const [id, outcome] of outcomeMap.entries()) {
        applyLocalResourcePatch(id, (r) => ({
          ...r,
          check_status: outcome.status,
          check_summary: outcome.summary,
          checked_at: outcome.checked_at || Math.floor(Date.now() / 1000),
        }));
      }
      showToast(`已完成 ${res.results.length} 条资源实时验活`, 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '批量验活失败', 'error');
    } finally {
      setBatchChecking(false);
    }
  };

  const handleToggleSave = async (resource: Resource) => {
    try {
      if (resource.saved) {
        await deleteSavedResource(resource.id);
        applyLocalResourcePatch(resource.id, (r) => ({ ...r, saved: false }));
        showToast('已取消收藏', 'info');
      } else {
        await saveResourceBookmark({
          resource_id: resource.id,
          tags: [],
          note: '',
        });
        applyLocalResourcePatch(resource.id, (r) => ({ ...r, saved: true }));
        showToast('已加入收藏资源（可在详情页添加标签）', 'success');
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '收藏操作失败', 'error');
    }
  };

  const handleBeforeOpenDetail = () => {
    if (currentOwnerKey) {
      updateSearchSnapshotUI(currentOwnerKey, {
        ...filtersRef.current,
        scrollY: window.scrollY,
      });
    }
  };

  const buildDetailHref = (resourceId: string) => {
    const qs = new URLSearchParams();
    if (currentKeyword) qs.set('q', currentKeyword);
    if (currentAliases.length > 0) qs.set('aliases', currentAliases.join(','));
    if (filters.drive !== 'all') qs.set('drive', filters.drive);
    if (filters.quality !== 'all') qs.set('quality', filters.quality);
    if (filters.sort !== 'relevance') qs.set('sort', filters.sort);
    if (filters.onlyValid) qs.set('onlyValid', '1');
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    return `/res/${encodeURIComponent(resourceId)}${suffix}`;
  };

  const backSearchPath = `${location.pathname}${location.search}`;

  return (
    <div className="mx-auto max-w-5xl space-y-4 px-3.5 py-6 sm:px-6">
      {/* 顶部标题与唯一「搜索」按钮搜索栏 */}
      <div className="space-y-3">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-bold tracking-tight text-slate-900 sm:text-2xl dark:text-slate-100 break-words">
              {currentKeyword
                ? `「${currentKeyword}」网盘资源`
                : '多网盘聚合搜索'}
            </h1>
            {currentKeyword ? (
              <button
                type="button"
                onClick={() => openLogWatchedModal(currentKeyword)}
                className="inline-flex items-center gap-1 rounded-xl border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-xs font-semibold text-emerald-700 transition-colors hover:bg-emerald-100 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300 dark:hover:bg-emerald-500/25"
              >
                <CheckCircle2 className="h-3.5 w-3.5" />
                <span>标记看过</span>
              </button>
            ) : null}
          </div>
          {currentKeyword ? (
            <span className="text-xs text-slate-500 dark:text-slate-400">
              {view.loading
                ? '实时流式合流中…'
                : view.fromSnapshot
                  ? '已秒开会话快照 · 再点「搜索」实时重搜'
                  : `共聚合 ${rawActiveItems.length} 条去重资源`}
              {view.stats?.elapsed_ms
                ? ` (${(view.stats.elapsed_ms / 1000).toFixed(1)}s)`
                : ''}
            </span>
          ) : null}
        </div>

        <SearchBox
          initialValue={currentKeyword}
          focusPriority={10}
          loading={view.loading && view.ownerKey === currentOwnerKey}
          placeholder="输入片名点「搜索」；词未变再次点「搜索」自动实时重搜…"
          onSubmitSearch={handleSearchBoxSubmit}
        />

        {currentAliases.length > 0 ? (
          <div className="flex flex-wrap items-center gap-1.5 text-xs text-slate-600 dark:text-slate-400">
            <Sparkles className="h-3.5 w-3.5 text-amber-500" />
            <span>已联动外文/别名检索：</span>
            {currentAliases.map((a) => (
              <span
                key={a}
                className="rounded-md bg-slate-200/70 px-1.5 py-0.5 text-slate-700 dark:bg-slate-800 dark:text-slate-300"
              >
                {a}
              </span>
            ))}
            <button
              type="button"
              onClick={handleRemoveAliases}
              className="inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 text-slate-500 hover:bg-slate-200/60 hover:text-slate-800 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <X className="h-3 w-3" />
              仅按原词搜
            </button>
          </div>
        ) : null}
      </div>

      {/* 实时流式阶段提示与上游警告提示条（仅警告条内带轻量重试链接） */}
      {view.loading && view.phaseText ? (
        <div className="flex items-center gap-2 rounded-xl border border-brand-200/70 bg-brand-50/70 px-3.5 py-2 text-xs font-medium text-brand-800 dark:border-brand-500/25 dark:bg-brand-500/10 dark:text-brand-200">
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin" />
          <span className="min-w-0 break-words">{view.phaseText}</span>
        </div>
      ) : null}

      {view.warnings.length > 0 && view.ownerKey === currentOwnerKey ? (
        <div className="flex items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50 px-3.5 py-2 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
          <span className="flex min-w-0 items-center gap-2 break-words">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            <span>{view.warnings[0]}</span>
          </span>
          {currentKeyword ? (
            <button
              type="button"
              onClick={() =>
                executeStreamSearch(currentKeyword, currentAliases, true)
              }
              className="shrink-0 font-semibold underline hover:text-amber-950 dark:hover:text-amber-100"
            >
              重试
            </button>
          ) : null}
        </div>
      ) : null}

      {currentKeyword ? (
        <>
          {/* 12 栏网盘实时计数分栏 + 画质/字幕/仅看有效筛选 + 多维排序 */}
          <div className="space-y-2.5 rounded-2xl border border-slate-200/90 bg-white p-3.5 shadow-sm dark:border-slate-800 dark:bg-[#141821]">
            <div
              role="tablist"
              aria-label="网盘分栏筛选"
              className="no-scrollbar -mx-1 flex flex-nowrap gap-1.5 overflow-x-auto px-1 pb-0.5 sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0"
            >
              {orderedDriveTabs.map((tab) => {
                const count = driveCounts[tab.id] || 0;
                const active = filters.drive === tab.id;
                return (
                  <button
                    key={tab.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => syncFiltersToStateAndCache({ drive: tab.id })}
                    className={`inline-flex shrink-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs font-semibold transition-all ${
                      active
                        ? 'border-brand-600 bg-brand-600 text-white shadow-sm dark:border-brand-500'
                        : count > 0
                          ? 'border-slate-200 bg-slate-50/80 text-slate-800 hover:bg-slate-100 dark:border-slate-700/80 dark:bg-slate-800/70 dark:text-slate-200 dark:hover:bg-slate-800'
                          : 'border-slate-200/60 bg-white text-slate-400 hover:text-slate-600 dark:border-slate-800 dark:bg-transparent dark:text-slate-500'
                    }`}
                  >
                    <span>{tab.shortLabel}</span>
                    <span
                      className={`rounded-md px-1.5 py-0.5 font-mono text-[11px] leading-none ${
                        active
                          ? 'bg-white/20 text-white'
                          : count > 0
                            ? 'bg-slate-200/80 text-slate-700 dark:bg-slate-700 dark:text-slate-200'
                            : 'bg-slate-100 text-slate-400 dark:bg-slate-800/60 dark:text-slate-500'
                      }`}
                    >
                      {count}
                    </span>
                  </button>
                );
              })}
            </div>

            <div className="flex flex-col gap-2.5 border-t border-slate-100 pt-2.5 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between dark:border-slate-800/80">
              <div className="no-scrollbar -mx-1 flex flex-nowrap items-center gap-1 overflow-x-auto px-1 sm:mx-0 sm:flex-wrap sm:gap-1.5 sm:overflow-visible sm:px-0">
                {QUALITY_PILLS.map((q) => {
                  const active = filters.quality === q.id;
                  return (
                    <button
                      key={q.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() =>
                        syncFiltersToStateAndCache({ quality: q.id })
                      }
                      className={`shrink-0 rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                        active
                          ? 'bg-brand-50 text-brand-700 ring-1 ring-brand-500/30 dark:bg-brand-500/15 dark:text-brand-300'
                          : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'
                      }`}
                    >
                      {q.label}
                    </button>
                  );
                })}

                <button
                  type="button"
                  aria-pressed={filters.subtitleOnly}
                  onClick={() =>
                    syncFiltersToStateAndCache({
                      subtitleOnly: !filters.subtitleOnly,
                    })
                  }
                  className={`shrink-0 rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                    filters.subtitleOnly
                      ? 'bg-brand-50 text-brand-700 ring-1 ring-brand-500/30 dark:bg-brand-500/15 dark:text-brand-300'
                      : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'
                  }`}
                >
                  中字 / 双语
                </button>

                <button
                  type="button"
                  aria-pressed={filters.onlyValid}
                  onClick={() =>
                    syncFiltersToStateAndCache({
                      onlyValid: !filters.onlyValid,
                    })
                  }
                  className={`shrink-0 rounded-lg px-2.5 py-1 text-xs font-medium transition-colors ${
                    filters.onlyValid
                      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-500/35 dark:bg-emerald-500/15 dark:text-emerald-300'
                      : 'text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800'
                  }`}
                >
                  仅看有效
                </button>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={batchChecking || rawActiveItems.length === 0}
                  onClick={handleBatchCheck}
                  className="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-200"
                >
                  {batchChecking ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Activity className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                  )}
                  <span>批量验活前排</span>
                </button>

                <select
                  aria-label="资源排序方式"
                  value={filters.sort}
                  onChange={(e) =>
                    syncFiltersToStateAndCache({
                      sort: e.target.value as SortMode,
                    })
                  }
                  className="rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1 text-base text-slate-800 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                >
                  {SORT_OPTIONS.map((opt) => (
                    <option key={opt.id} value={opt.id}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
            </div>
          </div>

          {/* 主结果列表与智能空状态 */}
          {visiblePrimaryItems.length > 0 ? (
            <div className="space-y-3">
              {visiblePrimaryItems.map((res) => (
                <ResourceCard
                  key={res.id || res.canonical_key || res.share_url}
                  resource={res}
                  detailHref={buildDetailHref(res.id)}
                  detailState={{ fromSearch: backSearchPath }}
                  checking={checkingIds.has(res.id)}
                  onBeforeOpenDetail={handleBeforeOpenDetail}
                  onOpenQr={setQrResource}
                  onCheckValidity={handleCheckSingle}
                  onToggleSave={handleToggleSave}
                />
              ))}
            </div>
          ) : view.loading && rawActiveItems.length === 0 ? (
            <div className="space-y-3">
              {Array.from({ length: 4 }).map((_, idx) => (
                <div
                  key={idx}
                  className="h-32 animate-pulse rounded-2xl border border-slate-200/70 bg-white p-4 dark:border-slate-800 dark:bg-[#141821]"
                />
              ))}
            </div>
          ) : (
            <div className="rounded-2xl border border-dashed border-slate-200 bg-white p-8 text-center dark:border-slate-800 dark:bg-[#141821]">
              {filters.drive !== 'all' && availableOtherDrives.length > 0 ? (
                <div className="mx-auto max-w-lg space-y-3">
                  <HardDrive className="mx-auto h-7 w-7 text-brand-500" />
                  <p className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                    当前「{getDriveMeta(filters.drive).fullLabel}」分栏暂无结果，其他网盘已有资源：
                  </p>
                  <div className="flex flex-wrap justify-center gap-2 pt-1">
                    {availableOtherDrives.map((d) => (
                      <button
                        key={d.id}
                        type="button"
                        onClick={() =>
                          syncFiltersToStateAndCache({ drive: d.id })
                        }
                        className="inline-flex items-center gap-1.5 rounded-xl border border-brand-200 bg-brand-50 px-3.5 py-2 text-xs font-semibold text-brand-700 hover:bg-brand-100 dark:border-brand-500/35 dark:bg-brand-500/15 dark:text-brand-300 dark:hover:bg-brand-500/25"
                      >
                        <span>切换到 {d.fullLabel}</span>
                        <span className="rounded-md bg-brand-600 px-1.5 py-0.5 font-mono text-[11px] text-white">
                          {driveCounts[d.id]}
                        </span>
                      </button>
                    ))}
                    <button
                      type="button"
                      onClick={() =>
                        syncFiltersToStateAndCache({ drive: 'all' })
                      }
                      className="rounded-xl border border-slate-200 px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                    >
                      查看全部网盘 ({driveCounts.all || 0})
                    </button>
                  </div>
                </div>
              ) : filters.onlyValid ||
                filters.quality !== 'all' ||
                filters.subtitleOnly ? (
                <div className="mx-auto max-w-md space-y-3">
                  <p className="text-sm font-semibold text-slate-800 dark:text-slate-200">
                    当前附加筛选条件下没有匹配项
                  </p>
                  <p className="text-xs text-slate-500 dark:text-slate-400">
                    {filters.onlyValid
                      ? '「仅看有效」只会展示已完成实时检测且确认为有效的资源。你可以先执行批量验活或重置筛选条件。'
                      : '可尝试放宽画质或字幕筛选条件查看全部资源。'}
                  </p>
                  <div className="flex flex-wrap justify-center gap-2">
                    {filters.onlyValid && rawActiveItems.length > 0 ? (
                      <button
                        type="button"
                        onClick={handleBatchCheck}
                        disabled={batchChecking}
                        className="rounded-xl bg-brand-600 px-3.5 py-2 text-xs font-semibold text-white hover:bg-brand-700"
                      >
                        立即批量验活前排
                      </button>
                    ) : null}
                    <button
                      type="button"
                      onClick={() =>
                        syncFiltersToStateAndCache({
                          quality: 'all',
                          subtitleOnly: false,
                          onlyValid: false,
                        })
                      }
                      className="rounded-xl border border-slate-200 px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
                    >
                      重置画质与有效筛选
                    </button>
                  </div>
                </div>
              ) : (
                <div className="mx-auto max-w-md space-y-3">
                  <p className="text-sm font-semibold text-slate-800 dark:text-slate-200">
                    暂未检索到「{currentKeyword}」对应的网盘分享
                  </p>
                  <p className="text-xs text-slate-500 dark:text-slate-400">
                    可尝试换用更简短的主片名、外文原名，或先登记到求片清单并检查设置页网络诊断。
                  </p>
                  <div className="flex flex-wrap justify-center gap-2 pt-1">
                    <button
                      type="button"
                      onClick={() => openWishModal(currentKeyword)}
                      className="inline-flex items-center gap-1.5 rounded-xl bg-brand-600 px-4 py-2 text-xs font-semibold text-white hover:bg-brand-700"
                    >
                      <MessageSquarePlus className="h-3.5 w-3.5" />
                      <span>登记到求片清单</span>
                    </button>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* R-06 底部默认收起的弱相关仅简介提及折叠区 */}
          {visibleMentionItems.length > 0 ? (
            <div className="pt-2">
              <button
                type="button"
                aria-expanded={filters.showMentions}
                onClick={() =>
                  syncFiltersToStateAndCache(
                    { showMentions: !filters.showMentions },
                    false
                  )
                }
                className="flex w-full items-center justify-between rounded-2xl border border-slate-200/90 bg-slate-100/70 px-4 py-3 text-left text-xs font-semibold text-slate-600 transition-colors hover:bg-slate-100 dark:border-slate-800 dark:bg-slate-900/60 dark:text-slate-300 dark:hover:bg-slate-900"
              >
                <span>
                  {filters.showMentions
                    ? `收起其余 ${visibleMentionItems.length} 条仅简介提及结果`
                    : `展开其余 ${visibleMentionItems.length} 条仅简介提及结果`}
                </span>
                {filters.showMentions ? (
                  <ChevronUp className="h-4 w-4 shrink-0" />
                ) : (
                  <ChevronDown className="h-4 w-4 shrink-0" />
                )}
              </button>

              {filters.showMentions ? (
                <div className="mt-3 space-y-3">
                  {visibleMentionItems.map((res) => (
                    <ResourceCard
                      key={res.id || res.canonical_key || res.share_url}
                      resource={res}
                      detailHref={buildDetailHref(res.id)}
                      detailState={{ fromSearch: backSearchPath }}
                      checking={checkingIds.has(res.id)}
                      onBeforeOpenDetail={handleBeforeOpenDetail}
                      onOpenQr={setQrResource}
                      onCheckValidity={handleCheckSingle}
                      onToggleSave={handleToggleSave}
                    />
                  ))}
                </div>
              ) : null}
            </div>
          ) : null}
        </>
      ) : (
        <div className="rounded-2xl border border-dashed border-slate-200 bg-white py-14 text-center dark:border-slate-800 dark:bg-[#141821]">
          <HardDrive className="mx-auto h-8 w-8 text-slate-400" />
          <p className="mt-2 text-sm font-medium text-slate-700 dark:text-slate-300">
            输入影视名称即可并发检索 11 类网盘资源
          </p>
          <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
            所有结果直接展示原始分享链接与真实提取码，无任何中转过期限制
          </p>
        </div>
      )}

      <QrModal
        open={Boolean(qrResource)}
        title={qrResource?.title || ''}
        shareUrl={qrResource?.share_url || ''}
        passcode={qrResource?.passcode}
        driveLabel={
          qrResource
            ? getDriveMeta(qrResource.drive_type, qrResource.drive_label)
                .fullLabel
            : undefined
        }
        onClose={() => setQrResource(null)}
      />
    </div>
  );
}
