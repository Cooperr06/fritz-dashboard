import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { PointerEvent as ReactPointerEvent } from 'react';
import {
  ArrowRight,
  Laptop,
  Maximize2,
  Minimize2,
  Minus,
  Network,
  Plus,
  Radio,
  RotateCcw,
  Router,
  X,
} from 'lucide-react';
import type { MeshLink, MeshNode, NetworkHost } from '../types/api';
import {
  MESH_MAX_SCALE,
  MESH_MIN_SCALE,
  buildEffectiveMeshGraph,
  computeActivePathIds,
  computeFitViewport,
  computeMeshLayout,
  isWifiLink,
  nodeBoxWidth,
  shortLabel,
  zoomMeshViewportAtPoint,
  type MeshViewport,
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

const DRAG_THRESHOLD_PX = 5;
const ZOOM_STEP_FACTOR = 1.2;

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
  const [expanded, setExpanded] = useState(false);
  const [viewport, setViewport] = useState<MeshViewport>({ x: 0, y: 0, scale: 1 });
  const [isDragging, setIsDragging] = useState(false);

  const viewportRef = useRef<HTMLDivElement | null>(null);
  const viewportStateRef = useRef<MeshViewport>(viewport);
  viewportStateRef.current = viewport;

  const hasFittedRef = useRef(false);
  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    origX: number;
    origY: number;
    moved: boolean;
  } | null>(null);
  const suppressNextClickRef = useRef(false);

  // Build effective topology: use mesh list if available, else derive a flat tree from active hosts.
  const graph = useMemo(
    () => buildEffectiveMeshGraph(available, nodes, links, hosts),
    [available, nodes, links, hosts],
  );

  const layout = useMemo(
    () => computeMeshLayout(graph, expandedParents),
    [graph, expandedParents],
  );

  const fitToContainer = useCallback(() => {
    const el = viewportRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    setViewport(computeFitViewport(layout.width, layout.height, rect.width, rect.height, 24));
    hasFittedRef.current = true;
  }, [layout.width, layout.height]);

  // Auto-fit once on initial layout measurement and whenever expanded mode toggles.
  useEffect(() => {
    hasFittedRef.current = false;
    const raf = window.requestAnimationFrame(() => {
      fitToContainer();
    });
    return () => window.cancelAnimationFrame(raf);
  }, [expanded, fitToContainer]);

  // Keep fitted if container resizes before any user pan/zoom.
  useEffect(() => {
    const el = viewportRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => {
      if (!hasFittedRef.current) {
        fitToContainer();
      }
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [fitToContainer]);

  // Escape closes expanded overlay and locks body scrolling while expanded.
  useEffect(() => {
    if (!expanded) return;
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setExpanded(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.body.style.overflow = prevOverflow;
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [expanded]);

  // Non-passive wheel listener to zoom smoothly around the cursor position.
  useEffect(() => {
    const el = viewportRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const rect = el.getBoundingClientRect();
      const anchorX = e.clientX - rect.left;
      const anchorY = e.clientY - rect.top;
      const factor = Math.exp(-e.deltaY * 0.0015);
      hasFittedRef.current = true;
      setViewport((prev) => zoomMeshViewportAtPoint(prev, prev.scale * factor, anchorX, anchorY));
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [graph.nodes.length, expanded]);

  const zoomByFactor = (factor: number) => {
    const el = viewportRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const anchorX = rect.width / 2;
    const anchorY = rect.height / 2;
    hasFittedRef.current = true;
    setViewport((prev) => zoomMeshViewportAtPoint(prev, prev.scale * factor, anchorX, anchorY));
  };

  const handlePointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const target = e.target as Element | null;
    if (target?.closest('button')) return;

    dragRef.current = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      origX: viewportStateRef.current.x,
      origY: viewportStateRef.current.y,
      moved: false,
    };
    suppressNextClickRef.current = false;
  };

  const handlePointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    const dx = e.clientX - drag.startX;
    const dy = e.clientY - drag.startY;
    if (!drag.moved) {
      if (Math.hypot(dx, dy) < DRAG_THRESHOLD_PX) return;
      drag.moved = true;
      suppressNextClickRef.current = true;
      hasFittedRef.current = true;
      setIsDragging(true);
      try {
        e.currentTarget.setPointerCapture(e.pointerId);
      } catch {
        // Ignore capture errors on synthetic or unsupported pointer sources.
      }
    }
    setViewport((prev) => ({
      ...prev,
      x: drag.origX + dx,
      y: drag.origY + dy,
    }));
  };

  const finishDrag = (e: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    if (drag.moved) {
      try {
        e.currentTarget.releasePointerCapture(e.pointerId);
      } catch {
        // Ignore release errors if pointer capture was already cleared.
      }
    }
    dragRef.current = null;
    setIsDragging(false);
    if (drag.moved) {
      window.setTimeout(() => {
        suppressNextClickRef.current = false;
      }, 0);
    }
  };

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
    if (suppressNextClickRef.current) return;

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
    if (suppressNextClickRef.current) return;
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

  const inlineHeight = Math.min(540, Math.max(300, layout.height + 48));
  const zoomPercent = Math.round(viewport.scale * 100);
  const canZoomOut = viewport.scale > MESH_MIN_SCALE + 0.001;
  const canZoomIn = viewport.scale < MESH_MAX_SCALE - 0.001;

  const content = (
    <div
      className={
        expanded
          ? 'fixed inset-0 z-50 flex flex-col bg-white dark:bg-slate-950'
          : 'relative flex flex-col'
      }
      role={expanded ? 'dialog' : undefined}
      aria-modal={expanded ? 'true' : undefined}
      aria-label={expanded ? 'Expanded network mesh topology' : undefined}
    >
      {/* Header legend + zoom/expand toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200/80 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">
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
          <span className="hidden tabular-nums xl:inline">
            {totalReachableNodes} connected node{totalReachableNodes === 1 ? '' : 's'} · Drag to pan · Scroll to zoom
          </span>
        </div>

        {/* Compact pan/zoom/expand toolbar */}
        <div className="flex items-center gap-1">
          <span className="mr-2 tabular-nums xl:hidden">
            {totalReachableNodes} node{totalReachableNodes === 1 ? '' : 's'}
          </span>
          <div className="inline-flex items-center rounded-lg border border-slate-200 bg-slate-50 p-0.5 dark:border-slate-700 dark:bg-slate-900">
            <button
              type="button"
              onClick={() => zoomByFactor(1 / ZOOM_STEP_FACTOR)}
              disabled={!canZoomOut}
              className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-slate-600 transition hover:bg-white hover:text-slate-900 disabled:cursor-not-allowed disabled:opacity-40 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
              title="Zoom out"
              aria-label="Zoom out"
            >
              <Minus className="h-3.5 w-3.5" />
            </button>
            <span
              className="min-w-[3.25rem] px-1 text-center text-[11px] font-medium text-slate-700 tabular-nums dark:text-slate-300"
              aria-label={`Zoom level ${zoomPercent} percent`}
            >
              {zoomPercent}%
            </span>
            <button
              type="button"
              onClick={() => zoomByFactor(ZOOM_STEP_FACTOR)}
              disabled={!canZoomIn}
              className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-md text-slate-600 transition hover:bg-white hover:text-slate-900 disabled:cursor-not-allowed disabled:opacity-40 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
              title="Zoom in"
              aria-label="Zoom in"
            >
              <Plus className="h-3.5 w-3.5" />
            </button>
          </div>
          <button
            type="button"
            onClick={fitToContainer}
            className="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-medium text-slate-700 transition hover:bg-slate-100 hover:text-slate-900 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
            title="Reset zoom and fit to view"
            aria-label="Fit topology to view"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">Fit</span>
          </button>
          <button
            type="button"
            onClick={() => setExpanded((prev) => !prev)}
            className="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-[11px] font-medium text-slate-700 transition hover:bg-slate-100 hover:text-slate-900 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100"
            title={expanded ? 'Close expanded view (Esc)' : 'Expand topology view'}
            aria-label={expanded ? 'Close expanded topology view' : 'Expand topology view'}
          >
            {expanded ? (
              <>
                <Minimize2 className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">Close</span>
              </>
            ) : (
              <>
                <Maximize2 className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">Expand</span>
              </>
            )}
          </button>
        </div>
      </div>

      {/* Pannable & zoomable canvas viewport */}
      <div
        ref={viewportRef}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={finishDrag}
        onPointerCancel={finishDrag}
        className={`relative overflow-hidden bg-slate-50/40 dark:bg-slate-950/30 ${
          expanded ? 'min-h-0 flex-1' : 'w-full'
        } ${isDragging ? 'cursor-grabbing select-none' : 'cursor-grab'}`}
        style={expanded ? undefined : { height: `${inlineHeight}px` }}
      >
        <div
          style={{
            position: 'absolute',
            left: 0,
            top: 0,
            width: `${layout.width}px`,
            height: `${layout.height}px`,
            transform: `translate(${viewport.x}px, ${viewport.y}px) scale(${viewport.scale})`,
            transformOrigin: '0 0',
            willChange: 'transform',
          }}
        >
          <svg
            width={layout.width}
            height={layout.height}
            viewBox={`0 0 ${layout.width} ${layout.height}`}
            className="block"
            role="img"
            aria-label="Network mesh topology diagram"
          >
            {/* Links */}
            {layout.edges.map(({ from, to, link }) => {
              const wifi = isWifiLink(link);
              const isHighlighted =
                activePathIds.size > 0 &&
                activePathIds.has(from.node.id) &&
                activePathIds.has(to.node.id);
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
                    {shortLabel(
                      pos.node.name || pos.node.ip || 'Device',
                      pos.isMaster ? 22 : pos.hasChildren ? 18 : 15,
                    )}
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
      </div>

      {/* Collapse expanded groups control */}
      {Object.values(expandedParents).some(Boolean) ? (
        <div className="border-t border-slate-200/70 px-5 py-2 text-right dark:border-slate-800">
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
        <div className="mx-5 my-3 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-cyan-500/30 bg-slate-50 px-4 py-2.5 text-xs dark:bg-slate-800/80">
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

  return content;
}
