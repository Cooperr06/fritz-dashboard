import type { NetworkHost } from '../types/api';

export type HostCategory = 'vpn' | 'guest' | 'lan' | 'wifi' | 'other';

function hostInterface(host: NetworkHost): string {
  return (host.interface ?? '').toLowerCase();
}

function hostBand(host: NetworkHost): string {
  return (host.band ?? '').toLowerCase();
}

export function isWifiHost(host: NetworkHost): boolean {
  const combined = `${hostInterface(host)} ${hostBand(host)}`;
  return (
    combined.includes('wi-fi') ||
    combined.includes('wifi') ||
    combined.includes('wlan') ||
    combined.includes('802.11') ||
    combined.includes('2.4') ||
    combined.includes('5g') ||
    combined.includes('6g')
  );
}

export function isLanHost(host: NetworkHost): boolean {
  const iface = hostInterface(host);
  return /(^|[^a-z])lan/.test(iface) || iface.includes('eth');
}

export function isGuestHost(host: NetworkHost): boolean {
  if (host.guest) return true;
  const combined = `${hostInterface(host)} ${hostBand(host)}`;
  return combined.includes('guest');
}

export function isVpnHost(host: NetworkHost): boolean {
  if (host.vpn) return true;
  return hostInterface(host).includes('vpn');
}

/**
 * Classify a host into a single primary category matching backend precedence:
 * `vpn > guest > lan > wifi > other`.
 */
export function classifyHost(host: NetworkHost): HostCategory {
  if (isVpnHost(host)) return 'vpn';
  if (isGuestHost(host)) return 'guest';
  if (isLanHost(host)) return 'lan';
  if (isWifiHost(host)) return 'wifi';
  return 'other';
}

/**
 * Return the host's signal strength in dBm, filtering out missing values, `0`,
 * and the `-100` sentinel when `signal_percent === 0`.
 */
export function getHostSignalDbm(host: NetworkHost): number | null {
  const dbm = host.signal_dbm;
  if (dbm === null || dbm === undefined || !Number.isFinite(dbm) || dbm === 0) {
    return null;
  }
  if (dbm === -100 && host.signal_percent === 0) {
    return null;
  }
  return dbm;
}

/**
 * Return the host's signal strength percentage when strictly positive.
 */
export function getHostSignalPercent(host: NetworkHost): number | null {
  const pct = host.signal_percent;
  if (pct === null || pct === undefined || !Number.isFinite(pct) || pct <= 0) {
    return null;
  }
  return pct;
}

/**
 * Return a unified dBm-equivalent sort score so mixed dBm and percentage hosts
 * sort consistently (matching the collector's conversion formula).
 */
export function getHostSignalSortScore(host: NetworkHost): number | null {
  const dbm = getHostSignalDbm(host);
  if (dbm !== null) {
    return dbm;
  }
  const pct = getHostSignalPercent(host);
  if (pct !== null) {
    return -100 + (pct * 70) / 100;
  }
  return null;
}
