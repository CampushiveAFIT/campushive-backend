import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { AlertTriangle } from 'lucide-react';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroWindow } from '../components/retro/RetroWindow';

export interface ConfirmOptions {
  title: string;
  message?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  tone?: 'danger' | 'primary';
}

type ConfirmFn = (options: ConfirmOptions) => Promise<boolean>;

const ConfirmContext = createContext<ConfirmFn | null>(null);

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [options, setOptions] = useState<ConfirmOptions | null>(null);
  const resolverRef = useRef<((value: boolean) => void) | null>(null);

  const confirm = useCallback<ConfirmFn>((opts) => {
    setOptions(opts);
    return new Promise<boolean>((resolve) => {
      resolverRef.current = resolve;
    });
  }, []);

  const closeWith = useCallback((result: boolean) => {
    resolverRef.current?.(result);
    resolverRef.current = null;
    setOptions(null);
  }, []);

  useEffect(() => {
    if (!options) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeWith(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [options, closeWith]);

  const isDanger = (options?.tone ?? 'danger') === 'danger';

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}

      {options && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby="confirm-dialog-title"
          onClick={() => closeWith(false)}
          className="fixed inset-0 z-50 flex items-center justify-center p-5 bg-black/40 backdrop-blur-xs"
        >
          <div
            onClick={(e) => e.stopPropagation()}
            className="w-full max-w-sm animate-window-in"
          >
            <RetroWindow
              title={isDanger ? 'Confirm action' : 'Confirm'}
              barTone={isDanger ? 'black' : 'lime'}
              shadow="lg"
              bodyClassName="p-5 sm:p-6 space-y-5"
            >
              <div className="flex items-start gap-3.5">
                <span
                  className={`mt-0.5 flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border-2 border-black shadow-[2px_2px_0px_#000000] ${
                    isDanger
                      ? 'bg-danger-bg text-danger'
                      : 'bg-brand-lime text-black'
                  }`}
                >
                  <AlertTriangle className="h-5 w-5" aria-hidden="true" />
                </span>
                <div className="space-y-1 min-w-0">
                  <h2
                    id="confirm-dialog-title"
                    className="font-display text-lg leading-snug text-black"
                  >
                    {options.title}
                  </h2>
                  {options.message && (
                    <p className="text-sm font-medium text-ink-muted leading-snug">
                      {options.message}
                    </p>
                  )}
                </div>
              </div>

              <div className="flex items-center justify-end gap-2.5 pt-1">
                <RetroButton
                  variant="white"
                  onClick={() => closeWith(false)}
                  className="py-2 px-4 text-xs"
                >
                  {options.cancelLabel ?? 'Cancel'}
                </RetroButton>
                <RetroButton
                  variant={isDanger ? 'black' : 'primary'}
                  onClick={() => closeWith(true)}
                  className={`py-2 px-4 text-xs ${
                    isDanger ? 'bg-danger text-white hover:bg-[#B42318]' : ''
                  }`}
                >
                  {options.confirmLabel ?? 'Confirm'}
                </RetroButton>
              </div>
            </RetroWindow>
          </div>
        </div>
      )}
    </ConfirmContext.Provider>
  );
}

export function useConfirm(): ConfirmFn {
  const ctx = useContext(ConfirmContext);
  if (!ctx) {
    throw new Error('useConfirm must be used inside ConfirmProvider');
  }
  return ctx;
}
