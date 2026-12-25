import { useEffect, useRef, useState } from 'react';
import { api, ApiError, triggerUnauthorized } from './client';
import type { TrafficEventPayload } from '../types/api';

export type StreamStatus = 'connecting' | 'connected' | 'reconnecting';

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

export interface EventStreamState {
  status: StreamStatus;
  latestTraffic: TrafficEventPayload | null;
  trafficHistory: TrafficEventPayload[];
  revisions: StreamRevisions;
}

export function useEventStream(enabled: boolean): EventStreamState {
  const [status, setStatus] = useState<StreamStatus>('connecting');
  const [latestTraffic, setLatestTraffic] = useState<TrafficEventPayload | null>(null);
  const [trafficHistory, setTrafficHistory] = useState<TrafficEventPayload[]>([]);
  const [revisions, setRevisions] = useState<StreamRevisions>(INITIAL_REVISIONS);
  const attemptRef = useRef(0);

  useEffect(() => {
    if (!enabled) {
      setStatus('connecting');
      setLatestTraffic(null);
      setTrafficHistory([]);
      setRevisions(INITIAL_REVISIONS);
      attemptRef.current = 0;
      return;
    }

    let closed = false;
    let source: EventSource | null = null;
    let retryTimer: number | null = null;
    let probeController: AbortController | null = null;

    const clearTimer = () => {
      if (retryTimer !== null) {
        window.clearTimeout(retryTimer);
        retryTimer = null;
      }
    };

    const scheduleReconnect = () => {
      if (closed) return;
      clearTimer();
      const attempt = attemptRef.current;
      attemptRef.current = Math.min(attempt + 1, 8);
      const delay = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** attempt);
      setStatus('reconnecting');
      retryTimer = window.setTimeout(connect, delay);
    };

    const connect = () => {
      if (closed) return;
      setStatus((prev) => (prev === 'connected' ? 'connected' : attemptRef.current > 0 ? 'reconnecting' : 'connecting'));

      source = new EventSource('/api/stream', { withCredentials: true });

      source.addEventListener('connected', () => {
        if (closed) return;
        attemptRef.current = 0;
        setStatus('connected');
      });

      source.onopen = () => {
        if (closed) return;
        attemptRef.current = 0;
        setStatus('connected');
      };

      source.addEventListener('traffic', (evt: MessageEvent<string>) => {
        if (closed) return;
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
          if (closed) return;
          setRevisions((prev) => ({
            ...prev,
            [eventName]: prev[eventName] + 1,
          }));
        });
      }

      source.onerror = () => {
        if (source) {
          source.close();
          source = null;
        }
        if (closed) return;

        if (probeController) {
          probeController.abort();
        }
        const controller = new AbortController();
        probeController = controller;

        void api
          .authMe(controller.signal)
          .then(() => {
            if (closed || controller.signal.aborted) return;
            scheduleReconnect();
          })
          .catch((err: unknown) => {
            if (closed || controller.signal.aborted) return;
            if (err instanceof ApiError && err.status === 401) {
              closed = true;
              clearTimer();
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

    connect();

    return () => {
      closed = true;
      clearTimer();
      if (probeController) {
        probeController.abort();
        probeController = null;
      }
      if (source) {
        source.close();
        source = null;
      }
    };
  }, [enabled]);

  return { status, latestTraffic, trafficHistory, revisions };
}
