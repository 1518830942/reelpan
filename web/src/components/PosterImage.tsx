import { useEffect, useState } from 'react';
import { Film } from 'lucide-react';
import { toProxiedImageUrl } from '../utils/urlSafety';

interface PosterImageProps {
  url?: string | null;
  title: string;
  year?: string;
  className?: string;
  imgClassName?: string;
}

const TONE_PALETTES = [
  'bg-slate-800 text-slate-100 border-slate-700/60',
  'bg-zinc-800 text-zinc-100 border-zinc-700/60',
  'bg-stone-800 text-stone-100 border-stone-700/60',
  'bg-neutral-800 text-neutral-100 border-neutral-700/60',
];

function pickTone(title: string): string {
  let hash = 0;
  for (let i = 0; i < title.length; i++) {
    hash = (hash * 31 + title.charCodeAt(i)) | 0;
  }
  return TONE_PALETTES[Math.abs(hash) % TONE_PALETTES.length];
}

/**
 * R-10 海报安全渲染组件：
 * - 统一走 /api/v1/image-proxy?url=...
 * - 当无地址或上游偶发异常触发 onError 时立即完全卸载 <img>，渲染精致首字胶片占位封面，永不露出浏览器碎图图标
 */
export function PosterImage({
  url,
  title,
  year,
  className = '',
  imgClassName = '',
}: PosterImageProps) {
  const proxiedSrc = toProxiedImageUrl(url);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFailed(false);
  }, [proxiedSrc]);

  const cleanTitle = (title || '影视').trim();
  const initial = Array.from(cleanTitle)[0] || '影';
  const tone = pickTone(cleanTitle);

  if (!proxiedSrc || failed) {
    return (
      <div
        role="img"
        aria-label={`${cleanTitle} 封面占位`}
        className={`relative flex flex-col items-center justify-center overflow-hidden border select-none ${tone} ${className}`}
      >
        <div className="pointer-events-none absolute inset-x-0 top-2 flex justify-between px-2 opacity-20">
          <span className="h-1.5 w-1.5 rounded-sm bg-current" />
          <span className="h-1.5 w-1.5 rounded-sm bg-current" />
          <span className="h-1.5 w-1.5 rounded-sm bg-current" />
          <span className="h-1.5 w-1.5 rounded-sm bg-current" />
        </div>
        <Film className="mb-1.5 h-5 w-5 opacity-40" />
        <span className="text-2xl font-bold tracking-tight text-amber-300/90">
          {initial}
        </span>
        <span className="mt-1.5 line-clamp-2 max-w-[86%] px-2 text-center text-xs leading-snug opacity-75 break-words">
          {cleanTitle}
        </span>
        {year ? (
          <span className="mt-1 text-[11px] font-mono opacity-50">{year}</span>
        ) : null}
      </div>
    );
  }

  return (
    <div className={`relative overflow-hidden bg-slate-200/70 dark:bg-slate-800/80 ${className}`}>
      <img
        src={proxiedSrc}
        alt={cleanTitle}
        loading="lazy"
        decoding="async"
        onError={() => setFailed(true)}
        className={`h-full w-full object-cover transition-transform duration-300 ${imgClassName}`}
      />
    </div>
  );
}
