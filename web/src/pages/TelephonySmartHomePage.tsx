import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Home,
  Phone,
  PhoneIncoming,
  PhoneMissed,
  PhoneOutgoing,
  Power,
  Thermometer,
  Voicemail,
  Zap,
} from 'lucide-react';
import { api } from '../api/client';
import type { StreamRevisions } from '../api/useEventStream';
import type { SmartHomeResponse, TelephonyResponse } from '../types/api';
import { formatTimestamp } from '../utils/format';
import { DataTable, type DataTableColumn } from '../components/DataTable';
import {
  Card,
  CardHeader,
  EmptyState,
  ErrorBanner,
  PageSkeleton,
  StatusPill,
} from '../components/StateBlocks';

interface TelephonySmartHomePageProps {
  revisions: StreamRevisions;
}

type CallFilter = 'all' | 'in' | 'out' | 'missed';
type CallRow = TelephonyResponse['calls'][number];

function normalizeCallType(t: string): 'in' | 'out' | 'missed' | 'other' {
  const s = t.toLowerCase();
  if (s === 'in' || s.includes('incom')) return 'in';
  if (s === 'out' || s.includes('outgo')) return 'out';
  if (s === 'missed' || s.includes('miss')) return 'missed';
  return 'other';
}

function callDirectionLabel(type: string): string {
  const kind = normalizeCallType(type);
  if (kind === 'in') return 'Incoming';
  if (kind === 'out') return 'Outgoing';
  if (kind === 'missed') return 'Missed';
  return type || 'Call';
}

function durationSortSeconds(duration: string): number | null {
  const trimmed = duration.trim();
  if (!trimmed) return null;
  const parts = trimmed.split(':').map((p) => Number.parseInt(p, 10));
  if (parts.some((n) => !Number.isFinite(n))) return null;
  if (parts.length === 2) {
    return (parts[0] ?? 0) * 60 + (parts[1] ?? 0);
  }
  if (parts.length === 3) {
    return (parts[0] ?? 0) * 3600 + (parts[1] ?? 0) * 60 + (parts[2] ?? 0);
  }
  return parts.length === 1 ? (parts[0] ?? 0) : null;
}

export function TelephonySmartHomePage({ revisions }: TelephonySmartHomePageProps) {
  const [telephony, setTelephony] = useState<TelephonyResponse | null>(null);
  const [smartHome, setSmartHome] = useState<SmartHomeResponse | null>(null);
  const [telError, setTelError] = useState<string | null>(null);
  const [shError, setShError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [callFilter, setCallFilter] = useState<CallFilter>('all');

  const load = useCallback(async (signal?: AbortSignal, background = false) => {
    const [telResult, shResult] = await Promise.allSettled([
      api.telephony(signal, background),
      api.smarthome(signal, background),
    ]);
    if (signal?.aborted) return;

    if (telResult.status === 'fulfilled') {
      setTelephony(telResult.value);
      setTelError(null);
    } else {
      setTelError(
        telResult.reason instanceof Error
          ? telResult.reason.message
          : 'Failed to load telephony data.',
      );
    }

    if (shResult.status === 'fulfilled') {
      setSmartHome(shResult.value);
      setShError(null);
    } else {
      setShError(
        shResult.reason instanceof Error
          ? shResult.reason.message
          : 'Failed to load Smart Home devices.',
      );
    }

    setLoading(false);
  }, []);

  const revSum = revisions.device;
  const prevRevRef = useRef<number | null>(null);

  useEffect(() => {
    const isSseReload = prevRevRef.current !== null && prevRevRef.current !== revSum;
    prevRevRef.current = revSum;

    const controller = new AbortController();
    if (!isSseReload) {
      void load(controller.signal, false);
      return () => controller.abort();
    }
    const timer = window.setTimeout(() => {
      void load(controller.signal, true);
    }, 150);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [load, revSum]);

  const filteredCalls = useMemo(() => {
    const list = telephony?.calls ?? [];
    if (callFilter === 'all') return list;
    return list.filter((c) => normalizeCallType(c.type) === callFilter);
  }, [telephony?.calls, callFilter]);

  const callColumns = useMemo<DataTableColumn<CallRow>[]>(
    () => [
      {
        key: 'type',
        label: 'Direction',
        sortValue: (call) => callDirectionLabel(call.type),
        searchValue: (call) => `${callDirectionLabel(call.type)} ${call.type}`,
        render: (call) => {
          const kind = normalizeCallType(call.type);
          if (kind === 'in') {
            return (
              <StatusPill tone="emerald">
                <PhoneIncoming className="h-3 w-3" /> Incoming
              </StatusPill>
            );
          }
          if (kind === 'out') {
            return (
              <StatusPill tone="cyan">
                <PhoneOutgoing className="h-3 w-3" /> Outgoing
              </StatusPill>
            );
          }
          if (kind === 'missed') {
            return (
              <StatusPill tone="rose">
                <PhoneMissed className="h-3 w-3" /> Missed
              </StatusPill>
            );
          }
          return <StatusPill tone="slate">{call.type || 'Call'}</StatusPill>;
        },
      },
      {
        key: 'ts',
        label: 'Timestamp',
        sortValue: (call) => call.ts,
        searchValue: (call) => formatTimestamp(call.ts),
        cellClassName: 'font-mono whitespace-nowrap text-slate-600 tabular-nums dark:text-slate-400',
        render: (call) => formatTimestamp(call.ts),
      },
      {
        key: 'name',
        label: 'Caller / Name',
        sortValue: (call) => call.name || 'Unknown',
        searchValue: (call) => call.name || 'Unknown',
        cellClassName: 'font-medium text-slate-900 dark:text-slate-100',
        render: (call) => call.name || 'Unknown',
      },
      {
        key: 'number',
        label: 'Number',
        sortValue: (call) => call.number || null,
        searchValue: (call) => call.number || '',
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (call) => call.number || '—',
      },
      {
        key: 'duration',
        label: 'Duration',
        sortValue: (call) => durationSortSeconds(call.duration),
        searchValue: (call) => call.duration || '',
        cellClassName: 'font-mono tabular-nums whitespace-nowrap',
        render: (call) => call.duration || '—',
      },
      {
        key: 'device',
        label: 'Line / Device',
        sortValue: (call) => call.device || null,
        searchValue: (call) => call.device || '',
        cellClassName: 'text-slate-600 dark:text-slate-400',
        render: (call) => call.device || '—',
      },
    ],
    [],
  );

  if (loading && !telephony && !smartHome) {
    return <PageSkeleton cards={3} charts={2} />;
  }

  return (
    <div className="space-y-6">
      {telError ? <ErrorBanner message={telError} onRetry={() => void load()} /> : null}
      {shError ? <ErrorBanner message={shError} onRetry={() => void load()} /> : null}

      {/* Telephony Section */}
      <div className="space-y-4">
        <div className="flex items-center gap-2">
          <Phone className="h-4 w-4 text-cyan-500 dark:text-cyan-400" />
          <h2 className="text-sm font-semibold tracking-wide text-slate-800 uppercase dark:text-slate-200">
            Telephony
          </h2>
        </div>

        {telephony && !telephony.available ? (
          <Card>
            <EmptyState
              compact
              icon={<Phone className="h-5 w-5" />}
              title="Telephony unavailable"
              description="No telephony services are configured, permitted, or exposed by this FRITZ!Box."
            />
          </Card>
        ) : telephony ? (
          <>
            <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
              {/* VoIP Numbers */}
              <Card>
                <CardHeader title="VoIP Numbers" icon={<Phone className="h-4 w-4" />} />
                {telephony.numbers.length === 0 ? (
                  <EmptyState compact title="No numbers registered" />
                ) : (
                  <ul className="divide-y divide-slate-200 text-xs dark:divide-slate-800">
                    {telephony.numbers.map((num, idx) => {
                      const ok =
                        num.status.toLowerCase().includes('register') ||
                        num.status.toLowerCase() === 'ok' ||
                        num.status.toLowerCase() === 'active';
                      return (
                        <li
                          key={`${num.number}-${idx}`}
                          className="flex items-center justify-between gap-2 px-5 py-3"
                        >
                          <div className="min-w-0">
                            <div className="font-mono font-medium text-slate-900 tabular-nums dark:text-slate-100">
                              {num.number}
                            </div>
                            <div className="truncate text-[11px] text-slate-500 dark:text-slate-400">
                              {num.provider || 'VoIP'}
                            </div>
                          </div>
                          <StatusPill tone={ok ? 'emerald' : 'amber'} dot>
                            {num.status || 'Unknown'}
                          </StatusPill>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </Card>

              {/* DECT Handsets */}
              <Card>
                <CardHeader title="DECT Handsets" />
                {telephony.dect_handsets.length === 0 ? (
                  <EmptyState compact title="No DECT handsets paired" />
                ) : (
                  <ul className="divide-y divide-slate-200 text-xs dark:divide-slate-800">
                    {telephony.dect_handsets.map((hs, idx) => {
                      const ok =
                        hs.status.toLowerCase().includes('connect') ||
                        hs.status.toLowerCase() === 'ok';
                      return (
                        <li
                          key={`${hs.id}-${hs.name}-${idx}`}
                          className="flex items-center justify-between gap-2 px-5 py-3"
                        >
                          <div className="min-w-0">
                            <div className="font-medium text-slate-900 dark:text-slate-100">
                              {hs.name}
                            </div>
                            <div className="truncate text-[11px] text-slate-500 dark:text-slate-400">
                              {hs.model || 'DECT Handset'}
                            </div>
                          </div>
                          <StatusPill tone={ok ? 'emerald' : 'slate'} dot>
                            {hs.status || 'Unknown'}
                          </StatusPill>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </Card>

              {/* Answering Machines (TAM) */}
              <Card>
                <CardHeader title="Answering Machines (TAM)" icon={<Voicemail className="h-4 w-4" />} />
                {telephony.tam.length === 0 ? (
                  <EmptyState compact title="No answering machines configured" />
                ) : (
                  <ul className="divide-y divide-slate-200 text-xs dark:divide-slate-800">
                    {telephony.tam.map((tam) => (
                      <li
                        key={tam.index}
                        className="flex items-center justify-between gap-2 px-5 py-3"
                      >
                        <div className="min-w-0">
                          <div className="font-medium text-slate-900 dark:text-slate-100">
                            {tam.name || `TAM ${tam.index + 1}`}
                          </div>
                          <div className="text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
                            {tam.messages} message{tam.messages === 1 ? '' : 's'}
                          </div>
                        </div>
                        <StatusPill tone={tam.enabled ? 'emerald' : 'slate'} dot>
                          {tam.enabled ? 'On' : 'Off'}
                        </StatusPill>
                      </li>
                    ))}
                  </ul>
                )}
              </Card>
            </div>

            {/* Call List Table */}
            <DataTable
              title="Call List"
              subtitle={`${telephony.calls.length} recorded calls`}
              searchPlaceholder="Search calls, caller, number…"
              rows={filteredCalls}
              columns={callColumns}
              rowKey={(call, idx) => `${call.id}-${call.ts}-${idx}`}
              defaultSort={{ key: 'ts', dir: 'desc' }}
              emptyTitle="No calls match the selected filter"
              filterBar={
                <div className="flex flex-wrap gap-1.5">
                  {(
                    [
                      ['all', 'All'],
                      ['in', 'Incoming'],
                      ['out', 'Outgoing'],
                      ['missed', 'Missed'],
                    ] as Array<[CallFilter, string]>
                  ).map(([id, label]) => {
                    const active = callFilter === id;
                    return (
                      <button
                        key={id}
                        type="button"
                        onClick={() => setCallFilter(id)}
                        className={`cursor-pointer rounded-full border px-2.5 py-1 text-xs font-medium transition ${
                          active
                            ? 'border-cyan-500/40 bg-cyan-500/15 text-cyan-700 dark:text-cyan-300'
                            : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800'
                        }`}
                      >
                        {label}
                      </button>
                    );
                  })}
                </div>
              }
            />
          </>
        ) : null}
      </div>

      {/* FRITZ!Smart Home Section */}
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <Home className="h-4 w-4 text-emerald-500 dark:text-emerald-400" />
            <h2 className="text-sm font-semibold tracking-wide text-slate-800 uppercase dark:text-slate-200">
              FRITZ!Smart Home
            </h2>
          </div>
          <StatusPill tone="slate">Read-only</StatusPill>
        </div>

        {!smartHome || !smartHome.available || smartHome.devices.length === 0 ? (
          <Card>
            <EmptyState
              compact
              icon={<Home className="h-5 w-5" />}
              title="No Smart Home devices available"
              description="No paired FRITZ!DECT plugs, thermostats, or sensors were returned by the router."
            />
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {smartHome.devices.map((dev) => {
              const stateLower = dev.switch_state.toLowerCase();
              const isOn = stateLower === 'on' || stateLower === 'open' || stateLower === '1';
              const productName = dev.product_name?.trim() ?? '';
              const showProductName =
                productName.length > 0 &&
                productName.toLowerCase() !== dev.type.trim().toLowerCase() &&
                productName.toLowerCase() !== dev.name.trim().toLowerCase();
              const hkrState = dev.hkr_state?.trim() ?? '';
              const hkrUpper = hkrState.toUpperCase();
              const hasMetrics =
                dev.power_w !== null ||
                dev.energy_kwh !== null ||
                dev.temp_c !== null ||
                dev.target_temp_c !== null;

              return (
                <Card key={dev.ain} className="p-5">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <h3 className="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                        {dev.name}
                      </h3>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-slate-500 dark:text-slate-400">
                        <span className="font-mono tabular-nums">{dev.ain}</span>
                        <span>·</span>
                        <span className="capitalize">{dev.type || 'Device'}</span>
                        {showProductName ? (
                          <>
                            <span>·</span>
                            <span className="truncate">{productName}</span>
                          </>
                        ) : null}
                      </div>
                    </div>
                    <StatusPill tone={dev.present ? 'emerald' : 'slate'} dot>
                      {dev.present ? 'Online' : 'Offline'}
                    </StatusPill>
                  </div>

                  {dev.switch_state || hkrState ? (
                    <div className="mt-3 flex flex-wrap items-center gap-2">
                      {dev.switch_state ? (
                        <StatusPill tone={isOn ? 'cyan' : 'slate'}>
                          <Power className="h-3 w-3" />
                          State: {dev.switch_state}
                        </StatusPill>
                      ) : null}
                      {hkrState ? (
                        <StatusPill tone={hkrUpper === 'ON' ? 'amber' : 'slate'}>
                          <Thermometer className="h-3 w-3" />
                          Thermostat: {hkrUpper === 'ON' || hkrUpper === 'OFF' ? hkrUpper : hkrState}
                        </StatusPill>
                      ) : null}
                    </div>
                  ) : null}

                  {hasMetrics ? (
                    <div className="mt-4 grid grid-cols-2 gap-2.5 text-xs">
                      {dev.power_w !== null ? (
                        <div className="rounded-lg border border-slate-200 bg-slate-50 p-2.5 dark:border-slate-800 dark:bg-slate-800/40">
                          <div className="flex items-center gap-1 text-[11px] text-slate-500 dark:text-slate-400">
                            <Zap className="h-3 w-3 text-cyan-500" /> Power
                          </div>
                          <div className="mt-0.5 font-mono text-sm font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                            {dev.power_w.toFixed(1)} W
                          </div>
                        </div>
                      ) : null}

                      {dev.energy_kwh !== null ? (
                        <div className="rounded-lg border border-slate-200 bg-slate-50 p-2.5 dark:border-slate-800 dark:bg-slate-800/40">
                          <div className="text-[11px] text-slate-500 dark:text-slate-400">
                            Energy
                          </div>
                          <div className="mt-0.5 font-mono text-sm font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                            {dev.energy_kwh.toFixed(2)} kWh
                          </div>
                        </div>
                      ) : null}

                      {dev.temp_c !== null ? (
                        <div className="rounded-lg border border-slate-200 bg-slate-50 p-2.5 dark:border-slate-800 dark:bg-slate-800/40">
                          <div className="flex items-center gap-1 text-[11px] text-slate-500 dark:text-slate-400">
                            <Thermometer className="h-3 w-3 text-amber-500" /> Temp
                          </div>
                          <div className="mt-0.5 font-mono text-sm font-semibold text-slate-900 tabular-nums dark:text-slate-100">
                            {dev.temp_c.toFixed(1)} °C
                          </div>
                        </div>
                      ) : null}

                      {dev.target_temp_c !== null ? (
                        <div className="rounded-lg border border-slate-200 bg-slate-50 p-2.5 dark:border-slate-800 dark:bg-slate-800/40">
                          <div className="text-[11px] text-slate-500 dark:text-slate-400">
                            Target
                          </div>
                          <div className="mt-0.5 font-mono text-sm font-semibold text-emerald-600 tabular-nums dark:text-emerald-400">
                            {dev.target_temp_c.toFixed(1)} °C
                          </div>
                        </div>
                      ) : null}
                    </div>
                  ) : null}
                </Card>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
