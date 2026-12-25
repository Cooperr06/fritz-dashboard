export function SignalBars({ percent }: { percent: number }) {
  const clamped = Math.max(0, Math.min(100, percent));
  const filled = clamped >= 80 ? 4 : clamped >= 55 ? 3 : clamped >= 30 ? 2 : clamped > 0 ? 1 : 0;
  const activeColor =
    filled >= 3
      ? 'bg-emerald-500 dark:bg-emerald-400'
      : filled === 2
        ? 'bg-amber-500 dark:bg-amber-400'
        : 'bg-rose-500 dark:bg-rose-400';

  return (
    <div className="inline-flex h-4 items-end gap-0.5" aria-hidden="true">
      {[1, 2, 3, 4].map((bar) => (
        <span
          key={bar}
          className={`w-1 rounded-xs ${bar <= filled ? activeColor : 'bg-slate-300 dark:bg-slate-700'}`}
          style={{ height: `${bar * 3 + 3}px` }}
        />
      ))}
    </div>
  );
}
