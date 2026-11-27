import { useState, useRef, useEffect, useCallback } from 'react';
import './TabBar.css';

export interface Tab {
  name?: string;
  tag?: string;
  color?: string;
  ended?: boolean;
  id: string;
  host: string;
  port: number;
  user: string;
}

interface TabBarProps {
  tabs: Tab[];
  activeId: string | null;
  onSelect: (id: string) => void;
  onClose: (id: string) => void;
  onNew: () => void;
  onReorder?: (fromId: string, toId: string) => void;
}

function tabLabel(tab: Tab): string {
  const portSuffix = tab.port === 22 ? '' : `:${tab.port}`;
  const label = tab.name || `${tab.user}@${tab.host}${portSuffix}`;
  return `${tab.tag ? `[${tab.tag}] ` : ''}${label}${tab.ended ? ' · 終了' : ''}`;
}

export function TabBar({
  tabs,
  activeId,
  onSelect,
  onClose,
  onNew,
  onReorder,
}: TabBarProps) {
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverId, setDragOverId] = useState<string | null>(null);
  const [canScrollLeft, setCanScrollLeft] = useState(false);
  const [canScrollRight, setCanScrollRight] = useState(false);
  const scrollAreaRef = useRef<HTMLDivElement>(null);

  const updateScrollIndicators = useCallback(() => {
    const el = scrollAreaRef.current;
    if (!el) return;
    setCanScrollLeft(el.scrollLeft > 0);
    setCanScrollRight(el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
  }, []);

  useEffect(() => {
    const el = scrollAreaRef.current;
    if (!el) return;
    updateScrollIndicators();
    el.addEventListener('scroll', updateScrollIndicators, { passive: true });
    const ro = new ResizeObserver(updateScrollIndicators);
    ro.observe(el);
    return () => {
      el.removeEventListener('scroll', updateScrollIndicators);
      ro.disconnect();
    };
  }, [updateScrollIndicators, tabs]);

  return (
    <div className="tab-bar" role="tablist">
      {/* Scrollable tab area with fade indicators */}
      <div
        className={`tab-scroll-area${canScrollLeft ? ' tab-scroll-area--fade-left' : ''}${canScrollRight ? ' tab-scroll-area--fade-right' : ''}`}
        ref={scrollAreaRef}
      >
        {tabs.map((tab) => {
          const isActive = tab.id === activeId;
          return (
            <div
              key={tab.id}
              style={{ borderBottom: `2px solid ${tab.color || 'transparent'}` }}
              className={`tab-item${isActive ? ' active' : ''}${draggingId === tab.id ? ' tab-item--dragging' : ''}${dragOverId === tab.id && draggingId !== tab.id ? ' tab-item--drag-over' : ''}`}
              role="tab"
              aria-selected={isActive}
              tabIndex={0}
              onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onSelect(tab.id); } }}
              draggable
              onDragStart={() => setDraggingId(tab.id)}
              onDragOver={(e) => { e.preventDefault(); setDragOverId(tab.id); }}
              onDrop={() => { if (draggingId && draggingId !== tab.id) onReorder?.(draggingId, tab.id); setDraggingId(null); setDragOverId(null); }}
              onDragEnd={() => { setDraggingId(null); setDragOverId(null); }}
              onClick={() => onSelect(tab.id)}
              title={tabLabel(tab)}
            >
              <span>{tabLabel(tab)}</span>
              <button
                className="tab-close"
                aria-label={`Close ${tabLabel(tab)}`}
                onClick={(e) => { e.stopPropagation(); onClose(tab.id); }}
              >✕</button>
            </div>
          );
        })}

        {/* + button — inside scroll area, stays next to last tab */}
        <button
          className="tab-new-btn"
          aria-label="New connection"
          title="New connection"
          onClick={onNew}
        >+</button>
      </div>
    </div>
  );
}
