import { describe, expect, it } from 'vitest';
import type { NetworkHost } from '../types/api';
import {
  classifyHost,
  getHostSignalDbm,
  getHostSignalPercent,
  getHostSignalSortScore,
  isGuestHost,
  isLanHost,
  isVpnHost,
  isWifiHost,
} from './hosts';

function makeHost(overrides: Partial<NetworkHost> = {}): NetworkHost {
  return {
    mac: '02:00:00:00:00:01',
    name: 'Host',
    ip: '192.0.2.10',
    active: true,
    interface: '',
    band: '',
    speed_mbps: 0,
    signal_dbm: null,
    signal_percent: null,
    guest: false,
    vpn: false,
    last_seen: 1_700_000_000,
    ...overrides,
  };
}

describe('host predicates', () => {
  it('detects Wi-Fi hosts via interface and band keywords', () => {
    expect(isWifiHost(makeHost({ interface: 'Wi-Fi' }))).toBe(true);
    expect(isWifiHost(makeHost({ interface: 'wifi' }))).toBe(true);
    expect(isWifiHost(makeHost({ interface: 'WLAN' }))).toBe(true);
    expect(isWifiHost(makeHost({ interface: '802.11ax' }))).toBe(true);
    expect(isWifiHost(makeHost({ band: '2.4 GHz' }))).toBe(true);
    expect(isWifiHost(makeHost({ band: '5GHz' }))).toBe(true);
    expect(isWifiHost(makeHost({ band: '6 GHz' }))).toBe(false);
    expect(isWifiHost(makeHost({ band: '6GHz' }))).toBe(true);
    expect(isWifiHost(makeHost({ interface: 'LAN 1' }))).toBe(false);
  });

  it('detects LAN hosts via interface without matching WLAN or VLAN', () => {
    expect(isLanHost(makeHost({ interface: 'LAN 1' }))).toBe(true);
    expect(isLanHost(makeHost({ interface: 'lan0' }))).toBe(true);
    expect(isLanHost(makeHost({ interface: 'Ethernet' }))).toBe(true);
    expect(isLanHost(makeHost({ interface: 'WLAN' }))).toBe(false);
    expect(isLanHost(makeHost({ interface: 'wlan0' }))).toBe(false);
    expect(isLanHost(makeHost({ interface: 'VLAN 10' }))).toBe(false);
  });

  it('detects guest hosts via flag, interface, or band', () => {
    expect(isGuestHost(makeHost({ guest: true }))).toBe(true);
    expect(isGuestHost(makeHost({ interface: 'Guest Wi-Fi' }))).toBe(true);
    expect(isGuestHost(makeHost({ band: 'Guest' }))).toBe(true);
    expect(isGuestHost(makeHost({ interface: 'LAN 2' }))).toBe(false);
  });

  it('detects VPN hosts via flag or interface', () => {
    expect(isVpnHost(makeHost({ vpn: true }))).toBe(true);
    expect(isVpnHost(makeHost({ interface: 'VPN (WireGuard)' }))).toBe(true);
    expect(isVpnHost(makeHost({ interface: 'Wi-Fi' }))).toBe(false);
  });
});

describe('classifyHost', () => {
  it('enforces strict precedence vpn > guest > lan > wifi > other', () => {
    expect(
      classifyHost(makeHost({ vpn: true, guest: true, interface: 'LAN 1', band: '5GHz' })),
    ).toBe('vpn');
    expect(classifyHost(makeHost({ guest: true, interface: 'LAN 1', band: '5GHz' }))).toBe('guest');
    expect(classifyHost(makeHost({ interface: 'LAN 1', band: '5GHz' }))).toBe('lan');
    expect(classifyHost(makeHost({ interface: 'WLAN', band: '2.4 GHz' }))).toBe('wifi');
    expect(classifyHost(makeHost({ interface: 'Unknown', band: '' }))).toBe('other');
  });
});

describe('host signal helpers', () => {
  it('filters invalid dBm values and -100 sentinel when signal_percent is 0', () => {
    expect(getHostSignalDbm(makeHost({ signal_dbm: null }))).toBeNull();
    expect(getHostSignalDbm(makeHost({ signal_dbm: 0 }))).toBeNull();
    expect(getHostSignalDbm(makeHost({ signal_dbm: -100, signal_percent: 0 }))).toBeNull();
    expect(getHostSignalDbm(makeHost({ signal_dbm: -100, signal_percent: 1 }))).toBe(-100);
    expect(getHostSignalDbm(makeHost({ signal_dbm: -62, signal_percent: 54 }))).toBe(-62);
  });

  it('returns only positive finite signal percentages', () => {
    expect(getHostSignalPercent(makeHost({ signal_percent: null }))).toBeNull();
    expect(getHostSignalPercent(makeHost({ signal_percent: undefined }))).toBeNull();
    expect(getHostSignalPercent(makeHost({ signal_percent: 0 }))).toBeNull();
    expect(getHostSignalPercent(makeHost({ signal_percent: -5 }))).toBeNull();
    expect(getHostSignalPercent(makeHost({ signal_percent: 80 }))).toBe(80);
  });

  it('computes unified dBm-equivalent sort scores matching collector conversion', () => {
    expect(getHostSignalSortScore(makeHost({ signal_dbm: -55, signal_percent: 90 }))).toBe(-55);
    expect(getHostSignalSortScore(makeHost({ signal_dbm: null, signal_percent: 100 }))).toBe(-30);
    expect(getHostSignalSortScore(makeHost({ signal_dbm: null, signal_percent: 50 }))).toBe(-65);
    expect(getHostSignalSortScore(makeHost({ signal_dbm: -100, signal_percent: 0 }))).toBeNull();
    expect(getHostSignalSortScore(makeHost({ signal_dbm: null, signal_percent: 0 }))).toBeNull();
  });
});
