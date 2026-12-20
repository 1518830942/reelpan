import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity,
  ArrowLeft,
  Bookmark,
  Check,
  Copy,
  ExternalLink,
  FolderTree,
  KeyRound,
  Loader2,
  Plus,
  QrCode,
  RefreshCw,
  ShieldAlert,
  Tag,
  Trash2,
  X,
} from 'lucide-react';
import {
  Link,
  Navigate,
  useLocation,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import {
  checkResources,
  deleteSavedResource,
  getResourceDetail,
  getResourceFiles,
  saveResourceBookmark,
} from '../api';
import { FileTreeView } from '../components/FileTreeView';
import { QrModal } from '../components/QrModal';
import { CheckStatusBadge } from '../components/ResourceCard';
import { useToast } from '../context/ToastContext';
import type { FileNode, Resource } from '../types';
import { copyTextToClipboard, formatShareCopyText } from '../utils/clipboard';
import { formatBytes, getDriveMeta } from '../utils/drives';
import { updateResourceInSnapshots } from '../utils/searchSession';
import {
  formatFriendlySource,
  isSafeShareUrl,
  openSafeExternalUrl,
} from '../utils/urlSafety';

const PRESET_TAGS = ['4K珍藏', '全集', '中字', '待转存', '高码原盘'];

/**
 * 兼容 /resource/:id 重定向至 /res/:id 并完整保留 query 参数与 location.state
 */
export function LegacyResourceRedirect() {
  const { id } = useParams<{ id: string }>();
  const location = useLocation();
  const target = `/res/${encodeURIComponent(id || '')}${location.search}`;
  return <Navigate to={target} state={location.state} replace />;
}

export default function ResourceDetailPage() {
  const { id = '' } = useParams<{ id: string }>();
  const [searchParams] = useSearchParams();
  const location = useLocation();
  const { showToast } = useToast();

  const contextKeyword = (
    searchParams.get('q') ||
    searchParams.get('keyword') ||
    ''
  ).trim();

  const backSearchHref = useMemo(() => {
    const stateFrom = (location.state as { fromSearch?: string } | null)
      ?.fromSearch;
    if (stateFrom && stateFrom.startsWith('/search')) {
      return stateFrom;
    }
    if (contextKeyword) {
      const qs = new URLSearchParams();
      qs.set('q', contextKeyword);
      const aliases = searchParams.get('aliases');
      const drive = searchParams.get('drive');
      const quality = searchParams.get('quality');
      const sort = searchParams.get('sort');
      const onlyValid = searchParams.get('onlyValid');
      if (aliases) qs.set('aliases', aliases);
      if (drive) qs.set('drive', drive);
      if (quality) qs.set('quality', quality);
      if (sort) qs.set('sort', sort);
      if (onlyValid) qs.set('onlyValid', onlyValid);
      return `/search?${qs.toString()}`;
    }
    return '/search';
  }, [location.state, contextKeyword, searchParams]);

  const [resource, setResource] = useState<Resource | null>(null);
  const [related, setRelated] = useState<Resource[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');

  // 提取码补填与实时检测
  const [draftPasscode, setDraftPasscode] = useState('');
  const [checking, setChecking] = useState(false);

  // 4 大网盘真实目录树
  const [files, setFiles] = useState<FileNode[]>([]);
  const [filesSupported, setFilesSupported] = useState(false);
  const [filesMessage, setFilesMessage] = useState('');
  const [filesLoading, setFilesLoading] = useState(false);

  // R-11 收藏标签与备注自动落盘（无需底部保存按钮）
  const [isSaved, setIsSaved] = useState(false);
  const [tags, setTags] = useState<string[]>([]);
  const [tagDraft, setTagDraft] = useState('');
  const [note, setNote] = useState('');
  const [saveHint, setSaveHint] = useState<'idle' | 'saving' | 'saved'>('idle');

  const [qrOpen, setQrOpen] = useState(false);

  const tagInputRef = useRef<HTMLInputElement>(null);
  const tagComposingRef = useRef(false);
  const saveSeqRef = useRef(0);
  const noteTimerRef = useRef<number | null>(null);
  const dirtyBookmarkRef = useRef(false);
  const latestBookmarkRef = useRef<{
    resource_id: string;
    tags: string[];
    note: string;
  } | null>(null);

  useEffect(() => {
    if (resource?.id) {
      latestBookmarkRef.current = {
        resource_id: resource.id,
        tags,
        note,
      };
    }
  }, [resource?.id, tags, note]);

  const loadFilesTree = useCallback(
    async (resId: string, code?: string, refresh = false) => {
      setFilesLoading(true);
      try {
        const treeRes = await getResourceFiles(resId, {
          passcode: code,
          refresh,
        });
        setFilesSupported(treeRes.supported);
        setFilesMessage(treeRes.message);
        setFiles(treeRes.files);
      } catch (err) {
        setFilesMessage(
          err instanceof Error ? err.message : '读取文件目录失败'
        );
      } finally {
        setFilesLoading(false);
      }
    },
    []
  );

  // 加载资源详情
  useEffect(() => {
    if (!id) return;
    const controller = new AbortController();
    setLoading(true);
    setLoadError('');

    getResourceDetail(id, contextKeyword || undefined, controller.signal)
      .then((data) => {
        setResource(data.resource);
        setDraftPasscode(data.resource.passcode || '');
        setRelated(data.related);

        if (data.saved_info) {
          setIsSaved(true);
          setTags(data.saved_info.tags || []);
          setNote(data.saved_info.note || '');
        } else {
          setIsSaved(Boolean(data.resource.saved));
          setTags([]);
          setNote('');
        }
        setSaveHint('idle');
        dirtyBookmarkRef.current = false;

        if (data.resource.file_tree && data.resource.file_tree.length > 0) {
          setFiles(data.resource.file_tree);
          setFilesSupported(true);
          setFilesMessage('');
        } else {
          const driveMeta = getDriveMeta(data.resource.drive_type);
          if (driveMeta.supportsTree) {
            void loadFilesTree(
              data.resource.id,
              data.resource.passcode || undefined,
              false
            );
          } else {
            setFiles([]);
            setFilesSupported(false);
            setFilesMessage(
              `当前 ${driveMeta.fullLabel} 暂不支持免登录展开子目录，可直接复制链接或直达网盘查看。`
            );
          }
        }
      })
      .catch((err) => {
        if (controller.signal.aborted) return;
        setLoadError(err instanceof Error ? err.message : '未找到该网盘资源');
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setLoading(false);
        }
      });

    return () => {
      controller.abort();
    };
  }, [id, contextKeyword, loadFilesTree]);

  const persistBookmarkNow = useCallback(
    async (
      resId: string,
      nextTags: string[],
      nextNote: string,
      silent = false
    ) => {
      const seq = ++saveSeqRef.current;
      dirtyBookmarkRef.current = false;
      setSaveHint('saving');
      try {
        await saveResourceBookmark({
          resource_id: resId,
          tags: nextTags,
          note: nextNote,
        });
        if (seq === saveSeqRef.current) {
          setIsSaved(true);
          setSaveHint('saved');
          setResource((prev) => (prev ? { ...prev, saved: true } : prev));
          updateResourceInSnapshots(resId, (r) => ({ ...r, saved: true }));
        }
      } catch (err) {
        if (seq === saveSeqRef.current) {
          setSaveHint('idle');
          if (!silent) {
            showToast(
              err instanceof Error ? err.message : '自动保存收藏失败',
              'error'
            );
          }
        }
      }
    },
    [showToast]
  );

  // 卸载或切换详情页前若有未落盘备注立即自动落盘
  useEffect(() => {
    return () => {
      if (noteTimerRef.current) {
        window.clearTimeout(noteTimerRef.current);
      }
      if (dirtyBookmarkRef.current && latestBookmarkRef.current) {
        void saveResourceBookmark(latestBookmarkRef.current).catch(() => {});
      }
    };
  }, [id]);

  const handleAddTag = (explicitTag?: string) => {
    if (!resource) return;
    const raw =
      explicitTag !== undefined
        ? explicitTag
        : (tagInputRef.current?.value ?? tagDraft);
    const clean = raw.trim().slice(0, 24);
    if (!clean) return;

    if (explicitTag === undefined) {
      setTagDraft('');
    }
    if (tags.includes(clean)) {
      if (!isSaved) {
        void persistBookmarkNow(resource.id, tags, note);
      }
      return;
    }
    const nextTags = [...tags, clean];
    setTags(nextTags);
    latestBookmarkRef.current = {
      resource_id: resource.id,
      tags: nextTags,
      note,
    };
    void persistBookmarkNow(resource.id, nextTags, note);
  };

  const handleRemoveTag = (targetTag: string) => {
    if (!resource) return;
    const nextTags = tags.filter((t) => t !== targetTag);
    setTags(nextTags);
    latestBookmarkRef.current = {
      resource_id: resource.id,
      tags: nextTags,
      note,
    };
    void persistBookmarkNow(resource.id, nextTags, note);
  };

  const handleTagKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    const isIME =
      tagComposingRef.current ||
      e.nativeEvent.isComposing ||
      e.keyCode === 229;
    if (e.key === 'Enter') {
      e.preventDefault();
      if (isIME) return;
      handleAddTag();
    }
  };

  const handleNoteChange = (nextNote: string) => {
    if (!resource) return;
    setNote(nextNote);
    latestBookmarkRef.current = {
      resource_id: resource.id,
      tags,
      note: nextNote,
    };
    dirtyBookmarkRef.current = true;
    setSaveHint('saving');

    if (noteTimerRef.current) {
      window.clearTimeout(noteTimerRef.current);
    }
    noteTimerRef.current = window.setTimeout(() => {
      noteTimerRef.current = null;
      if (latestBookmarkRef.current) {
        void persistBookmarkNow(
          latestBookmarkRef.current.resource_id,
          latestBookmarkRef.current.tags,
          latestBookmarkRef.current.note
        );
      }
    }, 420);
  };

  const handleNoteBlur = () => {
    if (dirtyBookmarkRef.current && latestBookmarkRef.current) {
      if (noteTimerRef.current) {
        window.clearTimeout(noteTimerRef.current);
        noteTimerRef.current = null;
      }
      void persistBookmarkNow(
        latestBookmarkRef.current.resource_id,
        latestBookmarkRef.current.tags,
        latestBookmarkRef.current.note
      );
    }
  };

  const handleToggleFavorite = async () => {
    if (!resource) return;
    if (noteTimerRef.current) {
      window.clearTimeout(noteTimerRef.current);
      noteTimerRef.current = null;
    }
    dirtyBookmarkRef.current = false;

    if (isSaved) {
      const seq = ++saveSeqRef.current;
      try {
        await deleteSavedResource(resource.id);
        if (seq === saveSeqRef.current) {
          setIsSaved(false);
          setTags([]);
          setNote('');
          setSaveHint('idle');
          setResource((prev) => (prev ? { ...prev, saved: false } : prev));
          updateResourceInSnapshots(resource.id, (r) => ({ ...r, saved: false }));
          showToast('已取消收藏该资源', 'info');
        }
      } catch (err) {
        showToast(err instanceof Error ? err.message : '取消收藏失败', 'error');
      }
    } else {
      await persistBookmarkNow(resource.id, tags, note);
      showToast('已收藏到个人片单库', 'success');
    }
  };

  const handleRunCheck = async () => {
    if (!resource || checking) return;
    setChecking(true);
    const code = draftPasscode.trim();
    try {
      const res = await checkResources([resource.id], code || undefined);
      const outcome =
        res.results.find((r) => r.id === resource.id) || res.results[0];
      if (outcome) {
        const nextPasscode = code || resource.passcode;
        setResource((prev) =>
          prev
            ? {
                ...prev,
                passcode: nextPasscode,
                check_status: outcome.status,
                check_summary: outcome.summary,
                checked_at: outcome.checked_at || Math.floor(Date.now() / 1000),
              }
            : prev
        );
        updateResourceInSnapshots(resource.id, (r) => ({
          ...r,
          passcode: nextPasscode,
          check_status: outcome.status,
          check_summary: outcome.summary,
          checked_at: outcome.checked_at || Math.floor(Date.now() / 1000),
        }));

        showToast(
          outcome.summary ||
            (outcome.status === 'valid'
              ? '检测通过：分享链接有效'
              : outcome.status === 'invalid'
                ? '检测结果：分享链接已失效'
                : '检测完成'),
          outcome.status === 'invalid' ? 'error' : 'success'
        );

        const driveMeta = getDriveMeta(resource.drive_type);
        if (driveMeta.supportsTree && outcome.status === 'valid') {
          void loadFilesTree(resource.id, nextPasscode || undefined, true);
        }
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : '实时验活失败', 'error');
    } finally {
      setChecking(false);
    }
  };

  if (loading) {
    return (
      <div className="mx-auto max-w-5xl space-y-4 px-4 py-8 sm:px-6">
        <h1 className="text-lg font-bold text-slate-700 dark:text-slate-200">
          正在加载资源详情…
        </h1>
        <div className="h-48 animate-pulse rounded-2xl border border-slate-200 bg-white dark:border-slate-800 dark:bg-[#141821]" />
      </div>
    );
  }

  if (loadError || !resource) {
    return (
      <div className="mx-auto max-w-3xl space-y-4 px-4 py-12 text-center sm:px-6">
        <h1 className="text-xl font-bold text-slate-900 dark:text-slate-100">
          资源不存在或已移除
        </h1>
        <p className="text-sm text-slate-500 dark:text-slate-400">
          {loadError || '无法读取对应的网盘资源记录'}
        </p>
        <Link
          to={backSearchHref}
          className="inline-flex items-center gap-1.5 rounded-xl bg-brand-600 px-4 py-2 text-sm font-semibold text-white hover:bg-brand-700"
        >
          <ArrowLeft className="h-4 w-4" />
          <span>返回搜索结果</span>
        </Link>
      </div>
    );
  }

  const drive = getDriveMeta(resource.drive_type, resource.drive_label);
  const safeShare = isSafeShareUrl(resource.share_url);
  const effectiveCode = draftPasscode.trim() || resource.passcode;
  const sizeText = formatBytes(resource.file_size_bytes, resource.size_label);
  const friendlySource = formatFriendlySource(
    resource.source,
    resource.source_display
  );

  const handleCopyLinkAndCode = async () => {
    if (!safeShare) {
      showToast('已拦截不安全的链接协议', 'error');
      return;
    }
    const ok = await copyTextToClipboard(
      formatShareCopyText(resource.share_url, effectiveCode)
    );
    showToast(
      ok
        ? effectiveCode
          ? `已复制链接与提取码 (${effectiveCode})`
          : '已复制原始分享链接'
        : '复制失败，请手动选中复制',
      ok ? 'success' : 'error'
    );
  };

  const handleCopyUrlOnly = async () => {
    if (!safeShare) {
      showToast('已拦截不安全的链接协议', 'error');
      return;
    }
    const ok = await copyTextToClipboard(resource.share_url.trim());
    showToast(ok ? '已复制纯链接' : '复制失败', ok ? 'success' : 'error');
  };

  const handleCopyCodeOnly = async () => {
    if (!effectiveCode) return;
    const ok = await copyTextToClipboard(effectiveCode);
    showToast(
      ok ? `已复制提取码 ${effectiveCode}` : '复制失败',
      ok ? 'success' : 'error'
    );
  };

  const handleOpenExternal = () => {
    if (!openSafeExternalUrl(resource.share_url)) {
      showToast(
        '安全护栏已拦截危险链接协议（仅放行 http/https/magnet/ed2k）',
        'error'
      );
    }
  };

  return (
    <div className="mx-auto max-w-6xl space-y-5 px-3.5 py-6 sm:px-6">
      {/* 顶部返回面包屑（保持搜索原列表与滚动位置上下文） */}
      <nav aria-label="面包屑导航">
        <Link
          to={backSearchHref}
          className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 shadow-sm transition-colors hover:bg-slate-50 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-200 dark:hover:bg-slate-800"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          <span>
            {contextKeyword
              ? `返回「${contextKeyword}」搜索结果`
              : '返回搜索结果'}
          </span>
        </Link>
      </nav>

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-3">
        {/* 左侧主区域（占 2 栏） */}
        <div className="min-w-0 space-y-5 lg:col-span-2">
          {/* 资源标题与直出分享链接主卡 */}
          <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-sm space-y-4 dark:border-slate-800 dark:bg-[#141821]">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2">
                <span
                  className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-semibold ${drive.badgeClass}`}
                >
                  <span className={`h-2 w-2 rounded-full ${drive.dotClass}`} />
                  {drive.fullLabel}
                </span>
                <CheckStatusBadge status={resource.check_status} />
                {sizeText ? (
                  <span className="rounded-lg bg-slate-100 px-2.5 py-1 font-mono text-xs font-semibold text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                    {sizeText}
                  </span>
                ) : null}
              </div>

              <button
                type="button"
                onClick={handleToggleFavorite}
                aria-pressed={isSaved}
                className={`inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-semibold transition-colors ${
                  isSaved
                    ? 'border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-500/40 dark:bg-amber-500/15 dark:text-amber-300'
                    : 'border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200'
                }`}
              >
                <Bookmark
                  className={`h-3.5 w-3.5 ${isSaved ? 'fill-current' : ''}`}
                />
                <span>{isSaved ? '已收藏' : '收藏此资源'}</span>
              </button>
            </div>

            <h1 className="text-lg font-bold leading-snug text-slate-900 sm:text-xl dark:text-slate-50 break-words">
              {resource.title}
            </h1>

            <div className="flex flex-wrap items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
              {resource.quality_tags?.map((qt) => (
                <span
                  key={qt}
                  className="rounded-md border border-brand-200/70 bg-brand-50/70 px-2 py-0.5 font-medium text-brand-700 dark:border-brand-500/25 dark:bg-brand-500/10 dark:text-brand-300"
                >
                  {qt}
                </span>
              ))}
              <span>
                来源：{friendlySource}
                {resource.published_at
                  ? ` · 发布于 ${resource.published_at.slice(0, 16).replace('T', ' ')}`
                  : ''}
              </span>
            </div>

            {resource.description &&
            resource.description.trim() !== resource.title.trim() ? (
              <div className="rounded-xl bg-slate-50/80 p-3.5 text-xs leading-relaxed text-slate-700 whitespace-pre-wrap break-words dark:bg-slate-900/60 dark:text-slate-300">
                {resource.description}
              </div>
            ) : null}

            {/* 原始网盘分享链接直出面板 */}
            <div className="rounded-2xl border border-slate-200 bg-slate-50/90 p-4 space-y-3 dark:border-slate-800 dark:bg-slate-900/70">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-semibold text-slate-700 dark:text-slate-200">
                  原始分享链接与提取码（免中转直出，永不过期）
                </span>
                {effectiveCode ? (
                  <button
                    type="button"
                    onClick={handleCopyCodeOnly}
                    className="inline-flex items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-0.5 font-mono text-xs font-bold text-amber-800 hover:bg-amber-100 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300"
                  >
                    <KeyRound className="h-3 w-3" />
                    提取码: {effectiveCode}
                  </button>
                ) : null}
              </div>

              {safeShare ? (
                <div className="rounded-xl border border-slate-200/80 bg-white px-3.5 py-2.5 font-mono text-xs text-slate-800 select-all break-all dark:border-slate-800 dark:bg-[#141821] dark:text-slate-200">
                  {resource.share_url}
                </div>
              ) : (
                <div
                  role="alert"
                  className="flex items-center gap-2 rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-xs font-semibold text-rose-700 dark:border-rose-500/30 dark:bg-rose-950/40 dark:text-rose-300"
                >
                  <ShieldAlert className="h-4 w-4 shrink-0" />
                  <span>检测到不安全的链接协议，系统已自动拦截外跳</span>
                </div>
              )}

              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  disabled={!safeShare}
                  onClick={handleCopyLinkAndCode}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-brand-600 px-4 py-2 text-xs font-semibold text-white shadow-sm hover:bg-brand-700 disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <Copy className="h-3.5 w-3.5" />
                  <span>
                    {effectiveCode ? '一键复制链接+提取码' : '一键复制分享链接'}
                  </span>
                </button>

                {effectiveCode && safeShare ? (
                  <button
                    type="button"
                    onClick={handleCopyUrlOnly}
                    className="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-200"
                  >
                    <span>仅复制链接</span>
                  </button>
                ) : null}

                <button
                  type="button"
                  onClick={handleOpenExternal}
                  className={`inline-flex items-center gap-1.5 rounded-xl border px-3.5 py-2 text-xs font-semibold transition-colors ${
                    safeShare
                      ? 'border-slate-200 bg-white text-slate-800 hover:bg-slate-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-100'
                      : 'border-rose-200 bg-rose-50 text-rose-600 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-400'
                  }`}
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>直达网盘打开</span>
                </button>

                {safeShare ? (
                  <button
                    type="button"
                    onClick={() => setQrOpen(true)}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-200"
                  >
                    <QrCode className="h-3.5 w-3.5" />
                    <span>扫码转存</span>
                  </button>
                ) : null}
              </div>
            </div>

            {/* 9 大网盘免登实时验活与补填提取码 */}
            <div className="rounded-2xl border border-slate-200/80 p-4 space-y-2.5 dark:border-slate-800">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="flex items-center gap-1.5 text-xs font-semibold text-slate-800 dark:text-slate-200">
                  <Activity className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                  实时有效性检测
                </span>
                {resource.check_summary ? (
                  <span className="text-xs text-slate-500 dark:text-slate-400">
                    {resource.check_summary}
                  </span>
                ) : null}
              </div>

              <div className="flex flex-col gap-2 sm:flex-row">
                <input
                  type="text"
                  value={draftPasscode}
                  onChange={(e) => setDraftPasscode(e.target.value)}
                  placeholder="可选补填或修改提取码"
                  aria-label="提取码"
                  className="min-w-0 flex-1 truncate rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                />
                <button
                  type="button"
                  disabled={checking}
                  onClick={handleRunCheck}
                  className="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-semibold text-slate-800 hover:bg-slate-50 disabled:opacity-60 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-100 dark:hover:bg-slate-800"
                >
                  {checking ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Activity className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                  )}
                  <span>{checking ? '正在检测…' : '立即检测有效性'}</span>
                </button>
              </div>
            </div>
          </section>

          {/* 4 大网盘（百度/夸克/阿里/123）真实文件目录树 */}
          <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-sm space-y-3 dark:border-slate-800 dark:bg-[#141821]">
            <div className="flex items-center justify-between gap-2">
              <h2 className="flex items-center gap-2 text-sm font-bold text-slate-900 dark:text-slate-100">
                <FolderTree className="h-4 w-4 text-brand-600 dark:text-brand-400" />
                <span>分享文件目录预览</span>
              </h2>
              {drive.supportsTree ? (
                <button
                  type="button"
                  disabled={filesLoading}
                  onClick={() =>
                    loadFilesTree(
                      resource.id,
                      effectiveCode || undefined,
                      true
                    )
                  }
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                >
                  <RefreshCw
                    className={`h-3 w-3 ${filesLoading ? 'animate-spin' : ''}`}
                  />
                  <span>刷新目录</span>
                </button>
              ) : null}
            </div>

            {filesLoading ? (
              <div className="flex items-center gap-2 py-6 text-xs text-slate-500">
                <Loader2 className="h-4 w-4 animate-spin" />
                <span>正在读取网盘真实文件列表…</span>
              </div>
            ) : files.length > 0 ? (
              <FileTreeView files={files} />
            ) : (
              <p className="rounded-xl bg-slate-50 px-3.5 py-4 text-xs text-slate-500 dark:bg-slate-900/50 dark:text-slate-400">
                {filesMessage ||
                  (filesSupported
                    ? '暂未读取到子目录信息（若需提取码可在上方补填后刷新）'
                    : '该网盘暂不支持免登录列目录，可直接复制链接打开查看')}
              </p>
            )}
          </section>

          {/* R-11 收藏标签与个人备注自动落盘面板 */}
          <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-sm space-y-3.5 dark:border-slate-800 dark:bg-[#141821]">
            <div className="flex items-center justify-between gap-2">
              <h2 className="flex items-center gap-2 text-sm font-bold text-slate-900 dark:text-slate-100">
                <Tag className="h-4 w-4 text-amber-500" />
                <span>收藏标签与备注</span>
              </h2>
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

                {isSaved ? (
                  <button
                    type="button"
                    onClick={handleToggleFavorite}
                    className="inline-flex items-center gap-1 rounded-lg px-2 py-0.5 text-xs text-slate-400 hover:bg-rose-50 hover:text-rose-600 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
                  >
                    <Trash2 className="h-3 w-3" />
                    移除收藏
                  </button>
                ) : null}
              </div>
            </div>

            {/* 已打标签 */}
            {tags.length > 0 ? (
              <div className="flex flex-wrap gap-1.5">
                {tags.map((t) => (
                  <span
                    key={t}
                    className="inline-flex items-center gap-1 rounded-lg border border-brand-200 bg-brand-50 px-2.5 py-1 text-xs font-semibold text-brand-700 dark:border-brand-500/30 dark:bg-brand-500/15 dark:text-brand-300"
                  >
                    <span>#{t}</span>
                    <button
                      type="button"
                      aria-label={`移除标签 ${t}`}
                      onClick={() => handleRemoveTag(t)}
                      className="rounded p-0.5 hover:bg-brand-200/60 dark:hover:bg-brand-500/30"
                    >
                      <X className="h-3 w-3" />
                    </button>
                  </span>
                ))}
              </div>
            ) : null}

            {/* 输入新标签按回车即刻自动落盘 */}
            <div className="flex gap-2">
              <input
                ref={tagInputRef}
                type="text"
                value={tagDraft}
                onChange={(e) => setTagDraft(e.target.value)}
                onCompositionStart={() => {
                  tagComposingRef.current = true;
                }}
                onCompositionEnd={(e) => {
                  tagComposingRef.current = false;
                  setTagDraft(e.currentTarget.value);
                }}
                onKeyDown={handleTagKeyDown}
                placeholder="输入收藏标签按回车即自动保存…"
                aria-label="添加收藏标签"
                className="min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              />
              <button
                type="button"
                onClick={() => handleAddTag()}
                className="inline-flex shrink-0 items-center gap-1 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-semibold text-white hover:bg-slate-800 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-white"
              >
                <Plus className="h-3.5 w-3.5" />
                <span>添加标签</span>
              </button>
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs text-slate-400">快捷打标：</span>
              {PRESET_TAGS.map((pt) => (
                <button
                  key={pt}
                  type="button"
                  onClick={() => handleAddTag(pt)}
                  className="rounded-lg border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs text-slate-600 hover:border-brand-300 hover:text-brand-700 dark:border-slate-700 dark:bg-slate-800/70 dark:text-slate-300"
                >
                  + {pt}
                </button>
              ))}
            </div>

            <div>
              <label
                htmlFor="resource-bookmark-note"
                className="mb-1 block text-xs text-slate-500 dark:text-slate-400"
              >
                收藏备注（输入后自动落盘保存，切页不丢失）
              </label>
              <textarea
                id="resource-bookmark-note"
                rows={2}
                value={note}
                onChange={(e) => handleNoteChange(e.target.value)}
                onBlur={handleNoteBlur}
                placeholder="记录音轨、内封字幕或转存目录备注…"
                className="w-full rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
              />
            </div>
          </section>
        </div>

        {/* 右侧：保留搜索上下文的相关资源推荐 */}
        <aside className="min-w-0 space-y-3">
          <div className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm space-y-3 dark:border-slate-800 dark:bg-[#141821]">
            <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100">
              同片其他网盘与画质推荐
            </h2>
            {related.length > 0 ? (
              <div className="space-y-2.5">
                {related.map((rel) => {
                  const relDrive = getDriveMeta(rel.drive_type, rel.drive_label);
                  const relSize = formatBytes(
                    rel.file_size_bytes,
                    rel.size_label
                  );
                  return (
                    <Link
                      key={rel.id}
                      to={`/res/${encodeURIComponent(rel.id)}${location.search}`}
                      state={location.state}
                      className="block rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 transition-colors hover:border-brand-300 hover:bg-white dark:border-slate-800 dark:bg-slate-900/50 dark:hover:border-brand-500/40 dark:hover:bg-slate-900"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span
                          className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] font-semibold ${relDrive.badgeClass}`}
                        >
                          {relDrive.shortLabel}
                        </span>
                        <div className="flex items-center gap-1.5">
                          <CheckStatusBadge status={rel.check_status} />
                          {relSize ? (
                            <span className="font-mono text-[11px] text-slate-500">
                              {relSize}
                            </span>
                          ) : null}
                        </div>
                      </div>
                      <p className="mt-1.5 line-clamp-2 text-xs font-semibold text-slate-800 dark:text-slate-200 break-words">
                        {rel.title}
                      </p>
                      {rel.passcode ? (
                        <p className="mt-1 font-mono text-[11px] text-amber-700 dark:text-amber-300">
                          提取码: {rel.passcode}
                        </p>
                      ) : null}
                    </Link>
                  );
                })}
              </div>
            ) : (
              <p className="py-4 text-xs text-slate-500 dark:text-slate-400">
                暂无更多同类资源推荐，可返回搜索页切换其他网盘分栏查看。
              </p>
            )}
          </div>
        </aside>
      </div>

      <QrModal
        open={qrOpen}
        title={resource.title}
        shareUrl={resource.share_url}
        passcode={effectiveCode}
        driveLabel={drive.fullLabel}
        onClose={() => setQrOpen(false)}
      />
    </div>
  );
}
