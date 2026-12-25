import { useMemo, useState } from 'react';
import { ArrowRight, Laptop, Network, Radio, Router, X } from 'lucide-react';
import type { MeshLink, MeshNode, NetworkHost } from '../types/api';
import {
  buildEffectiveMeshGraph,
  computeActivePathIds,
  computeMeshLayout,
  isWifiLink,
  nodeBoxWidth,
  shortLabel,
  type PositionedNode,
} from '../utils/meshLayout';
import { EmptyState } from './StateBlocks';

interface MeshTopologySvgProps {
  available: boolean;
  nodes: MeshNode[];
  links: MeshLink[];
  hosts: NetworkHost[];
  onOpenDevice?: (mac: string) => void;
  onOpenSystem?: () => void;
}

export function MeshTopologySvg({
  available,
  nodes,
  links,
  hosts,
  onOpenDevice,
  onOpenSystem,
}: MeshTopologySvgProps) {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [expandedParents, setExpandedParents] = useState<Record<string, boolean>>({});

  // Build effective topology: use mesh list if available, else derive a flat tree from active hosts.
  const graph = useMemo(
    () => buildEffectiveMeshGraph(available, nodes, links, hosts),
    [available, nodes, links, hosts],
  );

  const layout = useMemo(
    () => computeMeshLayout(graph, expandedParents),
    [graph, expandedParents],
  );

  const activeId = hoveredId ?? selectedId;

  const activePathIds = useMemo(
    () => computeActivePathIds(activeId, layout.parentMap),
    [activeId, layout.parentMap],
  );

  const inspected = useMemo(() => {
    const id = hoveredId ?? selectedId;
    if (!id) return null;
    return layout.positioned.find((p) => p.node.id === id) ?? null;
  }, [hoveredId, selectedId, layout.positioned]);

  const inspectedParentName = useMemo(() => {
    if (!inspected || inspected.isMaster) return null;
    const pid = layout.parentMap.get(inspected.node.id);
    if (!pid) return null;
    return layout.nodeMap.get(pid)?.name ?? null;
  }, [inspected, layout.parentMap, layout.nodeMap]);

  const openNodeDetails = (pos: PositionedNode) => {
    if (pos.isMaster && onOpenSystem) {
      onOpenSystem();
      return;
    }
    if (pos.node.mac && onOpenDevice) {
      onOpenDevice(pos.node.mac);
    }
  };

  const canOpenNode = (pos: PositionedNode): boolean =>
    Boolean((pos.isMaster && onOpenSystem) || (!pos.isMaster && pos.node.mac && onOpenDevice));

  const handleNodeClick = (pos: PositionedNode) => {
    const isCoarse =
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(pointer: coarse)').matches;

    if (isCoarse && selectedId !== pos.node.id) {
      setSelectedId(pos.node.id);
      return;
    }

    if (canOpenNode(pos)) {
      openNodeDetails(pos);
      return;
    }

    setSelectedId((prev) => (prev === pos.node.id ? null : pos.node.id));
  };

  const totalReachableNodes =
    layout.positioned.length + layout.hiddenGroups.reduce((a, g) => a + g.count, 0);

  const expandParent = (parentId: string) => {
    setExpandedParents((prev) => ({
      ...prev,
      [parentId]: true,
    }));
  };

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
          {totalReachableNodes} connected node{totalReachableNodes === 1 ? '' : 's'} · Hover for link details · Click to open device
        </span>
      </div>

      <div className="overflow-x-auto px-3 pb-4">
        <svg
          width={layout.width}
          height={layout.height}
          viewBox={`0 0 ${layout.width} ${layout.height}`}
          className="mx-auto block"
          role="img"
          aria-label="Network mesh topology diagram"
        >
          {/* Links */}
          {layout.edges.map(({ from, to, link }) => {
            const wifi = isWifiLink(link);
            const isHighlighted =
              activePathIds.size > 0 && activePathIds.has(from.node.id) && activePathIds.has(to.node.id);
            const dimmed = activePathIds.size > 0 && !isHighlighted;
            const y1 = from.y + (from.isMaster ? 24 : 22);
            const y2 = to.y - 22;
            const midY = (y1 + y2) / 2;
            const d = `M ${from.x} ${y1} C ${from.x} ${midY}, ${to.x} ${midY}, ${to.x} ${y2}`;
            return (
              <path
                key={`${from.node.id}->${to.node.id}`}
                d={d}
                fill="none"
                stroke={wifi ? '#10b981' : '#06b6d4'}
                strokeWidth={isHighlighted ? 2.8 : 1.7}
                strokeDasharray={wifi ? '5 4' : undefined}
                opacity={dimmed ? 0.18 : isHighlighted ? 1 : 0.72}
                className="transition-opacity duration-150"
              />
            );
          })}

          {/* Collapsed group links */}
          {layout.hiddenGroups.map((group) => {
            const parent = layout.positioned.find((p) => p.node.id === group.parentId);
            if (!parent) return null;
            const y1 = parent.y + (parent.isMaster ? 24 : 22);
            const y2 = group.y - 18;
            const midY = (y1 + y2) / 2;
            const d = `M ${parent.x} ${y1} C ${parent.x} ${midY}, ${group.x} ${midY}, ${group.x} ${y2}`;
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
            const highlighted = activePathIds.has(pos.node.id);
            const dimmed = activePathIds.size > 0 && !highlighted;
            const strokeColor = pos.isMaster
              ? '#06b6d4'
              : pos.hasChildren
                ? '#10b981'
                : highlighted
                  ? '#22d3ee'
                  : '#475569';
            const nw = nodeBoxWidth(pos);
            const nh = pos.isMaster ? 48 : 42;
            const subtitle = pos.isMaster
              ? pos.node.ip || 'Mesh Master'
              : pos.linkFromParent?.band
                ? pos.linkFromParent.band
                : isWifiLink(pos.linkFromParent)
                  ? 'Wi-Fi'
                  : 'LAN';

            return (
              <g
                key={pos.node.id}
                transform={`translate(${pos.x}, ${pos.y})`}
                role="button"
                tabIndex={0}
                aria-label={`${pos.node.name || pos.node.ip || 'Device'} (${subtitle})`}
                onMouseEnter={() => setHoveredId(pos.node.id)}
                onMouseLeave={() => setHoveredId(null)}
                onFocus={() => setHoveredId(pos.node.id)}
                onBlur={() => setHoveredId(null)}
                onClick={() => handleNodeClick(pos)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    handleNodeClick(pos);
                  }
                }}
                className="cursor-pointer transition-opacity duration-150 focus-visible:outline-2 focus-visible:outline-cyan-500"
                opacity={dimmed ? 0.35 : 1}
              >
                <rect
                  x={-nw / 2}
                  y={-nh / 2}
                  width={nw}
                  height={nh}
                  rx={10}
                  className="fill-white dark:fill-slate-900"
                  stroke={strokeColor}
                  strokeWidth={highlighted || pos.isMaster ? 2.1 : 1.2}
                />
                <text
                  textAnchor="middle"
                  y={-2}
                  className="fill-slate-900 text-[11px] font-semibold dark:fill-slate-100"
                >
                  {shortLabel(pos.node.name || pos.node.ip || 'Device', pos.isMaster ? 22 : pos.hasChildren ? 18 : 15)}
                </text>
                <text
                  textAnchor="middle"
                  y={13}
                  className="fill-slate-500 text-[9.5px] dark:fill-slate-400"
                  style={{ fontVariantNumeric: 'tabular-nums' }}
                >
                  {subtitle}
                </text>
              </g>
            );
          })}

          {/* Collapsed group pills */}
          {layout.hiddenGroups.map((group) => (
            <g
              key={`group-${group.parentId}`}
              transform={`translate(${group.x}, ${group.y})`}
              role="button"
              tabIndex={0}
              aria-label={`Show ${group.count} more connected clients`}
              onClick={() => expandParent(group.parentId)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  expandParent(group.parentId);
                }
              }}
              className="cursor-pointer focus-visible:outline-2 focus-visible:outline-cyan-500"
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

      {/* Collapse expanded groups control */}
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

      {/* Compact mesh-focused hover inspector (no role label) */}
      {inspected ? (
        <div className="mx-5 mb-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-cyan-500/30 bg-slate-50 px-4 py-2.5 text-xs dark:bg-slate-800/80">
          <div className="flex flex-wrap items-center gap-3">
            <span className="flex h-7 w-7 items-center justify-center rounded-md bg-cyan-500/15 text-cyan-600 dark:text-cyan-400">
              {inspected.isMaster ? (
                <Router className="h-4 w-4" />
              ) : inspected.hasChildren ? (
                <Radio className="h-4 w-4" />
              ) : (
                <Laptop className="h-4 w-4" />
              )}
            </span>
            <div>
              <div className="font-semibold text-slate-900 dark:text-slate-100">
                {inspected.node.name || 'Unnamed device'}
                {inspectedParentName ? (
                  <span className="ml-2 font-normal text-slate-500 dark:text-slate-400">
                    via {inspectedParentName}
                  </span>
                ) : null}
              </div>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-slate-500 tabular-nums dark:text-slate-400">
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
                    {typeof inspected.linkFromParent.signal_percent === 'number' &&
                    inspected.linkFromParent.signal_percent > 0 ? (
                      <span>Signal: {inspected.linkFromParent.signal_percent}%</span>
                    ) : null}
                  </>
                ) : (
                  <span>Mesh root</span>
                )}
              </div>
            </div>
          </div>
          <div className="flex items-center gap-2">
            {canOpenNode(inspected) ? (
              <button
                type="button"
                onClick={() => openNodeDetails(inspected)}
                className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-cyan-500/30 bg-cyan-500/10 px-2.5 py-1 text-[11px] font-medium text-cyan-700 transition hover:bg-cyan-500/20 dark:text-cyan-300"
              >
                {inspected.isMaster ? 'System overview' : 'Open details'}
                <ArrowRight className="h-3 w-3" />
              </button>
            ) : null}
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
        </div>
      ) : null}
    </div>
  );
}
