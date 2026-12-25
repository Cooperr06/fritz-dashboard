import { useCallback, useEffect, useRef, useState } from 'react';
import type { PointerEvent as ReactPointerEvent, RefObject } from 'react';
import {
  computeFitViewport,
  normalizeWheelDelta,
  zoomMeshViewportAtPoint,
  type MeshViewport,
} from '../utils/meshLayout';

const DRAG_THRESHOLD_PX = 5;

export interface UseMeshPanZoomOptions {
  layoutWidth: number;
  layoutHeight: number;
  expanded: boolean;
  hasNodes: boolean;
}

export interface UseMeshPanZoomResult {
  viewport: MeshViewport;
  isDragging: boolean;
  viewportRef: RefObject<HTMLDivElement | null>;
  canvasContainerRef: RefObject<HTMLDivElement | null>;
  zoomBy: (factor: number) => void;
  fitToContainer: () => void;
  consumeSuppressedClick: () => boolean;
  onPointerDown: (e: ReactPointerEvent<HTMLDivElement>) => void;
  onPointerMove: (e: ReactPointerEvent<HTMLDivElement>) => void;
  onPointerUp: (e: ReactPointerEvent<HTMLDivElement>) => void;
  onPointerCancel: (e: ReactPointerEvent<HTMLDivElement>) => void;
}

export function useMeshPanZoom({
  layoutWidth,
  layoutHeight,
  expanded,
  hasNodes,
}: UseMeshPanZoomOptions): UseMeshPanZoomResult {
  const [viewport, setViewport] = useState<MeshViewport>({ x: 0, y: 0, scale: 1 });
  const [isDragging, setIsDragging] = useState(false);

  const viewportRef = useRef<HTMLDivElement | null>(null);
  const canvasContainerRef = useRef<HTMLDivElement | null>(null);
  const viewportStateRef = useRef<MeshViewport>(viewport);
  const layoutSizeRef = useRef({ width: layoutWidth, height: layoutHeight });
  const userInteractedRef = useRef(false);
  const hasFittedRef = useRef(false);
  const expandedRef = useRef(expanded);

  const dragRef = useRef<{
    pointerId: number;
    startX: number;
    startY: number;
    origX: number;
    origY: number;
    moved: boolean;
  } | null>(null);
  const suppressNextClickRef = useRef(false);

  // Keep refs synchronized outside render (Rules of React).
  useEffect(() => {
    viewportStateRef.current = viewport;
  }, [viewport]);

  useEffect(() => {
    layoutSizeRef.current = { width: layoutWidth, height: layoutHeight };
  }, [layoutWidth, layoutHeight]);

  useEffect(() => {
    expandedRef.current = expanded;
  }, [expanded]);

  const applyFit = useCallback(() => {
    const el = viewportRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const { width, height } = layoutSizeRef.current;
    setViewport(computeFitViewport(width, height, rect.width, rect.height, 24));
    hasFittedRef.current = true;
  }, []);

  const fitToContainer = useCallback(() => {
    userInteractedRef.current = false;
    applyFit();
  }, [applyFit]);

  // Reset user interaction and re-fit whenever expanded mode toggles or nodes first appear.
  useEffect(() => {
    if (!hasNodes) return;
    userInteractedRef.current = false;
    hasFittedRef.current = false;
    const raf = window.requestAnimationFrame(() => {
      applyFit();
    });
    return () => window.cancelAnimationFrame(raf);
  }, [expanded, hasNodes, applyFit]);

  // Re-fit on container resize as long as the user has not manually panned or zoomed.
  useEffect(() => {
    if (!hasNodes) return;
    const el = viewportRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => {
      if (!userInteractedRef.current) {
        applyFit();
      }
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [expanded, hasNodes, applyFit]);

  // Non-passive wheel listener: inline requires modifier key so page scrolling stays natural.
  useEffect(() => {
    if (!hasNodes) return;
    const el = viewportRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      const allowZoom = expandedRef.current || e.ctrlKey || e.metaKey || e.shiftKey;
      if (!allowZoom) return;
      e.preventDefault();
      const delta = normalizeWheelDelta(e.deltaY, e.deltaX, e.deltaMode);
      if (delta === 0) return;
      const rect = el.getBoundingClientRect();
      const anchorX = e.clientX - rect.left;
      const anchorY = e.clientY - rect.top;
      const factor = Math.exp(-delta * 0.002);
      userInteractedRef.current = true;
      hasFittedRef.current = true;
      setViewport((prev) => zoomMeshViewportAtPoint(prev, prev.scale * factor, anchorX, anchorY));
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [hasNodes, expanded]);

  const zoomBy = useCallback((factor: number) => {
    const el = viewportRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const anchorX = rect.width / 2;
    const anchorY = rect.height / 2;
    userInteractedRef.current = true;
    hasFittedRef.current = true;
    setViewport((prev) => zoomMeshViewportAtPoint(prev, prev.scale * factor, anchorX, anchorY));
  }, []);

  const consumeSuppressedClick = useCallback(() => {
    if (suppressNextClickRef.current) {
      suppressNextClickRef.current = false;
      return true;
    }
    return false;
  }, []);

  const onPointerDown = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return;
    const target = e.target as Element | null;
    if (target?.closest('button, [data-mesh-inspector="true"]')) return;

    dragRef.current = {
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      origX: viewportStateRef.current.x,
      origY: viewportStateRef.current.y,
      moved: false,
    };
    suppressNextClickRef.current = false;
  }, []);

  const onPointerMove = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== e.pointerId) return;
    const dx = e.clientX - drag.startX;
    const dy = e.clientY - drag.startY;
    if (!drag.moved) {
      if (Math.hypot(dx, dy) < DRAG_THRESHOLD_PX) return;
      drag.moved = true;
      suppressNextClickRef.current = true;
      userInteractedRef.current = true;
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
  }, []);

  const finishDrag = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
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
  }, []);

  return {
    viewport,
    isDragging,
    viewportRef,
    canvasContainerRef,
    zoomBy,
    fitToContainer,
    consumeSuppressedClick,
    onPointerDown,
    onPointerMove,
    onPointerUp: finishDrag,
    onPointerCancel: finishDrag,
  };
}
