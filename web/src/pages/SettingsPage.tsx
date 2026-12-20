import React, { useEffect, useRef, useState } from 'react';
import {
  Activity,
  AlertCircle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Database,
  Download,
  Globe,
  Loader2,
  Network,
  Plus,
  Save,
  Trash2,
  Upload,
  XCircle,
} from 'lucide-react';
import {
  clearServerCache,
  diagnoseNetwork,
  downloadBackupFile,
  getSettings,
  restoreBackupJson,
  testTelegramChannel,
  updateSettings,
} from '../api';
import { useToast } from '../context/ToastContext';
import type {
  AppSettings,
  DiagnosticsReport,
  RouteProbeResult,
} from '../types';
import { clearAllSearchSnapshots } from '../utils/searchSession';
import {
  extractTelegramChannelId,
  validateBackupJsonText,
} from '../utils/urlSafety';

const EMPTY_SETTINGS: AppSettings = {
  proxy_url: '',
  default_hide_unrated: false,
  builtin_engine_enabled: true,
  search_concurrency: 16,
  channel_timeout_sec: 8,
  telegram_channels: [],
  external_pansou: {
    enabled: false,
    base_url: '',
  },
  custom_webhook: {
    enabled: false,
    name: '',
    url_template: '',
  },
};

function ProbeResultCard({ probe }: { probe: RouteProbeResult }) {
  return (
    <div
      className={`rounded-xl border p-3.5 space-y-1.5 ${
        probe.ok
          ? 'border-emerald-200 bg-emerald-50/70 dark:border-emerald-500/30 dark:bg-emerald-500/10'
          : 'border-rose-200 bg-rose-50/70 dark:border-rose-500/30 dark:bg-rose-500/10'
      }`}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="flex items-center gap-1.5 text-xs font-bold text-slate-900 dark:text-slate-100">
          {probe.ok ? (
            <CheckCircle2 className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
          ) : (
            <XCircle className="h-4 w-4 text-rose-600 dark:text-rose-400" />
          )}
          {probe.name}
        </span>
        <span className="rounded-md bg-white/80 px-2 py-0.5 font-mono text-xs font-semibold text-slate-700 dark:bg-slate-900/70 dark:text-slate-200">
          {probe.latency_ms} ms
        </span>
      </div>
      <p className="text-xs text-slate-700 dark:text-slate-300 break-words">
        {probe.message}
      </p>
      <p className="text-[11px] text-slate-500 dark:text-slate-400 break-words">
        路由策略：{probe.route_mode}
        {probe.proxy_used ? ` (${probe.proxy_used})` : ''}
      </p>
    </div>
  );
}

/**
 * 设置与诊断页面（严格落实 R-08、R-09、R-11）：
 * - 零双层 sticky 吸顶遮挡（所有操作按钮采用正常清晰文档流）
 * - 支持未点保存直接拿输入框草稿代理做「双路连通诊断」与「单频道测活」
 * - 支持粘贴完整 https://t.me/... 自动提取频道 ID
 * - 零假配置项，界面文案零内部模块代号
 * - 导入备份前严格校验 JSON 备份结构，拦截空文件/非法对象防止误清全库
 */
export default function SettingsPage() {
  const { showToast } = useToast();

  const [draft, setDraft] = useState<AppSettings>(EMPTY_SETTINGS);
  const [effectiveProxy, setEffectiveProxy] = useState('');
  const [proxySource, setProxySource] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  // 双路网络诊断状态
  const [diagnosing, setDiagnosing] = useState(false);
  const [diagReport, setDiagReport] = useState<DiagnosticsReport | null>(null);

  // 公开频道新增与单频道草稿测活
  const [newChannelInput, setNewChannelInput] = useState('');
  const channelInputRef = useRef<HTMLInputElement>(null);
  const channelComposingRef = useRef(false);
  const [testingChannelIds, setTestingChannelIds] = useState<Set<string>>(
    new Set()
  );
  const [channelProbeMap, setChannelProbeMap] = useState<
    Record<string, RouteProbeResult>
  >({});

  // 高级扩展源折叠区
  const [showAdvanced, setShowAdvanced] = useState(false);

  // 缓存与备份恢复
  const [clearingCache, setClearingCache] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [replaceOnRestore, setReplaceOnRestore] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [restoreError, setRestoreError] = useState('');
  const [restoreSuccess, setRestoreSuccess] = useState('');
  const fileInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    getSettings()
      .then((res) => {
        if (cancelled) return;
        setDraft(res.settings);
        setEffectiveProxy(res.effective_proxy || '');
        setProxySource(res.proxy_source || '');
      })
      .catch((err) => {
        if (!cancelled) {
          showToast(
            err instanceof Error ? err.message : '读取系统设置失败',
            'error'
          );
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [showToast]);

  const handleSaveSettings = async () => {
    if (saving) return;
    setSaving(true);
    try {
      const res = await updateSettings({
        ...draft,
        proxy_url: draft.proxy_url.trim(),
      });
      setDraft(res.settings);
      setEffectiveProxy(res.effective_proxy || '');
      setProxySource(res.proxy_source || '');
      clearAllSearchSnapshots();
      showToast('设置已保存并全局生效', 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '保存设置失败', 'error');
    } finally {
      setSaving(false);
    }
  };

  // 未点保存直接携带输入框草稿代理做双路测速诊断
  const handleRunDiagnose = async () => {
    if (diagnosing) return;
    setDiagnosing(true);
    try {
      const report = await diagnoseNetwork({
        proxy_url: draft.proxy_url.trim(),
      });
      setDiagReport(report);
      showToast(
        report.direct_probe.ok && report.overseas_probe.ok
          ? '国内外双路连通测试全部正常'
          : '诊断完成，请查看下方分路结果',
        report.direct_probe.ok && report.overseas_probe.ok ? 'success' : 'info'
      );
    } catch (err) {
      showToast(err instanceof Error ? err.message : '网络诊断失败', 'error');
    } finally {
      setDiagnosing(false);
    }
  };

  // 支持粘贴完整 https://t.me/... 自动提取频道 ID
  const handleAddChannel = () => {
    const raw = (channelInputRef.current?.value ?? newChannelInput).trim();
    if (!raw) {
      channelInputRef.current?.focus();
      return;
    }
    const id = extractTelegramChannelId(raw);
    if (!id) {
      showToast(
        '无法识别频道标识，请粘贴 https://t.me/频道名 或输入 @频道名',
        'error'
      );
      return;
    }
    const exists = draft.telegram_channels.some(
      (c) => c.id.toLowerCase() === id.toLowerCase()
    );
    if (exists) {
      showToast(`频道 @${id} 已在列表中`, 'info');
      setNewChannelInput('');
      return;
    }
    setDraft((prev) => ({
      ...prev,
      telegram_channels: [
        { id, name: `@${id}`, enabled: true },
        ...prev.telegram_channels,
      ],
    }));
    setNewChannelInput('');
    showToast(`已添加频道 @${id}（点击下方保存设置后持久化）`, 'success');
  };

  // 未点保存直接用草稿代理测单频道连通性
  const handleTestSingleChannel = async (channelId: string) => {
    setTestingChannelIds((prev) => new Set(prev).add(channelId));
    try {
      const probe = await testTelegramChannel({
        channel_id: channelId,
        proxy_url: draft.proxy_url.trim(),
      });
      setChannelProbeMap((prev) => ({ ...prev, [channelId]: probe }));
      showToast(
        probe.ok
          ? `@${channelId} 连通正常 (${probe.latency_ms}ms)`
          : `@${channelId} 无法连接：${probe.message}`,
        probe.ok ? 'success' : 'error'
      );
    } catch (err) {
      showToast(
        err instanceof Error ? err.message : `@${channelId} 测活失败`,
        'error'
      );
    } finally {
      setTestingChannelIds((prev) => {
        const next = new Set(prev);
        next.delete(channelId);
        return next;
      });
    }
  };

  const handleToggleAllChannels = (enabled: boolean) => {
    setDraft((prev) => ({
      ...prev,
      telegram_channels: prev.telegram_channels.map((ch) => ({
        ...ch,
        enabled,
      })),
    }));
  };

  const handleClearCache = async () => {
    if (clearingCache) return;
    setClearingCache(true);
    try {
      await clearServerCache();
      clearAllSearchSnapshots();
      showToast('已清空全部检索与榜单缓存', 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '清理缓存失败', 'error');
    } finally {
      setClearingCache(false);
    }
  };

  const handleExportBackup = async () => {
    if (exporting) return;
    setExporting(true);
    try {
      await downloadBackupFile();
      showToast('已导出 JSON 备份文件', 'success');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '导出备份失败', 'error');
    } finally {
      setExporting(false);
    }
  };

  const handleRestoreFileSelected = async (
    e: React.ChangeEvent<HTMLInputElement>
  ) => {
    const file = e.target.files?.[0];
    setRestoreError('');
    setRestoreSuccess('');
    if (!file) return;

    try {
      const text = await file.text();
      const validation = validateBackupJsonText(text, replaceOnRestore);
      if (!validation.ok) {
        setRestoreError(validation.error);
        showToast(validation.error, 'error');
        if (fileInputRef.current) fileInputRef.current.value = '';
        return;
      }

      setRestoring(true);
      const res = await restoreBackupJson(text, replaceOnRestore);
      const imp = res.imported || {};
      const detailText = Object.entries(imp)
        .map(([k, v]) => `${k}: ${v}`)
        .join(' · ');
      const msg = `导入成功（${validation.summary}${detailText ? ` | 已写入 ${detailText}` : ''}）`;
      setRestoreSuccess(msg);
      showToast('数据备份已恢复', 'success');
    } catch (err) {
      const errMsg = err instanceof Error ? err.message : '导入备份文件失败';
      setRestoreError(errMsg);
      showToast(errMsg, 'error');
    } finally {
      setRestoring(false);
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  };

  if (loading) {
    return (
      <div className="mx-auto max-w-4xl space-y-4 px-4 py-8 sm:px-6">
        <h1 className="text-xl font-bold text-slate-900 dark:text-slate-100">
          设置与网络诊断
        </h1>
        <div className="h-44 animate-pulse rounded-2xl border border-slate-200 bg-white dark:border-slate-800 dark:bg-[#141821]" />
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-4xl space-y-6 px-3.5 py-6 sm:px-6">
      <div>
        <h1 className="text-xl font-bold tracking-tight text-slate-900 sm:text-2xl dark:text-slate-100">
          设置与网络诊断
        </h1>
        <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
          国内外智能网络分流、内置全网聚合引擎、公开频道草稿测活与本地数据备份管理
        </p>
      </div>

      {/* 1. 国内外网络分流与一键双路测速 */}
      <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-2xs space-y-4 dark:border-slate-800 dark:bg-[#141821]">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="flex items-center gap-2 text-base font-bold text-slate-900 dark:text-slate-100">
            <Network className="h-5 w-5 text-brand-600 dark:text-brand-400" />
            <span>国内外分流与双路连通诊断</span>
          </h2>
          <span className="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-medium text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300">
            当前生效海外路由：
            <strong className="ml-1 font-mono text-slate-900 dark:text-slate-100">
              {effectiveProxy || '无代理直连'}
            </strong>
            {proxySource ? ` (${proxySource})` : ''}
          </span>
        </div>

        <p className="text-xs leading-relaxed text-slate-600 dark:text-slate-400">
          智能分流规则：豆瓣、猫眼及全部国内网盘接口强制直连（不经过代理）；公开海外频道与海外资源站自动走下方配置的代理或系统代理。修改代理输入框后可<strong>无需保存直接点「双路连通诊断」实时测试草稿地址</strong>。
        </p>

        <div className="flex flex-col gap-2.5 sm:flex-row">
          <div className="min-w-0 flex-1">
            <label
              htmlFor="settings-proxy-input"
              className="sr-only"
            >
              海外分流代理地址
            </label>
            <input
              id="settings-proxy-input"
              type="text"
              value={draft.proxy_url}
              onChange={(e) =>
                setDraft((prev) => ({ ...prev, proxy_url: e.target.value }))
              }
              placeholder="留空自动识别系统代理，或填 http://127.0.0.1:7897 / socks5://127.0.0.1:7897"
              className="w-full rounded-xl border border-slate-300 bg-slate-50 px-3.5 py-2.5 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>

          <button
            type="button"
            disabled={diagnosing}
            onClick={handleRunDiagnose}
            className="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl border border-brand-200 bg-brand-50 px-4 py-2.5 text-xs font-semibold text-brand-700 hover:bg-brand-100 disabled:opacity-60 dark:border-brand-500/35 dark:bg-brand-500/15 dark:text-brand-300 dark:hover:bg-brand-500/25"
          >
            {diagnosing ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Activity className="h-4 w-4" />
            )}
            <span>{diagnosing ? '正在双路测速…' : '双路连通诊断'}</span>
          </button>
        </div>

        {diagReport ? (
          <div className="space-y-2.5 pt-1">
            <div className="text-xs text-slate-500 dark:text-slate-400">
              本次测试路由来源：
              <strong className="ml-1 text-slate-800 dark:text-slate-200">
                {diagReport.proxy_source || '自动检测'}
              </strong>
              {diagReport.effective_proxy
                ? ` · ${diagReport.effective_proxy}`
                : ''}
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <ProbeResultCard probe={diagReport.direct_probe} />
              <ProbeResultCard probe={diagReport.overseas_probe} />
            </div>
          </div>
        ) : null}
      </section>

      {/* 2. 内置全网聚合引擎与公开频道管理 */}
      <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-2xs space-y-5 dark:border-slate-800 dark:bg-[#141821]">
        <h2 className="flex items-center gap-2 text-base font-bold text-slate-900 dark:text-slate-100">
          <Globe className="h-5 w-5 text-brand-600 dark:text-brand-400" />
          <span>聚合检索引擎与公开频道</span>
        </h2>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="flex cursor-pointer items-start justify-between gap-3 rounded-xl border border-slate-200/80 bg-slate-50/70 p-3.5 dark:border-slate-800 dark:bg-slate-900/50">
            <div className="min-w-0">
              <div className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                启用内置全网聚合引擎
              </div>
              <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                开箱并发聚合 80+ 精选公开频道与 60+ 影视网盘站点插件
              </p>
            </div>
            <input
              type="checkbox"
              checked={draft.builtin_engine_enabled}
              onChange={(e) =>
                setDraft((prev) => ({
                  ...prev,
                  builtin_engine_enabled: e.target.checked,
                }))
              }
              className="mt-1 h-5 w-5 shrink-0 rounded border-slate-300 text-base text-brand-600 focus:ring-brand-500"
            />
          </label>

          <label className="flex cursor-pointer items-start justify-between gap-3 rounded-xl border border-slate-200/80 bg-slate-50/70 p-3.5 dark:border-slate-800 dark:bg-slate-900/50">
            <div className="min-w-0">
              <div className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                发现页默认隐藏无评分影视
              </div>
              <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                浏览榜单时默认过滤尚未开分或未定档的条目
              </p>
            </div>
            <input
              type="checkbox"
              checked={draft.default_hide_unrated}
              onChange={(e) =>
                setDraft((prev) => ({
                  ...prev,
                  default_hide_unrated: e.target.checked,
                }))
              }
              className="mt-1 h-5 w-5 shrink-0 rounded border-slate-300 text-base text-brand-600 focus:ring-brand-500"
            />
          </label>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label
              htmlFor="settings-concurrency"
              className="mb-1 block text-xs font-medium text-slate-600 dark:text-slate-400"
            >
              首波频道检索并发数 (4 ~ 32)
            </label>
            <input
              id="settings-concurrency"
              type="number"
              min={2}
              max={48}
              value={draft.search_concurrency}
              onChange={(e) =>
                setDraft((prev) => ({
                  ...prev,
                  search_concurrency: Math.max(
                    2,
                    Math.min(48, Number(e.target.value) || 16)
                  ),
                }))
              }
              className="w-full rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>

          <div>
            <label
              htmlFor="settings-timeout"
              className="mb-1 block text-xs font-medium text-slate-600 dark:text-slate-400"
            >
              单源检索超时秒数 (3 ~ 30 秒)
            </label>
            <input
              id="settings-timeout"
              type="number"
              min={3}
              max={30}
              value={draft.channel_timeout_sec}
              onChange={(e) =>
                setDraft((prev) => ({
                  ...prev,
                  channel_timeout_sec: Math.max(
                    3,
                    Math.min(30, Number(e.target.value) || 8)
                  ),
                }))
              }
              className="w-full rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>
        </div>

        {/* 首屏快波公开频道列表增删与单频道草稿测活 */}
        <div className="space-y-3 border-t border-slate-100 pt-4 dark:border-slate-800">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-sm font-bold text-slate-900 dark:text-slate-100">
                首屏直出公开频道列表 ({draft.telegram_channels.filter((c) => c.enabled).length}/
                {draft.telegram_channels.length} 已启用)
              </h3>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                支持直接粘贴完整 https://t.me/s/频道名 或 @频道名 自动提取添加
              </p>
            </div>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={() => handleToggleAllChannels(true)}
                className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
              >
                全部启用
              </button>
              <button
                type="button"
                onClick={() => handleToggleAllChannels(false)}
                className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
              >
                全部停用
              </button>
            </div>
          </div>

          <div className="flex flex-col gap-2 sm:flex-row">
            <input
              ref={channelInputRef}
              type="text"
              value={newChannelInput}
              onChange={(e) => setNewChannelInput(e.target.value)}
              onCompositionStart={() => {
                channelComposingRef.current = true;
              }}
              onCompositionEnd={(e) => {
                channelComposingRef.current = false;
                setNewChannelInput(e.currentTarget.value);
              }}
              onKeyDown={(e) => {
                const isIME =
                  channelComposingRef.current ||
                  e.nativeEvent.isComposing ||
                  e.keyCode === 229;
                if (e.key === 'Enter') {
                  e.preventDefault();
                  if (isIME) return;
                  handleAddChannel();
                }
              }}
              placeholder="粘贴 https://t.me/Quark_Movies 或输入频道 ID…"
              aria-label="新增公开频道"
              className="min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
            <button
              type="button"
              onClick={handleAddChannel}
              className="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-semibold text-white hover:bg-slate-800 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-white"
            >
              <Plus className="h-3.5 w-3.5" />
              <span>添加频道</span>
            </button>
          </div>

          <div className="max-h-72 divide-y divide-slate-100 overflow-y-auto rounded-xl border border-slate-200/80 px-3 dark:divide-slate-800/80 dark:border-slate-800">
            {draft.telegram_channels.map((ch) => {
              const probe = channelProbeMap[ch.id];
              const isTesting = testingChannelIds.has(ch.id);
              return (
                <div
                  key={ch.id}
                  className="flex flex-wrap items-center justify-between gap-2 py-2.5"
                >
                  <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5">
                    <input
                      type="checkbox"
                      checked={ch.enabled}
                      onChange={(e) =>
                        setDraft((prev) => ({
                          ...prev,
                          telegram_channels: prev.telegram_channels.map((item) =>
                            item.id === ch.id
                              ? { ...item, enabled: e.target.checked }
                              : item
                          ),
                        }))
                      }
                      className="h-4 w-4 rounded border-slate-300 text-base text-brand-600 focus:ring-brand-500"
                    />
                    <span className="truncate font-mono text-xs font-semibold text-slate-800 dark:text-slate-200">
                      @{ch.id}
                    </span>
                    {probe ? (
                      <span
                        className={`rounded px-1.5 py-0.5 text-[11px] font-medium ${
                          probe.ok
                            ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                            : 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
                        }`}
                      >
                        {probe.ok
                          ? `${probe.latency_ms}ms`
                          : probe.message || '连接失败'}
                      </span>
                    ) : null}
                  </label>

                  <div className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      disabled={isTesting}
                      onClick={() => handleTestSingleChannel(ch.id)}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
                    >
                      {isTesting ? (
                        <Loader2 className="h-3 w-3 animate-spin" />
                      ) : (
                        <Activity className="h-3 w-3" />
                      )}
                      <span>测活</span>
                    </button>
                    <button
                      type="button"
                      aria-label={`删除频道 ${ch.id}`}
                      onClick={() =>
                        setDraft((prev) => ({
                          ...prev,
                          telegram_channels: prev.telegram_channels.filter(
                            (item) => item.id !== ch.id
                          ),
                        }))
                      }
                      className="rounded-lg p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>

        {/* 高级扩展源折叠区（零假配置、零内部代号） */}
        <div className="border-t border-slate-100 pt-3 dark:border-slate-800">
          <button
            type="button"
            aria-expanded={showAdvanced}
            onClick={() => setShowAdvanced((v) => !v)}
            className="flex w-full items-center justify-between rounded-xl bg-slate-50 px-3.5 py-2.5 text-left text-xs font-semibold text-slate-700 hover:bg-slate-100 dark:bg-slate-900/60 dark:text-slate-300 dark:hover:bg-slate-900"
          >
            <span>高级扩展检索源（可选外接服务与自定义 JSON 接口）</span>
            {showAdvanced ? (
              <ChevronUp className="h-4 w-4 shrink-0" />
            ) : (
              <ChevronDown className="h-4 w-4 shrink-0" />
            )}
          </button>

          {showAdvanced ? (
            <div className="mt-3 space-y-4 rounded-xl border border-slate-200/80 p-4 dark:border-slate-800">
              <div className="space-y-2">
                <label className="flex cursor-pointer items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                    启用外接聚合检索服务（局域网或远程兼容端点）
                  </span>
                  <input
                    type="checkbox"
                    checked={draft.external_pansou.enabled}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        external_pansou: {
                          ...prev.external_pansou,
                          enabled: e.target.checked,
                        },
                      }))
                    }
                    className="h-4 w-4 rounded border-slate-300 text-base text-brand-600"
                  />
                </label>
                <input
                  type="text"
                  value={draft.external_pansou.base_url}
                  onChange={(e) =>
                    setDraft((prev) => ({
                      ...prev,
                      external_pansou: {
                        ...prev.external_pansou,
                        base_url: e.target.value,
                      },
                    }))
                  }
                  placeholder="https://example.com（仅公网或授权端点）"
                  aria-label="外接聚合检索服务地址"
                  className="w-full rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                />
              </div>

              <div className="space-y-2 border-t border-slate-100 pt-3 dark:border-slate-800">
                <label className="flex cursor-pointer items-center justify-between gap-2">
                  <span className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                    启用自定义 JSON 订阅源
                  </span>
                  <input
                    type="checkbox"
                    checked={draft.custom_webhook.enabled}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        custom_webhook: {
                          ...prev.custom_webhook,
                          enabled: e.target.checked,
                        },
                      }))
                    }
                    className="h-4 w-4 rounded border-slate-300 text-base text-brand-600"
                  />
                </label>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                  <input
                    type="text"
                    value={draft.custom_webhook.name}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        custom_webhook: {
                          ...prev.custom_webhook,
                          name: e.target.value,
                        },
                      }))
                    }
                    placeholder="源显示名称"
                    aria-label="自定义源名称"
                    className="rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                  />
                  <input
                    type="text"
                    value={draft.custom_webhook.url_template}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        custom_webhook: {
                          ...prev.custom_webhook,
                          url_template: e.target.value,
                        },
                      }))
                    }
                    placeholder="https://api.example.com/search?q={keyword}"
                    aria-label="自定义源 URL 模板"
                    className="sm:col-span-2 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
                  />
                </div>
              </div>
            </div>
          ) : null}
        </div>

        {/* 正常文档流保存栏（零双层 sticky 遮挡） */}
        <div className="flex flex-wrap items-center justify-end gap-3 border-t border-slate-100 pt-4 dark:border-slate-800">
          <button
            type="button"
            disabled={saving}
            onClick={handleSaveSettings}
            className="inline-flex items-center gap-2 rounded-xl bg-brand-600 px-5 py-2.5 text-sm font-semibold text-white shadow-xs transition-colors hover:bg-brand-700 disabled:opacity-60"
          >
            {saving ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            <span>{saving ? '保存中…' : '保存全部设置'}</span>
          </button>
        </div>
      </section>

      {/* 3. 缓存清理与 JSON 备份导出/防误清校验导入 */}
      <section className="rounded-2xl border border-slate-200/90 bg-white p-5 shadow-2xs space-y-4 dark:border-slate-800 dark:bg-[#141821]">
        <h2 className="flex items-center gap-2 text-base font-bold text-slate-900 dark:text-slate-100">
          <Database className="h-5 w-5 text-brand-600 dark:text-brand-400" />
          <span>缓存维护与数据备份恢复</span>
        </h2>

        <div className="flex flex-wrap items-center gap-3">
          <button
            type="button"
            disabled={clearingCache}
            onClick={handleClearCache}
            className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-4 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
          >
            {clearingCache ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Trash2 className="h-3.5 w-3.5" />
            )}
            <span>清理检索与榜单缓存</span>
          </button>

          <button
            type="button"
            disabled={exporting}
            onClick={handleExportBackup}
            className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-semibold text-slate-800 hover:bg-slate-50 disabled:opacity-50 dark:border-slate-700 dark:bg-[#191e2b] dark:text-slate-100"
          >
            {exporting ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Download className="h-3.5 w-3.5" />
            )}
            <span>导出 JSON 数据备份</span>
          </button>
        </div>

        <div className="rounded-xl border border-slate-200/80 bg-slate-50/70 p-4 space-y-3 dark:border-slate-800 dark:bg-slate-900/50">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-semibold text-slate-800 dark:text-slate-200">
              从 JSON 备份文件恢复片单与收藏
            </span>
            <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-600 dark:text-slate-300">
              <input
                type="checkbox"
                checked={replaceOnRestore}
                onChange={(e) => setReplaceOnRestore(e.target.checked)}
                className="h-4 w-4 rounded border-slate-300 text-base text-brand-600"
              />
              <span>覆盖模式（替换现有记录）</span>
            </label>
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-semibold text-white hover:bg-slate-800 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-white">
              {restoring ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Upload className="h-3.5 w-3.5" />
              )}
              <span>{restoring ? '正在校验并导入…' : '选择备份 JSON 文件'}</span>
              <input
                ref={fileInputRef}
                type="file"
                accept=".json,application/json"
                aria-label="选择备份 JSON 文件"
                disabled={restoring}
                onChange={handleRestoreFileSelected}
                className="sr-only text-base"
              />
            </label>
            <span className="text-xs text-slate-500 dark:text-slate-400">
              自动校验备份结构，空文件或损坏 JSON 会被安全拦截
            </span>
          </div>

          {restoreError ? (
            <div
              role="alert"
              className="flex items-center gap-2 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs font-medium text-rose-700 dark:border-rose-500/30 dark:bg-rose-950/40 dark:text-rose-300"
            >
              <AlertCircle className="h-4 w-4 shrink-0" />
              <span>{restoreError}</span>
            </div>
          ) : null}

          {restoreSuccess ? (
            <div
              role="status"
              className="flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs font-medium text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-950/40 dark:text-emerald-300"
            >
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              <span>{restoreSuccess}</span>
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}
