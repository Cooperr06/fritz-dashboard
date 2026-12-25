import { useEffect, useState } from 'react';
import type { FormEvent } from 'react';
import {
  AlertTriangle,
  Clock,
  Eye,
  EyeOff,
  Lock,
  Moon,
  ShieldCheck,
  Sun,
  User,
} from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { AuthUser } from '../types/api';
import type { ThemeMode } from '../utils/theme';

interface LoginViewProps {
  theme: ThemeMode;
  onToggleTheme: () => void;
  onSuccess: (user: AuthUser) => void;
}

type ErrorKind = 'validation' | 'auth' | 'forbidden' | 'blocked' | 'unreachable';

interface FormError {
  kind: ErrorKind;
  message: string;
}

export function LoginView({ theme, onToggleTheme, onSuccess }: LoginViewProps) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<FormError | null>(null);
  const [lockoutSeconds, setLockoutSeconds] = useState(0);

  const isLocked = lockoutSeconds > 0;

  useEffect(() => {
    if (!isLocked) return;
    const timer = window.setInterval(() => {
      setLockoutSeconds((prev) => (prev > 1 ? prev - 1 : 0));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [isLocked]);

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (submitting || lockoutSeconds > 0) return;

    const trimmedUser = username.trim();
    if (!trimmedUser || !password) {
      setError({
        kind: 'validation',
        message: 'Please enter both username and password.',
      });
      return;
    }

    setSubmitting(true);
    setError(null);

    try {
      const user = await api.login({ username: trimmedUser, password });
      setPassword('');
      onSuccess(user);
    } catch (err) {
      if (err instanceof ApiError) {
        switch (err.status) {
          case 400:
            setError({
              kind: 'validation',
              message: err.message || 'Missing username or password.',
            });
            break;
          case 401:
            setPassword('');
            setError({
              kind: 'auth',
              message: 'Invalid username or password.',
            });
            break;
          case 403:
            setError({
              kind: 'forbidden',
              message:
                err.message ||
                'Your account lacks the required FRITZ!Box permissions or is not permitted to sign in.',
            });
            break;
          case 429: {
            const wait = Math.max(1, err.retryAfterSeconds || 10);
            setLockoutSeconds(wait);
            setError({
              kind: 'blocked',
              message: 'FRITZ!Box login throttling is active. Please wait before trying again.',
            });
            break;
          }
          case 502:
            setError({
              kind: 'unreachable',
              message:
                'The FRITZ!Box could not be reached for authentication. Check router connectivity and try again.',
            });
            break;
          default:
            setError({
              kind: 'unreachable',
              message: err.message || 'Sign-in failed unexpectedly.',
            });
        }
      } else {
        setError({
          kind: 'unreachable',
          message: 'Network error while contacting the dashboard backend.',
        });
      }
    } finally {
      setSubmitting(false);
    }
  };

  const isAmber = error?.kind === 'blocked' || error?.kind === 'forbidden';

  return (
    <div className="relative flex min-h-screen flex-col items-center justify-center bg-slate-50 px-4 py-12 dark:bg-slate-950">
      {/* Top-right theme switch */}
      <button
        type="button"
        onClick={onToggleTheme}
        className="absolute top-5 right-5 inline-flex h-9 w-9 cursor-pointer items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-600 shadow-xs transition hover:bg-slate-100 hover:text-slate-900 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
        title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
        aria-label={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
      >
        {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
      </button>

      <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-8 shadow-sm dark:border-slate-800 dark:bg-slate-900">
        {/* Project mark */}
        <div className="mb-7 flex flex-col items-center text-center">
          <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-xl bg-slate-900 text-cyan-400 shadow-inner dark:bg-cyan-500/15">
            <svg viewBox="0 0 24 24" className="h-7 w-7" aria-hidden="true">
              <path
                d="M4 18h3.5v-6H4v6zm6.25 0h3.5V7h-3.5v11zm6.25 0H20v-3.5h-3.5V18z"
                fill="currentColor"
              />
              <circle cx="18.25" cy="7.5" r="2.25" fill="#34d399" />
            </svg>
          </div>
          <h1 className="text-xl font-semibold tracking-tight text-slate-900 dark:text-slate-100">
            FRITZ!Box Dashboard
          </h1>
          <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
            Read-only FRITZ!Box Monitor
          </p>
        </div>

        {/* Status / error banner */}
        {error ? (
          <div
            role="alert"
            className={`mb-5 flex items-start gap-2.5 rounded-xl border px-3.5 py-3 text-sm ${
              isAmber
                ? 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-200'
                : 'border-rose-500/30 bg-rose-500/10 text-rose-800 dark:text-rose-200'
            }`}
          >
            {error.kind === 'blocked' ? (
              <Clock className="mt-0.5 h-4 w-4 shrink-0" />
            ) : (
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            )}
            <div className="space-y-1">
              <p>{error.message}</p>
              {error.kind === 'blocked' && lockoutSeconds > 0 ? (
                <p className="text-xs font-semibold tabular-nums">
                  Retry available in {lockoutSeconds}s
                </p>
              ) : null}
            </div>
          </div>
        ) : null}

        <form onSubmit={handleSubmit} className="space-y-4" noValidate>
          <div>
            <label
              htmlFor="login-username"
              className="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              Username
            </label>
            <div className="relative">
              <User className="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-slate-400" />
              <input
                id="login-username"
                name="username"
                type="text"
                autoComplete="username"
                autoFocus
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                disabled={submitting}
                placeholder="FRITZ!Box user"
                className="w-full rounded-lg border border-slate-300 bg-white py-2.5 pr-3 pl-9 text-sm text-slate-900 placeholder:text-slate-400 focus:border-cyan-500 focus:ring-2 focus:ring-cyan-500/20 focus:outline-none disabled:opacity-60 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-500"
              />
            </div>
          </div>

          <div>
            <label
              htmlFor="login-password"
              className="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              Password
            </label>
            <div className="relative">
              <Lock className="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-slate-400" />
              <input
                id="login-password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                disabled={submitting}
                placeholder="••••••••"
                className="w-full rounded-lg border border-slate-300 bg-white py-2.5 pr-10 pl-9 text-sm text-slate-900 placeholder:text-slate-400 focus:border-cyan-500 focus:ring-2 focus:ring-cyan-500/20 focus:outline-none disabled:opacity-60 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-500"
              />
              <button
                type="button"
                onClick={() => setShowPassword((prev) => !prev)}
                className="absolute top-1/2 right-2.5 -translate-y-1/2 cursor-pointer rounded p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                aria-label={showPassword ? 'Hide password' : 'Show password'}
              >
                {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </button>
            </div>
          </div>

          <button
            type="submit"
            disabled={submitting || lockoutSeconds > 0}
            className="mt-2 flex w-full cursor-pointer items-center justify-center rounded-lg bg-cyan-600 px-4 py-2.5 text-sm font-semibold text-white transition hover:bg-cyan-500 focus:ring-2 focus:ring-cyan-500/40 focus:outline-none disabled:cursor-not-allowed disabled:opacity-50 dark:bg-cyan-500 dark:text-slate-950 dark:hover:bg-cyan-400"
          >
            {lockoutSeconds > 0 ? (
              <span className="tabular-nums">Locked ({lockoutSeconds}s)</span>
            ) : submitting ? (
              'Verifying with router…'
            ) : (
              'Sign in'
            )}
          </button>
        </form>

        <div className="mt-6 flex items-center justify-center gap-2 border-t border-slate-200 pt-4 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
          <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-emerald-500 dark:text-emerald-400" />
          <span>Credentials are verified live and never stored.</span>
        </div>
      </div>
    </div>
  );
}
