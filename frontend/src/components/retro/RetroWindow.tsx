import type { ReactNode } from 'react';

export type WindowBarTone = 'deep' | 'vibrant' | 'lime' | 'black';

interface RetroWindowProps {
  title?: string;
  barTone?: WindowBarTone;
  rightSlot?: ReactNode;
  shadow?: 'sm' | 'md' | 'lg';
  className?: string;
  bodyClassName?: string;
  children: ReactNode;
}

const BAR_STYLES: Record<WindowBarTone, string> = {
  deep: 'bg-brand-deep text-black',
  vibrant: 'bg-brand-vibrant text-black',
  lime: 'bg-brand-lime text-black',
  black: 'bg-black text-white',
};

const SHADOW_STYLES: Record<'sm' | 'md' | 'lg', string> = {
  sm: 'shadow-[3px_3px_0px_#000000]',
  md: 'shadow-[5px_5px_0px_#000000]',
  lg: 'shadow-[8px_8px_0px_#000000]',
};

export function RetroWindow({
  title,
  barTone = 'deep',
  rightSlot,
  shadow = 'md',
  className = '',
  bodyClassName = '',
  children,
}: RetroWindowProps) {
  return (
    <div
      className={`overflow-hidden rounded-xl border-2 border-black bg-white ${SHADOW_STYLES[shadow]} ${className}`}
    >
      {title !== undefined && (
        <div
          className={`flex items-center justify-between gap-3 border-b-2 border-black px-3.5 py-2 ${BAR_STYLES[barTone]}`}
        >
          <div className="flex items-center gap-2 min-w-0">
            <span className="flex items-center gap-1.5 shrink-0" aria-hidden="true">
              <span className="h-3 w-3 rounded-full border-[1.5px] border-black bg-brand-lime" />
              <span className="h-3 w-3 rounded-full border-[1.5px] border-black bg-brand-vibrant" />
              <span className="h-3 w-3 rounded-full border-[1.5px] border-black bg-white" />
            </span>
            <span className="truncate font-mono text-xs font-bold">
              {title}
            </span>
          </div>
          {rightSlot ? (
            <div className="shrink-0">{rightSlot}</div>
          ) : (
            <span
              className="shrink-0 whitespace-nowrap font-mono text-[11px] font-bold tracking-widest opacity-80 select-none"
              aria-hidden="true"
            >
              × × ×
            </span>
          )}
        </div>
      )}
      <div className={bodyClassName}>{children}</div>
    </div>
  );
}
