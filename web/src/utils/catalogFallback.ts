import type { CatalogCategory, CatalogSubTag } from '../types';

export interface ClassicShortcut {
  main: string;
  tag?: string;
  label: string;
  subtitle: string;
}

/**
 * 首页 6 大豆瓣经典排行直达药丸（与后端 internal/media/types.go defaultCatalog 100% 对齐，含冷门佳片 movie_underrated）
 */
export const CLASSIC_DOUBAN_SHORTCUTS: ClassicShortcut[] = [
  { main: 'movie_hot', label: '热门电影', subtitle: '近期热度院线与流媒体佳作' },
  { main: 'tv_drama', label: '热门剧集', subtitle: '国产/欧美/日韩热播剧集与动画' },
  { main: 'tv_variety', label: '热门综艺', subtitle: '国内与海外高口碑真人秀' },
  { main: 'movie_latest', label: '最新电影', subtitle: '近期上线高清新片速递' },
  { main: 'movie_top', label: '豆瓣高分', subtitle: '历久弥新的口碑高分电影' },
  { main: 'movie_underrated', label: '冷门佳片', subtitle: '低关注高口碑宝藏好片' },
];

export const PERIOD_RANK_SHORTCUTS: Array<{
  main: string;
  tag: string;
  label: string;
}> = [
  { main: 'movie_period_rank', tag: '周榜', label: '电影周榜' },
  { main: 'movie_period_rank', tag: '月榜', label: '电影月榜' },
  { main: 'movie_period_rank', tag: '半年榜', label: '电影半年榜' },
  { main: 'movie_period_rank', tag: '年榜', label: '电影年榜' },
  { main: 'tv_period_rank', tag: '周榜', label: '剧集周榜' },
  { main: 'tv_period_rank', tag: '月榜', label: '剧集月榜' },
  { main: 'tv_period_rank', tag: '半年榜', label: '剧集半年榜' },
  { main: 'tv_period_rank', tag: '年榜', label: '剧集年榜' },
];

export const GENRE_RANK_SHORTCUTS: Array<{
  main: string;
  tag: string;
  label: string;
}> = [
  { main: 'movie_genre_rank', tag: '科幻', label: '科幻片 Top' },
  { main: 'movie_genre_rank', tag: '悬疑', label: '悬疑片 Top' },
  { main: 'movie_genre_rank', tag: '喜剧', label: '喜剧片 Top' },
  { main: 'movie_genre_rank', tag: '犯罪', label: '犯罪片 Top' },
  { main: 'movie_genre_rank', tag: '动作', label: '动作片 Top' },
  { main: 'movie_genre_rank', tag: '动画', label: '动画片 Top' },
  { main: 'tv_genre_rank', tag: '悬疑', label: '悬疑剧 Top' },
  { main: 'tv_genre_rank', tag: '犯罪', label: '犯罪剧 Top' },
  { main: 'tv_genre_rank', tag: '科幻', label: '科幻剧 Top' },
  { main: 'tv_genre_rank', tag: '古装', label: '古装剧 Top' },
];

export const DEFAULT_GENRES = [
  '全部',
  '剧情',
  '喜剧',
  '动作',
  '爱情',
  '科幻',
  '动画',
  '悬疑',
  '惊悚',
  '恐怖',
  '犯罪',
  '奇幻',
  '冒险',
  '战争',
  '历史',
  '传记',
  '纪录片',
];

export const DEFAULT_REGIONS = [
  '全部',
  '华语',
  '欧美',
  '韩国',
  '日本',
  '中国大陆',
  '美国',
  '中国香港',
  '中国台湾',
  '英国',
  '法国',
];

export const DEFAULT_YEARS = [
  '全部',
  '2026',
  '2025',
  '2024',
  '2023',
  '2022',
  '2020年代',
  '2010年代',
  '2000年代',
  '90年代',
  '更早',
];

export const DEFAULT_SORTS = [
  { id: 'T', label: '综合热度' },
  { id: 'R', label: '最新上映' },
  { id: 'S', label: '高分优先' },
];

const MOVIE_REGION_SUBTAGS: CatalogSubTag[] = [
  { id: '全部', label: '全部' },
  { id: '华语', label: '华语' },
  { id: '欧美', label: '欧美' },
  { id: '韩国', label: '韩国' },
  { id: '日本', label: '日本' },
];

const PERIOD_RANK_SUBTAGS: CatalogSubTag[] = [
  '周榜',
  '月榜',
  '半年榜',
  '年榜',
  '2025年度',
  '2024年度',
].map((t) => ({ id: t, label: t }));

const MOVIE_GENRE_SUBTAGS: CatalogSubTag[] = [
  '科幻',
  '悬疑',
  '喜剧',
  '动作',
  '犯罪',
  '剧情',
  '爱情',
  '动画',
  '惊悚',
  '恐怖',
  '奇幻',
  '冒险',
  '战争',
  '历史',
  '传记',
  '灾难',
  '武侠',
  '纪录片',
].map((t) => ({ id: t, label: t }));

const TV_GENRE_SUBTAGS: CatalogSubTag[] = [
  '悬疑',
  '犯罪',
  '喜剧',
  '剧情',
  '爱情',
  '科幻',
  '古装',
  '家庭',
  '历史',
  '奇幻',
  '动作',
  '惊悚',
  '战争',
  '动画',
].map((t) => ({ id: t, label: t }));

/**
 * 14 大发现榜单内置完整配置（与后端 defaultCatalog 完全对齐）
 */
export const FALLBACK_CATALOG_CATEGORIES: CatalogCategory[] = [
  {
    id: 'movie_period_rank',
    label: '电影周期榜',
    group: 'rank',
    source: 'douban',
    media_type: 'movie',
    default_tag: '周榜',
    supports_filters: false,
    tags: PERIOD_RANK_SUBTAGS,
  },
  {
    id: 'tv_period_rank',
    label: '剧集周期榜',
    group: 'rank',
    source: 'douban',
    media_type: 'tv',
    default_tag: '周榜',
    supports_filters: false,
    tags: PERIOD_RANK_SUBTAGS,
  },
  {
    id: 'movie_genre_rank',
    label: '电影类型榜',
    group: 'rank',
    source: 'douban',
    media_type: 'movie',
    default_tag: '科幻',
    supports_filters: false,
    tags: MOVIE_GENRE_SUBTAGS,
  },
  {
    id: 'tv_genre_rank',
    label: '剧集类型榜',
    group: 'rank',
    source: 'douban',
    media_type: 'tv',
    default_tag: '悬疑',
    supports_filters: false,
    tags: TV_GENRE_SUBTAGS,
  },
  {
    id: 'movie_hot',
    label: '热门电影',
    group: 'movie',
    source: 'douban',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: true,
    tags: MOVIE_REGION_SUBTAGS,
  },
  {
    id: 'tv_drama',
    label: '热门剧集',
    group: 'tv',
    source: 'douban',
    media_type: 'tv',
    default_tag: '综合',
    supports_filters: true,
    tags: [
      { id: '综合', label: '综合' },
      { id: '国产剧', label: '国产剧' },
      { id: '欧美剧', label: '欧美剧' },
      { id: '日剧', label: '日剧' },
      { id: '韩剧', label: '韩剧' },
      { id: '动画', label: '动画' },
      { id: '纪录片', label: '纪录片' },
    ],
  },
  {
    id: 'movie_top250',
    label: '豆瓣 Top250',
    group: 'rank',
    source: 'douban',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: false,
    tags: [{ id: '全部', label: '全部' }],
  },
  {
    id: 'movie_showing',
    label: '院线正在热映',
    group: 'movie',
    source: 'douban',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: false,
    tags: [{ id: '全部', label: '全部' }],
  },
  {
    id: 'maoyan_boxoffice',
    label: '猫眼实时票房榜',
    group: 'rank',
    source: 'maoyan',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: false,
    tags: [{ id: '全部', label: '全部' }],
  },
  {
    id: 'movie_latest',
    label: '最新电影',
    group: 'movie',
    source: 'douban',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: true,
    tags: MOVIE_REGION_SUBTAGS,
  },
  {
    id: 'movie_top',
    label: '豆瓣高分',
    group: 'movie',
    source: 'douban',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: true,
    tags: MOVIE_REGION_SUBTAGS,
  },
  {
    id: 'movie_underrated',
    label: '冷门佳片',
    group: 'movie',
    source: 'douban',
    media_type: 'movie',
    default_tag: '全部',
    supports_filters: true,
    tags: MOVIE_REGION_SUBTAGS,
  },
  {
    id: 'tv_variety',
    label: '热门综艺',
    group: 'tv',
    source: 'douban',
    media_type: 'variety',
    default_tag: '综合',
    supports_filters: true,
    tags: [
      { id: '综合', label: '综合' },
      { id: '国内', label: '国内' },
      { id: '国外', label: '国外' },
    ],
  },
  {
    id: 'bangumi_calendar',
    label: '每日新番表',
    group: 'tv',
    source: 'bangumi',
    media_type: 'anime',
    default_tag: '全部',
    supports_filters: false,
    tags: [
      { id: '全部', label: '全部' },
      { id: '周一', label: '周一' },
      { id: '周二', label: '周二' },
      { id: '周三', label: '周三' },
      { id: '周四', label: '周四' },
      { id: '周五', label: '周五' },
      { id: '周六', label: '周六' },
      { id: '周日', label: '周日' },
    ],
  },
];

function normalizeSubTags(raw: unknown): CatalogSubTag[] {
  if (!Array.isArray(raw)) return [];
  const out: CatalogSubTag[] = [];
  for (const item of raw) {
    if (typeof item === 'string' && item.trim()) {
      out.push({ id: item.trim(), label: item.trim() });
    } else if (item && typeof item === 'object') {
      const rec = item as Record<string, unknown>;
      const id = String(rec.id ?? rec.key ?? rec.value ?? rec.name ?? rec.label ?? '').trim();
      const label = String(rec.label ?? rec.name ?? rec.title ?? id).trim();
      if (id) {
        out.push({ id, label: label || id });
      }
    }
  }
  return out;
}

export function normalizeCatalogCategories(rawList: unknown): CatalogCategory[] {
  if (!Array.isArray(rawList) || rawList.length === 0) {
    return FALLBACK_CATALOG_CATEGORIES;
  }
  const out: CatalogCategory[] = [];
  for (const item of rawList) {
    if (!item || typeof item !== 'object') continue;
    const rec = item as Record<string, unknown>;
    const id = String(rec.id ?? rec.key ?? rec.main ?? '').trim();
    const label = String(rec.label ?? rec.name ?? rec.title ?? id).trim();
    if (!id || !label) continue;

    const tags = normalizeSubTags(rec.tags ?? rec.sub_tags);
    const supportsFilters = Boolean(
      rec.supports_filters ?? rec.filterable ?? rec.has_filters ?? false
    );

    const sortsRaw = Array.isArray(rec.sorts) ? rec.sorts : undefined;
    const sorts = sortsRaw
      ?.map((s) => {
        if (typeof s === 'string') return { id: s, label: s };
        if (s && typeof s === 'object') {
          const sr = s as Record<string, unknown>;
          const sid = String(sr.id ?? sr.key ?? sr.value ?? '').trim();
          const slabel = String(sr.label ?? sr.name ?? sid).trim();
          return sid ? { id: sid, label: slabel } : null;
        }
        return null;
      })
      .filter((x): x is { id: string; label: string } => Boolean(x));

    out.push({
      id,
      label,
      default_tag:
        typeof rec.default_tag === 'string' ? rec.default_tag : undefined,
      group: typeof rec.group === 'string' ? rec.group : undefined,
      source: typeof rec.source === 'string' ? rec.source : undefined,
      media_type: typeof rec.media_type === 'string' ? rec.media_type : undefined,
      description: typeof rec.description === 'string' ? rec.description : undefined,
      tags,
      genres: Array.isArray(rec.genres) ? (rec.genres as string[]) : undefined,
      regions: Array.isArray(rec.regions) ? (rec.regions as string[]) : undefined,
      years: Array.isArray(rec.years) ? (rec.years as string[]) : undefined,
      sorts: sorts && sorts.length > 0 ? sorts : undefined,
      supports_filters: supportsFilters,
    });
  }

  return out.length > 0 ? out : FALLBACK_CATALOG_CATEGORIES;
}
