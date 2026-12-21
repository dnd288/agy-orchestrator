import React, { useId } from "react";

export interface AoLogoProps {
  variant?: "dark" | "light";
  className?: string;
  title?: string;
}

export const AoLogo: React.FC<AoLogoProps> = ({
  variant = "dark",
  className = "h-5 w-auto shrink-0",
  title = "ao",
}) => {
  const uid = useId().replace(/:/g, "");
  const maskId = `ao-gate-cut-${uid}`;
  const fg = variant === "light" ? "#0f1011" : "#eceef1";
  const accent = variant === "light" ? "#5e6ad2" : "#828fff";

  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 220 120"
      role="img"
      aria-label={title}
      className={className}
    >
      <title>{title}</title>
      <defs>
        <mask id={maskId} maskUnits="userSpaceOnUse" x="0" y="0" width="220" height="120">
          <rect width="220" height="120" fill="#fff" />
          <rect x="94.5" y="44.5" width="31" height="31" rx="8.5" fill="#000" />
        </mask>
      </defs>
      <g mask={`url(#${maskId})`} fill={fg} stroke={fg}>
        <rect x="24" y="24" width="72" height="72" rx="24" fill="none" strokeWidth="16" />
        <rect x="88" y="16" width="16" height="88" rx="3" stroke="none" />
        <rect x="124" y="24" width="72" height="72" rx="24" fill="none" strokeWidth="16" />
      </g>
      <rect x="99.5" y="49.5" width="21" height="21" rx="3.5" fill={accent} />
    </svg>
  );
};
