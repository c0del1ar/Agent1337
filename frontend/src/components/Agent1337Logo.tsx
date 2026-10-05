import type { CSSProperties } from "react";

export interface LogoProps {
  size?: number;
  className?: string;
  gradient?: boolean;
  style?: CSSProperties;
}

/**
 * Official AGENT1337 Logo — strict sketch geometry v4.
 * Geometry constructed with visible construction coordinates:
 * - Upper agent/cap form
 * - Main diagonal agent stroke
 * - Lower-right return stroke
 * - Two motion speed bars
 * Primary gradient: #6D28D9 → #8B5CF6 → #A855F7 → #E9D5FF
 */
export function Agent1337Logo({
  size = 22,
  className,
  gradient = true,
  style,
}: LogoProps) {
  const gradientId = "agent1337-purple-grad";
  // The official SVG viewBox is 0 0 470 370 (aspect ratio 470:370)
  const height = Math.round(size * (370 / 470));

  return (
    <svg
      width={size}
      height={height}
      viewBox="0 0 470 370"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
      style={style}
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={gradientId} x1="0" y1="1" x2="1" y2="0">
          <stop offset="0%" stopColor="#6D28D9" />
          <stop offset="45%" stopColor="#8B5CF6" />
          <stop offset="78%" stopColor="#A855F7" />
          <stop offset="100%" stopColor="#E9D5FF" />
        </linearGradient>
      </defs>
      <g fill={gradient ? `url(#${gradientId})` : "currentColor"}>
        {/* Upper agent/cap form */}
        <path d="M178 165 L282 60 L375 60 L375 282 L330 236 L330 103 L309 124 L246 124 Z" />
        {/* Main diagonal agent stroke */}
        <path d="M84 335 L153 335 L309 143 L257 143 Z" />
        {/* Lower-right return stroke */}
        <path d="M267 177 L309 143 L309 242 L397 331 L327 331 L267 265 Z" />
        {/* Motion bars */}
        <path d="M124 211 L187 211 L175 228 L125 228 Z" />
        <path d="M97 246 L156 246 L142 263 L96 263 Z" />
      </g>
    </svg>
  );
}

export default Agent1337Logo;
