import { describe, expect, it } from 'vitest';
import { getTransitionMeta } from './transitions';

describe('getTransitionMeta', () => {
  it('maps known transition states to expected tone and label', () => {
    expect(getTransitionMeta('online')).toEqual({ tone: 'emerald', label: 'Online' });
    expect(getTransitionMeta('connected')).toEqual({ tone: 'emerald', label: 'Online' });
    expect(getTransitionMeta('offline')).toEqual({ tone: 'rose', label: 'Offline' });
    expect(getTransitionMeta('disconnected')).toEqual({ tone: 'rose', label: 'Offline' });
    expect(getTransitionMeta('ip_change')).toEqual({ tone: 'cyan', label: 'IP changed' });
    expect(getTransitionMeta('iface_change')).toEqual({
      tone: 'amber',
      label: 'Interface changed',
    });
  });

  it('handles mixed case inputs', () => {
    expect(getTransitionMeta('OnLiNe')).toEqual({ tone: 'emerald', label: 'Online' });
    expect(getTransitionMeta('DISCONNECTED')).toEqual({ tone: 'rose', label: 'Offline' });
    expect(getTransitionMeta('IP_Change')).toEqual({ tone: 'cyan', label: 'IP changed' });
    expect(getTransitionMeta('Iface_Change')).toEqual({
      tone: 'amber',
      label: 'Interface changed',
    });
  });

  it('falls back to slate tone preserving the original state string', () => {
    expect(getTransitionMeta('roamed')).toEqual({ tone: 'slate', label: 'roamed' });
    expect(getTransitionMeta('CustomState')).toEqual({ tone: 'slate', label: 'CustomState' });
  });
});
