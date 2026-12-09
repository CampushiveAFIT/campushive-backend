interface ProgressiveBlurEdgeProps {
  position: 'top' | 'bottom';
  className?: string;
}

/**
 * True multi-layer iOS 26/27 scrollEdgeEffectStyle(.soft) progressive blur.
 * Uses 6 staggered backdrop-filter bands with overlapping linear masks and
 * zero opaque white fog, so content stays crisp until it actually scrolls
 * behind the navbar/edge, then ramps smoothly from 0.5px → 16px blur.
 */
const LAYERS = [
  { blur: 0.5, start: 0, mid: 18, end: 36 },
  { blur: 1, start: 12, mid: 30, end: 50 },
  { blur: 2, start: 25, mid: 45, end: 65 },
  { blur: 4, start: 40, mid: 60, end: 80 },
  { blur: 8, start: 55, mid: 75, end: 92 },
  { blur: 16, start: 70, mid: 88, end: 100 },
] as const;

export function ProgressiveBlurEdge({
  position,
  className = '',
}: ProgressiveBlurEdgeProps) {
  const dir = position === 'top' ? 'to top' : 'to bottom';
  const tintDir = position === 'top' ? 'to bottom' : 'to top';

  return (
    <div
      aria-hidden="true"
      className={`pointer-events-none select-none ${className}`}
    >
      {LAYERS.map((layer, idx) => {
        const mask =
          idx === LAYERS.length - 1
            ? `linear-gradient(${dir}, rgba(0,0,0,0) ${layer.start}%, rgba(0,0,0,1) ${layer.mid}%)`
            : `linear-gradient(${dir}, rgba(0,0,0,0) ${layer.start}%, rgba(0,0,0,1) ${layer.mid}%, rgba(0,0,0,1) ${layer.end}%, rgba(0,0,0,0) ${Math.min(100, layer.end + 12)}%)`;

        return (
          <div
            key={layer.blur}
            className="absolute inset-0"
            style={{
              backdropFilter: `blur(${layer.blur}px)`,
              WebkitBackdropFilter: `blur(${layer.blur}px)`,
              maskImage: mask,
              WebkitMaskImage: mask,
            }}
          />
        );
      })}
      {/* Whisper-light optical edge tint only at the very outer rim for legibility */}
      <div
        className="absolute inset-0"
        style={{
          background: `linear-gradient(${tintDir}, rgba(255,255,255,0.42) 0%, rgba(255,255,255,0) 65%)`,
        }}
      />
    </div>
  );
}
