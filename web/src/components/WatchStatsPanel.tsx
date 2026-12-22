import { useMemo, useState } from 'react';
import {
  BarChart3,
  Calendar,
  CheckCircle2,
  Compass,
  Film,
  Globe2,
  History,
  Plus,
  Search,
  Sparkles,
  Star,
  X,
} from 'lucide-react';
import { Link } from 'react-router-dom';
import type { BucketStat, WatchlistItem, WatchStats } from '../types';
import {
  formatMonthHeading,
  formatWatchedDateFriendly,
  todayDateString,
} from '../utils/date';
import { PosterImage } from './PosterImage';

interface WatchStatsPanelProps {
  stats: WatchStats | null;
  loading: boolean;
  selectedYear: string;
  onSelectYear: (year: string) => void;
  onOpenLogWatched: () => void;
  onOpenDetail: (item: WatchlistItem) => void;
  onUpdateWatchedDate: (item: WatchlistItem, nextDate: string) => void;
  onSearchItem: (item: WatchlistItem) => void;
}

function DistributionCard({
  title,
  icon,
  buckets,
  barClass,
}: {
  title: string;
  icon: React.ReactNode;
  buckets: BucketStat[];
  barClass: string;
}) {
  const maxVal = buckets.reduce((m, b) => Math.max(m, b.count), 1);

  return (
    <div className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-[#141821]">
      <h3 className="flex items-center gap-1.5 text-sm font-bold text-slate-900 dark:text-slate-100">
        {icon}
        <span>{title}</span>
      </h3>

      {buckets.length === 0 ? (
        <p className="mt-4 text-xs text-slate-400 dark:text-slate-500">
          记录几部电影后自动生成统计分布
        </p>
      ) : (
        <div className="mt-3.5 space-y-2.5">
          {buckets.slice(0, 6).map((b) => {
            const pct = Math.max(10, Math.round((b.count / maxVal) * 100));
            return (
              <div key={b.name} className="space-y-1">
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span className="truncate font-medium text-slate-700 dark:text-slate-200">
                    {b.name}
                  </span>
                  <span className="shrink-0 font-mono text-slate-500 dark:text-slate-400">
                    {b.count} 部
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800">
                  <div
                    className={`h-full rounded-full transition-all ${barClass}`}
                    style={{ width: `${pct}%` }}
                  />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function WatchStatsPanel({
  stats,
  loading,
  selectedYear,
  onSelectYear,
  onOpenLogWatched,
  onOpenDetail,
  onUpdateWatchedDate,
  onSearchItem,
}: WatchStatsPanelProps) {
  const [selectedMonth, setSelectedMonth] = useState<string>('');
  const [editingDateKey, setEditingDateKey] = useState<string>('');

  const effectiveTimeline = useMemo(() => {
    if (!stats?.timeline) return [];
    if (!selectedMonth) return stats.timeline;
    return stats.timeline.filter((item) =>
      (item.watched_at || '').startsWith(selectedMonth)
    );
  }, [stats, selectedMonth]);

  const groupedTimeline = useMemo(() => {
    const groups: Array<{ monthKey: string; label: string; items: WatchlistItem[] }> = [];
    const byKey = new Map<string, WatchlistItem[]>();
    for (const item of effectiveTimeline) {
      const d = (item.watched_at || '').trim();
      const mk = d.length >= 7 ? d.slice(0, 7) : 'unknown';
      const arr = byKey.get(mk);
      if (arr) {
        arr.push(item);
      } else {
        const nextArr = [item];
        byKey.set(mk, nextArr);
        groups.push({
          monthKey: mk,
          label: mk === 'unknown' ? '早期记录' : formatMonthHeading(mk),
          items: nextArr,
        });
      }
    }
    return groups;
  }, [effectiveTimeline]);

  if (loading && !stats) {
    return (
      <div className="space-y-4">
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <div
              key={i}
              className="h-24 animate-pulse rounded-2xl bg-slate-200/70 dark:bg-slate-800/70"
            />
          ))}
        </div>
        <div className="h-52 animate-pulse rounded-2xl bg-slate-200/70 dark:bg-slate-800/70" />
      </div>
    );
  }

  const totalWatched = stats?.total_watched ?? 0;
  const periodWatched = stats?.period_watched ?? 0;
  const maxMonthCount = Math.max(
    1,
    ...(stats?.monthly_counts || []).map((m) => m.count)
  );

  return (
    <section className="space-y-5">
      {/* 年份筛选栏 */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="no-scrollbar -mx-1 flex flex-nowrap items-center gap-1.5 overflow-x-auto px-1 pb-0.5 sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0">
          <button
            type="button"
            aria-pressed={selectedYear === 'all'}
            onClick={() => {
              setSelectedMonth('');
              onSelectYear('all');
            }}
            className={`shrink-0 rounded-xl px-3 py-1.5 text-xs font-semibold transition-colors ${
              selectedYear === 'all'
                ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300'
            }`}
          >
            全部年份
          </button>
          {(stats?.available_years || []).map((yr) => (
            <button
              key={yr}
              type="button"
              aria-pressed={selectedYear === yr}
              onClick={() => {
                setSelectedMonth('');
                onSelectYear(yr);
              }}
              className={`shrink-0 rounded-xl px-3 py-1.5 text-xs font-semibold transition-colors ${
                selectedYear === yr
                  ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                  : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-300'
              }`}
            >
              {yr} 年
            </button>
          ))}
        </div>

        <span className="text-xs text-slate-400 dark:text-slate-500">
          收藏资源 {stats?.saved_count ?? 0} · 待找求片 {stats?.wish_count ?? 0}
        </span>
      </div>

      {/* 4 格核心观影统计指标 */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div className="rounded-2xl border border-emerald-200/80 bg-emerald-50/50 p-4 shadow-sm dark:border-emerald-500/20 dark:bg-emerald-500/10">
          <div className="flex items-center justify-between text-xs font-medium text-emerald-800 dark:text-emerald-300">
            <span>{selectedYear === 'all' ? '累计看过' : `${selectedYear} 年看过`}</span>
            <CheckCircle2 className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
          </div>
          <div className="mt-2 flex items-baseline gap-1">
            <span className="font-mono text-2xl font-extrabold text-slate-900 sm:text-3xl dark:text-slate-50">
              {periodWatched}
            </span>
            <span className="text-xs text-slate-500 dark:text-slate-400">部</span>
          </div>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            电影 {stats?.movie_watched ?? 0} · 剧集/动漫 {stats?.tv_watched ?? 0}
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-[#141821]">
          <div className="flex items-center justify-between text-xs font-medium text-slate-500 dark:text-slate-400">
            <span>本月看过</span>
            <Calendar className="h-4 w-4 text-brand-500" />
          </div>
          <div className="mt-2 flex items-baseline gap-1">
            <span className="font-mono text-2xl font-extrabold text-slate-900 sm:text-3xl dark:text-slate-50">
              {stats?.this_month_watched ?? 0}
            </span>
            <span className="text-xs text-slate-500 dark:text-slate-400">部</span>
          </div>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            今年累计 {stats?.this_year_watched ?? 0} 部
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-[#141821]">
          <div className="flex items-center justify-between text-xs font-medium text-slate-500 dark:text-slate-400">
            <span>观影均分</span>
            <Star className="h-4 w-4 fill-amber-400 text-amber-500" />
          </div>
          <div className="mt-2 flex items-baseline gap-1">
            <span className="font-mono text-2xl font-extrabold text-slate-900 sm:text-3xl dark:text-slate-50">
              {stats && stats.avg_douban_rating > 0
                ? stats.avg_douban_rating.toFixed(1)
                : '--'}
            </span>
            <span className="text-xs text-slate-500 dark:text-slate-400">豆瓣</span>
          </div>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            {stats && stats.personal_rated_count > 0
              ? `个人打星均分 ${stats.avg_personal_rating.toFixed(1)} ★ (${stats.personal_rated_count}部)`
              : '记看过时可顺手打 1~5 星'}
          </p>
        </div>

        <div className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-[#141821]">
          <div className="flex items-center justify-between text-xs font-medium text-slate-500 dark:text-slate-400">
            <span>待看清单</span>
            <Film className="h-4 w-4 text-amber-500" />
          </div>
          <div className="mt-2 flex items-baseline gap-1">
            <span className="font-mono text-2xl font-extrabold text-slate-900 sm:text-3xl dark:text-slate-50">
              {(stats?.want_count ?? 0) + (stats?.watching_count ?? 0)}
            </span>
            <span className="text-xs text-slate-500 dark:text-slate-400">部</span>
          </div>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            想看 {stats?.want_count ?? 0} · 在看 {stats?.watching_count ?? 0}
          </p>
        </div>
      </div>

      {/* 空状态引导 */}
      {totalWatched === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-200 bg-white px-6 py-12 text-center dark:border-slate-800 dark:bg-[#141821]">
          <CheckCircle2 className="mx-auto h-10 w-10 text-emerald-500/80" />
          <h3 className="mt-3 text-base font-bold text-slate-900 dark:text-slate-100">
            还没有观影记录，记下你的第一部电影吧
          </h3>
          <p className="mx-auto mt-1 max-w-md text-xs leading-relaxed text-slate-500 dark:text-slate-400">
            标记看过的电影并记录观影日期后，这里会自动统计你的月度观影曲线、最爱类型、常看地区与完整观影时间轴。
          </p>
          <div className="mt-5 flex flex-wrap items-center justify-center gap-2.5">
            <button
              type="button"
              onClick={onOpenLogWatched}
              className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-emerald-700"
            >
              <Plus className="h-4 w-4" />
              <span>记录第一部看过的电影</span>
            </button>
            <Link
              to="/discovery"
              className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
            >
              <Compass className="h-4 w-4" />
              <span>去片库发现挑片</span>
            </Link>
          </div>
        </div>
      ) : (
        <>
          {/* 月度观影频率柱状图（点击柱子按月筛选时间轴） */}
          <div className="rounded-2xl border border-slate-200/90 bg-white p-4 shadow-sm sm:p-5 dark:border-slate-800 dark:bg-[#141821]">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="flex items-center gap-1.5 text-sm font-bold text-slate-900 dark:text-slate-100">
                <BarChart3 className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                <span>
                  {selectedYear === 'all'
                    ? '近 12 个月观影频率'
                    : `${selectedYear} 年月度观影统计`}
                </span>
              </h3>
              {selectedMonth ? (
                <button
                  type="button"
                  onClick={() => setSelectedMonth('')}
                  className="inline-flex items-center gap-1 rounded-lg bg-emerald-50 px-2.5 py-1 text-xs font-semibold text-emerald-700 hover:bg-emerald-100 dark:bg-emerald-500/15 dark:text-emerald-300"
                >
                  <span>已筛选：{formatMonthHeading(selectedMonth)}</span>
                  <X className="h-3 w-3" />
                </button>
              ) : (
                <span className="text-xs text-slate-400 dark:text-slate-500">
                  点击任意月份柱条可筛选该月记录
                </span>
              )}
            </div>

            <div className="mt-4 grid h-40 grid-cols-12 items-end gap-1 sm:gap-2">
              {(stats?.monthly_counts || []).map((m) => {
                const isSelected = selectedMonth === m.month;
                const heightPct =
                  m.count > 0 ? Math.max(14, Math.round((m.count / maxMonthCount) * 100)) : 4;
                return (
                  <button
                    key={m.month}
                    type="button"
                    onClick={() =>
                      setSelectedMonth((prev) =>
                        prev === m.month ? '' : m.month
                      )
                    }
                    title={`${formatMonthHeading(m.month)}：看过 ${m.count} 部`}
                    aria-label={`${formatMonthHeading(m.month)} 看过 ${m.count} 部`}
                    className="group flex h-full flex-col items-center justify-end gap-1 focus:outline-none"
                  >
                    <span
                      className={`font-mono text-[10px] font-semibold leading-none ${
                        m.count > 0
                          ? isSelected
                            ? 'text-emerald-600 dark:text-emerald-400'
                            : 'text-slate-600 dark:text-slate-300'
                          : 'text-transparent'
                      }`}
                    >
                      {m.count}
                    </span>
                    <div className="flex w-full flex-1 items-end justify-center">
                      <div
                        className={`w-full max-w-[26px] rounded-t-md transition-all ${
                          m.count === 0
                            ? 'bg-slate-100 dark:bg-slate-800/70'
                            : isSelected
                              ? 'bg-emerald-500 shadow-sm ring-2 ring-emerald-400/40'
                              : 'bg-brand-500/85 group-hover:bg-brand-600 dark:bg-brand-500/80 dark:group-hover:bg-brand-400'
                        }`}
                        style={{ height: `${heightPct}%` }}
                      />
                    </div>
                    <span
                      className={`truncate text-[10px] leading-none sm:text-[11px] ${
                        isSelected
                          ? 'font-bold text-emerald-700 dark:text-emerald-300'
                          : 'text-slate-400 dark:text-slate-500'
                      }`}
                    >
                      {m.label.replace('月', '')}
                      <span className="hidden sm:inline">月</span>
                    </span>
                  </button>
                );
              })}
            </div>
          </div>

          {/* 观影偏好分布：类型 + 地区 + 年代 */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <DistributionCard
              title="偏好题材类型"
              icon={<Sparkles className="h-4 w-4 text-brand-500" />}
              buckets={stats?.top_genres || []}
              barClass="bg-brand-500"
            />
            <DistributionCard
              title="常看国家与地区"
              icon={<Globe2 className="h-4 w-4 text-emerald-500" />}
              buckets={stats?.top_regions || []}
              barClass="bg-emerald-500"
            />
            <DistributionCard
              title="影片上映年代"
              icon={<History className="h-4 w-4 text-amber-500" />}
              buckets={stats?.release_decades || []}
              barClass="bg-amber-500"
            />
          </div>

          {/* 按观影月份分组的时间轴 */}
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="flex items-center gap-1.5 text-sm font-bold text-slate-900 dark:text-slate-100">
                <Calendar className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
                <span>
                  观影时间轴（{effectiveTimeline.length} 部）
                </span>
              </h3>
              {selectedMonth ? (
                <button
                  type="button"
                  onClick={() => setSelectedMonth('')}
                  className="text-xs font-semibold text-brand-600 hover:underline dark:text-brand-400"
                >
                  显示全部月份
                </button>
              ) : null}
            </div>

            {groupedTimeline.length === 0 ? (
              <div className="rounded-2xl border border-dashed border-slate-200 bg-white py-10 text-center text-xs text-slate-500 dark:border-slate-800 dark:bg-[#141821] dark:text-slate-400">
                该时间范围内暂无观影记录
              </div>
            ) : (
              <div className="space-y-5">
                {groupedTimeline.map((grp) => (
                  <div key={grp.monthKey} className="space-y-2.5">
                    <div className="flex items-center gap-2">
                      <span className="rounded-lg bg-slate-200/70 px-2.5 py-0.5 text-xs font-bold text-slate-700 dark:bg-slate-800 dark:text-slate-200">
                        {grp.label}
                      </span>
                      <span className="text-xs text-slate-400 dark:text-slate-500">
                        共 {grp.items.length} 部
                      </span>
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      {grp.items.map((item) => {
                        const rowKey = `${item.source}:${item.media_id}`;
                        const isEditingDate = editingDateKey === rowKey;
                        const friendlyDate = formatWatchedDateFriendly(
                          item.watched_at
                        );
                        return (
                          <div
                            key={rowKey}
                            className="flex min-w-0 gap-3 rounded-2xl border border-slate-200/90 bg-white p-3.5 shadow-sm transition-colors hover:border-slate-300 dark:border-slate-800 dark:bg-[#141821] dark:hover:border-slate-700"
                          >
                            <div
                              role="button"
                              tabIndex={0}
                              onClick={() => onOpenDetail(item)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') onOpenDetail(item);
                              }}
                              className="shrink-0 cursor-pointer"
                            >
                              <PosterImage
                                url={item.poster_url}
                                title={item.title}
                                year={item.year}
                                className="aspect-[2/3] w-16 rounded-xl sm:w-20"
                              />
                            </div>

                            <div className="min-w-0 flex-1 space-y-1.5">
                              <div className="flex items-start justify-between gap-2">
                                <button
                                  type="button"
                                  onClick={() => onOpenDetail(item)}
                                  className="min-w-0 text-left text-sm font-bold text-slate-900 hover:text-brand-600 dark:text-slate-100 dark:hover:text-brand-400 break-words"
                                >
                                  {item.title}
                                  {item.year ? (
                                    <span className="ml-1 font-mono text-xs font-normal text-slate-400">
                                      ({item.year})
                                    </span>
                                  ) : null}
                                </button>

                                {item.rating > 0 ? (
                                  <span className="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-xs font-bold text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300">
                                    <Star className="h-3 w-3 fill-amber-400 text-amber-500" />
                                    {item.rating.toFixed(1)}
                                  </span>
                                ) : null}
                              </div>

                              {/* 观影日期与个人星级 */}
                              <div className="flex flex-wrap items-center gap-1.5">
                                {isEditingDate ? (
                                  <input
                                    type="date"
                                    aria-label={`修改 ${item.title} 观影日期`}
                                    value={item.watched_at || todayDateString()}
                                    max={todayDateString()}
                                    onChange={(e) => {
                                      if (e.target.value) {
                                        onUpdateWatchedDate(item, e.target.value);
                                      }
                                      setEditingDateKey('');
                                    }}
                                    onBlur={() => setEditingDateKey('')}
                                    className="rounded-lg border border-emerald-400 bg-white px-2 py-0.5 text-base text-slate-900 focus:outline-none dark:bg-slate-900 dark:text-slate-100"
                                  />
                                ) : (
                                  <button
                                    type="button"
                                    title="点击修改观影日期"
                                    onClick={() => setEditingDateKey(rowKey)}
                                    className="inline-flex items-center gap-1 rounded-lg border border-emerald-200/80 bg-emerald-50 px-2 py-0.5 text-xs font-medium text-emerald-700 transition-colors hover:bg-emerald-100 dark:border-emerald-500/25 dark:bg-emerald-500/10 dark:text-emerald-300"
                                  >
                                    <Calendar className="h-3 w-3" />
                                    <span>
                                      {item.watched_at || '补录日期'}
                                      {friendlyDate &&
                                      friendlyDate !== item.watched_at
                                        ? ` · ${friendlyDate}`
                                        : ''}
                                    </span>
                                  </button>
                                )}

                                {item.personal_rating && item.personal_rating > 0 ? (
                                  <span className="inline-flex items-center gap-0.5 rounded-lg bg-amber-50 px-1.5 py-0.5 text-xs font-semibold text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
                                    {'★'.repeat(Math.round(item.personal_rating))}
                                  </span>
                                ) : null}

                                <button
                                  type="button"
                                  onClick={() => onSearchItem(item)}
                                  className="ml-auto inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2 py-0.5 text-xs font-medium text-brand-600 hover:bg-brand-50 dark:border-slate-700 dark:text-brand-400 dark:hover:bg-brand-500/10"
                                >
                                  <Search className="h-3 w-3" />
                                  搜盘
                                </button>
                              </div>

                              {item.note ? (
                                <p className="line-clamp-2 text-xs leading-relaxed text-slate-600 dark:text-slate-400 break-words">
                                  {item.note}
                                </p>
                              ) : item.subtitle ? (
                                <p className="line-clamp-1 text-xs text-slate-400 dark:text-slate-500 break-words">
                                  {item.subtitle}
                                </p>
                              ) : null}
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </>
      )}
    </section>
  );
}
