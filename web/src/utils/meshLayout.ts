import type { MeshLink, MeshNode, NetworkHost } from '../types/api';

export interface PositionedNode {
  node: MeshNode;
  x: number;
  y: number;
  depth: number;
  isMaster: boolean;
  hasChildren: boolean;
  linkFromParent?: MeshLink;
}

export interface TreeEdge {
  from: PositionedNode;
  to: PositionedNode;
  link: MeshLink;
}

export interface HiddenGroup {
  parentId: string;
  x: number;
  y: number;
  count: number;
}

export interface MeshGraphInput {
  nodes: MeshNode[];
  links: MeshLink[];
  fallback: boolean;
}

export interface MeshLayoutResult {
  positioned: PositionedNode[];
  edges: TreeEdge[];
  parentMap: Map<string, string>;
  nodeMap: Map<string, MeshNode>;
  hiddenGroups: HiddenGroup[];
  width: number;
  height: number;
}

export const MAX_VISIBLE_LEAVES_PER_PARENT = 8;
export const LEVEL_HEIGHT = 128;
export const TOP_PADDING = 52;
export const BOTTOM_PADDING = 56;
export const SIDE_PADDING = 44;

export const MESH_MIN_SCALE = 0.35;
export const MESH_MAX_SCALE = 3.0;

export interface MeshViewport {
  x: number;
  y: number;
  scale: number;
}

export function clampMeshScale(scale: number): number {
  if (!Number.isFinite(scale)) return 1;
  return Math.min(MESH_MAX_SCALE, Math.max(MESH_MIN_SCALE, scale));
}

export function normalizeWheelDelta(deltaY: number, deltaX: number, deltaMode: number): number {
  const raw = deltaY !== 0 ? deltaY : deltaX;
  if (!Number.isFinite(raw) || raw === 0) return 0;
  if (deltaMode === 1) return raw * 40; // DOM_DELTA_LINE
  if (deltaMode === 2) return raw * 400; // DOM_DELTA_PAGE
  return raw;
}

export function zoomMeshViewportAtPoint(
  viewport: MeshViewport,
  nextScale: number,
  anchorX: number,
  anchorY: number,
): MeshViewport {
  const safeCurrentScale = viewport.scale > 0 && Number.isFinite(viewport.scale) ? viewport.scale : 1;
  const clampedScale = clampMeshScale(nextScale);
  const contentX = (anchorX - viewport.x) / safeCurrentScale;
  const contentY = (anchorY - viewport.y) / safeCurrentScale;
  return {
    x: anchorX - contentX * clampedScale,
    y: anchorY - contentY * clampedScale,
    scale: clampedScale,
  };
}

export function computeFitViewport(
  contentWidth: number,
  contentHeight: number,
  containerWidth: number,
  containerHeight: number,
  padding = 24,
): MeshViewport {
  if (
    !Number.isFinite(contentWidth) ||
    !Number.isFinite(contentHeight) ||
    !Number.isFinite(containerWidth) ||
    !Number.isFinite(containerHeight) ||
    contentWidth <= 0 ||
    contentHeight <= 0 ||
    containerWidth <= 0 ||
    containerHeight <= 0
  ) {
    return { x: 0, y: 0, scale: 1 };
  }
  const availW = Math.max(1, containerWidth - padding * 2);
  const availH = Math.max(1, containerHeight - padding * 2);
  const scale = clampMeshScale(Math.min(availW / contentWidth, availH / contentHeight, 1));
  return {
    x: (containerWidth - contentWidth * scale) / 2,
    y: (containerHeight - contentHeight * scale) / 2,
    scale,
  };
}

export function isMasterRole(role: string): boolean {
  const lower = role.toLowerCase();
  return lower.includes('master') || lower.includes('gateway');
}

export function isWifiToken(raw: string): boolean {
  const lower = raw.toLowerCase();
  return (
    lower.includes('wi-fi') ||
    lower.includes('wifi') ||
    lower.includes('wlan') ||
    lower.includes('802.11')
  );
}

export function isWifiLink(link?: MeshLink): boolean {
  if (!link) return false;
  return isWifiToken(link.type) || link.type.toLowerCase().includes('wireless');
}

export function shortLabel(name: string, max = 16): string {
  if (name.length <= max) return name;
  return `${name.slice(0, max - 1)}…`;
}

export function nodeBoxWidth(pos: { isMaster: boolean; hasChildren: boolean }): number {
  if (pos.isMaster) return 168;
  if (pos.hasChildren) return 146;
  return 116;
}

/**
 * Build the effective topology graph: use mesh nodes/links when available,
 * otherwise derive a flat tree from active hosts.
 */
export function buildEffectiveMeshGraph(
  available: boolean,
  nodes: MeshNode[],
  links: MeshLink[],
  hosts: NetworkHost[],
): MeshGraphInput {
  if (available && nodes.length > 0) {
    return { nodes, links, fallback: false };
  }
  const activeHosts = hosts.filter((h) => h.active);
  if (activeHosts.length === 0) {
    return { nodes: [], links: [], fallback: true };
  }
  const masterId = 'fallback-master';
  const derivedNodes: MeshNode[] = [
    { id: masterId, name: 'FRITZ!Box', role: 'master', ip: '', mac: '', depth: 0 },
    ...activeHosts.map((h) => ({
      id: `host-${h.mac || h.ip || h.name}`,
      name: h.name || h.ip || h.mac || 'Client',
      role: 'client',
      ip: h.ip,
      mac: h.mac,
      depth: 1,
    })),
  ];
  const derivedLinks: MeshLink[] = activeHosts.map((h) => {
    const wifi = isWifiToken(`${h.interface} ${h.band}`);
    return {
      source: masterId,
      target: `host-${h.mac || h.ip || h.name}`,
      type: wifi ? 'wifi' : 'lan',
      band: h.band,
      rx_mbps: h.speed_mbps,
      tx_mbps: h.speed_mbps,
      signal_percent: h.signal_percent ?? null,
    };
  });
  return { nodes: derivedNodes, links: derivedLinks, fallback: true };
}

/**
 * Compute hierarchical SVG layout positions for a mesh graph using BFS from
 * the master node, subtree-width centering, and overflow leaf collapsing.
 */
export function computeMeshLayout(
  graph: Pick<MeshGraphInput, 'nodes' | 'links'>,
  expandedParents: Record<string, boolean>,
): MeshLayoutResult {
  const nodeMap = new Map<string, MeshNode>();
  for (const n of graph.nodes) nodeMap.set(n.id, n);

  const masterNode =
    graph.nodes.find((n) => n.depth === 0) ??
    graph.nodes.find((n) => isMasterRole(n.role)) ??
    graph.nodes[0];

  if (!masterNode) {
    return {
      positioned: [],
      edges: [],
      parentMap: new Map<string, string>(),
      nodeMap,
      hiddenGroups: [],
      width: 800,
      height: 240,
    };
  }

  // Build undirected adjacency map so reversed source/target links still produce a true tree.
  const pairKey = (a: string, b: string) => (a < b ? `${a}|${b}` : `${b}|${a}`);
  const edgeByPair = new Map<string, MeshLink>();
  const adj = new Map<string, string[]>();
  const addAdj = (u: string, v: string) => {
    const list = adj.get(u) ?? [];
    if (!list.includes(v)) {
      list.push(v);
      adj.set(u, list);
    }
  };

  for (const l of graph.links) {
    if (!nodeMap.has(l.source) || !nodeMap.has(l.target) || l.source === l.target) continue;
    const k = pairKey(l.source, l.target);
    if (!edgeByPair.has(k)) {
      edgeByPair.set(k, l);
    }
    addAdj(l.source, l.target);
    addAdj(l.target, l.source);
  }

  // BFS from master to assign exact depth levels and parent pointers.
  const depthMap = new Map<string, number>([[masterNode.id, 0]]);
  const parentMap = new Map<string, string>();
  const childrenMap = new Map<string, string[]>();
  const incomingLink = new Map<string, MeshLink>();
  const queue: string[] = [masterNode.id];

  while (queue.length > 0) {
    const cur = queue.shift()!;
    const curDepth = depthMap.get(cur) ?? 0;
    const neighbors = adj.get(cur) ?? [];
    for (const nxt of neighbors) {
      if (depthMap.has(nxt)) continue;
      depthMap.set(nxt, curDepth + 1);
      parentMap.set(nxt, cur);
      const list = childrenMap.get(cur) ?? [];
      list.push(nxt);
      childrenMap.set(cur, list);
      const rawLink = edgeByPair.get(pairKey(cur, nxt));
      if (rawLink) {
        incomingLink.set(nxt, {
          ...rawLink,
          source: cur,
          target: nxt,
        });
      }
      queue.push(nxt);
    }
  }

  // Sort children: infrastructure nodes (with children) first, then alphabetically.
  for (const [pid, list] of childrenMap.entries()) {
    list.sort((a, b) => {
      const aHasKids = (childrenMap.get(a)?.length ?? 0) > 0;
      const bHasKids = (childrenMap.get(b)?.length ?? 0) > 0;
      if (aHasKids !== bHasKids) return aHasKids ? -1 : 1;
      const an = nodeMap.get(a)?.name ?? '';
      const bn = nodeMap.get(b)?.name ?? '';
      return an.localeCompare(bn);
    });
    childrenMap.set(pid, list);
  }

  // Compute visible children per parent (collapsing overflow leaf clients under each parent).
  type LayoutSlot =
    | { kind: 'node'; id: string }
    | { kind: 'group'; parentId: string; count: number };

  const visibleSlots = new Map<string, LayoutSlot[]>();
  const buildSlots = (id: string) => {
    const kids = childrenMap.get(id) ?? [];
    if (kids.length === 0) {
      visibleSlots.set(id, []);
      return;
    }
    const infraKids: string[] = [];
    const leafKids: string[] = [];
    for (const kid of kids) {
      if ((childrenMap.get(kid)?.length ?? 0) > 0) {
        infraKids.push(kid);
      } else {
        leafKids.push(kid);
      }
    }

    const slots: LayoutSlot[] = infraKids.map((kid) => ({ kind: 'node', id: kid }));
    const expanded = expandedParents[id] ?? false;
    if (!expanded && leafKids.length > MAX_VISIBLE_LEAVES_PER_PARENT) {
      for (const kid of leafKids.slice(0, MAX_VISIBLE_LEAVES_PER_PARENT)) {
        slots.push({ kind: 'node', id: kid });
      }
      slots.push({
        kind: 'group',
        parentId: id,
        count: leafKids.length - MAX_VISIBLE_LEAVES_PER_PARENT,
      });
    } else {
      for (const kid of leafKids) {
        slots.push({ kind: 'node', id: kid });
      }
    }
    visibleSlots.set(id, slots);

    for (const kid of infraKids) {
      buildSlots(kid);
    }
    for (const slot of slots) {
      if (slot.kind === 'node' && !visibleSlots.has(slot.id)) {
        visibleSlots.set(slot.id, []);
      }
    }
  };
  buildSlots(masterNode.id);

  // Recursive subtree-width calculation so parents sit centered directly over their own children.
  const SUBTREE_GAP = 16;
  const widthMemo = new Map<string, number>();

  const measureNodeWidth = (id: string): number => {
    const cached = widthMemo.get(id);
    if (cached !== undefined) return cached;
    const isMaster = id === masterNode.id;
    const hasChildren = (childrenMap.get(id)?.length ?? 0) > 0;
    const selfW = nodeBoxWidth({ isMaster, hasChildren });
    const slots = visibleSlots.get(id) ?? [];
    if (slots.length === 0) {
      widthMemo.set(id, selfW);
      return selfW;
    }
    let childrenW = 0;
    for (let i = 0; i < slots.length; i++) {
      const slot = slots[i]!;
      const sw = slot.kind === 'node' ? measureNodeWidth(slot.id) : 112;
      childrenW += sw + (i > 0 ? SUBTREE_GAP : 0);
    }
    const total = Math.max(selfW, childrenW);
    widthMemo.set(id, total);
    return total;
  };

  const treeWidth = measureNodeWidth(masterNode.id);
  const width = Math.max(760, treeWidth + SIDE_PADDING * 2);

  const positionedMap = new Map<string, PositionedNode>();
  const hiddenGroups: HiddenGroup[] = [];
  let maxDepth = 0;

  const placeNode = (id: string, centerX: number) => {
    const node = nodeMap.get(id);
    if (!node) return;
    const depth = depthMap.get(id) ?? 0;
    if (depth > maxDepth) maxDepth = depth;
    const isMaster = id === masterNode.id;
    const hasChildren = (childrenMap.get(id)?.length ?? 0) > 0;
    positionedMap.set(id, {
      node,
      x: centerX,
      y: TOP_PADDING + depth * LEVEL_HEIGHT,
      depth,
      isMaster,
      hasChildren,
      linkFromParent: incomingLink.get(id),
    });

    const slots = visibleSlots.get(id) ?? [];
    if (slots.length === 0) return;

    const slotWidths = slots.map((s) => (s.kind === 'node' ? measureNodeWidth(s.id) : 112));
    const totalChildrenW =
      slotWidths.reduce((a, b) => a + b, 0) + SUBTREE_GAP * (slots.length - 1);
    let cursorX = centerX - totalChildrenW / 2;

    for (let i = 0; i < slots.length; i++) {
      const slot = slots[i]!;
      const sw = slotWidths[i]!;
      const childCenterX = cursorX + sw / 2;
      if (slot.kind === 'node') {
        placeNode(slot.id, childCenterX);
      } else {
        const groupDepth = depth + 1;
        if (groupDepth > maxDepth) maxDepth = groupDepth;
        hiddenGroups.push({
          parentId: slot.parentId,
          x: childCenterX,
          y: TOP_PADDING + groupDepth * LEVEL_HEIGHT,
          count: slot.count,
        });
      }
      cursorX += sw + SUBTREE_GAP;
    }
  };

  placeNode(masterNode.id, width / 2);

  const edges: TreeEdge[] = [];
  for (const pos of positionedMap.values()) {
    if (pos.isMaster) continue;
    const pid = parentMap.get(pos.node.id);
    if (!pid) continue;
    const from = positionedMap.get(pid);
    if (!from) continue;
    const link: MeshLink = pos.linkFromParent ?? {
      source: from.node.id,
      target: pos.node.id,
      type: 'lan',
      band: '',
      rx_mbps: 0,
      tx_mbps: 0,
    };
    edges.push({ from, to: pos, link });
  }

  const height = Math.max(220, TOP_PADDING + maxDepth * LEVEL_HEIGHT + BOTTOM_PADDING);

  return {
    positioned: Array.from(positionedMap.values()),
    edges,
    parentMap,
    nodeMap,
    hiddenGroups,
    width,
    height,
  };
}

/**
 * Trace ancestor node IDs from `activeId` up to the root, guarded against cycles.
 */
export function computeActivePathIds(
  activeId: string | null,
  parentMap: Map<string, string>,
): Set<string> {
  const ids = new Set<string>();
  if (!activeId) return ids;
  let cur: string | undefined = activeId;
  let guard = 0;
  while (cur && !ids.has(cur) && guard < 32) {
    ids.add(cur);
    cur = parentMap.get(cur);
    guard += 1;
  }
  return ids;
}
