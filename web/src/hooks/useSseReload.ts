import { useEffect, useRef } from 'react';

export type SseReloadFn = (signal?: AbortSignal, background?: boolean) => void | Promise<void>;

/**
 * Trigger `load` immediately on mount or whenever `load` identity changes (foreground load),
 * and re-run it debounced with `background = true` whenever `revision` increments on the same `load`.
 * Cancels pending timers and aborts in-flight requests cleanly on cleanup.
 */
export function useSseReload(load: SseReloadFn, revision: number, debounceMs = 150): void {
  const lastLoadRef = useRef<SseReloadFn | null>(null);
  const lastRevisionRef = useRef<number>(revision);
  const controllerRef = useRef<AbortController | null>(null);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    const loadChanged = lastLoadRef.current !== load;
    const revisionChanged = lastRevisionRef.current !== revision;

    if (!loadChanged && !revisionChanged) {
      return;
    }

    lastLoadRef.current = load;
    lastRevisionRef.current = revision;

    const startLoad = (background: boolean) => {
      controllerRef.current?.abort();
      const controller = new AbortController();
      controllerRef.current = controller;
      void load(controller.signal, background);
    };

    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }

    if (loadChanged) {
      startLoad(false);
      return;
    }

    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      startLoad(true);
    }, debounceMs);
  }, [load, revision, debounceMs]);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
      controllerRef.current?.abort();
      controllerRef.current = null;
      lastLoadRef.current = null;
    };
  }, []);
}
