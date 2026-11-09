import type { CSSProperties } from "react";

export interface LogoProps {
  size?: number;
  className?: string;
  style?: CSSProperties;
}

/**
 * Official AGENT1337 Logo — strict sketch geometry v4.
 * Geometry constructed with visible construction coordinates:
 * - Upper agent/cap form
 * - Main diagonal agent stroke
 * - Lower-right return stroke
 * - Two motion speed bars
 *
 * Fill is a single solid accent — the mark inherits `currentColor` and the
 * component pins that to `--accent`, so it reads as one flat violet instead
 * of the purple→lavender gradient that read as template "AI" chrome.
 */
export function Agent1337Logo({
  size = 22,
  className,
  style,
}: LogoProps) {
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
      style={{ color: "var(--accent)", ...style }}
      aria-hidden="true"
    >
      <g fill="currentColor">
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
