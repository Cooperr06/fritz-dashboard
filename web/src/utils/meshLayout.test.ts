import { describe, expect, it } from 'vitest';
import type { MeshLink, MeshNode, NetworkHost } from '../types/api';
import {
  MAX_VISIBLE_LEAVES_PER_PARENT,
  buildEffectiveMeshGraph,
  computeActivePathIds,
  computeMeshLayout,
  isMasterRole,
  isWifiLink,
  isWifiToken,
  nodeBoxWidth,
  shortLabel,
} from './meshLayout';

function makeNode(overrides: Partial<MeshNode> & Pick<MeshNode, 'id'>): MeshNode {
  return {
    name: overrides.id,
    role: 'client',
    ip: '',
    mac: '',
    ...overrides,
  };
}

function makeLink(overrides: Partial<MeshLink> & Pick<MeshLink, 'source' | 'target'>): MeshLink {
  return {
    type: 'lan',
    band: '',
    rx_mbps: 1000,
    tx_mbps: 1000,
    ...overrides,
  };
}

function makeHost(overrides: Partial<NetworkHost> & Pick<NetworkHost, 'mac'>): NetworkHost {
  return {
    name: 'Host',
    ip: '192.0.2.10',
    active: true,
    interface: 'LAN',
    band: '',
    speed_mbps: 1000,
    signal_dbm: null,
    last_seen: 1_700_000_000,
    ...overrides,
  };
}

describe('meshLayout helpers', () => {
  it('identifies master roles case-insensitively', () => {
    expect(isMasterRole('Mesh Master')).toBe(true);
    expect(isMasterRole('gateway')).toBe(true);
    expect(isMasterRole('repeater')).toBe(false);
    expect(isMasterRole('client')).toBe(false);
  });

  it('detects Wi-Fi tokens and links', () => {
    expect(isWifiToken('Wi-Fi 6')).toBe(true);
    expect(isWifiToken('wifi')).toBe(true);
    expect(isWifiToken('WLAN')).toBe(true);
    expect(isWifiToken('802.11ax')).toBe(true);
    expect(isWifiToken('Ethernet LAN')).toBe(false);

    expect(isWifiLink(undefined)).toBe(false);
    expect(isWifiLink(makeLink({ source: 'a', target: 'b', type: 'wireless' }))).toBe(true);
    expect(isWifiLink(makeLink({ source: 'a', target: 'b', type: 'wifi' }))).toBe(true);
    expect(isWifiLink(makeLink({ source: 'a', target: 'b', type: 'lan' }))).toBe(false);
  });

  it('truncates long labels with ellipsis and computes node widths', () => {
    expect(shortLabel('Router')).toBe('Router');
    expect(shortLabel('VeryLongDeviceNameHere', 10)).toBe('VeryLongD…');
    expect(nodeBoxWidth({ isMaster: true, hasChildren: true })).toBe(168);
    expect(nodeBoxWidth({ isMaster: false, hasChildren: true })).toBe(146);
    expect(nodeBoxWidth({ isMaster: false, hasChildren: false })).toBe(116);
  });
});

describe('buildEffectiveMeshGraph', () => {
  it('uses provided mesh graph when available and non-empty', () => {
    const nodes = [makeNode({ id: 'master', role: 'master', depth: 0 })];
    const links: MeshLink[] = [];
    const hosts = [makeHost({ mac: '02:00:00:00:00:01', active: true })];

    const graph = buildEffectiveMeshGraph(true, nodes, links, hosts);
    expect(graph.fallback).toBe(false);
    expect(graph.nodes).toBe(nodes);
    expect(graph.links).toBe(links);
  });

  it('builds a fallback tree from active hosts only when mesh is unavailable', () => {
    const hosts: NetworkHost[] = [
      makeHost({
        mac: '02:00:00:00:00:01',
        name: 'Wired PC',
        ip: '192.0.2.11',
        active: true,
        interface: 'LAN',
        band: '',
        speed_mbps: 1000,
      }),
      makeHost({
        mac: '02:00:00:00:00:02',
        name: 'Phone',
        ip: '192.0.2.12',
        active: true,
        interface: 'WLAN',
        band: '5 GHz',
        speed_mbps: 866,
        signal_percent: 82,
      }),
      makeHost({
        mac: '02:00:00:00:00:03',
        name: 'Offline Laptop',
        ip: '192.0.2.13',
        active: false,
      }),
    ];

    const graph = buildEffectiveMeshGraph(false, [], [], hosts);
    expect(graph.fallback).toBe(true);
    expect(graph.nodes).toHaveLength(3);
    expect(graph.nodes[0]?.id).toBe('fallback-master');
    expect(graph.nodes.map((n) => n.name)).not.toContain('Offline Laptop');
    expect(graph.links).toHaveLength(2);
    expect(graph.links.find((l) => l.target === 'host-02:00:00:00:00:01')?.type).toBe('lan');
    const wifiLink = graph.links.find((l) => l.target === 'host-02:00:00:00:00:02');
    expect(wifiLink?.type).toBe('wifi');
    expect(wifiLink?.band).toBe('5 GHz');
    expect(wifiLink?.signal_percent).toBe(82);
  });

  it('returns an empty fallback graph when no hosts are active', () => {
    const hosts = [makeHost({ mac: '02:00:00:00:00:09', active: false })];
    const graph = buildEffectiveMeshGraph(false, [], [], hosts);
    expect(graph.fallback).toBe(true);
    expect(graph.nodes).toEqual([]);
    expect(graph.links).toEqual([]);
  });
});

describe('computeMeshLayout', () => {
  it('returns an empty default layout for empty graphs', () => {
    const result = computeMeshLayout({ nodes: [], links: [] }, {});
    expect(result.positioned).toEqual([]);
    expect(result.edges).toEqual([]);
    expect(result.hiddenGroups).toEqual([]);
    expect(result.width).toBe(800);
    expect(result.height).toBe(240);
  });

  it('orients multi-level BFS depths even when source/target links are reversed', () => {
    const nodes = [
      makeNode({ id: 'master', name: 'FRITZ!Box', role: 'master', depth: 0 }),
      makeNode({ id: 'rep-1', name: 'Repeater 1', role: 'repeater' }),
      makeNode({ id: 'leaf-1', name: 'Laptop', role: 'client' }),
    ];
    // Reversed edges: child is source, parent is target.
    const links = [
      makeLink({ source: 'rep-1', target: 'master', type: 'lan' }),
      makeLink({ source: 'leaf-1', target: 'rep-1', type: 'wifi', band: '5 GHz', rx_mbps: 600, tx_mbps: 500 }),
    ];

    const result = computeMeshLayout({ nodes, links }, {});
    const byId = new Map(result.positioned.map((p) => [p.node.id, p]));

    expect(byId.get('master')?.depth).toBe(0);
    expect(byId.get('master')?.isMaster).toBe(true);
    expect(byId.get('rep-1')?.depth).toBe(1);
    expect(byId.get('rep-1')?.hasChildren).toBe(true);
    expect(byId.get('leaf-1')?.depth).toBe(2);
    expect(byId.get('leaf-1')?.hasChildren).toBe(false);

    expect(result.parentMap.get('rep-1')).toBe('master');
    expect(result.parentMap.get('leaf-1')).toBe('rep-1');

    // Reoriented edge directions match parent -> child.
    expect(byId.get('rep-1')?.linkFromParent?.source).toBe('master');
    expect(byId.get('rep-1')?.linkFromParent?.target).toBe('rep-1');
    expect(byId.get('leaf-1')?.linkFromParent?.source).toBe('rep-1');
    expect(byId.get('leaf-1')?.linkFromParent?.target).toBe('leaf-1');
    expect(result.edges).toHaveLength(2);
  });

  it('collapses overflow leaves beyond MAX_VISIBLE_LEAVES_PER_PARENT and expands cleanly', () => {
    const leafCount = MAX_VISIBLE_LEAVES_PER_PARENT + 4;
    const nodes: MeshNode[] = [makeNode({ id: 'master', name: 'Router', role: 'master', depth: 0 })];
    const links: MeshLink[] = [];
    for (let i = 1; i <= leafCount; i++) {
      const id = `client-${String(i).padStart(2, '0')}`;
      nodes.push(makeNode({ id, name: `Client ${String(i).padStart(2, '0')}`, ip: `198.51.100.${i}` }));
      links.push(makeLink({ source: 'master', target: id, type: 'wifi', band: '2.4 GHz' }));
    }

    const collapsed = computeMeshLayout({ nodes, links }, {});
    expect(collapsed.positioned).toHaveLength(1 + MAX_VISIBLE_LEAVES_PER_PARENT);
    expect(collapsed.hiddenGroups).toHaveLength(1);
    expect(collapsed.hiddenGroups[0]?.parentId).toBe('master');
    expect(collapsed.hiddenGroups[0]?.count).toBe(4);

    const expanded = computeMeshLayout({ nodes, links }, { master: true });
    expect(expanded.positioned).toHaveLength(1 + leafCount);
    expect(expanded.hiddenGroups).toHaveLength(0);
    expect(expanded.edges).toHaveLength(leafCount);
  });

  it('handles cycles safely and excludes disconnected nodes', () => {
    const nodes = [
      makeNode({ id: 'master', name: 'Router', role: 'master', depth: 0 }),
      makeNode({ id: 'a', name: 'Node A', role: 'repeater' }),
      makeNode({ id: 'b', name: 'Node B', role: 'repeater' }),
      makeNode({ id: 'island', name: 'Island', role: 'client' }),
    ];
    const links = [
      makeLink({ source: 'master', target: 'a' }),
      makeLink({ source: 'a', target: 'b' }),
      makeLink({ source: 'b', target: 'master' }), // cycle
      makeLink({ source: 'a', target: 'a' }), // self-loop
    ];

    const result = computeMeshLayout({ nodes, links }, {});
    const ids = result.positioned.map((p) => p.node.id).sort();
    expect(ids).toEqual(['a', 'b', 'master']);
    expect(ids).not.toContain('island');
    expect(result.edges).toHaveLength(2);
  });
});

describe('computeActivePathIds', () => {
  it('returns an empty set for null activeId', () => {
    const parentMap = new Map<string, string>([['leaf', 'master']]);
    expect(computeActivePathIds(null, parentMap).size).toBe(0);
  });

  it('traces ancestors back to root', () => {
    const parentMap = new Map<string, string>([
      ['leaf', 'rep'],
      ['rep', 'master'],
    ]);
    expect(Array.from(computeActivePathIds('leaf', parentMap))).toEqual(['leaf', 'rep', 'master']);
  });

  it('terminates cleanly on cyclic parent maps', () => {
    const parentMap = new Map<string, string>([
      ['a', 'b'],
      ['b', 'a'],
    ]);
    expect(Array.from(computeActivePathIds('a', parentMap))).toEqual(['a', 'b']);
  });
});
