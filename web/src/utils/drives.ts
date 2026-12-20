import type { QualityFilter, Resource, SortMode } from '../types';

export interface DriveTabMeta {
  id: string;
  shortLabel: string;
  fullLabel: string;
  badgeClass: string;
  dotClass: string;
  supportsCheck: boolean;
  supportsTree: boolean;
}

export const DRIVE_TABS: DriveTabMeta[] = [
  {
    id: 'all',
    shortLabel: '全部',
    fullLabel: '全部网盘',
    badgeClass:
      'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800 dark:text-slate-200 dark:border-slate-700',
    dotClass: 'bg-slate-400',
    supportsCheck: false,
    supportsTree: false,
  },
  {
    id: 'baidu',
    shortLabel: '百度',
    fullLabel: '百度网盘',
    badgeClass:
      'bg-sky-50 text-sky-700 border-sky-200/80 dark:bg-sky-500/12 dark:text-sky-300 dark:border-sky-500/25',
    dotClass: 'bg-sky-500',
    supportsCheck: true,
    supportsTree: true,
  },
  {
    id: 'quark',
    shortLabel: '夸克',
    fullLabel: '夸克网盘',
    badgeClass:
      'bg-indigo-50 text-indigo-700 border-indigo-200/80 dark:bg-indigo-500/12 dark:text-indigo-300 dark:border-indigo-500/25',
    dotClass: 'bg-indigo-500',
    supportsCheck: true,
    supportsTree: true,
  },
  {
    id: 'aliyun',
    shortLabel: '阿里',
    fullLabel: '阿里云盘',
    badgeClass:
      'bg-blue-50 text-blue-700 border-blue-200/80 dark:bg-blue-500/12 dark:text-blue-300 dark:border-blue-500/25',
    dotClass: 'bg-blue-500',
    supportsCheck: true,
    supportsTree: true,
  },
  {
    id: '123',
    shortLabel: '123',
    fullLabel: '123云盘',
    badgeClass:
      'bg-emerald-50 text-emerald-700 border-emerald-200/80 dark:bg-emerald-500/12 dark:text-emerald-300 dark:border-emerald-500/25',
    dotClass: 'bg-emerald-500',
    supportsCheck: true,
    supportsTree: true,
  },
  {
    id: 'xunlei',
    shortLabel: '迅雷',
    fullLabel: '迅雷云盘',
    badgeClass:
      'bg-cyan-50 text-cyan-700 border-cyan-200/80 dark:bg-cyan-500/12 dark:text-cyan-300 dark:border-cyan-500/25',
    dotClass: 'bg-cyan-500',
    supportsCheck: true,
    supportsTree: false,
  },
  {
    id: 'tianyi',
    shortLabel: '天翼',
    fullLabel: '天翼云盘',
    badgeClass:
      'bg-rose-50 text-rose-700 border-rose-200/80 dark:bg-rose-500/12 dark:text-rose-300 dark:border-rose-500/25',
    dotClass: 'bg-rose-500',
    supportsCheck: true,
    supportsTree: false,
  },
  {
    id: 'uc',
    shortLabel: 'UC',
    fullLabel: 'UC网盘',
    badgeClass:
      'bg-amber-50 text-amber-700 border-amber-200/80 dark:bg-amber-500/12 dark:text-amber-300 dark:border-amber-500/25',
    dotClass: 'bg-amber-500',
    supportsCheck: true,
    supportsTree: false,
  },
  {
    id: '115',
    shortLabel: '115',
    fullLabel: '115网盘',
    badgeClass:
      'bg-teal-50 text-teal-700 border-teal-200/80 dark:bg-teal-500/12 dark:text-teal-300 dark:border-teal-500/25',
    dotClass: 'bg-teal-500',
    supportsCheck: true,
    supportsTree: false,
  },
  {
    id: 'mobile',
    shortLabel: '移动',
    fullLabel: '移动云盘',
    badgeClass:
      'bg-sky-50 text-sky-800 border-sky-200/80 dark:bg-sky-500/12 dark:text-sky-200 dark:border-sky-500/25',
    dotClass: 'bg-sky-600',
    supportsCheck: true,
    supportsTree: false,
  },
  {
    id: 'pikpak',
    shortLabel: 'PikPak',
    fullLabel: 'PikPak',
    badgeClass:
      'bg-violet-50 text-violet-700 border-violet-200/80 dark:bg-violet-500/12 dark:text-violet-300 dark:border-violet-500/25',
    dotClass: 'bg-violet-500',
    supportsCheck: false,
    supportsTree: false,
  },
  {
    id: 'magnet',
    shortLabel: '磁力',
    fullLabel: '磁力/电驴',
    badgeClass:
      'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-700/40 dark:text-slate-300 dark:border-slate-600/50',
    dotClass: 'bg-slate-500',
    supportsCheck: false,
    supportsTree: false,
  },
];

const DRIVE_MAP = new Map<string, DriveTabMeta>(
  DRIVE_TABS.map((d) => [d.id, d])
);

export function normalizeDriveId(driveType?: string): string {
  const lower = (driveType || '').trim().toLowerCase();
  if (lower === 'ed2k') return 'magnet';
  if (lower === 'ali' || lower === 'alipan' || lower === 'aliyundrive') return 'aliyun';
  if (lower === '123pan') return '123';
  if (lower === '189') return 'tianyi';
  if (lower === '139' || lower === 'chinamobile') return 'mobile';
  return lower || 'other';
}

export function getDriveMeta(driveType?: string, customLabel?: string): DriveTabMeta {
  const norm = normalizeDriveId(driveType);
  const hit = DRIVE_MAP.get(norm);
  if (hit) {
    if (driveType?.toLowerCase() === 'ed2k') {
      return { ...hit, fullLabel: customLabel || '电驴链接', shortLabel: '电驴' };
    }
    return customLabel ? { ...hit, fullLabel: customLabel } : hit;
  }
  return {
    id: norm,
    shortLabel: customLabel || '网盘',
    fullLabel: customLabel || '网盘链接',
    badgeClass:
      'bg-slate-100 text-slate-700 border-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:border-slate-700',
    dotClass: 'bg-slate-400',
    supportsCheck: false,
    supportsTree: false,
  };
}

export function matchesDriveTab(resource: Resource, selectedDrive: string): boolean {
  if (!selectedDrive || selectedDrive === 'all') return true;
  return normalizeDriveId(resource.drive_type) === selectedDrive;
}

function collectResourceSignalText(r: Resource): string {
  const tags = Array.isArray(r.quality_tags) ? r.quality_tags.join(' ') : '';
  return `${r.title || ''} ${tags} ${r.description || ''}`.toUpperCase();
}

export function matchesQualityFilter(r: Resource, filter: QualityFilter): boolean {
  if (!filter || filter === 'all') return true;
  const text = collectResourceSignalText(r);
  switch (filter) {
    case '4k':
      return /\b(4K|2160P|UHD)\b/.test(text) || text.includes('4K') || text.includes('2160P');
    case 'remux':
      return (
        text.includes('REMUX') ||
        text.includes('原盘') ||
        text.includes('BLURAY') ||
        text.includes('BLU-RAY') ||
        text.includes('BDMV') ||
        text.includes('ISO')
      );
    case '1080p':
      return text.includes('1080P') || text.includes('1080I') || text.includes('FHD');
    case 'hdr':
      return (
        text.includes('HDR') ||
        text.includes('杜比') ||
        text.includes('DOLBY') ||
        /\bDV\b/.test(text)
      );
    default:
      return true;
  }
}

export function hasSubtitleSignal(r: Resource): boolean {
  const text = collectResourceSignalText(r);
  return (
    text.includes('中字') ||
    text.includes('双语') ||
    text.includes('字幕') ||
    text.includes('简繁') ||
    text.includes('内封') ||
    text.includes('特效') ||
    text.includes('国粤')
  );
}

export function computeQualityRank(r: Resource): number {
  const text = collectResourceSignalText(r);
  let score = 0;
  if (text.includes('REMUX') || text.includes('原盘') || text.includes('BDMV')) score += 50;
  if (text.includes('4K') || text.includes('2160P') || text.includes('UHD')) score += 40;
  if (text.includes('HDR') || text.includes('杜比') || /\bDV\b/.test(text)) score += 20;
  if (text.includes('1080P')) score += 15;
  if (hasSubtitleSignal(r)) score += 8;
  return score;
}

function parseTimestamp(raw?: string, fallback?: number): number {
  if (raw) {
    const t = Date.parse(raw);
    if (!Number.isNaN(t)) return t;
  }
  return fallback || 0;
}

export function sortResources(items: Resource[], sort: SortMode): Resource[] {
  const copy = [...items];
  switch (sort) {
    case 'quality':
      return copy.sort((a, b) => {
        const diff = computeQualityRank(b) - computeQualityRank(a);
        if (diff !== 0) return diff;
        return (b.score ?? 0) - (a.score ?? 0);
      });
    case 'size':
      return copy.sort((a, b) => {
        const diff = (b.file_size_bytes || 0) - (a.file_size_bytes || 0);
        if (diff !== 0) return diff;
        return (b.score ?? 0) - (a.score ?? 0);
      });
    case 'latest':
      return copy.sort((a, b) => {
        const diff =
          parseTimestamp(b.published_at, b.updated_at) -
          parseTimestamp(a.published_at, a.updated_at);
        if (diff !== 0) return diff;
        return (b.score ?? 0) - (a.score ?? 0);
      });
    case 'valid':
      return copy.sort((a, b) => {
        const rank = (s: string) =>
          s === 'valid' ? 3 : s === 'need_passcode' ? 2 : s === 'invalid' ? -2 : 1;
        const diff = rank(b.check_status) - rank(a.check_status);
        if (diff !== 0) return diff;
        return (b.score ?? 0) - (a.score ?? 0);
      });
    case 'relevance':
    default:
      return copy;
  }
}

export function formatBytes(bytes?: number, existingLabel?: string): string {
  if (existingLabel && existingLabel.trim()) return existingLabel.trim();
  if (!bytes || bytes <= 0) return '';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx += 1;
  }
  return `${val >= 100 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`;
}
