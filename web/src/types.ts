export interface HealthResponse {
  ok: boolean;
  version: string;
  builtin_engine: boolean;
  effective_proxy: string;
  proxy_source: string;
}

export interface SuggestItem {
  id?: string;
  media_id?: string;
  source?: string;
  media_type?: string;
  type?: string;
  title: string;
  original_title?: string;
  sub_title?: string;
  subtitle?: string;
  year?: string;
  rating?: number;
  poster_url?: string;
  aliases?: string[];
}

export type HotWindowMode = 'realtime' | 'popular' | '24h' | 'all';

export interface HotKeywordItem {
  keyword: string;
  rating?: number;
  year?: string;
  count: number;
}

export interface CatalogSubTag {
  id: string;
  label: string;
}

export interface CatalogSortOption {
  id: string;
  label: string;
}

export interface CatalogCategory {
  id: string;
  label: string;
  default_tag?: string;
  source?: string;
  media_type?: string;
  group?: string;
  description?: string;
  tags: CatalogSubTag[];
  genres?: string[];
  regions?: string[];
  years?: string[];
  sorts?: CatalogSortOption[];
  supports_filters?: boolean;
}

export interface DiscoverItem {
  id: string;
  media_id?: string;
  source: string;
  media_type: string;
  title: string;
  original_title?: string;
  aliases?: string[];
  year?: string;
  rating?: number;
  rating_count?: number;
  poster_url?: string;
  subtitle?: string;
  genres?: string[];
  regions?: string[];
  badge?: string;
  episodes_info?: string;
}

export interface DiscoverPage {
  main?: string;
  tag?: string;
  items: DiscoverItem[];
  start?: number;
  limit?: number;
  next_start: number;
  total?: number;
  has_more: boolean;
  warning?: string;
}

export interface MediaDetail {
  id: string;
  media_id?: string;
  source: string;
  media_type: string;
  title: string;
  original_title?: string;
  aliases: string[];
  year?: string;
  rating?: number;
  rating_count?: number;
  poster_url?: string;
  subtitle?: string;
  summary: string;
  genres: string[];
  regions: string[];
  directors: string[];
  actors: string[];
  duration?: string;
  episodes?: string;
  pubdate?: string;
  external_url?: string;
  watch_status?: WatchStatus | '';
  watched_at?: string;
  personal_rating?: number;
  watch_note?: string;
}

export interface FileNode {
  name: string;
  is_dir: boolean;
  size: number;
  size_label?: string;
  children?: FileNode[];
}

export interface Resource {
  id: string;
  canonical_key: string;
  title: string;
  description: string;
  drive_type: string;
  drive_label?: string;
  share_url: string;
  passcode: string;
  file_size_bytes: number;
  size_label: string;
  quality_tags: string[];
  source: string;
  source_display?: string;
  poster_url: string;
  check_status: string; // '' | 'unchecked' | 'valid' | 'invalid' | 'need_passcode' | 'unknown'
  check_summary: string;
  checked_at: number;
  file_tree?: FileNode[];
  published_at: string;
  clicks: number;
  updated_at: number;
  score?: number;
  match_level?: 'primary' | 'mention' | string;
  saved?: boolean;
}

export interface SearchStats {
  total: number;
  primary_count?: number;
  mention_count?: number;
  by_drive?: Record<string, number>;
  sources_done?: number;
  sources_total?: number;
  sources_queried?: number;
  elapsed_ms?: number;
  cached?: boolean;
  warnings?: string[];
}

export interface SearchResponse {
  keyword: string;
  items: Resource[];
  stats: SearchStats;
}

export interface StreamEvent {
  event: string;
  type?: string;
  phase?: string;
  message?: string;
  keyword?: string;
  items?: Resource[];
  replace?: boolean;
  stats?: SearchStats;
  warning?: string;
  error?: string;
}

export interface ResourceDetailResponse {
  resource: Resource;
  saved_info: SavedResource | null;
  related: Resource[];
}

export interface CheckOutcome {
  id: string;
  status: string;
  summary: string;
  checked_at?: number;
}

export interface ResourceFilesResponse {
  supported: boolean;
  message: string;
  files: FileNode[];
}

export type WatchStatus = 'want' | 'watching' | 'watched';

export interface WatchlistItem {
  media_id: string;
  source: string;
  media_type: string;
  title: string;
  original_title?: string;
  aliases?: string[];
  year: string;
  rating: number;
  poster_url: string;
  subtitle: string;
  status: WatchStatus;
  note: string;
  watched_at?: string;
  personal_rating?: number;
  genres?: string[];
  regions?: string[];
  updated_at?: number;
}

export interface MonthlyStat {
  month: string;
  label: string;
  count: number;
}

export interface BucketStat {
  name: string;
  count: number;
}

export interface WatchStats {
  selected_year: string;
  available_years: string[];
  total_watched: number;
  period_watched: number;
  this_year_watched: number;
  this_month_watched: number;
  movie_watched: number;
  tv_watched: number;
  want_count: number;
  watching_count: number;
  saved_count: number;
  wish_count: number;
  avg_douban_rating: number;
  avg_personal_rating: number;
  personal_rated_count: number;
  monthly_counts: MonthlyStat[];
  top_genres: BucketStat[];
  top_regions: BucketStat[];
  release_decades: BucketStat[];
  timeline: WatchlistItem[];
}

export interface SavedResource {
  resource_id: string;
  resource?: Resource;
  tags: string[];
  note: string;
  updated_at: number;
}

export interface SearchHistoryItem {
  keyword: string;
  count: number;
  last_result_count: number;
  updated_at: number;
}

export interface WishItem {
  id: number;
  title: string;
  note: string;
  status: 'pending' | 'found';
  created_at: number;
  updated_at?: number;
}

export interface TelegramChannel {
  id: string;
  name: string;
  enabled: boolean;
}

export interface ExternalPanSouConfig {
  enabled: boolean;
  base_url: string;
}

export interface CustomWebhookConfig {
  enabled: boolean;
  name: string;
  url_template: string;
}

export interface AppSettings {
  proxy_url: string;
  default_hide_unrated: boolean;
  builtin_engine_enabled: boolean;
  search_concurrency: number;
  channel_timeout_sec: number;
  telegram_channels: TelegramChannel[];
  external_pansou: ExternalPanSouConfig;
  custom_webhook: CustomWebhookConfig;
}

export interface SettingsResponse {
  settings: AppSettings;
  effective_proxy: string;
  proxy_source: string;
}

export interface RouteProbeResult {
  name: string;
  target: string;
  route_mode: string;
  proxy_used?: string;
  ok: boolean;
  status_code: number;
  latency_ms: number;
  message: string;
}

export interface DiagnosticsReport {
  configured_proxy: string;
  effective_proxy: string;
  proxy_source: string;
  direct_probe: RouteProbeResult;
  overseas_probe: RouteProbeResult;
  extra_probes?: RouteProbeResult[];
}

export interface BackupBundle {
  app?: string;
  version?: number;
  exported_at?: number;
  watchlist?: WatchlistItem[];
  saved_resources?: SavedResource[];
  wish_requests?: WishItem[];
  search_history?: SearchHistoryItem[];
}

export type SortMode = 'relevance' | 'quality' | 'size' | 'latest' | 'valid';
export type QualityFilter = 'all' | '4k' | 'remux' | '1080p' | 'hdr';
