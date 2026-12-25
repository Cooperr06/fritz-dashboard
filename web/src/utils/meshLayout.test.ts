import { describe, expect, it } from 'vitest';
import type { MeshLink, MeshNode, NetworkHost } from '../types/api';
import {
  MAX_VISIBLE_LEAVES_PER_PARENT,
  MESH_MAX_SCALE,
  MESH_MIN_SCALE,
  buildEffectiveMeshGraph,
  clampMeshScale,
  computeActivePathIds,
  computeFitViewport,
  computeMeshLayout,
  isMasterRole,
  isWifiLink,
  isWifiToken,
  nodeBoxWidth,
  normalizeWheelDelta,
  shortLabel,
  zoomMeshViewportAtPoint,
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

describe('mesh viewport helpers', () => {
  it('clamps scale within MESH_MIN_SCALE and MESH_MAX_SCALE', () => {
    expect(clampMeshScale(0.1)).toBe(MESH_MIN_SCALE);
    expect(clampMeshScale(10)).toBe(MESH_MAX_SCALE);
    expect(clampMeshScale(1.5)).toBe(1.5);
    expect(clampMeshScale(Number.NaN)).toBe(1);
  });

  it('keeps the content point under the anchor invariant when zooming', () => {
    const vp = { x: 40, y: -20, scale: 1.25 };
    const anchorX = 320;
    const anchorY = 180;
    const contentXBefore = (anchorX - vp.x) / vp.scale;
    const contentYBefore = (anchorY - vp.y) / vp.scale;

    const zoomed = zoomMeshViewportAtPoint(vp, 2.0, anchorX, anchorY);
    const contentXAfter = (anchorX - zoomed.x) / zoomed.scale;
    const contentYAfter = (anchorY - zoomed.y) / zoomed.scale;

    expect(zoomed.scale).toBe(2.0);
    expect(contentXAfter).toBeCloseTo(contentXBefore, 10);
    expect(contentYAfter).toBeCloseTo(contentYBefore, 10);

    // Clamped zoom still preserves anchor invariance at the clamped scale.
    const clampedZoom = zoomMeshViewportAtPoint(vp, 99, anchorX, anchorY);
    expect(clampedZoom.scale).toBe(MESH_MAX_SCALE);
    expect((anchorX - clampedZoom.x) / clampedZoom.scale).toBeCloseTo(contentXBefore, 10);
    expect((anchorY - clampedZoom.y) / clampedZoom.scale).toBeCloseTo(contentYBefore, 10);
  });

  it('computes centered fit viewports for oversized and small content', () => {
    const largeFit = computeFitViewport(2000, 1000, 1048, 548, 24);
    expect(largeFit.scale).toBeCloseTo(0.5, 5);
    expect(largeFit.x).toBeCloseTo((1048 - 2000 * largeFit.scale) / 2, 5);
    expect(largeFit.y).toBeCloseTo((548 - 1000 * largeFit.scale) / 2, 5);

    // Small content is capped at scale 1 and centered.
    const smallFit = computeFitViewport(400, 200, 1000, 600, 24);
    expect(smallFit.scale).toBe(1);
    expect(smallFit.x).toBe(300);
    expect(smallFit.y).toBe(200);

    // Degenerate dimensions fall back safely.
    expect(computeFitViewport(0, 200, 800, 600)).toEqual({ x: 0, y: 0, scale: 1 });
  });

  it('normalizes wheel deltas across deltaX, deltaMode, zero, and non-finite inputs', () => {
    expect(normalizeWheelDelta(120, 0, 0)).toBe(120);
    expect(normalizeWheelDelta(-80, 30, 0)).toBe(-80);
    // Shift+Wheel on desktop browsers swaps vertical scroll to deltaX with deltaY === 0.
    expect(normalizeWheelDelta(0, 100, 0)).toBe(100);
    expect(normalizeWheelDelta(0, -60, 0)).toBe(-60);
    // DOM_DELTA_LINE (1) and DOM_DELTA_PAGE (2) scaling.
    expect(normalizeWheelDelta(3, 0, 1)).toBe(120);
    expect(normalizeWheelDelta(0, -2, 1)).toBe(-80);
    expect(normalizeWheelDelta(1, 0, 2)).toBe(400);
    expect(normalizeWheelDelta(0, -1, 2)).toBe(-400);
    // Zero and non-finite values safely resolve to 0.
    expect(normalizeWheelDelta(0, 0, 0)).toBe(0);
    expect(normalizeWheelDelta(0, 0, 1)).toBe(0);
    expect(normalizeWheelDelta(Number.NaN, 0, 0)).toBe(0);
    expect(normalizeWheelDelta(Number.POSITIVE_INFINITY, 0, 0)).toBe(0);
    expect(normalizeWheelDelta(0, Number.NEGATIVE_INFINITY, 2)).toBe(0);
  });
});
