import { useRef, useState, type FormEvent } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router-dom';
import {
  ArrowRight,
  Check,
  Eye,
  EyeOff,
  MailCheck,
  Sparkles,
} from 'lucide-react';
import {
  config,
  getDataSourceMode,
  setDataSourceMode,
  type DataSourceMode,
} from '../config';
import { ApiError } from '../lib/apiClient';
import {
  authService,
  isPasswordValid,
  PASSWORD_RULES,
} from '../services/authService';
import type { UserProfile } from '../types/api';
import { CampusHiveLogo } from '../components/retro/CampusHiveLogo';
import { HoneycombCanvas } from '../components/retro/HoneycombCanvas';
import { RetroButton } from '../components/retro/RetroButton';
import { RetroInput } from '../components/retro/RetroInput';
import { RetroWindow } from '../components/retro/RetroWindow';

export type AuthView = 'login' | 'register' | 'forgot' | 'verify';

interface AuthPageProps {
  view: AuthView;
  onAuthenticated: (user: UserProfile) => void | Promise<void>;
}

export function AuthPage({ view, onAuthenticated }: AuthPageProps) {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const stageRef = useRef<HTMLElement | null>(null);
  const [mode, setMode] = useState<DataSourceMode>(getDataSourceMode);

  // Form states
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [showPassword, setShowPassword] = useState(false);

  // Feedback states
  const [submitting, setSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [registeredEmail, setRegisteredEmail] = useState<string | null>(null);
  const [resetSentTo, setResetSentTo] = useState<string | null>(null);
  const [resendState, setResendState] = useState<'idle' | 'sending' | 'sent'>('idle');
  const [verifyToken, setVerifyToken] = useState(() => searchParams.get('token') ?? '');
  const [verifyDone, setVerifyDone] = useState(false);

  const handleModeChange = (next: DataSourceMode) => {
    setDataSourceMode(next);
    setMode(next);
    setErrorMessage(null);
  };

  const resetFeedback = () => {
    setErrorMessage(null);
    setRegisteredEmail(null);
    setResetSentTo(null);
    setResendState('idle');
  };

  const fillDemoCredentials = () => {
    setEmail('adaeze@afit.edu.ng');
    setPassword('Campus2026!');
    setErrorMessage(null);
  };

  const handleLogin = async (e: FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);
    setSubmitting(true);
    try {
      const res = await authService.login({ email, password });
      await onAuthenticated(res.user);
      navigate('/', { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        setErrorMessage(
          err.code === 'RATE_LIMITED'
            ? 'Too many login attempts. Wait a few minutes and try again.'
            : err.message,
        );
      } else {
        setErrorMessage(
          mode === 'live'
            ? `Could not reach Go backend at ${config.apiBaseUrl}. Switch to Mock Data to preview locally.`
            : 'Unable to sign in right now. Please try again.',
        );
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleRegister = async (e: FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);
    if (!isPasswordValid(password)) {
      setErrorMessage(
        'Your password needs 8+ characters, an uppercase letter, a lowercase letter, and a number.',
      );
      return;
    }
    setSubmitting(true);
    try {
      const res = await authService.register({ email, password, displayName });
      setRegisteredEmail(res.email);
      setPassword('');
    } catch (err) {
      if (err instanceof ApiError) {
        setErrorMessage(
          err.code === 'RATE_LIMITED'
            ? 'Too many signup attempts. Please wait a bit before trying again.'
            : err.message,
        );
      } else {
        setErrorMessage(
          mode === 'live'
            ? `Could not reach Go backend at ${config.apiBaseUrl}. Switch to Mock Data to preview locally.`
            : 'Unable to create your account right now.',
        );
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleForgotPassword = async (e: FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);
    setSubmitting(true);
    try {
      await authService.requestPasswordReset(email);
      setResetSentTo(email.trim().toLowerCase());
    } catch (err) {
      setErrorMessage(
        err instanceof ApiError
          ? err.message
          : 'Could not send reset email. Check your connection or switch to Mock Data.',
      );
    } finally {
      setSubmitting(false);
    }
  };

  const handleResendVerification = async (targetEmail: string) => {
    setResendState('sending');
    try {
      await authService.requestEmailVerification(targetEmail);
      setResendState('sent');
    } catch {
      setResendState('idle');
      setErrorMessage('Could not resend verification email right now.');
    }
  };

  const handleConfirmVerify = async (e: FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);
    if (!verifyToken.trim()) {
      setErrorMessage('Paste the verification token from your email.');
      return;
    }
    setSubmitting(true);
    try {
      await authService.confirmEmailVerification(verifyToken.trim());
      setVerifyDone(true);
    } catch (err) {
      setErrorMessage(
        err instanceof ApiError ? err.message : 'Verification token is invalid or expired.',
      );
    } finally {
      setSubmitting(false);
    }
  };

  const windowTitle =
    view === 'login'
      ? 'Sign in'
      : view === 'register'
        ? 'Create account'
        : view === 'forgot'
          ? 'Reset access'
          : 'Verify email';

  return (
    <div className="min-h-screen grid lg:grid-cols-12 bg-white text-black">
      {/* LEFT STAGE: Retro Incursion Campus Showcase */}
      <aside
        ref={stageRef}
        className="relative overflow-hidden lg:col-span-6 xl:col-span-7 bg-brand-lime border-b-2 lg:border-b-0 lg:border-r-2 border-black flex flex-col justify-between p-6 sm:p-10 lg:p-12"
      >
        <HoneycombCanvas containerRef={stageRef} />

        {/* Top brand bar */}
        <header className="relative z-10 flex items-center">
          <CampusHiveLogo showWordmark={false} />
        </header>

        {/* Centerpiece Headline */}
        <div className="relative z-10 my-10 lg:my-12 max-w-xl">
          <h1 className="font-display text-5xl sm:text-6xl xl:text-[68px] leading-[0.98] tracking-[-0.035em] text-black">
            Your campus,
            <br />
            all in one hive.
          </h1>
        </div>

        {/* Bottom Workspace Mode Bar (Zero-.env local switcher) */}
        <footer className="relative z-10 flex items-center justify-between gap-3 flex-wrap pt-4 border-t-2 border-black">
          <div className="flex items-center gap-2 text-xs font-bold">
            <span
              className={`h-2.5 w-2.5 rounded-full border-[1.5px] border-black ${
                mode === 'mock' ? 'bg-brand-vibrant' : 'bg-brand-deep'
              }`}
              aria-hidden="true"
            />
            <span className="font-mono">
              {mode === 'mock' ? 'Local mock mode' : `Go API · ${config.apiBaseUrl}`}
            </span>
          </div>

          <div
            className="inline-flex rounded-lg border-2 border-black bg-white p-0.5 shadow-[2px_2px_0px_#000000]"
            role="group"
            aria-label="Data source mode"
          >
            <button
              type="button"
              onClick={() => handleModeChange('mock')}
              className={`rounded-md px-2.5 py-1 font-mono text-xs font-bold cursor-pointer transition-colors ${
                mode === 'mock' ? 'bg-black text-white' : 'text-black hover:bg-brand-lime/50'
              }`}
            >
              Mock
            </button>
            <button
              type="button"
              onClick={() => handleModeChange('live')}
              className={`rounded-md px-2.5 py-1 font-mono text-xs font-bold cursor-pointer transition-colors ${
                mode === 'live' ? 'bg-brand-deep text-black' : 'text-black hover:bg-brand-lime/50'
              }`}
            >
              Live Go API
            </button>
          </div>
        </footer>
      </aside>

      {/* RIGHT STAGE: Auth Window Workspace */}
      <main className="lg:col-span-6 xl:col-span-5 retro-grid-white flex flex-col items-center justify-center p-6 sm:p-10">
        <div className="w-full max-w-[440px] animate-window-in">
          <RetroWindow
            title={windowTitle}
            barTone={view === 'register' ? 'lime' : 'deep'}
            shadow="lg"
            bodyClassName="p-6 sm:p-7 space-y-6"
          >
            {/* Mode Switcher Tabs (Login / Register) */}
            {(view === 'login' || view === 'register') && (
              <div
                className="grid grid-cols-2 rounded-lg border-2 border-black bg-surface-subtle p-1"
                role="tablist"
                aria-label="Authentication mode"
              >
                <Link
                  to="/login"
                  role="tab"
                  aria-selected={view === 'login'}
                  onClick={resetFeedback}
                  className={`rounded-md py-2 text-center text-xs font-bold transition-colors ${
                    view === 'login'
                      ? 'bg-black text-white'
                      : 'text-black hover:bg-brand-lime/60'
                  }`}
                >
                  Log in
                </Link>
                <Link
                  to="/register"
                  role="tab"
                  aria-selected={view === 'register'}
                  onClick={resetFeedback}
                  className={`rounded-md py-2 text-center text-xs font-bold transition-colors ${
                    view === 'register'
                      ? 'bg-black text-white'
                      : 'text-black hover:bg-brand-lime/60'
                  }`}
                >
                  Create account
                </Link>
              </div>
            )}

            {/* Shared Error Alert */}
            {errorMessage && (
              <div
                role="alert"
                className="rounded-lg border-2 border-black bg-danger-bg px-3.5 py-2.5 text-sm font-semibold text-danger shadow-[3px_3px_0px_#000000]"
              >
                {errorMessage}
              </div>
            )}

            {/* -------------------- LOGIN VIEW -------------------- */}
            {view === 'login' && (
              <form onSubmit={handleLogin} className="space-y-5" noValidate>
                <h2 className="font-display text-2xl tracking-[-0.02em]">
                  Welcome back
                </h2>

                <div className="space-y-4">
                  <RetroInput
                    label="Campus Email"
                    type="email"
                    autoComplete="email"
                    required
                    placeholder="adaeze@afit.edu.ng"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                  />

                  <div className="space-y-1.5">
                    <RetroInput
                      label="Password"
                      type={showPassword ? 'text' : 'password'}
                      autoComplete="current-password"
                      required
                      placeholder="Enter your password"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      rightElement={
                        <button
                          type="button"
                          onClick={() => setShowPassword((s) => !s)}
                          aria-label={showPassword ? 'Hide password' : 'Show password'}
                          className="p-1 text-black/70 hover:text-black cursor-pointer"
                        >
                          {showPassword ? (
                            <EyeOff className="h-4 w-4" />
                          ) : (
                            <Eye className="h-4 w-4" />
                          )}
                        </button>
                      }
                    />
                    <div className="flex justify-end">
                      <Link
                        to="/forgot-password"
                        onClick={resetFeedback}
                        className="text-xs font-bold underline decoration-2 underline-offset-4 hover:text-brand-deep"
                      >
                        Forgot password?
                      </Link>
                    </div>
                  </div>
                </div>

                <div className="space-y-3 pt-1">
                  <RetroButton
                    type="submit"
                    variant="primary"
                    fullWidth
                    loading={submitting}
                    icon={<ArrowRight className="h-4 w-4" aria-hidden="true" />}
                  >
                    Sign in to Campus Hive
                  </RetroButton>

                  {mode === 'mock' && (
                    <RetroButton
                      type="button"
                      variant="white"
                      fullWidth
                      onClick={fillDemoCredentials}
                      icon={<Sparkles className="h-4 w-4 text-brand-deep" aria-hidden="true" />}
                    >
                      Fill demo AFIT student account
                    </RetroButton>
                  )}
                </div>

                <p className="text-center text-xs font-medium text-ink-muted pt-1">
                  Have a verification token?{' '}
                  <Link
                    to="/verify-email"
                    onClick={resetFeedback}
                    className="font-bold text-black underline decoration-2 underline-offset-4 hover:text-brand-deep"
                  >
                    Verify email
                  </Link>
                </p>
              </form>
            )}

            {/* -------------------- REGISTER VIEW -------------------- */}
            {view === 'register' && !registeredEmail && (
              <form onSubmit={handleRegister} className="space-y-5" noValidate>
                <h2 className="font-display text-2xl tracking-[-0.02em]">
                  Join the hive
                </h2>

                <div className="space-y-4">
                  <RetroInput
                    label="Display Name"
                    hint="Optional"
                    type="text"
                    autoComplete="name"
                    maxLength={120}
                    placeholder="Adaeze Okafor"
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                  />

                  <RetroInput
                    label="Email Address"
                    type="email"
                    autoComplete="email"
                    required
                    maxLength={255}
                    placeholder="you@afit.edu.ng"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                  />

                  <div className="space-y-2.5">
                    <RetroInput
                      label="Password"
                      type={showPassword ? 'text' : 'password'}
                      autoComplete="new-password"
                      required
                      maxLength={128}
                      placeholder="Create a strong password"
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      rightElement={
                        <button
                          type="button"
                          onClick={() => setShowPassword((s) => !s)}
                          aria-label={showPassword ? 'Hide password' : 'Show password'}
                          className="p-1 text-black/70 hover:text-black cursor-pointer"
                        >
                          {showPassword ? (
                            <EyeOff className="h-4 w-4" />
                          ) : (
                            <Eye className="h-4 w-4" />
                          )}
                        </button>
                      }
                    />

                    {/* Live Go-backend Password Policy Checklist */}
                    <div
                      className="grid grid-cols-2 sm:grid-cols-4 gap-1.5"
                      aria-label="Password requirements"
                    >
                      {PASSWORD_RULES.map((rule) => {
                        const met = rule.test(password);
                        return (
                          <div
                            key={rule.id}
                            className={`flex items-center justify-center gap-1 rounded-md border-[1.5px] border-black px-2 py-1 font-mono text-[11px] font-bold transition-colors ${
                              met
                                ? 'bg-brand-lime text-black'
                                : 'bg-white text-black/55'
                            }`}
                          >
                            {met && <Check className="h-3 w-3 stroke-[3]" aria-hidden="true" />}
                            <span>{rule.label}</span>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                </div>

                <RetroButton
                  type="submit"
                  variant="primary"
                  fullWidth
                  loading={submitting}
                  icon={<ArrowRight className="h-4 w-4" aria-hidden="true" />}
                >
                  Create student account
                </RetroButton>
              </form>
            )}

            {/* Post-Register Confirmation (Go backend does NOT auto-login on register) */}
            {view === 'register' && registeredEmail && (
              <div className="space-y-5">
                <div className="inline-flex h-12 w-12 items-center justify-center rounded-lg border-2 border-black bg-brand-lime shadow-[3px_3px_0px_#000000]">
                  <MailCheck className="h-6 w-6 text-black" aria-hidden="true" />
                </div>

                <div className="space-y-1.5">
                  <h2 className="font-display text-2xl tracking-[-0.02em]">
                    Check your inbox
                  </h2>
                  <p className="text-sm font-medium text-ink-muted leading-relaxed">
                    Account created for{' '}
                    <span className="font-bold text-black">{registeredEmail}</span>.
                    Confirm your verification email, then sign in to pick your campus.
                  </p>
                </div>

                <div className="space-y-2.5 pt-1">
                  <RetroButton
                    variant="primary"
                    fullWidth
                    onClick={() => {
                      setEmail(registeredEmail);
                      setRegisteredEmail(null);
                      navigate('/login');
                    }}
                    icon={<ArrowRight className="h-4 w-4" aria-hidden="true" />}
                  >
                    Continue to sign in
                  </RetroButton>

                  <RetroButton
                    variant="white"
                    fullWidth
                    loading={resendState === 'sending'}
                    disabled={resendState === 'sent'}
                    onClick={() => handleResendVerification(registeredEmail)}
                  >
                    {resendState === 'sent'
                      ? 'Verification Email Resent'
                      : 'Resend Verification Email'}
                  </RetroButton>
                </div>
              </div>
            )}

            {/* -------------------- FORGOT PASSWORD VIEW -------------------- */}
            {view === 'forgot' && (
              <div className="space-y-5">
                <h2 className="font-display text-2xl tracking-[-0.02em]">
                  Reset password
                </h2>

                {resetSentTo ? (
                  <div className="space-y-4">
                    <div className="rounded-lg border-2 border-black bg-brand-lime p-3.5 text-sm font-semibold shadow-[3px_3px_0px_#000000]">
                      If <span className="underline">{resetSentTo}</span> is registered,
                      a password reset email is on its way.
                    </div>
                    <RetroButton
                      variant="black"
                      fullWidth
                      onClick={() => {
                        resetFeedback();
                        navigate('/login');
                      }}
                    >
                      Back to sign in
                    </RetroButton>
                  </div>
                ) : (
                  <form onSubmit={handleForgotPassword} className="space-y-4">
                    <RetroInput
                      label="Campus Email"
                      type="email"
                      required
                      placeholder="adaeze@afit.edu.ng"
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                    />
                    <RetroButton
                      type="submit"
                      variant="primary"
                      fullWidth
                      loading={submitting}
                    >
                      Send reset link
                    </RetroButton>
                    <div className="text-center">
                      <Link
                        to="/login"
                        onClick={resetFeedback}
                        className="text-xs font-bold underline decoration-2 underline-offset-4 hover:text-brand-deep"
                      >
                        Back to Log In
                      </Link>
                    </div>
                  </form>
                )}
              </div>
            )}

            {/* -------------------- VERIFY EMAIL VIEW -------------------- */}
            {view === 'verify' && (
              <div className="space-y-5">
                <h2 className="font-display text-2xl tracking-[-0.02em]">
                  Verify your email
                </h2>

                {verifyDone ? (
                  <div className="space-y-4">
                    <div className="rounded-lg border-2 border-black bg-brand-lime p-3.5 text-sm font-bold shadow-[3px_3px_0px_#000000]">
                      Email verified! You can sign in to Campus Hive now.
                    </div>
                    <RetroButton
                      variant="primary"
                      fullWidth
                      onClick={() => navigate('/login')}
                    >
                      Go to sign in
                    </RetroButton>
                  </div>
                ) : (
                  <form onSubmit={handleConfirmVerify} className="space-y-4">
                    <RetroInput
                      label="Verification Token"
                      type="text"
                      required
                      placeholder="Paste token from email"
                      value={verifyToken}
                      onChange={(e) => setVerifyToken(e.target.value)}
                      className="font-mono text-xs"
                    />
                    <RetroButton
                      type="submit"
                      variant="primary"
                      fullWidth
                      loading={submitting}
                    >
                      Confirm email
                    </RetroButton>
                    <div className="text-center">
                      <Link
                        to="/login"
                        onClick={resetFeedback}
                        className="text-xs font-bold underline decoration-2 underline-offset-4 hover:text-brand-deep"
                      >
                        Back to Log In
                      </Link>
                    </div>
                  </form>
                )}
              </div>
            )}
          </RetroWindow>
        </div>
      </main>
    </div>
  );
}
