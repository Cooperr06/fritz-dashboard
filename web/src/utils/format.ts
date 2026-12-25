export function toEpochMs(ts: number): number {
  if (!Number.isFinite(ts) || ts <= 0) return 0;
  return ts < 1_000_000_000_000 ? ts * 1000 : ts;
}

export function formatBps(bps: number | null | undefined, decimals = 2): string {
  if (bps === null || bps === undefined || !Number.isFinite(bps)) return '—';
  const abs = Math.abs(bps);
  if (abs >= 1_000_000_000) {
    return `${(bps / 1_000_000_000).toFixed(decimals)} Gbit/s`;
  }
  if (abs >= 1_000_000) {
    return `${(bps / 1_000_000).toFixed(abs >= 100_000_000 ? 1 : decimals)} Mbit/s`;
  }
  if (abs >= 1_000) {
    return `${(bps / 1_000).toFixed(abs >= 100_000 ? 0 : 1)} Kbit/s`;
  }
  return `${Math.round(bps)} bit/s`;
}

export function formatKbps(kbps: number | null | undefined): string {
  if (kbps === null || kbps === undefined || !Number.isFinite(kbps)) return '—';
  if (kbps >= 1_000_000) {
    return `${(kbps / 1_000_000).toFixed(2)} Gbit/s`;
  }
  if (kbps >= 1_000) {
    return `${(kbps / 1_000).toFixed(kbps >= 100_000 ? 1 : 2)} Mbit/s`;
  }
  return `${Math.round(kbps)} Kbit/s`;
}

export function formatBytes(bytes: number | null | undefined, decimals = 1): string {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes)) return '—';
  if (bytes === 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  const abs = Math.abs(bytes);
  const idx = Math.max(0, Math.min(Math.floor(Math.log(abs) / Math.log(1024)), units.length - 1));
  const value = bytes / 1024 ** idx;
  const unit = units[idx] ?? 'B';
  return `${value.toFixed(idx === 0 ? 0 : decimals)} ${unit}`;
}

export function formatDuration(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds) || seconds < 0) {
    return '—';
  }
  const total = Math.floor(seconds);
  const days = Math.floor(total / 86_400);
  const hours = Math.floor((total % 86_400) / 3_600);
  const minutes = Math.floor((total % 3_600) / 60);
  const secs = total % 60;

  if (days > 0) return `${days}d ${hours}h ${minutes}m`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${secs}s`;
  return `${secs}s`;
}

export function formatTimestamp(ts: number | string | null | undefined, withSeconds = false): string {
  if (ts === null || ts === undefined || ts === '') return '—';
  const date = typeof ts === 'number' ? new Date(toEpochMs(ts)) : new Date(ts);
  if (Number.isNaN(date.getTime()) || date.getTime() === 0) return '—';
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    ...(withSeconds ? { second: '2-digit' } : {}),
  });
}

export function formatShortTime(ts: number, range?: string): string {
  const date = new Date(toEpochMs(ts));
  if (Number.isNaN(date.getTime())) return '';
  if (range === '7d' || range === '30d' || range === '90d') {
    return date.toLocaleString(undefined, {
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    });
  }
  return date.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    ...(range === '1h' || range === 'live' ? { second: '2-digit' } : {}),
  });
}

export function formatRelativeTime(ts: number | null | undefined): string {
  if (ts === null || ts === undefined || !Number.isFinite(ts) || ts <= 0) return '—';
  const ms = toEpochMs(ts);
  const diffSec = Math.round((Date.now() - ms) / 1000);
  if (diffSec < 0) return 'just now';
  if (diffSec < 10) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDays = Math.floor(diffHr / 24);
  return `${diffDays}d ago`;
}

export function formatDb(db: number | null | undefined): string {
  if (db === null || db === undefined || !Number.isFinite(db)) return '—';
  return `${db.toFixed(1)} dB`;
}

export function formatNumber(n: number | null | undefined): string {
  if (n === null || n === undefined || !Number.isFinite(n)) return '—';
  return n.toLocaleString();
}

export function trafficAxisUnit(maxBps: number): { divisor: number; unit: string } {
  if (maxBps >= 1_000_000_000) return { divisor: 1_000_000_000, unit: 'Gbit/s' };
  if (maxBps >= 1_000_000) return { divisor: 1_000_000, unit: 'Mbit/s' };
  if (maxBps >= 1_000) return { divisor: 1_000, unit: 'Kbit/s' };
  return { divisor: 1, unit: 'bit/s' };
}

export function normalizeBandLabel(band: string): string {
  const clean = band.trim().toLowerCase();
  if (clean.includes('6')) return '6 GHz';
  if (clean.includes('5')) return '5 GHz';
  if (clean.includes('2.4') || clean.includes('24') || clean.includes('2_4')) return '2.4 GHz';
  if (clean.includes('guest')) return 'Guest';
  return band || 'Wi-Fi';
}
