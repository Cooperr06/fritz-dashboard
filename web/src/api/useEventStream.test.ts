import { describe, expect, it } from 'vitest';
import { shouldPauseOnMount, shouldReconnectOnPageShow } from './useEventStream';

describe('useEventStream visibility and bfcache helpers', () => {
  it('pauses on mount only when document starts hidden', () => {
    expect(shouldPauseOnMount('hidden')).toBe(true);
    expect(shouldPauseOnMount('visible')).toBe(false);
    expect(shouldPauseOnMount(undefined)).toBe(false);
  });

  it('reconnects on pageshow when restored from bfcache or paused while visible', () => {
    expect(shouldReconnectOnPageShow(true, false, 'visible')).toBe(true);
    expect(shouldReconnectOnPageShow(false, true, 'visible')).toBe(true);
    expect(shouldReconnectOnPageShow(true, true, 'visible')).toBe(true);
    expect(shouldReconnectOnPageShow(false, true, undefined)).toBe(true);
  });

  it('does not reconnect on pageshow when hidden or neither persisted nor paused', () => {
    expect(shouldReconnectOnPageShow(true, true, 'hidden')).toBe(false);
    expect(shouldReconnectOnPageShow(true, false, 'hidden')).toBe(false);
    expect(shouldReconnectOnPageShow(false, true, 'hidden')).toBe(false);
    expect(shouldReconnectOnPageShow(false, false, 'visible')).toBe(false);
  });
});
