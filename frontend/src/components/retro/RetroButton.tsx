import type { ButtonHTMLAttributes, ReactNode } from 'react';
import { Loader2 } from 'lucide-react';

export type RetroButtonVariant = 'primary' | 'deep' | 'lime' | 'black' | 'white';

interface RetroButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: RetroButtonVariant;
  loading?: boolean;
  fullWidth?: boolean;
  icon?: ReactNode;
}

const VARIANT_CLASSES: Record<RetroButtonVariant, string> = {
  primary: 'bg-brand-vibrant text-black hover:bg-[#6AD640]',
  deep: 'bg-brand-deep text-black hover:bg-[#10B773]',
  lime: 'bg-brand-lime text-black hover:bg-[#C4F24B]',
  black: 'bg-black text-white hover:bg-[#1A1F1B]',
  white: 'bg-white text-black hover:bg-surface-tint',
};

export function RetroButton({
  variant = 'primary',
  loading = false,
  fullWidth = false,
  icon,
  children,
  className = '',
  disabled,
  type = 'button',
  ...props
}: RetroButtonProps) {
  return (
    <button
      type={type}
      disabled={disabled || loading}
      className={`retro-press inline-flex items-center justify-center gap-2 rounded-lg border-2 border-black px-4 py-3 font-sans text-sm font-bold tracking-tight shadow-[3px_3px_0px_#000000] cursor-pointer disabled:cursor-not-allowed disabled:opacity-55 disabled:shadow-none ${VARIANT_CLASSES[variant]} ${fullWidth ? 'w-full' : ''} ${className}`}
      {...props}
    >
      {loading ? (
        <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
      ) : (
        icon
      )}
      <span>{children}</span>
    </button>
  );
}
