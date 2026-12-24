import { useMemo, useState } from 'react';
import { Laptop, Network, Radio, Router, X } from 'lucide-react';
import type { MeshLink, MeshNode, NetworkHost } from '../types/api';
import { EmptyState } from './StateBlocks';

interface MeshTopologySvgProps {
  available: boolean;
  nodes: MeshNode[];
  links: MeshLink[];
  hosts: NetworkHost[];
}

interface PositionedNode {
  node: MeshNode;
  x: number;
  y: number;
  tier: 'master' | 'repeater' | 'client';
  linkFromParent?: MeshLink;
}

const COLLAPSE_THRESHOLD = 12;

function isMasterRole(role: string): boolean {
  const lower = role.toLowerCase();
  return lower.includes('master') || lower.includes('router') || lower.includes('gateway');
}

function isRepeaterRole(role: string): boolean {
  const lower = role.toLowerCase();
  return lower.includes('repeater') || lower.includes('mesh') || lower.includes('ap') || lower.includes('switch');
}

function isWifiLink(link?: MeshLink): boolean {
  if (!link) return false;
  const lower = link.type.toLowerCase();
  return lower.includes('wifi') || lower.includes('wlan') || lower.includes('wireless');
}

function shortLabel(name: string, max = 18): string {
  if (name.length <= max) return name;
  return `${name.slice(0, max - 1)}…`;
}

export function MeshTopologySvg({ available, nodes, links, hosts }: MeshTopologySvgProps) {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [expandedParents, setExpandedParents] = useState<Record<string, boolean>>({});

  // Build effective topology: use mesh list if available, else derive a flat tree from active hosts.
  const graph = useMemo(() => {
    if (available && nodes.length > 0) {
      return { nodes, links, fallback: false };
    }
    const activeHosts = hosts.filter((h) => h.active);
    if (activeHosts.length === 0) {
      return { nodes: [] as MeshNode[], links: [] as MeshLink[], fallback: true };
    }
    const masterId = 'fallback-master';
    const derivedNodes: MeshNode[] = [
      { id: masterId, name: 'FRITZ!Box', role: 'master', ip: '', mac: '' },
      ...activeHosts.map((h) => ({
        id: `host-${h.mac || h.ip || h.name}`,
        name: h.name || h.ip || h.mac || 'Client',
        role: 'client',
        ip: h.ip,
        mac: h.mac,
      })),
    ];
    const derivedLinks: MeshLink[] = activeHosts.map((h) => {
      const iface = h.interface.toLowerCase();
      const wifi = iface.includes('wi') || iface.includes('wlan');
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
  }, [available, nodes, links, hosts]);

  const layout = useMemo(() => {
    const nodeMap = new Map<string, MeshNode>();
    for (const n of graph.nodes) nodeMap.set(n.id, n);

    const masterNode =
      graph.nodes.find((n) => isMasterRole(n.role)) ?? graph.nodes[0];
    if (!masterNode) {
      return {
        positioned: [] as PositionedNode[],
        edges: [] as Array<{ from: PositionedNode; to: PositionedNode; link: MeshLink }>,
        parentMap: new Map<string, string>(),
        hiddenGroups: [] as Array<{ parentId: string; x: number; y: number; count: number }>,
        width: 800,
        height: 260,
      };
    }

    const parentMap = new Map<string, string>();
    const incomingLink = new Map<string, MeshLink>();
    const childrenMap = new Map<string, string[]>();

    for (const l of graph.links) {
      if (!nodeMap.has(l.source) || !nodeMap.has(l.target)) continue;
      if (l.target === masterNode.id) continue;
      if (!parentMap.has(l.target)) {
        parentMap.set(l.target, l.source);
        incomingLink.set(l.target, l);
        const list = childrenMap.get(l.source) ?? [];
        list.push(l.target);
        childrenMap.set(l.source, list);
      }
    }

    const repeaters: MeshNode[] = [];
    const clients: MeshNode[] = [];
    for (const n of graph.nodes) {
      if (n.id === masterNode.id) continue;
      if (isRepeaterRole(n.role)) {
        repeaters.push(n);
      } else {
        clients.push(n);
      }
      if (!parentMap.has(n.id)) {
        parentMap.set(n.id, masterNode.id);
        const list = childrenMap.get(masterNode.id) ?? [];
        list.push(n.id);
        childrenMap.set(masterNode.id, list);
      }
    }

    const totalClients = clients.length;
    const collapseDefault = totalClients > COLLAPSE_THRESHOLD;

    // Determine visible clients and collapsed group summaries per parent.
    const visibleClients: MeshNode[] = [];
    const hiddenByParent = new Map<string, number>();

    const clientsByParent = new Map<string, MeshNode[]>();
    for (const c of clients) {
      const pid = parentMap.get(c.id) ?? masterNode.id;
      const arr = clientsByParent.get(pid) ?? [];
      arr.push(c);
      clientsByParent.set(pid, arr);
    }

    for (const [pid, list] of clientsByParent.entries()) {
      const isExpanded = expandedParents[pid] ?? false;
      if (collapseDefault && !isExpanded && list.length > 4) {
        visibleClients.push(...list.slice(0, 4));
        hiddenByParent.set(pid, list.length - 4);
      } else {
        visibleClients.push(...list);
      }
    }

    const leafSlots = visibleClients.length + hiddenByParent.size;
    const width = Math.max(760, Math.min(1800, Math.max(leafSlots * 116, repeaters.length * 180 + 200)));
    const hasRepeaters = repeaters.length > 0;
    const hasClients = visibleClients.length > 0 || hiddenByParent.size > 0;
    const height = hasRepeaters && hasClients ? 370 : hasClients ? 270 : 180;

    const masterY = 58;
    const repeaterY = 185;
    const clientY = hasRepeaters ? 310 : 205;

    const positionedMap = new Map<string, PositionedNode>();
    const masterPos: PositionedNode = {
      node: masterNode,
      x: width / 2,
      y: masterY,
      tier: 'master',
    };
    positionedMap.set(masterNode.id, masterPos);

    if (repeaters.length > 0) {
      const step = width / (repeaters.length + 1);
      repeaters.forEach((rep, idx) => {
        positionedMap.set(rep.id, {
          node: rep,
          x: step * (idx + 1),
          y: repeaterY,
          tier: 'repeater',
          linkFromParent: incomingLink.get(rep.id),
        });
      });
    }

    const hiddenGroups: Array<{ parentId: string; x: number; y: number; count: number }> = [];
    const slotItems: Array<{ kind: 'client'; node: MeshNode } | { kind: 'group'; parentId: string; count: number }> = [];

    for (const c of visibleClients) {
      slotItems.push({ kind: 'client', node: c });
    }
    for (const [pid, count] of hiddenByParent.entries()) {
      slotItems.push({ kind: 'group', parentId: pid, count });
    }

    if (slotItems.length > 0) {
      const step = width / (slotItems.length + 1);
      slotItems.forEach((item, idx) => {
        const x = step * (idx + 1);
        if (item.kind === 'client') {
          positionedMap.set(item.node.id, {
            node: item.node,
            x,
            y: clientY,
            tier: 'client',
            linkFromParent: incomingLink.get(item.node.id),
          });
        } else {
          hiddenGroups.push({ parentId: item.parentId, x, y: clientY, count: item.count });
        }
      });
    }

    const edges: Array<{ from: PositionedNode; to: PositionedNode; link: MeshLink }> = [];
    for (const pos of positionedMap.values()) {
      if (pos.node.id === masterNode.id) continue;
      const pid = parentMap.get(pos.node.id) ?? masterNode.id;
      const from = positionedMap.get(pid) ?? masterPos;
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

    return {
      positioned: Array.from(positionedMap.values()),
      edges,
      parentMap,
      hiddenGroups,
      width,
      height,
    };
  }, [graph, expandedParents]);

  const activeId = hoveredId ?? selectedId;

  const activePathIds = useMemo(() => {
    const ids = new Set<string>();
    if (!activeId) return ids;
    let cur: string | undefined = activeId;
    let guard = 0;
    while (cur && guard < 16) {
      ids.add(cur);
      cur = layout.parentMap.get(cur);
      guard += 1;
    }
    return ids;
  }, [activeId, layout.parentMap]);

  const inspected = useMemo(() => {
    const id = selectedId ?? hoveredId;
    if (!id) return null;
    const pos = layout.positioned.find((p) => p.node.id === id);
    if (!pos) return null;
    return pos;
  }, [selectedId, hoveredId, layout.positioned]);

  if (graph.nodes.length === 0) {
    return (
      <EmptyState
        icon={<Network className="h-5 w-5" />}
        title="No mesh topology available"
        description="The FRITZ!Box did not return mesh nodes or active client links yet."
      />
    );
  }

  return (
    <div className="relative">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2 px-5 pt-4 text-xs text-slate-500 dark:text-slate-400">
        <div className="flex flex-wrap items-center gap-4">
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block h-0.5 w-5 bg-cyan-500 dark:bg-cyan-400" />
            LAN link
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block h-0 w-5 border-t-2 border-dashed border-emerald-500 dark:border-emerald-400" />
            Wi-Fi link
          </span>
          {graph.fallback ? (
            <span className="rounded-full border border-amber-500/30 bg-amber-500/10 px-2 py-0.5 text-[11px] text-amber-700 dark:text-amber-300">
              Fallback view from active hosts
            </span>
          ) : null}
        </div>
        <span className="tabular-nums">
          {graph.nodes.length} nodes · Hover or click to trace path to master
        </span>
      </div>

      <div className="overflow-x-auto px-3 pb-4">
        <svg
          viewBox={`0 0 ${layout.width} ${layout.height}`}
          className="mx-auto block w-full min-w-[680px]"
          style={{ maxHeight: 420 }}
          role="img"
          aria-label="Network mesh topology diagram"
        >
          {/* Links */}
          {layout.edges.map(({ from, to, link }) => {
            const wifi = isWifiLink(link);
            const isHighlighted =
              activePathIds.size > 0 && activePathIds.has(from.node.id) && activePathIds.has(to.node.id);
            const dimmed = activePathIds.size > 0 && !isHighlighted;
            const midY = (from.y + to.y) / 2;
            const d = `M ${from.x} ${from.y + 22} C ${from.x} ${midY}, ${to.x} ${midY}, ${to.x} ${to.y - 22}`;
            return (
              <path
                key={`${from.node.id}->${to.node.id}`}
                d={d}
                fill="none"
                stroke={wifi ? '#10b981' : '#06b6d4'}
                strokeWidth={isHighlighted ? 2.8 : 1.7}
                strokeDasharray={wifi ? '5 4' : undefined}
                opacity={dimmed ? 0.2 : isHighlighted ? 1 : 0.72}
                className="transition-opacity duration-150"
              />
            );
          })}

          {/* Collapsed group links */}
          {layout.hiddenGroups.map((group) => {
            const parent = layout.positioned.find((p) => p.node.id === group.parentId);
            if (!parent) return null;
            const midY = (parent.y + group.y) / 2;
            const d = `M ${parent.x} ${parent.y + 22} C ${parent.x} ${midY}, ${group.x} ${midY}, ${group.x} ${group.y - 20}`;
            return (
              <path
                key={`group-edge-${group.parentId}`}
                d={d}
                fill="none"
                stroke="#64748b"
                strokeWidth={1.5}
                strokeDasharray="3 4"
                opacity={0.5}
              />
            );
          })}

          {/* Nodes */}
          {layout.positioned.map((pos) => {
            const isMaster = pos.tier === 'master';
            const isRepeater = pos.tier === 'repeater';
            const highlighted = activePathIds.has(pos.node.id);
            const dimmed = activePathIds.size > 0 && !highlighted;
            const strokeColor = isMaster
              ? '#06b6d4'
              : isRepeater
                ? '#10b981'
                : highlighted
                  ? '#22d3ee'
                  : '#475569';
            const nodeWidth = isMaster ? 160 : isRepeater ? 140 : 108;
            const nodeHeight = isMaster ? 46 : 42;

            return (
              <g
                key={pos.node.id}
                transform={`translate(${pos.x}, ${pos.y})`}
                onMouseEnter={() => setHoveredId(pos.node.id)}
                onMouseLeave={() => setHoveredId(null)}
                onClick={() =>
                  setSelectedId((prev) => (prev === pos.node.id ? null : pos.node.id))
                }
                className="cursor-pointer transition-opacity duration-150"
                opacity={dimmed ? 0.35 : 1}
              >
                <rect
                  x={-nodeWidth / 2}
                  y={-nodeHeight / 2}
                  width={nodeWidth}
                  height={nodeHeight}
                  rx={10}
                  className="fill-white dark:fill-slate-900"
                  stroke={strokeColor}
                  strokeWidth={highlighted || isMaster ? 2 : 1.2}
                />
                <text
                  textAnchor="middle"
                  y={-2}
                  className="fill-slate-900 text-[11px] font-semibold dark:fill-slate-100"
                >
                  {shortLabel(pos.node.name || pos.node.ip || 'Node', isMaster ? 20 : 14)}
                </text>
                <text
                  textAnchor="middle"
                  y={13}
                  className="fill-slate-500 text-[9.5px] dark:fill-slate-400"
                  style={{ fontVariantNumeric: 'tabular-nums' }}
                >
                  {isMaster
                    ? pos.node.ip || 'Mesh Master'
                    : isRepeater
                      ? pos.linkFromParent?.band || 'Repeater'
                      : pos.linkFromParent?.band ||
                        (isWifiLink(pos.linkFromParent) ? 'Wi-Fi' : 'LAN')}
                </text>
              </g>
            );
          })}

          {/* Collapsed group pills */}
          {layout.hiddenGroups.map((group) => (
            <g
              key={`group-${group.parentId}`}
              transform={`translate(${group.x}, ${group.y})`}
              onClick={() =>
                setExpandedParents((prev) => ({
                  ...prev,
                  [group.parentId]: true,
                }))
              }
              className="cursor-pointer"
            >
              <rect
                x={-50}
                y={-18}
                width={100}
                height={36}
                rx={18}
                className="fill-slate-100 stroke-slate-400 dark:fill-slate-800 dark:stroke-slate-600"
                strokeWidth={1.2}
                strokeDasharray="4 3"
              />
              <text
                textAnchor="middle"
                y={4}
                className="fill-slate-700 text-[11px] font-medium dark:fill-slate-200"
              >
                +{group.count} more
              </text>
            </g>
          ))}
        </svg>
      </div>

      {/* Expand/collapse reset control */}
      {Object.values(expandedParents).some(Boolean) ? (
        <div className="px-5 pb-3 text-right">
          <button
            type="button"
            onClick={() => setExpandedParents({})}
            className="cursor-pointer text-xs font-medium text-cyan-600 hover:underline dark:text-cyan-400"
          >
            Collapse large client groups
          </button>
        </div>
      ) : null}

      {/* Floating inspector pill */}
      {inspected ? (
        <div className="mx-5 mb-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-cyan-500/30 bg-slate-50 px-4 py-2.5 text-xs dark:bg-slate-800/80">
          <div className="flex flex-wrap items-center gap-3">
            <span className="flex h-7 w-7 items-center justify-center rounded-md bg-cyan-500/15 text-cyan-600 dark:text-cyan-400">
              {inspected.tier === 'master' ? (
                <Router className="h-4 w-4" />
              ) : inspected.tier === 'repeater' ? (
                <Radio className="h-4 w-4" />
              ) : (
                <Laptop className="h-4 w-4" />
              )}
            </span>
            <div>
              <div className="font-semibold text-slate-900 dark:text-slate-100">
                {inspected.node.name || 'Unnamed node'}
              </div>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-slate-500 tabular-nums dark:text-slate-400">
                {inspected.node.ip ? <span>IP: {inspected.node.ip}</span> : null}
                {inspected.node.mac ? <span>MAC: {inspected.node.mac}</span> : null}
                <span>Role: {inspected.node.role || inspected.tier}</span>
                {inspected.linkFromParent ? (
                  <>
                    <span>
                      Link: {isWifiLink(inspected.linkFromParent) ? 'Wi-Fi' : 'LAN'}
                      {inspected.linkFromParent.band ? ` (${inspected.linkFromParent.band})` : ''}
                    </span>
                    {inspected.linkFromParent.rx_mbps > 0 || inspected.linkFromParent.tx_mbps > 0 ? (
                      <span>
                        RX/TX: {inspected.linkFromParent.rx_mbps}/{inspected.linkFromParent.tx_mbps} Mbit/s
                      </span>
                    ) : null}
                    {typeof inspected.linkFromParent.signal_percent === 'number' ? (
                      <span>Signal: {inspected.linkFromParent.signal_percent}%</span>
                    ) : null}
                  </>
                ) : null}
              </div>
            </div>
          </div>
          {selectedId ? (
            <button
              type="button"
              onClick={() => setSelectedId(null)}
              className="cursor-pointer rounded p-1 text-slate-400 hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
              aria-label="Clear selection"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
