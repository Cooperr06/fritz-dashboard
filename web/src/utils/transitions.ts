export type TransitionTone = 'emerald' | 'rose' | 'cyan' | 'amber' | 'slate';

export interface TransitionMeta {
  tone: TransitionTone;
  label: string;
}

export function getTransitionMeta(state: string): TransitionMeta {
  const lower = state.toLowerCase();
  if (lower === 'online' || lower === 'connected') {
    return { tone: 'emerald', label: 'Online' };
  }
  if (lower === 'offline' || lower === 'disconnected') {
    return { tone: 'rose', label: 'Offline' };
  }
  if (lower === 'ip_change') {
    return { tone: 'cyan', label: 'IP changed' };
  }
  if (lower === 'iface_change') {
    return { tone: 'amber', label: 'Interface changed' };
  }
  return { tone: 'slate', label: state };
}
