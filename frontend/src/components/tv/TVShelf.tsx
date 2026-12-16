"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";

interface TVShelfProps {
  title?: React.ReactNode;
  subtitle?: React.ReactNode;
  /** Optional trailing header content, e.g. a "See All" link. */
  action?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}

/**
 * Apple TV style shelf: a header and a horizontally snapping row. Cards
 * inside lift on hover/focus (see .tv-card), so the row keeps vertical
 * padding for the lift + shadow to render without clipping.
 */
export default function TVShelf({ title, subtitle, action, children, className = "" }: TVShelfProps) {
  const rowRef = useRef<HTMLDivElement>(null);
  const [canLeft, setCanLeft] = useState(false);
  const [canRight, setCanRight] = useState(false);

  const update = useCallback(() => {
    const el = rowRef.current;
    if (!el) return;
    setCanLeft(el.scrollLeft > 4);
    setCanRight(el.scrollLeft + el.clientWidth < el.scrollWidth - 4);
  }, []);

  useEffect(() => {
    update();
    const el = rowRef.current;
    if (!el) return;
    // Cards can grow after their art loads, so watch them as well as the row.
    const ro = new ResizeObserver(update);
    ro.observe(el);
    Array.from(el.children).forEach((child) => ro.observe(child));
    return () => ro.disconnect();
  }, [update, children]);

  const scrollBy = (dir: 1 | -1) => {
    const el = rowRef.current;
    if (el) el.scrollBy({ left: dir * el.clientWidth * 0.85, behavior: "smooth" });
  };

  const scrollable = canLeft || canRight;
  const arrows = scrollable && (
    <div className="flex shrink-0 items-center gap-1.5" role="group" aria-label="Scroll this row">
      <ShelfArrow dir={-1} enabled={canLeft} onClick={() => scrollBy(-1)} />
      <ShelfArrow dir={1} enabled={canRight} onClick={() => scrollBy(1)} />
    </div>
  );

  return (
    <section className={`group/shelf relative ${className}`}>
      {(title || action || scrollable) && (
        <div className="tv-gutter flex items-end justify-between gap-4">
          <div className="min-w-0">
            {title && <h2 className="tv-shelf-title truncate">{title}</h2>}
            {subtitle && <p className="tv-caption mt-0.5 truncate">{subtitle}</p>}
          </div>
          <div className="flex shrink-0 items-center gap-3">
            {action}
            {arrows}
          </div>
        </div>
      )}
      <div className="relative">
        <div ref={rowRef} onScroll={update} className="tv-shelf">
          {children}
        </div>
      </div>
    </section>
  );
}

/** Small previous / next button in the shelf header. Shown on every screen
 * size (touch included) whenever the row has more to scroll; the button for a
 * direction with nothing left is dimmed and disabled. */
function ShelfArrow({ dir, enabled, onClick }: { dir: 1 | -1; enabled: boolean; onClick: () => void }) {
  const Icon = dir < 0 ? ChevronLeft : ChevronRight;
  return (
    <button
      type="button"
      aria-label={dir < 0 ? "Previous" : "Next"}
      disabled={!enabled}
      onClick={onClick}
      className="flex h-8 w-8 items-center justify-center rounded-full border border-white/15 bg-white/[0.06] text-white transition-colors hover:bg-white hover:text-black focus-visible:bg-white focus-visible:text-black focus-visible:outline-none disabled:cursor-default disabled:opacity-30 disabled:hover:bg-white/[0.06] disabled:hover:text-white"
    >
      <Icon className="h-[18px] w-[18px]" />
    </button>
  );
}
