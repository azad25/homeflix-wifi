"use client";

import React, { useEffect, useRef, useState } from "react";

export interface HeroIndicatorItem {
  id: number | string;
  title: string;
  /** Poster (2:3) shown in the peek card while hovering or focusing a bar. */
  poster?: string | null;
  /** Small line under the title in the peek card, e.g. "Coming Soon · Mar 5". */
  note?: string | null;
}

/**
 * Slide indicators shared by every full-screen hero (Home, TV Shows, Movies,
 * Channels): one thin bar per slide, the current one filling up as its
 * trailer plays (or as its turn runs out), so you can see when the hero will
 * move on. Hover or focus a bar to peek at that title's poster; click or tap
 * it to jump there. Left and Right arrow keys move between bars.
 *
 * The bars sit on the hero's own scrim, so nothing boxes in the bottom edge
 * and the hero fades straight into the rows under it.
 */
export default function HeroIndicators({
  items,
  active,
  onSelect,
  progress,
  className = "",
}: {
  items: HeroIndicatorItem[];
  active: number;
  onSelect: (index: number) => void;
  /** Read every frame: how far the active slide is, from 0 to 1. */
  progress?: () => number;
  className?: string;
}) {
  const fillRef = useRef<HTMLSpanElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const [peek, setPeek] = useState<number | null>(null);
  const [broken, setBroken] = useState<Record<string, boolean>>({});
  const progressRef = useRef(progress);
  progressRef.current = progress;

  // Fill the active bar without re-rendering the hero.
  useEffect(() => {
    const fill = fillRef.current;
    if (!fill) return;
    let frame = 0;
    const tick = () => {
      const read = progressRef.current;
      const p = read ? read() : 0;
      fill.style.transform = `scaleX(${Number.isFinite(p) ? Math.max(0, Math.min(1, p)) : 0})`;
      frame = requestAnimationFrame(tick);
    };
    fill.style.transform = "scaleX(0)";
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [active, items.length]);

  if (items.length < 2) return null;

  const move = (to: number) => {
    const n = items.length;
    const i = ((to % n) + n) % n;
    onSelect(i);
    listRef.current?.querySelector<HTMLButtonElement>(`[data-i="${i}"]`)?.focus();
  };

  return (
    <div
      ref={listRef}
      role="tablist"
      aria-label="Featured titles"
      className={`pointer-events-auto flex items-center gap-1.5 md:gap-2 ${className}`}
      onKeyDown={(e) => {
        if (e.key === "ArrowRight") { e.preventDefault(); e.stopPropagation(); move(active + 1); }
        else if (e.key === "ArrowLeft") { e.preventDefault(); e.stopPropagation(); move(active - 1); }
        else if (e.key === "Home") { e.preventDefault(); move(0); }
        else if (e.key === "End") { e.preventDefault(); move(items.length - 1); }
      }}
      onMouseLeave={() => setPeek(null)}
    >
      {items.map((it, i) => {
        const on = i === active;
        const key = String(it.id);
        const done = i < active;
        const showPeek = peek === i && !on;
        return (
          <button
            key={key}
            data-i={i}
            type="button"
            role="tab"
            aria-selected={on}
            aria-label={it.note ? `${it.title}, ${it.note}` : it.title}
            tabIndex={on ? 0 : -1}
            onClick={() => onSelect(i)}
            onMouseEnter={() => setPeek(i)}
            onFocus={() => setPeek(i)}
            onBlur={() => setPeek((p) => (p === i ? null : p))}
            className="tv-focus group relative flex h-7 items-center rounded-full outline-none"
          >
            <span
              className={`relative block h-[3px] overflow-hidden rounded-full transition-[width,background-color] duration-500 ease-out ${
                on ? "w-12 bg-white/25 md:w-16" : `w-5 md:w-7 ${done ? "bg-white/55" : "bg-white/25"} group-hover:bg-white/70`
              }`}
            >
              {on && (
                <span
                  ref={fillRef}
                  className="absolute inset-0 origin-left rounded-full bg-white will-change-transform"
                  style={{ transform: "scaleX(0)" }}
                />
              )}
            </span>

            {/* Peek: the title's poster above the bar (pointer and keyboard). */}
            <span
              aria-hidden="true"
              className={`pointer-events-none absolute bottom-full left-1/2 mb-2 w-[92px] -translate-x-1/2 transition-[opacity,transform] duration-200 md:w-[108px] ${
                showPeek ? "translate-y-0 opacity-100" : "translate-y-1 opacity-0"
              }`}
            >
              <span className="block aspect-[2/3] w-full overflow-hidden rounded-[10px] bg-zinc-800 shadow-[0_18px_40px_-12px_rgba(0,0,0,0.9)] ring-1 ring-white/15">
                {it.poster && !broken[key] ? (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={it.poster}
                    alt=""
                    loading="lazy"
                    className="h-full w-full object-cover"
                    onError={() => setBroken((b) => ({ ...b, [key]: true }))}
                  />
                ) : (
                  <span className="flex h-full w-full items-end p-2 text-left text-[11px] font-semibold leading-tight text-white/80">
                    {it.title}
                  </span>
                )}
              </span>
              <span className="mt-1.5 block truncate text-center text-[11px] font-semibold text-white drop-shadow-[0_1px_4px_rgba(0,0,0,0.9)]">
                {it.title}
              </span>
              {it.note && (
                <span className="block truncate text-center text-[10px] font-medium text-white/65 drop-shadow-[0_1px_4px_rgba(0,0,0,0.9)]">
                  {it.note}
                </span>
              )}
            </span>
          </button>
        );
      })}
    </div>
  );
}

/**
 * Swipe and arrow-key navigation for a hero. Swipe left or right on a touch
 * screen; Left and Right arrows work while the hero is on screen and nothing
 * else (a field, a dialog, the player) has the keyboard.
 */
export function useHeroNav({
  rootRef,
  count,
  onPrev,
  onNext,
  enabled = true,
}: {
  rootRef: React.RefObject<HTMLElement | null>;
  count: number;
  onPrev: () => void;
  onNext: () => void;
  enabled?: boolean;
}) {
  const prevRef = useRef(onPrev);
  const nextRef = useRef(onNext);
  prevRef.current = onPrev;
  nextRef.current = onNext;

  // Arrow keys
  useEffect(() => {
    if (!enabled || count < 2) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
      if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      const root = rootRef.current;
      if (!root) return;
      const focus = document.activeElement as HTMLElement | null;
      const inHero = !!focus && root.contains(focus);
      if (focus && focus !== document.body && !inHero) return;
      if (focus?.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(focus?.tagName || "")) return;
      // Not while the player, a dialog or a menu that took over the screen is open.
      if (document.querySelector('[data-hfx-player], [aria-modal="true"], [role="dialog"]')) return;
      const r = root.getBoundingClientRect();
      const visible = Math.min(r.bottom, window.innerHeight) - Math.max(r.top, 0);
      if (visible < Math.min(r.height, window.innerHeight) * 0.5) return;
      e.preventDefault();
      if (e.key === "ArrowRight") nextRef.current();
      else prevRef.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [enabled, count, rootRef]);

  // Swipe (touch only, so mouse drags still select text)
  useEffect(() => {
    const root = rootRef.current;
    if (!root || !enabled || count < 2) return;
    let x = 0;
    let y = 0;
    let t = 0;
    let tracking = false;
    const down = (e: PointerEvent) => {
      if (e.pointerType !== "touch") return;
      tracking = true;
      x = e.clientX;
      y = e.clientY;
      t = Date.now();
    };
    const up = (e: PointerEvent) => {
      if (!tracking) return;
      tracking = false;
      const dx = e.clientX - x;
      const dy = e.clientY - y;
      if (Math.abs(dx) < 50 || Math.abs(dx) < Math.abs(dy) * 1.5 || Date.now() - t > 800) return;
      if (dx < 0) nextRef.current();
      else prevRef.current();
    };
    const cancel = () => { tracking = false; };
    root.addEventListener("pointerdown", down, { passive: true });
    root.addEventListener("pointerup", up, { passive: true });
    root.addEventListener("pointercancel", cancel, { passive: true });
    return () => {
      root.removeEventListener("pointerdown", down);
      root.removeEventListener("pointerup", up);
      root.removeEventListener("pointercancel", cancel);
    };
  }, [enabled, count, rootRef]);
}
