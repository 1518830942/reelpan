import type { QualityFilter, Resource, SearchStats, SortMode } from '../types';

const SNAPSHOT_TTL_MS = 5 * 60 * 1000; // 5 分钟有效会话缓存
const STORAGE_PREFIX = 'reelpan_search_snap_v1:';
const MAX_ENTRIES = 16;

export interface SearchFilterState {
  drive: string;
  quality: QualityFilter;
  subtitleOnly: boolean;
  onlyValid: boolean;
  sort: SortMode;
  showMentions: boolean;
  scrollY: number;
}

export interface SearchSnapshot {
  ownerKey: string;
  keyword: string;
  aliases: string[];
  items: Resource[];
  stats: SearchStats | null;
  warnings: string[];
  completed: boolean;
  updatedAt: number;
  ui: SearchFilterState;
}

const memoryCache = new Map<string, SearchSnapshot>();

export const DEFAULT_SEARCH_UI: SearchFilterState = {
  drive: 'all',
  quality: 'all',
  subtitleOnly: false,
  onlyValid: false,
  sort: 'relevance',
  showMentions: false,
  scrollY: 0,
};

export function normalizeKeyword(raw: string): string {
  return raw.trim().replace(/\s+/g, ' ');
}

export function parseAliasesParam(raw?: string | string[] | null): string[] {
  if (!raw) return [];
  const list = Array.isArray(raw) ? raw : raw.split(/[|,]/);
  const seen = new Set<string>();
  const out: string[] = [];
  for (const item of list) {
    const trimmed = item.trim();
    if (!trimmed) continue;
    const key = trimmed.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(trimmed);
  }
  return out.slice(0, 6);
}

/**
 * R-05 铁律：由规范化 keyword + 排序去重后的 aliases 构造不可变 ownerKey，
 * 从根本上杜绝切换新片名时跨词污染缓存！
 */
export function buildSearchOwnerKey(keyword: string, aliases?: string[]): string {
  const normKw = normalizeKeyword(keyword).toLowerCase();
  if (!normKw) return '';
  const normAliases = parseAliasesParam(aliases)
    .map((a) => a.toLowerCase())
    .filter((a) => a !== normKw)
    .sort();
  return `${normKw}||${normAliases.join('|')}`;
}

function pruneMemoryCache() {
  if (memoryCache.size <= MAX_ENTRIES) return;
  const sorted = [...memoryCache.entries()].sort(
    (a, b) => a[1].updatedAt - b[1].updatedAt
  );
  while (sorted.length > MAX_ENTRIES) {
    const oldest = sorted.shift();
    if (oldest) {
      memoryCache.delete(oldest[0]);
    }
  }
}

export function getSearchSnapshot(ownerKey: string): SearchSnapshot | null {
  if (!ownerKey) return null;
  const now = Date.now();
  const mem = memoryCache.get(ownerKey);
  if (mem) {
    if (now - mem.updatedAt <= SNAPSHOT_TTL_MS) {
      return mem;
    }
    memoryCache.delete(ownerKey);
  }

  if (typeof sessionStorage !== 'undefined') {
    try {
      const raw = sessionStorage.getItem(STORAGE_PREFIX + ownerKey);
      if (raw) {
        const parsed = JSON.parse(raw) as SearchSnapshot;
        if (
          parsed &&
          parsed.ownerKey === ownerKey &&
          Array.isArray(parsed.items) &&
          now - parsed.updatedAt <= SNAPSHOT_TTL_MS
        ) {
          memoryCache.set(ownerKey, parsed);
          return parsed;
        }
        sessionStorage.removeItem(STORAGE_PREFIX + ownerKey);
      }
    } catch {
      // sessionStorage 不可用或配额满时安全降级内存缓存
    }
  }

  return null;
}

export function saveSearchSnapshot(snapshot: SearchSnapshot): void {
  if (!snapshot.ownerKey) return;
  const expectedKey = buildSearchOwnerKey(snapshot.keyword, snapshot.aliases);
  // 双重校验：快照携带的 ownerKey 必须与自身 keyword+aliases 一致，拒绝任何跨词写入！
  if (!expectedKey || expectedKey !== snapshot.ownerKey) {
    return;
  }

  const record: SearchSnapshot = {
    ...snapshot,
    updatedAt: snapshot.updatedAt || Date.now(),
  };
  memoryCache.set(record.ownerKey, record);
  pruneMemoryCache();

  if (typeof sessionStorage !== 'undefined') {
    try {
      sessionStorage.setItem(STORAGE_PREFIX + record.ownerKey, JSON.stringify(record));
    } catch {
      // 忽略配额限制
    }
  }
}

export function updateSearchSnapshotUI(
  ownerKey: string,
  patch: Partial<SearchFilterState>
): void {
  if (!ownerKey) return;
  const existing = getSearchSnapshot(ownerKey);
  if (!existing) return;
  saveSearchSnapshot({
    ...existing,
    ui: {
      ...existing.ui,
      ...patch,
    },
  });
}

export function updateResourceInSnapshots(
  resourceId: string,
  updater: (r: Resource) => Resource
): void {
  for (const [key, snap] of memoryCache.entries()) {
    let changed = false;
    const nextItems = snap.items.map((item) => {
      if (item.id === resourceId) {
        changed = true;
        return updater(item);
      }
      return item;
    });
    if (changed) {
      saveSearchSnapshot({
        ...snap,
        items: nextItems,
      });
      memoryCache.set(key, { ...snap, items: nextItems });
    }
  }
}

export function clearAllSearchSnapshots(): void {
  memoryCache.clear();
  if (typeof sessionStorage !== 'undefined') {
    try {
      const toRemove: string[] = [];
      for (let i = 0; i < sessionStorage.length; i++) {
        const k = sessionStorage.key(i);
        if (k && k.startsWith(STORAGE_PREFIX)) {
          toRemove.push(k);
        }
      }
      for (const k of toRemove) {
        sessionStorage.removeItem(k);
      }
    } catch {
      // ignore
    }
  }
}
