import { forwardRef, type InputHTMLAttributes, type ReactNode } from 'react';

interface RetroInputProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  error?: string | null;
  hint?: string;
  rightElement?: ReactNode;
}

export const RetroInput = forwardRef<HTMLInputElement, RetroInputProps>(
  function RetroInput(
    { label, id, error, hint, rightElement, className = '', ...props },
    ref,
  ) {
    const inputId = id ?? label.toLowerCase().replace(/[^a-z0-9]+/g, '-');

    return (
      <div className="space-y-1.5">
        <div className="flex items-baseline justify-between gap-2">
          <label
            htmlFor={inputId}
            className="block text-xs font-bold text-black"
          >
            {label}
          </label>
          {hint && !error && (
            <span className="text-xs font-medium text-ink-muted">{hint}</span>
          )}
        </div>

        <div className="relative">
          <input
            ref={ref}
            id={inputId}
            aria-invalid={Boolean(error)}
            className={`w-full rounded-lg border-2 border-black bg-white px-3.5 py-2.5 text-[15px] font-medium text-black placeholder:text-black/45 transition-shadow duration-100 focus:bg-surface-tint focus:shadow-[3px_3px_0px_#000000] focus:outline-none disabled:bg-surface-subtle disabled:opacity-60 ${
              rightElement ? 'pr-11' : ''
            } ${error ? 'bg-danger-bg border-danger' : ''} ${className}`}
            {...props}
          />
          {rightElement && (
            <div className="absolute inset-y-0 right-0 flex items-center pr-2.5">
              {rightElement}
            </div>
          )}
        </div>

        {error && (
          <p role="alert" className="text-xs font-semibold text-danger">
            {error}
          </p>
        )}
      </div>
    );
  },
);
