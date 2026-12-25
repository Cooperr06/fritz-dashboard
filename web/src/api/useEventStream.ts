import { useEffect, useRef, useState } from 'react';
import { api, ApiError, triggerUnauthorized } from './client';
import type { TrafficEventPayload } from '../types/api';

export type StreamStatus = 'connecting' | 'connected' | 'reconnecting' | 'paused';

export type StreamEventKind =
  | 'wan'
  | 'dsl'
  | 'resources'
  | 'clients'
  | 'wlan'
  | 'device'
  | 'logs';

export type StreamRevisions = Record<StreamEventKind, number>;

const INITIAL_REVISIONS: StreamRevisions = {
  wan: 0,
  dsl: 0,
  resources: 0,
  clients: 0,
  wlan: 0,
  device: 0,
  logs: 0,
};

const LIGHTWEIGHT_EVENTS: readonly StreamEventKind[] = [
  'wan',
  'dsl',
  'resources',
  'clients',
  'wlan',
  'device',
  'logs',
];

const MAX_TRAFFIC_HISTORY = 120;
const BASE_BACKOFF_MS = 1_500;
const MAX_BACKOFF_MS = 30_000;
const HIDE_GRACE_MS = 15_000;

export interface EventStreamState {
  status: StreamStatus;
  latestTraffic: TrafficEventPayload | null;
  trafficHistory: TrafficEventPayload[];
  revisions: StreamRevisions;
}

export function shouldPauseOnMount(visibilityState: DocumentVisibilityState | undefined): boolean {
  return visibilityState === 'hidden';
}

export function shouldReconnectOnPageShow(
  persisted: boolean,
  isPaused: boolean,
  visibilityState: DocumentVisibilityState | undefined,
): boolean {
  return (persisted || isPaused) && visibilityState !== 'hidden';
}

export function useEventStream(enabled: boolean): EventStreamState {
  const [status, setStatus] = useState<StreamStatus>('connecting');
  const [latestTraffic, setLatestTraffic] = useState<TrafficEventPayload | null>(null);
  const [trafficHistory, setTrafficHistory] = useState<TrafficEventPayload[]>([]);
  const [revisions, setRevisions] = useState<StreamRevisions>(INITIAL_REVISIONS);
  const attemptRef = useRef(0);
  const pausedRef = useRef(false);

  useEffect(() => {
    if (!enabled) {
      setStatus('connecting');
      setLatestTraffic(null);
      setTrafficHistory([]);
      setRevisions(INITIAL_REVISIONS);
      attemptRef.current = 0;
      pausedRef.current = false;
      return;
    }

    let closed = false;
    let source: EventSource | null = null;
    let retryTimer: number | null = null;
    let hideTimer: number | null = null;
    let probeController: AbortController | null = null;

    const clearTimer = () => {
      if (retryTimer !== null) {
        window.clearTimeout(retryTimer);
        retryTimer = null;
      }
    };

    const clearHideTimer = () => {
      if (hideTimer !== null) {
        window.clearTimeout(hideTimer);
        hideTimer = null;
      }
    };

    const abortProbe = () => {
      if (probeController) {
        probeController.abort();
        probeController = null;
      }
    };

    const closeSource = () => {
      if (source) {
        source.close();
        source = null;
      }
    };

    const bumpAllRevisions = () => {
      setRevisions((prev) => ({
        wan: prev.wan + 1,
        dsl: prev.dsl + 1,
        resources: prev.resources + 1,
        clients: prev.clients + 1,
        wlan: prev.wlan + 1,
        device: prev.device + 1,
        logs: prev.logs + 1,
      }));
    };

    const scheduleReconnect = () => {
      if (closed || pausedRef.current) return;
      clearTimer();
      const attempt = attemptRef.current;
      attemptRef.current = Math.min(attempt + 1, 8);
      const delay = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** attempt);
      setStatus('reconnecting');
      retryTimer = window.setTimeout(connect, delay);
    };

    const connect = () => {
      if (closed || pausedRef.current) return;
      closeSource();
      setStatus((prev) => (prev === 'connected' ? 'connected' : attemptRef.current > 0 ? 'reconnecting' : 'connecting'));

      source = new EventSource('/api/stream', { withCredentials: true });

      source.addEventListener('connected', () => {
        if (closed || pausedRef.current) return;
        attemptRef.current = 0;
        setStatus('connected');
      });

      source.onopen = () => {
        if (closed || pausedRef.current) return;
        attemptRef.current = 0;
        setStatus('connected');
      };

      source.addEventListener('traffic', (evt: MessageEvent<string>) => {
        if (closed || pausedRef.current) return;
        try {
          const parsed = JSON.parse(evt.data) as TrafficEventPayload;
          if (!Number.isFinite(parsed.ts) || !Number.isFinite(parsed.down_bps) || !Number.isFinite(parsed.up_bps)) {
            return;
          }
          setLatestTraffic(parsed);
          setTrafficHistory((prev) => {
            const last = prev[prev.length - 1];
            if (last && last.ts === parsed.ts) {
              const copy = prev.slice(0, -1);
              copy.push(parsed);
              return copy;
            }
            const next = [...prev, parsed];
            return next.length > MAX_TRAFFIC_HISTORY ? next.slice(next.length - MAX_TRAFFIC_HISTORY) : next;
          });
        } catch {
          // Ignore malformed SSE payload frames.
        }
      });

      for (const eventName of LIGHTWEIGHT_EVENTS) {
        source.addEventListener(eventName, () => {
          if (closed || pausedRef.current) return;
          setRevisions((prev) => ({
            ...prev,
            [eventName]: prev[eventName] + 1,
          }));
        });
      }

      source.onerror = () => {
        closeSource();
        if (closed || pausedRef.current) return;

        abortProbe();
        const controller = new AbortController();
        probeController = controller;

        void api
          .authMe(controller.signal)
          .then(() => {
            if (closed || pausedRef.current || controller.signal.aborted) return;
            scheduleReconnect();
          })
          .catch((err: unknown) => {
            if (closed || pausedRef.current || controller.signal.aborted) return;
            if (err instanceof ApiError && err.status === 401) {
              closed = true;
              clearTimer();
              clearHideTimer();
              triggerUnauthorized();
              return;
            }
            scheduleReconnect();
          })
          .finally(() => {
            if (probeController === controller) {
              probeController = null;
            }
          });
      };
    };

    const handleVisibilityChange = () => {
      if (closed) return;
      if (document.visibilityState === 'hidden') {
        if (hideTimer === null && !pausedRef.current) {
          hideTimer = window.setTimeout(() => {
            hideTimer = null;
            if (closed || document.visibilityState !== 'hidden') return;
            pausedRef.current = true;
            closeSource();
            clearTimer();
            abortProbe();
            setStatus('paused');
          }, HIDE_GRACE_MS);
        }
      } else if (document.visibilityState === 'visible') {
        clearHideTimer();
        if (pausedRef.current) {
          pausedRef.current = false;
          attemptRef.current = 0;
          connect();
          bumpAllRevisions();
        }
      }
    };

    const handlePageHide = () => {
      pausedRef.current = true;
      setStatus('paused');
      clearHideTimer();
      clearTimer();
      abortProbe();
      closeSource();
    };

    const handlePageShow = (event: PageTransitionEvent) => {
      if (closed) return;
      const visibility = typeof document !== 'undefined' ? document.visibilityState : undefined;
      if (shouldReconnectOnPageShow(event.persisted, pausedRef.current, visibility)) {
        clearHideTimer();
        pausedRef.current = false;
        attemptRef.current = 0;
        connect();
        bumpAllRevisions();
      }
    };

    document.addEventListener('visibilitychange', handleVisibilityChange);
    window.addEventListener('pagehide', handlePageHide);
    window.addEventListener('pageshow', handlePageShow);

    const initialVisibility = typeof document !== 'undefined' ? document.visibilityState : undefined;
    if (shouldPauseOnMount(initialVisibility)) {
      pausedRef.current = true;
      setStatus('paused');
    } else {
      connect();
    }

    return () => {
      closed = true;
      document.removeEventListener('visibilitychange', handleVisibilityChange);
      window.removeEventListener('pagehide', handlePageHide);
      window.removeEventListener('pageshow', handlePageShow);
      clearHideTimer();
      clearTimer();
      abortProbe();
      closeSource();
      pausedRef.current = false;
    };
  }, [enabled]);

  return { status, latestTraffic, trafficHistory, revisions };
}
