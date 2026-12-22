import { useId } from 'react';

interface BrandLogoProps {
  className?: string;
}

/**
 * 影盘 ReelPan 专属品牌图标（暗夜 R 影轮）：
 * 深邃影院黑底配蓝青渐变几何「R」光轨与放映轮盘暖金核心。
 */
export function BrandLogo({ className = 'h-8 w-8' }: BrandLogoProps) {
  const uid = useId().replace(/:/g, '');
  const bgId = `rp-bg-${uid}`;
  const ringId = `rp-ring-${uid}`;
  const amberId = `rp-amber-${uid}`;

  return (
    <svg
      viewBox="0 0 512 512"
      aria-hidden="true"
      className={className}
      xmlns="http://www.w3.org/2000/svg"
    >
      <defs>
        <linearGradient
          id={bgId}
          x1="48"
          y1="24"
          x2="464"
          y2="488"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#1e293b" />
          <stop offset="55%" stopColor="#0f172a" />
          <stop offset="100%" stopColor="#060913" />
        </linearGradient>
        <linearGradient
          id={ringId}
          x1="112"
          y1="100"
          x2="400"
          y2="412"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#38bdf8" />
          <stop offset="55%" stopColor="#3b82f6" />
          <stop offset="100%" stopColor="#6366f1" />
        </linearGradient>
        <linearGradient
          id={amberId}
          x1="216"
          y1="184"
          x2="368"
          y2="400"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#fde68a" />
          <stop offset="100%" stopColor="#f59e0b" />
        </linearGradient>
      </defs>
      <rect x="16" y="16" width="480" height="480" rx="112" fill={`url(#${bgId})`} />
      <rect
        x="20"
        y="20"
        width="472"
        height="472"
        rx="108"
        fill="none"
        stroke="#38bdf8"
        strokeOpacity="0.28"
        strokeWidth="6"
      />
      <circle cx="256" cy="236" r="148" fill="#2563eb" fillOpacity="0.16" />
      <path
        d="M156 124 L156 392"
        fill="none"
        stroke={`url(#${ringId})`}
        strokeWidth="52"
        strokeLinecap="round"
      />
      <path
        d="M156 124 L268 124 A98 98 0 0 1 268 320 L156 320"
        fill="none"
        stroke={`url(#${ringId})`}
        strokeWidth="52"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M274 316 L364 394"
        fill="none"
        stroke={`url(#${amberId})`}
        strokeWidth="52"
        strokeLinecap="round"
      />
      <circle cx="256" cy="222" r="38" fill={`url(#${amberId})`} />
      <circle cx="256" cy="222" r="14" fill="#0f172a" />
    </svg>
  );
}
