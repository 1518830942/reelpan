/**
 * 本地时区观影日期辅助工具（统一 YYYY-MM-DD 格式，避免 UTC 偏移导致差一天）。
 */
export function formatLocalYMD(date: Date): string {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

export function todayDateString(): string {
  return formatLocalYMD(new Date());
}

export function daysAgoDateString(daysAgo: number): string {
  const d = new Date();
  d.setDate(d.getDate() - daysAgo);
  return formatLocalYMD(d);
}

export function formatWatchedDateFriendly(ymd?: string): string {
  const clean = (ymd || '').trim().slice(0, 10);
  if (!/^\d{4}-\d{2}-\d{2}$/.test(clean)) return '';
  const today = todayDateString();
  if (clean === today) return '今天';
  if (clean === daysAgoDateString(1)) return '昨天';
  if (clean === daysAgoDateString(2)) return '前天';
  const curYear = String(new Date().getFullYear());
  if (clean.startsWith(`${curYear}-`)) {
    const [, mm, dd] = clean.split('-');
    return `${Number(mm)}月${Number(dd)}日`;
  }
  return clean;
}

export function formatMonthHeading(yyyyMM: string): string {
  const clean = (yyyyMM || '').trim();
  const m = /^(\d{4})-(\d{2})$/.exec(clean);
  if (!m) return clean || '未知时间';
  return `${m[1]}年${Number(m[2])}月`;
}
