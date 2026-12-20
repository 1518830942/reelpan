const IMAGE_PROXY_PREFIX = '/api/v1/image-proxy?';

/**
 * 严格校验外链协议，仅放行 http: / https: / magnet: / ed2k:
 * 拦截 javascript: / data: / vbscript: / file: 等危险伪协议
 */
export function isSafeShareUrl(raw?: string | null): boolean {
  if (!raw) return false;
  const trimmed = raw.trim();
  if (!trimmed || /[\r\n\t]/.test(trimmed)) {
    return false;
  }
  const lower = trimmed.toLowerCase();
  if (lower.startsWith('magnet:?') || lower.startsWith('ed2k://')) {
    return true;
  }
  try {
    const parsed = new URL(trimmed);
    const protocol = parsed.protocol.toLowerCase();
    if (protocol !== 'http:' && protocol !== 'https:') {
      return false;
    }
    return Boolean(parsed.hostname);
  } catch {
    return false;
  }
}

/**
 * 安全打开外链；若协议非法则直接拦截并返回 false
 */
export function openSafeExternalUrl(raw?: string | null): boolean {
  if (!isSafeShareUrl(raw)) {
    return false;
  }
  const trimmed = raw!.trim();
  const win = window.open(trimmed, '_blank', 'noopener,noreferrer');
  if (win) {
    win.opener = null;
  }
  return true;
}

/**
 * 将上游海报地址转换为站内图片代理地址 /api/v1/image-proxy?url=...
 */
export function toProxiedImageUrl(raw?: string | null): string {
  if (!raw) return '';
  const trimmed = raw.trim();
  if (!trimmed) return '';
  if (trimmed.startsWith('/api/v1/image-proxy?')) {
    return trimmed;
  }
  if (trimmed.startsWith('data:image/') || trimmed.startsWith('blob:')) {
    return trimmed;
  }
  try {
    const parsed = new URL(trimmed);
    const protocol = parsed.protocol.toLowerCase();
    if ((protocol === 'http:' || protocol === 'https:') && parsed.hostname) {
      return `/api/v1/image-proxy?url=${encodeURIComponent(trimmed)}`;
    }
  } catch {
    return '';
  }
  return '';
}

/**
 * 传给后端入库前剥离 /api/v1/image-proxy?url=... 还原原始海报 URL
 */
export function stripImageProxyUrl(raw?: string | null): string {
  if (!raw) return '';
  let current = raw.trim();
  if (!current) return '';

  for (let i = 0; i < 3; i++) {
    const idx = current.indexOf(IMAGE_PROXY_PREFIX);
    if (idx < 0) break;
    const queryStr = current.slice(idx + IMAGE_PROXY_PREFIX.length);
    const params = new URLSearchParams(queryStr);
    const inner = (params.get('url') || '').trim();
    if (!inner) break;
    current = inner;
  }

  try {
    const parsed = new URL(current);
    const protocol = parsed.protocol.toLowerCase();
    if ((protocol === 'http:' || protocol === 'https:') && parsed.hostname) {
      return current;
    }
  } catch {
    return '';
  }
  return '';
}

/**
 * 支持粘贴完整 https://t.me/s/xxx、https://t.me/xxx、@xxx 或纯频道名，提取干净的频道 ID
 */
export function extractTelegramChannelId(raw: string): string {
  let s = raw.trim();
  if (!s) return '';

  // 处理完整或无协议 t.me 链接
  if (/^(https?:\/\/)?(www\.)?(t\.me|telegram\.me)\//i.test(s)) {
    if (!/^https?:\/\//i.test(s)) {
      s = `https://${s}`;
    }
    try {
      const u = new URL(s);
      const parts = u.pathname
        .split('/')
        .map((p) => p.trim())
        .filter(Boolean);
      if (parts.length >= 2 && parts[0].toLowerCase() === 's') {
        s = parts[1];
      } else if (parts.length >= 1) {
        s = parts[0];
      }
    } catch {
      // 回退正则提取
    }
  }

  s = s.replace(/^@+/, '').split(/[/?#&\s]/)[0].trim();
  if (!/^[A-Za-z0-9_]{3,64}$/.test(s)) {
    return '';
  }
  return s;
}

/**
 * 清洗来源标签，严禁向用户界面暴露任何内部模块代号
 */
export function formatFriendlySource(source?: string, sourceDisplay?: string): string {
  const candidate = (sourceDisplay || source || '').trim();
  if (!candidate) return '聚合频道';

  let clean = candidate.replace(/^pansou:/i, '').trim();
  if (/^tg:/i.test(clean)) {
    const ch = clean.replace(/^tg:/i, '').replace(/^@+/, '').trim();
    return ch ? `@${ch}` : '公开频道';
  }
  if (/^plugin:/i.test(clean)) {
    const p = clean.replace(/^plugin:/i, '').trim();
    return p ? `资源站 · ${p}` : '影视资源站';
  }
  if (/^webhook:/i.test(clean)) {
    const w = clean.replace(/^webhook:/i, '').trim();
    return w ? `扩展源 · ${w}` : '扩展源';
  }
  if (/^pansou$/i.test(clean)) {
    return '聚合引擎';
  }
  return clean;
}

export type BackupValidationResult =
  | { ok: true; totalCount: number; summary: string }
  | { ok: false; error: string };

/**
 * R-11：前端预校验备份 JSON 文件，严格拦截空文件、非法 JSON、无备份字段对象或会导致覆盖误清全库的空数据备份
 */
export function validateBackupJsonText(
  rawText: string,
  replaceMode: boolean
): BackupValidationResult {
  const trimmed = rawText.trim();
  if (!trimmed) {
    return { ok: false, error: '备份文件内容为空，已拦截导入以保护现有数据' };
  }

  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return { ok: false, error: '文件不是有效的 JSON 格式，已拦截导入' };
  }

  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { ok: false, error: '备份文件根节点必须是 JSON 对象，已拦截导入' };
  }

  const obj = parsed as Record<string, unknown>;
  const knownArrayKeys = [
    'watchlist',
    'saved_resources',
    'wish_requests',
    'search_history',
  ] as const;

  let recognizedArrayCount = 0;
  let totalItems = 0;
  const counts: Record<string, number> = {};

  for (const key of knownArrayKeys) {
    const val = obj[key];
    if (val !== undefined && val !== null) {
      if (!Array.isArray(val)) {
        return {
          ok: false,
          error: `备份字段 "${key}" 格式损坏（应为数组），已拦截导入`,
        };
      }
      recognizedArrayCount += 1;
      counts[key] = val.length;
      totalItems += val.length;
    }
  }

  if (recognizedArrayCount === 0) {
    return {
      ok: false,
      error: '未识别到有效的影盘备份字段（片单/收藏/求片/历史），已拦截导入',
    };
  }

  if (totalItems === 0 && replaceMode) {
    return {
      ok: false,
      error: '该备份文件没有任何记录，覆盖模式会清空本地片单与收藏，已安全拦截',
    };
  }

  if (totalItems === 0) {
    return {
      ok: false,
      error: '该备份文件内包含 0 条记录，无需导入',
    };
  }

  const summary = `片单 ${counts.watchlist ?? 0} · 收藏 ${counts.saved_resources ?? 0} · 求片 ${counts.wish_requests ?? 0} · 历史 ${counts.search_history ?? 0}`;
  return { ok: true, totalCount: totalItems, summary };
}
