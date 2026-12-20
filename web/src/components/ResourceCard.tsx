import { useState } from 'react';
import {
  Activity,
  Bookmark,
  CheckCircle2,
  Copy,
  ExternalLink,
  FileText,
  KeyRound,
  Loader2,
  QrCode,
  ShieldAlert,
  XCircle,
} from 'lucide-react';
import { Link } from 'react-router-dom';
import type { Resource } from '../types';
import { copyTextToClipboard, formatShareCopyText } from '../utils/clipboard';
import { formatBytes, getDriveMeta } from '../utils/drives';
import {
  formatFriendlySource,
  isSafeShareUrl,
  openSafeExternalUrl,
} from '../utils/urlSafety';
import { useToast } from '../context/ToastContext';

interface ResourceCardProps {
  resource: Resource;
  detailHref: string;
  detailState?: Record<string, unknown>;
  checking?: boolean;
  onBeforeOpenDetail?: () => void;
  onOpenQr: (resource: Resource) => void;
  onCheckValidity?: (resource: Resource) => void;
  onToggleSave?: (resource: Resource) => void;
}

export function CheckStatusBadge({ status }: { status?: string }) {
  const s = (status || '').toLowerCase();
  if (s === 'valid' || s === 'ok') {
    return (
      <span className="inline-flex items-center gap-1 rounded-md border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-xs font-semibold text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300">
        <CheckCircle2 className="h-3 w-3" />
        已验有效
      </span>
    );
  }
  if (s === 'invalid' || s === 'bad') {
    return (
      <span className="inline-flex items-center gap-1 rounded-md border border-rose-200 bg-rose-50 px-2 py-0.5 text-xs font-semibold text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/15 dark:text-rose-300">
        <XCircle className="h-3 w-3" />
        已失效
      </span>
    );
  }
  if (s === 'need_passcode' || s === 'passcode_required' || s === 'locked') {
    return (
      <span className="inline-flex items-center gap-1 rounded-md border border-amber-200 bg-amber-50 px-2 py-0.5 text-xs font-semibold text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300">
        <KeyRound className="h-3 w-3" />
        需提取码
      </span>
    );
  }
  return null;
}

export function ResourceCard({
  resource,
  detailHref,
  detailState,
  checking = false,
  onBeforeOpenDetail,
  onOpenQr,
  onCheckValidity,
  onToggleSave,
}: ResourceCardProps) {
  const { showToast } = useToast();
  const [justCopied, setJustCopied] = useState(false);

  const drive = getDriveMeta(resource.drive_type, resource.drive_label);
  const sizeText = formatBytes(resource.file_size_bytes, resource.size_label);
  const friendlySource = formatFriendlySource(
    resource.source,
    resource.source_display
  );
  const safeUrl = isSafeShareUrl(resource.share_url);
  const isInvalid = resource.check_status?.toLowerCase() === 'invalid';
  const statusLower = (resource.check_status || '').toLowerCase();
  const hasStatusBadge =
    statusLower === 'valid' ||
    statusLower === 'ok' ||
    statusLower === 'invalid' ||
    statusLower === 'bad' ||
    statusLower === 'need_passcode' ||
    statusLower === 'passcode_required' ||
    statusLower === 'locked';
  const hasRightMeta = hasStatusBadge || Boolean(sizeText);

  const handleCopyMain = async () => {
    if (!safeUrl) {
      showToast('已拦截不安全的分享链接协议', 'error');
      return;
    }
    const text = formatShareCopyText(resource.share_url, resource.passcode);
    const ok = await copyTextToClipboard(text);
    if (ok) {
      setJustCopied(true);
      window.setTimeout(() => setJustCopied(false), 1600);
      showToast(
        resource.passcode
          ? `已复制链接与提取码 (${resource.passcode})`
          : '已复制分享链接',
        'success'
      );
    } else {
      showToast('复制失败，请长按下方链接手动复制', 'error');
    }
  };

  const handleCopyPasscodeOnly = async () => {
    if (!resource.passcode) return;
    const ok = await copyTextToClipboard(resource.passcode);
    showToast(
      ok ? `已复制提取码 ${resource.passcode}` : '复制提取码失败',
      ok ? 'success' : 'error'
    );
  };

  const handleOpenExternal = () => {
    if (!openSafeExternalUrl(resource.share_url)) {
      showToast('已拦截不安全的链接协议（仅允许 http/https/magnet/ed2k）', 'error');
    }
  };

  return (
    <article
      className={`group min-w-0 rounded-2xl border bg-white p-4 shadow-sm transition-all hover:border-slate-300 dark:bg-[#141821] dark:hover:border-slate-700 ${
        isInvalid
          ? 'border-slate-200/70 opacity-70 dark:border-slate-800/70'
          : 'border-slate-200/90 dark:border-slate-800'
      }`}
    >
      {/* 顶栏：手机端徽标置顶占一行、标题独占全宽不挤压成细长竖条；桌面端单行三栏紧凑排布 */}
      <div
        className={`grid grid-cols-[auto_1fr] items-center gap-x-2.5 gap-y-2 sm:items-start ${
          hasRightMeta
            ? 'sm:grid-cols-[auto_minmax(0,1fr)_auto]'
            : 'sm:grid-cols-[auto_minmax(0,1fr)]'
        }`}
      >
        <span
          className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg border px-2 py-0.5 text-xs font-semibold sm:mt-0.5 ${drive.badgeClass}`}
        >
          <span className={`h-1.5 w-1.5 rounded-full ${drive.dotClass}`} />
          {drive.fullLabel}
        </span>

        <div
          className={`flex shrink-0 flex-wrap items-center justify-end gap-1.5 sm:order-3 ${
            hasRightMeta ? '' : 'sm:hidden'
          }`}
        >
          <CheckStatusBadge status={resource.check_status} />
          {sizeText ? (
            <span className="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-xs font-medium text-slate-700 dark:bg-slate-800 dark:text-slate-300">
              {sizeText}
            </span>
          ) : null}
        </div>

        <Link
          to={detailHref}
          state={detailState}
          onClick={onBeforeOpenDetail}
          className="col-span-2 min-w-0 text-[15px] font-semibold leading-snug text-slate-900 transition-colors hover:text-brand-600 sm:order-2 sm:col-span-1 sm:text-base dark:text-slate-100 dark:hover:text-brand-400 break-words"
        >
          {resource.title}
        </Link>
      </div>

      {/* 标签与来源行 */}
      <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs">
        {resource.quality_tags?.map((tag) => (
          <span
            key={tag}
            className="rounded-md border border-brand-200/70 bg-brand-50/70 px-1.5 py-0.5 font-medium text-brand-700 dark:border-brand-500/25 dark:bg-brand-500/10 dark:text-brand-300"
          >
            {tag}
          </span>
        ))}
        <span className="text-slate-400 dark:text-slate-500">
          来源：{friendlySource}
          {resource.published_at ? ` · ${resource.published_at.slice(0, 10)}` : ''}
        </span>
      </div>

      {resource.description &&
      resource.description.trim() !== resource.title.trim() ? (
        <p className="mt-2 line-clamp-2 text-xs leading-relaxed text-slate-600 dark:text-slate-400 break-words">
          {resource.description}
        </p>
      ) : null}

      {/* 平铺原始网盘分享链接与真实提取码（零等待直出！） */}
      <div className="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200/80 bg-slate-50/90 px-3 py-2 dark:border-slate-800 dark:bg-slate-900/70">
        {safeUrl ? (
          <code className="min-w-0 flex-1 font-mono text-xs text-slate-700 dark:text-slate-300 break-all">
            {resource.share_url}
          </code>
        ) : (
          <span className="inline-flex min-w-0 flex-1 items-center gap-1.5 text-xs font-medium text-rose-600 dark:text-rose-400 break-all">
            <ShieldAlert className="h-4 w-4 shrink-0" />
            已拦截异常协议链接
          </span>
        )}

        {resource.passcode ? (
          <button
            type="button"
            onClick={handleCopyPasscodeOnly}
            title="点击单独复制提取码"
            className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2 py-0.5 font-mono text-xs font-semibold text-amber-800 hover:bg-amber-100 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300"
          >
            <span>提取码: {resource.passcode}</span>
          </button>
        ) : null}
      </div>

      {/* 一步操作栏 */}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={handleCopyMain}
          disabled={!safeUrl}
          className="inline-flex items-center gap-1.5 rounded-xl bg-brand-600 px-3 py-1.5 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-brand-700 disabled:cursor-not-allowed disabled:opacity-50"
        >
          <Copy className="h-3.5 w-3.5" />
          <span>
            {justCopied
              ? '已复制'
              : resource.passcode
                ? '复制链接+码'
                : '复制链接'}
          </span>
        </button>

        <button
          type="button"
          onClick={handleOpenExternal}
          className={`inline-flex items-center gap-1 rounded-xl border px-3 py-1.5 text-xs font-medium transition-colors ${
            safeUrl
              ? 'border-slate-200 bg-white text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-200 dark:hover:bg-slate-800'
              : 'border-rose-200 bg-rose-50 text-rose-600 dark:border-rose-800 dark:bg-rose-950/40 dark:text-rose-400'
          }`}
        >
          <ExternalLink className="h-3.5 w-3.5" />
          <span>直达打开</span>
        </button>

        {safeUrl ? (
          <button
            type="button"
            onClick={() => onOpenQr(resource)}
            className="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-200 dark:hover:bg-slate-800"
          >
            <QrCode className="h-3.5 w-3.5" />
            <span>扫码</span>
          </button>
        ) : null}

        {onCheckValidity && drive.supportsCheck ? (
          <button
            type="button"
            disabled={checking}
            onClick={() => onCheckValidity(resource)}
            className="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-200 dark:hover:bg-slate-800"
          >
            {checking ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Activity className="h-3.5 w-3.5" />
            )}
            <span>测活</span>
          </button>
        ) : null}

        {onToggleSave ? (
          <button
            type="button"
            onClick={() => onToggleSave(resource)}
            aria-pressed={Boolean(resource.saved)}
            className={`inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition-colors ${
              resource.saved
                ? 'border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-500/40 dark:bg-amber-500/15 dark:text-amber-300'
                : 'border-slate-200 bg-white text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-200 dark:hover:bg-slate-800'
            }`}
          >
            <Bookmark
              className={`h-3.5 w-3.5 ${resource.saved ? 'fill-current' : ''}`}
            />
            <span>{resource.saved ? '已收藏' : '收藏'}</span>
          </button>
        ) : null}

        <Link
          to={detailHref}
          state={detailState}
          onClick={onBeforeOpenDetail}
          className="ml-auto inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-200 dark:hover:bg-slate-800"
        >
          <FileText className="h-3.5 w-3.5" />
          <span>查看详情</span>
        </Link>
      </div>
    </article>
  );
}
