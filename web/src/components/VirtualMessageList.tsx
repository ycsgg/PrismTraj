import React, {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type { Message, Segment } from '../types/traj';

export type VirtualStreamItem =
  | {
      type: 'segment_divider';
      key: string;
      segment: Segment;
    }
  | {
      type: 'message';
      key: string;
      message: Message;
    };

export interface VirtualMessageListHandle {
  scrollToRef: (ref: string, options?: { forceCenter?: boolean }) => void;
  isNearBottom: (thresholdPx?: number) => boolean;
  scrollToBottom: (smooth?: boolean) => void;
}

interface VirtualMessageListProps {
  items: VirtualStreamItem[];
  resetKey: string;
  expandedRefs: Set<string>;
  renderSegmentDivider: (segment: Segment) => React.ReactNode;
  renderMessage: (message: Message) => React.ReactNode;
  onNearBottomChange?: (nearBottom: boolean) => void;
}

const VIRTUALIZE_THRESHOLD = 80;
const ESTIMATED_MESSAGE_HEIGHT = 44;
const ESTIMATED_DIVIDER_HEIGHT = 68;
const OVERSCAN_PX = 600;
const OVERSCAN_ITEMS = 12;
const STREAM_PADDING_TOP = 12; // matches py-3 (12px)
const DEFAULT_NEAR_BOTTOM_THRESHOLD = 80;

function findIndexAtOffset(offsets: Float64Array, count: number, y: number): number {
  if (count <= 1 || y <= 0) return 0;
  if (y >= offsets[count]) return count - 1;
  let lo = 0;
  let hi = count - 1;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (offsets[mid + 1] <= y) {
      lo = mid + 1;
    } else {
      hi = mid;
    }
  }
  return lo;
}

function computeVisibleRange(
  scrollTop: number,
  viewportHeight: number,
  offsets: Float64Array,
  count: number
): { start: number; end: number } {
  if (count === 0) return { start: 0, end: -1 };
  const relTop = Math.max(0, scrollTop - STREAM_PADDING_TOP);
  const relBottom = relTop + Math.max(viewportHeight, 240);

  const visStart = findIndexAtOffset(offsets, count, relTop);
  const visEnd = findIndexAtOffset(offsets, count, relBottom);

  const pxStart = findIndexAtOffset(offsets, count, Math.max(0, relTop - OVERSCAN_PX));
  const pxEnd = findIndexAtOffset(offsets, count, relBottom + OVERSCAN_PX);

  const start = Math.max(0, Math.min(pxStart, visStart - OVERSCAN_ITEMS));
  const end = Math.min(count - 1, Math.max(pxEnd, visEnd + OVERSCAN_ITEMS));
  return { start, end };
}

function escapeAttrValue(value: string): string {
  return typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
    ? CSS.escape(value)
    : value.replace(/["\\]/g, '\\$&');
}

interface VirtualSlotProps {
  index: number;
  cacheKey: string;
  offsetTop: number;
  isDivider: boolean;
  onBindElement: (
    el: HTMLDivElement | null,
    prevEl: HTMLDivElement | null,
    index: number,
    cacheKey: string
  ) => void;
  children: React.ReactNode;
}

const VirtualSlot = React.memo(function VirtualSlot({
  index,
  cacheKey,
  offsetTop,
  isDivider,
  onBindElement,
  children,
}: VirtualSlotProps) {
  const elRef = useRef<HTMLDivElement | null>(null);

  useLayoutEffect(() => {
    const el = elRef.current;
    onBindElement(el, null, index, cacheKey);
    return () => {
      onBindElement(null, el, index, cacheKey);
    };
  }, [index, cacheKey, onBindElement]);

  return (
    <div
      ref={elRef}
      style={{
        position: 'absolute',
        top: 0,
        left: 0,
        width: '100%',
        transform: `translateY(${offsetTop}px)`,
      }}
      className={isDivider ? 'pt-1 pb-3' : 'pb-2'}
    >
      {children}
    </div>
  );
});

export const VirtualMessageList = forwardRef<VirtualMessageListHandle, VirtualMessageListProps>(
  function VirtualMessageList(
    { items, resetKey, expandedRefs, renderSegmentDivider, renderMessage, onNearBottomChange },
    ref
  ) {
    const isVirtualized = items.length > VIRTUALIZE_THRESHOLD;

    const containerRef = useRef<HTMLDivElement | null>(null);
    const heightsRef = useRef<Map<string, number>>(new Map());
    const elMetaRef = useRef<Map<Element, { index: number; cacheKey: string }>>(new Map());
    const itemObserverRef = useRef<ResizeObserver | null>(null);

    const scrollTopRef = useRef(0);
    const viewportHeightRef = useRef(800);
    const lastContainerWidthRef = useRef(0);
    const renderedRangeRef = useRef<{ start: number; end: number }>({ start: 0, end: -1 });

    const isProgrammaticJumpRef = useRef(false);
    const jumpRafIdsRef = useRef<number[]>([]);
    const onNearBottomChangeRef = useRef(onNearBottomChange);
    onNearBottomChangeRef.current = onNearBottomChange;
    const lastNearBottomRef = useRef<boolean | null>(null);

    const [measureVersion, setMeasureVersion] = useState(0);
    const [, setRangeTick] = useState(0);
    const prevResetKeyRef = useRef(resetKey);

    // Synchronously clear stale heights & scrollTop on trial/conversation switch
    // so the very first render uses fresh estimates with zero stale-offset flash.
    if (prevResetKeyRef.current !== resetKey) {
      prevResetKeyRef.current = resetKey;
      heightsRef.current.clear();
      scrollTopRef.current = 0;
      renderedRangeRef.current = { start: 0, end: -1 };
      lastNearBottomRef.current = null;
    }

    // Keep latest props/derived arrays accessible inside observers & imperative handles
    const itemsRef = useRef(items);
    itemsRef.current = items;

    const { offsets, totalHeight, refToIndex } = useMemo(() => {
      const n = items.length;
      const off = new Float64Array(n + 1);
      const refMap = new Map<string, number>();
      const heights = heightsRef.current;
      let acc = 0;

      for (let i = 0; i < n; i++) {
        off[i] = acc;
        const item = items[i];
        let h: number;
        if (item.type === 'message') {
          refMap.set(item.message.ref, i);
          const cacheKey = `${item.key}:${expandedRefs.has(item.message.ref) ? 'e' : 'c'}`;
          h = heights.get(cacheKey) ?? ESTIMATED_MESSAGE_HEIGHT;
        } else {
          h = heights.get(item.key) ?? ESTIMATED_DIVIDER_HEIGHT;
        }
        acc += h;
      }
      off[n] = acc;
      return { offsets: off, totalHeight: acc, refToIndex: refMap };
      // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [items, expandedRefs, measureVersion, resetKey]);

    const offsetsRef = useRef(offsets);
    offsetsRef.current = offsets;
    const refToIndexRef = useRef(refToIndex);
    refToIndexRef.current = refToIndex;

    const cancelPendingJump = useCallback(() => {
      for (const id of jumpRafIdsRef.current) {
        cancelAnimationFrame(id);
      }
      jumpRafIdsRef.current = [];
      isProgrammaticJumpRef.current = false;
    }, []);

    // Reset DOM scrollTop & cancel any in-flight jumps when switching trial or conversation
    useLayoutEffect(() => {
      cancelPendingJump();
      scrollTopRef.current = 0;
      if (containerRef.current) {
        containerRef.current.scrollTop = 0;
      }
    }, [resetKey, cancelPendingJump]);

    // Shared ResizeObserver for all mounted virtual slots
    const getItemObserver = useCallback((): ResizeObserver | null => {
      if (typeof ResizeObserver === 'undefined') return null;
      if (itemObserverRef.current) return itemObserverRef.current;

      itemObserverRef.current = new ResizeObserver((entries) => {
        const container = containerRef.current;
        const curScrollTop = container ? container.scrollTop : scrollTopRef.current;
        const curOffsets = offsetsRef.current;
        const curItems = itemsRef.current;
        const curCount = curItems.length;
        const heights = heightsRef.current;

        let anyChanged = false;
        let scrollDelta = 0;

        for (const entry of entries) {
          const meta = elMetaRef.current.get(entry.target);
          if (!meta) continue;

          let measured = 0;
          if (entry.borderBoxSize && entry.borderBoxSize.length > 0) {
            measured = entry.borderBoxSize[0].blockSize;
          } else {
            measured = entry.target.getBoundingClientRect().height;
          }
          if (measured <= 0) continue;
          const rounded = Math.round(measured * 2) / 2;

          const item = curItems[meta.index];
          const fallback =
            item?.type === 'segment_divider'
              ? ESTIMATED_DIVIDER_HEIGHT
              : ESTIMATED_MESSAGE_HEIGHT;
          const oldHeight = heights.get(meta.cacheKey) ?? fallback;

          if (Math.abs(rounded - oldHeight) >= 0.5) {
            heights.set(meta.cacheKey, rounded);
            anyChanged = true;

            // Compensate scrollTop only for items strictly above the viewport top
            // so visible rows stay anchored with zero scroll jumping.
            if (
              !isProgrammaticJumpRef.current &&
              meta.index < curCount &&
              curOffsets[meta.index] + oldHeight + STREAM_PADDING_TOP <= curScrollTop + 1
            ) {
              scrollDelta += rounded - oldHeight;
            }
          }
        }

        if (anyChanged) {
          if (container && scrollDelta !== 0 && !isProgrammaticJumpRef.current) {
            const nextTop = Math.max(0, container.scrollTop + scrollDelta);
            container.scrollTop = nextTop;
            scrollTopRef.current = nextTop;
          }
          setMeasureVersion((v) => v + 1);
        }
      });

      return itemObserverRef.current;
    }, []);

    const measureRafRef = useRef<number | null>(null);
    const scheduleMeasureFlush = useCallback(() => {
      if (measureRafRef.current !== null) return;
      measureRafRef.current = requestAnimationFrame(() => {
        measureRafRef.current = null;
        setMeasureVersion((v) => v + 1);
      });
    }, []);

    const remeasureMountedSlots = useCallback(() => {
      const heights = heightsRef.current;
      const curItems = itemsRef.current;
      let anyChanged = false;
      for (const [el, meta] of elMetaRef.current.entries()) {
        const measured = el.getBoundingClientRect().height;
        if (measured <= 0) continue;
        const rounded = Math.round(measured * 2) / 2;
        const item = curItems[meta.index];
        const fallback =
          item?.type === 'segment_divider'
            ? ESTIMATED_DIVIDER_HEIGHT
            : ESTIMATED_MESSAGE_HEIGHT;
        const oldHeight = heights.get(meta.cacheKey) ?? fallback;
        if (Math.abs(rounded - oldHeight) >= 0.5) {
          heights.set(meta.cacheKey, rounded);
          anyChanged = true;
        }
      }
      if (anyChanged) {
        setMeasureVersion((v) => v + 1);
      }
    }, []);

    // Cleanup ResizeObserver & pending rAFs on unmount (StrictMode-safe: re-observes mounted slots on re-mount)
    useEffect(() => {
      const ro = getItemObserver();
      if (ro && elMetaRef.current.size > 0) {
        for (const el of elMetaRef.current.keys()) {
          ro.observe(el);
        }
        remeasureMountedSlots();
      }
      return () => {
        cancelPendingJump();
        if (measureRafRef.current !== null) {
          cancelAnimationFrame(measureRafRef.current);
          measureRafRef.current = null;
        }
        if (itemObserverRef.current) {
          itemObserverRef.current.disconnect();
          itemObserverRef.current = null;
        }
      };
    }, [cancelPendingJump, getItemObserver, remeasureMountedSlots]);

    // Observe scroll container size (viewportHeight & width changes)
    useLayoutEffect(() => {
      const container = containerRef.current;
      if (!container) return;

      const updateDimensions = (height: number, width: number) => {
        let shouldUpdateRange = false;
        if (height > 0 && Math.abs(height - viewportHeightRef.current) >= 1) {
          viewportHeightRef.current = height;
          shouldUpdateRange = true;
        }
        if (width > 0) {
          if (
            lastContainerWidthRef.current > 0 &&
            Math.abs(width - lastContainerWidthRef.current) > 8
          ) {
            // Container width changed meaningfully (e.g. sidebar toggled / window resized);
            // clear stale off-screen heights, then immediately re-measure all currently mounted slots
            // so visible rows never fall back to the 44px estimate when ResizeObserver doesn't re-fire.
            heightsRef.current.clear();
            remeasureMountedSlots();
            scheduleMeasureFlush();
          }
          lastContainerWidthRef.current = width;
        }
        if (shouldUpdateRange) {
          const next = computeVisibleRange(
            scrollTopRef.current,
            viewportHeightRef.current,
            offsetsRef.current,
            itemsRef.current.length
          );
          if (
            next.start !== renderedRangeRef.current.start ||
            next.end !== renderedRangeRef.current.end
          ) {
            setRangeTick((t) => t + 1);
          }
        }
      };

      updateDimensions(container.clientHeight, container.clientWidth);

      if (typeof ResizeObserver === 'undefined') return;
      const ro = new ResizeObserver((entries) => {
        const entry = entries[0];
        if (!entry) return;
        updateDimensions(entry.contentRect.height, entry.contentRect.width);
      });
      ro.observe(container);
      return () => ro.disconnect();
    }, [remeasureMountedSlots, scheduleMeasureFlush]);

    const handleBindElement = useCallback(
      (
        el: HTMLDivElement | null,
        prevEl: HTMLDivElement | null,
        index: number,
        cacheKey: string
      ) => {
        const ro = getItemObserver();
        if (prevEl) {
          elMetaRef.current.delete(prevEl);
          ro?.unobserve(prevEl);
        }
        if (el) {
          elMetaRef.current.set(el, { index, cacheKey });
          ro?.observe(el);
          // Synchronously capture initial/toggled height so non-manual expansions
          // (deep-link ?at=, search jump, Expand All) never overlap waiting for ResizeObserver.
          const measured = el.getBoundingClientRect().height;
          if (measured > 0) {
            const rounded = Math.round(measured * 2) / 2;
            const item = itemsRef.current[index];
            const fallback =
              item?.type === 'segment_divider'
                ? ESTIMATED_DIVIDER_HEIGHT
                : ESTIMATED_MESSAGE_HEIGHT;
            const oldHeight = heightsRef.current.get(cacheKey) ?? fallback;
            if (Math.abs(rounded - oldHeight) >= 0.5) {
              heightsRef.current.set(cacheKey, rounded);
              scheduleMeasureFlush();
            }
          }
        }
      },
      [getItemObserver, scheduleMeasureFlush]
    );

    const computeIsNearBottom = useCallback((thresholdPx = DEFAULT_NEAR_BOTTOM_THRESHOLD): boolean => {
      const container = containerRef.current;
      if (!container) return true;
      return container.scrollHeight - container.scrollTop - container.clientHeight <= thresholdPx;
    }, []);

    const handleScroll = useCallback(() => {
      const container = containerRef.current;
      if (!container) return;
      const st = container.scrollTop;
      scrollTopRef.current = st;

      const nearBottom =
        container.scrollHeight - st - container.clientHeight <= DEFAULT_NEAR_BOTTOM_THRESHOLD;
      if (lastNearBottomRef.current !== nearBottom) {
        lastNearBottomRef.current = nearBottom;
        onNearBottomChangeRef.current?.(nearBottom);
      }

      if (itemsRef.current.length <= VIRTUALIZE_THRESHOLD) return;

      const next = computeVisibleRange(
        st,
        container.clientHeight || viewportHeightRef.current,
        offsetsRef.current,
        itemsRef.current.length
      );
      if (
        next.start !== renderedRangeRef.current.start ||
        next.end !== renderedRangeRef.current.end
      ) {
        setRangeTick((t) => t + 1);
      }
    }, []);

    const handleUserScrollIntent = useCallback(() => {
      if (isProgrammaticJumpRef.current) {
        cancelPendingJump();
      }
    }, [cancelPendingJump]);

    useImperativeHandle(
      ref,
      () => ({
        isNearBottom(thresholdPx = DEFAULT_NEAR_BOTTOM_THRESHOLD): boolean {
          return computeIsNearBottom(thresholdPx);
        },

        scrollToBottom(smooth = true) {
          const container = containerRef.current;
          if (!container) return;

          cancelPendingJump();

          const getBottomTop = () => {
            const c = containerRef.current;
            if (!c) return 0;
            return Math.max(0, c.scrollHeight - c.clientHeight);
          };

          // Non-virtualized path
          if (itemsRef.current.length <= VIRTUALIZE_THRESHOLD) {
            const target = getBottomTop();
            if (smooth) {
              container.scrollTo({ top: target, behavior: 'smooth' });
            } else {
              container.scrollTop = target;
            }
            scrollTopRef.current = target;
            return;
          }

          // Virtualized path: refine across rAF passes as newly mounted bottom rows measure
          isProgrammaticJumpRef.current = true;
          const initialTarget = getBottomTop();
          const useSmooth =
            smooth &&
            Math.abs(initialTarget - container.scrollTop) <=
              Math.max(container.clientHeight * 2.5, 1600);

          if (useSmooth) {
            container.scrollTo({ top: initialTarget, behavior: 'smooth' });
          } else {
            container.scrollTop = initialTarget;
          }
          scrollTopRef.current = initialTarget;
          setRangeTick((t) => t + 1);

          let lastScrollHeight = container.scrollHeight;
          const refineBottom = (remainingPasses: number, stablePasses: number) => {
            const id = requestAnimationFrame(() => {
              if (!isProgrammaticJumpRef.current || !containerRef.current) return;
              const c = containerRef.current;
              const nextBottom = Math.max(0, c.scrollHeight - c.clientHeight);
              const heightChanged = Math.abs(c.scrollHeight - lastScrollHeight) > 1;
              lastScrollHeight = c.scrollHeight;

              if (heightChanged || (!useSmooth && Math.abs(c.scrollTop - nextBottom) > 2)) {
                if (useSmooth) {
                  c.scrollTo({ top: nextBottom, behavior: 'smooth' });
                } else {
                  c.scrollTop = nextBottom;
                }
                scrollTopRef.current = nextBottom;
                setRangeTick((t) => t + 1);
              } else if (useSmooth && remainingPasses === 1 && Math.abs(c.scrollTop - nextBottom) > 2) {
                c.scrollTo({ top: nextBottom, behavior: 'smooth' });
                scrollTopRef.current = nextBottom;
                setRangeTick((t) => t + 1);
              }

              const nextStable = heightChanged ? 0 : stablePasses + 1;
              if (remainingPasses > 1 && nextStable < 4) {
                refineBottom(remainingPasses - 1, nextStable);
              } else {
                isProgrammaticJumpRef.current = false;
              }
            });
            jumpRafIdsRef.current.push(id);
          };

          refineBottom(8, 0);
        },

        scrollToRef(targetRef: string, options?: { forceCenter?: boolean }) {
          const container = containerRef.current;
          if (!container || !targetRef) return;
          const forceCenter = options?.forceCenter ?? true;

          // Non-virtualized path: direct DOM lookup
          if (itemsRef.current.length <= VIRTUALIZE_THRESHOLD) {
            const escaped = escapeAttrValue(targetRef);
            const el = container.querySelector<HTMLDivElement>(`[data-msg-ref="${escaped}"]`);
            if (!el) return;
            if (!forceCenter) {
              const cRect = container.getBoundingClientRect();
              const eRect = el.getBoundingClientRect();
              if (eRect.top >= cRect.top + 12 && eRect.top + Math.min(eRect.height, 64) <= cRect.bottom - 20) {
                return;
              }
            }
            el.scrollIntoView({ behavior: 'smooth', block: 'center' });
            return;
          }

          const idx = refToIndexRef.current.get(targetRef);
          if (idx === undefined) return;

          const computeTargetTop = (targetIdx: number): number => {
            const off = offsetsRef.current;
            const n = itemsRef.current.length;
            if (targetIdx < 0 || targetIdx >= n) return 0;
            const itemTop = off[targetIdx] + STREAM_PADDING_TOP;
            const itemHeight = off[targetIdx + 1] - off[targetIdx];
            const vh = container.clientHeight || viewportHeightRef.current || 600;
            const maxScroll = Math.max(0, off[n] + STREAM_PADDING_TOP * 2 - vh);
            const desired =
              itemHeight >= vh * 0.85
                ? itemTop - 20
                : itemTop - (vh - itemHeight) / 2;
            return Math.max(0, Math.min(maxScroll, desired));
          };

          // Avoid yanking the scroll bar when clicking an already-visible row
          if (!forceCenter) {
            const off = offsetsRef.current;
            const itemTop = off[idx] + STREAM_PADDING_TOP;
            const itemHeight = off[idx + 1] - off[idx];
            const curTop = container.scrollTop;
            const vh = container.clientHeight || viewportHeightRef.current || 600;
            if (
              itemTop >= curTop + 12 &&
              itemTop + Math.min(itemHeight, 64) <= curTop + vh - 20
            ) {
              return;
            }
          }

          cancelPendingJump();
          isProgrammaticJumpRef.current = true;

          const initialTop = computeTargetTop(idx);
          container.scrollTop = initialTop;
          scrollTopRef.current = initialTop;
          setRangeTick((t) => t + 1);

          // Refine position once the target item & neighbors mount and ResizeObserver settles
          const refineScroll = (remainingPasses: number) => {
            const id = requestAnimationFrame(() => {
              if (!isProgrammaticJumpRef.current || !containerRef.current) return;
              const liveIdx = refToIndexRef.current.get(targetRef);
              if (liveIdx === undefined) {
                isProgrammaticJumpRef.current = false;
                return;
              }
              const nextTop = computeTargetTop(liveIdx);
              if (Math.abs(containerRef.current.scrollTop - nextTop) > 2) {
                containerRef.current.scrollTop = nextTop;
                scrollTopRef.current = nextTop;
                setRangeTick((t) => t + 1);
              }
              if (remainingPasses > 1) {
                refineScroll(remainingPasses - 1);
              } else {
                isProgrammaticJumpRef.current = false;
              }
            });
            jumpRafIdsRef.current.push(id);
          };

          refineScroll(3);
        },
      }),
      [cancelPendingJump, computeIsNearBottom]
    );

    let content: React.ReactNode;
    if (!isVirtualized) {
      content = items.map((item) =>
        item.type === 'segment_divider' ? (
          <div key={item.key} className="pt-1 pb-3">
            {renderSegmentDivider(item.segment)}
          </div>
        ) : (
          <div key={item.key} className="pb-2">
            {renderMessage(item.message)}
          </div>
        )
      );
    } else {
      const { start, end } = computeVisibleRange(
        scrollTopRef.current,
        viewportHeightRef.current,
        offsets,
        items.length
      );
      renderedRangeRef.current = { start, end };

      const visibleNodes: React.ReactNode[] = [];
      for (let i = start; i <= end; i++) {
        const item = items[i];
        if (item.type === 'segment_divider') {
          visibleNodes.push(
            <VirtualSlot
              key={`${resetKey}:${item.key}`}
              index={i}
              cacheKey={item.key}
              offsetTop={offsets[i]}
              isDivider={true}
              onBindElement={handleBindElement}
            >
              {renderSegmentDivider(item.segment)}
            </VirtualSlot>
          );
        } else {
          const cacheKey = `${item.key}:${expandedRefs.has(item.message.ref) ? 'e' : 'c'}`;
          visibleNodes.push(
            <VirtualSlot
              key={`${resetKey}:${item.key}`}
              index={i}
              cacheKey={cacheKey}
              offsetTop={offsets[i]}
              isDivider={false}
              onBindElement={handleBindElement}
            >
              {renderMessage(item.message)}
            </VirtualSlot>
          );
        }
      }

      content = (
        <div
          style={{
            position: 'relative',
            width: '100%',
            height: `${totalHeight}px`,
          }}
        >
          {visibleNodes}
        </div>
      );
    }

    return (
      <div
        ref={containerRef}
        onScroll={handleScroll}
        onWheel={handleUserScrollIntent}
        onTouchStart={handleUserScrollIntent}
        onPointerDown={handleUserScrollIntent}
        className="flex-1 overflow-y-auto px-4 py-3"
      >
        {content}
      </div>
    );
  }
);
