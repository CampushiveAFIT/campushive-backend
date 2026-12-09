interface CampusHiveLogoProps {
  size?: 'sm' | 'md';
  showWordmark?: boolean;
}

export function CampusHiveLogo({
  size = 'md',
  showWordmark = true,
}: CampusHiveLogoProps) {
  const iconSize = size === 'sm' ? 'h-10 w-10' : 'h-12 w-12';
  const textSize = size === 'sm' ? 'text-lg' : 'text-2xl';

  return (
    <div className="inline-flex items-center gap-3 select-none">
      <svg
        viewBox="0 0 52 50"
        className={`${iconSize} shrink-0 drop-shadow-[3px_3px_0px_#000000]`}
        fill="none"
        aria-hidden="true"
      >
        {/* Top Honeycomb Cell — Deep Green */}
        <polygon
          points="26,2 37,8.5 37,21.5 26,28 15,21.5 15,8.5"
          fill="#0BA365"
          stroke="#000000"
          strokeWidth="2.4"
          strokeLinejoin="miter"
        />
        {/* Bottom-Left Honeycomb Cell — Vibrant Green */}
        <polygon
          points="15,21.5 26,28 26,41 15,47.5 4,41 4,28"
          fill="#5FC935"
          stroke="#000000"
          strokeWidth="2.4"
          strokeLinejoin="miter"
        />
        {/* Bottom-Right Honeycomb Cell — Light Lime */}
        <polygon
          points="37,21.5 48,28 48,41 37,47.5 26,41 26,28"
          fill="#B6EA36"
          stroke="#000000"
          strokeWidth="2.4"
          strokeLinejoin="miter"
        />
        {/* Center Hive Core */}
        <circle cx="26" cy="28" r="3.4" fill="#000000" />
      </svg>

      {showWordmark && (
        <span
          className={`font-display ${textSize} uppercase leading-none tracking-[-0.03em] text-black`}
        >
          CAMPUS HIVE
        </span>
      )}
    </div>
  );
}
