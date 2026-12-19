"use client";

// The web player's pause screen (docs/PAUSE_SCREEN.md). The paused title
// stays in front, with Resume and the player's buttons; behind it, the
// newest titles fade from one full-screen backdrop to the next, and a row of
// cards below lets you browse them by what is new: everything, the ISP,
// HomeFlix or in theaters. Each title carries a badge that says what is new
// about it (Just added, New episodes, In theaters...).
import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChevronRight, Play, SkipForward, X } from "lucide-react";
import type { Media } from "@/types/media";
import { getApiUrl } from "@/lib/api";
import { useNavigate } from "@/hooks/useNavigate";
import { updatePlaybackProgress } from "@/lib/playback";
import { badgeStyle, loadPauseFeed, pauseArt, peekPauseFeed, type PauseFeed, type PauseItem } from "@/lib/pauseFeed";

const glass = "inline-flex size-11 shrink-0 items-center justify-center rounded-full bg-white/15 ring-1 ring-white/20 transition-colors hover:bg-white/25 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white";
const SLIDE_MS = 7000;
const SLIDE_MS_REDUCED = 11000;

function useReducedMotion() {
  const [reduced, setReduced] = useState(false);
  useEffect(() => {
    const q = matchMedia("(prefers-reduced-motion: reduce)");
    const update = () => setReduced(q.matches);
    update();
    q.addEventListener("change", update);
    return () => q.removeEventListener("change", update);
  }, []);
  return reduced;
}

function Badge({ item, small }: { item: PauseItem; small?: boolean }) {
  return (
    <span className={`inline-flex shrink-0 items-center rounded font-extrabold uppercase tracking-[0.12em] shadow-sm ${badgeStyle[item.badge_tone] || badgeStyle.neutral} ${small ? "px-1.5 py-0.5 text-[9px]" : "px-2 py-1 text-[10px] md:text-[11px]"}`}>
      {item.badge}
    </span>
  );
}

/**
 * A title's logo or its name, never both: the logo once it has loaded, the
 * name when there is none or it fails (or takes over 2.5 s). Nothing shows
 * while the logo loads.
 */
function useLogo(url: string) {
  const [state, setState] = useState<{ url: string; status: "loading" | "ready" | "failed" }>({ url, status: url ? "loading" : "failed" });
  const status = state.url === url ? state.status : url ? "loading" : "failed";
  useEffect(() => {
    if (!url) return;
    let live = true;
    const img = new Image();
    const done = (ok: boolean) => { if (live) setState(s => (s.url === url && s.status !== "loading" ? s : { url, status: ok ? "ready" : "failed" })); };
    const timer = window.setTimeout(() => done(false), 2500);
    img.onload = () => { clearTimeout(timer); done(img.naturalWidth > 0); };
    img.onerror = () => { clearTimeout(timer); done(false); };
    img.src = url;
    if (img.complete && img.naturalWidth > 0) { clearTimeout(timer); done(true); }
    return () => { live = false; clearTimeout(timer); };
  }, [url]);
  return status;
}

function TitleArt({ title, logo, className, textClass, as: Tag = "h3" }: {
  title: string; logo: string; className: string; textClass: string; as?: "h2" | "h3";
}) {
  const status = useLogo(logo);
  if (status === "ready") {
    return (
      <Tag className="m-0">
        <span className="sr-only">{title}</span>
        <img src={logo} alt="" aria-hidden className={`${className} block object-contain object-left drop-shadow-[0_4px_18px_rgba(0,0,0,0.7)]`} />
      </Tag>
    );
  }
  if (status === "loading") return <Tag className={`${className} m-0 h-[clamp(36px,7vh,72px)]`} aria-label={title} />;
  return <Tag className={`${textClass} m-0 line-clamp-2 break-words font-extrabold leading-[1.05] tracking-tight drop-shadow-[0_2px_12px_rgba(0,0,0,0.8)]`}>{title}</Tag>;
}

function meta(item: PauseItem) {
  const parts: string[] = [];
  if (item.year) parts.push(String(item.year));
  parts.push(...item.genres.slice(0, 2));
  if (item.type === "series") parts.push("Series");
  return parts;
}

export default function PauseScreen({
  open, media, series, logo, time, duration, formatTime, resume, close, next, ended,
}: {
  /** Shown (fades in) or hidden (fades out; stays mounted so it reopens at once). */
  open: boolean;
  media: Media; series: Media | null; logo?: string; time: number; duration: number;
  formatTime: (seconds: number) => string; resume: () => void; close: () => void;
  next?: () => void; ended: boolean;
}) {
  const navigate = useNavigate();
  const reduced = useReducedMotion();
  const [feed, setFeed] = useState<PauseFeed | null>(() => peekPauseFeed());
  // Fade in a frame after mounting, so the browser animates it.
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    if (!open) { setVisible(false); return; }
    const id = requestAnimationFrame(() => requestAnimationFrame(() => setVisible(true)));
    return () => cancelAnimationFrame(id);
  }, [open]);
  const [index, setIndex] = useState(0);
  const [prev, setPrev] = useState(-1);
  const [seen, setSeen] = useState<Set<number>>(() => new Set([0, 1]));
  const [hold, setHold] = useState(false);
  const [tab, setTab] = useState("latest");
  const swipe = useRef<{ x: number; y: number } | null>(null);
  const swiped = useRef(false);

  const episode = media.type === "episode";
  const title = series?.title || media.title;
  const year = series?.year || media.year;
  const rating = series?.rating || media.rating;
  const genre = series?.genre_names?.[0] || media.genre_names?.[0];
  const description = media.description || media.long_desc || media.short_desc || series?.description;
  const poster = series?.tmdb_poster_url || (series?.poster_path && getApiUrl() + "/api/" + series.poster_path)
    || media.poster_url || media.tmdb_poster_url || getApiUrl() + "/api/posters/" + media.id;
  const ownBackdrop = series?.tmdb_backdrop_url || media.tmdb_backdrop_url || getApiUrl() + "/api/backdrops/" + media.id;

  useEffect(() => {
    let live = true;
    void loadPauseFeed().then(f => { if (live) setFeed(f); });
    return () => { live = false; };
  }, []);

  // The title that is playing is never offered again.
  const playing = useCallback((it: PauseItem) => {
    const ids = [media.id, series?.id, media.series_id].filter(Boolean).map(String);
    const last = it.href.split("?")[0].split("/").pop() || "";
    return (it.source !== "tmdb" && ids.includes(last)) ||
      (!!it.tmdb_id && (it.tmdb_id === media.tmdb_id || (!!series?.tmdb_id && it.tmdb_id === series.tmdb_id)));
  }, [media.id, media.series_id, media.tmdb_id, series?.id, series?.tmdb_id]);

  const slides = useMemo(() => (feed?.slides || []).filter(s => !playing(s)), [feed, playing]);
  const rows = useMemo(() => (feed?.rows || []).map(r => ({ ...r, items: r.items.filter(i => !playing(i)) })).filter(r => r.items.length), [feed, playing]);
  const row = rows.find(r => r.id === tab) || rows[0];
  const slide = slides.length ? slides[index % slides.length] : null;

  const go = useCallback((to: number) => {
    if (!slides.length) return;
    const i = (to + slides.length) % slides.length;
    setPrev(index);
    setIndex(i);
    setSeen(was => new Set(was).add(i).add((i + 1) % slides.length));
  }, [slides.length, index]);

  // Decode the next backdrop before its turn, so every fade is smooth.
  useEffect(() => {
    if (slides.length < 2) return;
    const next = slides[(index + 1) % slides.length];
    const img = new Image();
    img.src = pauseArt(next.backdrop, "backdrop");
    if (next.logo) new Image().src = pauseArt(next.logo, "logo");
  }, [index, slides]);

  const openTitle = async (it: PauseItem) => {
    if (media.id && duration > 0) await updatePlaybackProgress(media.id, time, duration).catch(() => {});
    close();
    navigate.push(it.href);
  };

  const slideMs = reduced ? SLIDE_MS_REDUCED : SLIDE_MS;
  const still = hold || !open;
  // The slider waits while a mouse is over the cards or the slide, or the
  // keyboard is in them (a tap on a phone doesn't stop it).
  const holdProps = {
    onPointerEnter: (e: React.PointerEvent) => { if (e.pointerType === "mouse") setHold(true); },
    onPointerLeave: (e: React.PointerEvent) => { if (e.pointerType === "mouse") setHold(false); },
    onFocus: (e: React.FocusEvent) => { if ((e.target as Element).matches(":focus-visible")) setHold(true); },
    onBlur: () => setHold(false),
  };
  const keep = "[data-pause-keep], button, a";

  return (
    <section aria-label={ended ? "Playback ended" : "Playback paused"} data-pause-screen="" aria-hidden={!open} inert={!open}
      className={`absolute inset-0 z-40 cursor-default overflow-hidden bg-black text-white transition-opacity ease-out will-change-[opacity] ${visible ? "opacity-100" : "pointer-events-none opacity-0"}`}
      style={{ transitionDuration: reduced ? "150ms" : visible ? "400ms" : "350ms" }}
      onPointerDown={e => { swipe.current = { x: e.clientX, y: e.clientY }; swiped.current = false; }}
      onPointerUp={e => {
        const s = swipe.current;
        swipe.current = null;
        if (!s || (e.target as Element).closest("[data-pause-scroll]")) return;
        const dx = e.clientX - s.x, dy = e.clientY - s.y;
        if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.4) {
          swiped.current = true;
          go(index + (dx < 0 ? 1 : -1));
        }
      }}
      onClick={event => {
        if (swiped.current) { swiped.current = false; return; }
        if (!(event.target as Element).closest(keep)) resume();
      }}>
      <style>{`
        @keyframes hfx-pause-fill { from { transform: scaleX(0) } to { transform: scaleX(1) } }
        @keyframes hfx-pause-drift { from { transform: scale(1.09) translate3d(1.2%, 0.6%, 0) } to { transform: scale(1) translate3d(0, 0, 0) } }
        @keyframes hfx-pause-rise { from { opacity: 0; transform: translateY(14px) } to { opacity: 1; transform: none } }
        [data-pause-screen] .hfx-noscroll { scrollbar-width: none; -ms-overflow-style: none; }
        [data-pause-screen] .hfx-noscroll::-webkit-scrollbar { display: none; width: 0; height: 0; }
        @keyframes hfx-pause-dot { 0%,100% { opacity: 1 } 50% { opacity: .25 } }
      `}</style>

      {/* The slider: full-screen backdrops that fade into each other. */}
      <div aria-hidden className="absolute inset-0">
        {slides.length === 0 && (
          <img src={ownBackdrop} alt="" className="absolute inset-0 size-full object-cover opacity-60"
            onError={e => { e.currentTarget.style.display = "none"; }} />
        )}
        {slides.map((s, i) => seen.has(i) && (
          <div key={s.key} className={`absolute inset-0 transition-opacity ease-in-out ${i === index ? "opacity-100" : "opacity-0"}`}
            style={{ transitionDuration: reduced ? "500ms" : "1400ms" }}>
            <img src={pauseArt(s.backdrop, "backdrop")} alt="" decoding="async"
              className="size-full object-cover object-[center_25%]"
              style={!reduced && (i === index || i === prev) ? { animation: `hfx-pause-drift ${slideMs + 1600}ms ease-out both`, animationPlayState: open ? "running" : "paused" } : undefined}
              onError={e => { e.currentTarget.style.visibility = "hidden"; }} />
          </div>
        ))}
        <div className="absolute inset-0 bg-gradient-to-r from-black/90 via-black/45 to-black/10" />
        <div className="absolute inset-x-0 bottom-0 h-[72%] bg-gradient-to-t from-black via-black/75 to-transparent" />
        <div className="absolute inset-x-0 top-0 h-32 bg-gradient-to-b from-black/80 to-transparent" />
      </div>

      <div className="hfx-noscroll relative z-10 flex h-full flex-col overflow-y-auto overflow-x-hidden"
        style={{
          paddingTop: "max(10px, env(safe-area-inset-top))",
          paddingBottom: "max(12px, env(safe-area-inset-bottom))",
          paddingLeft: "max(4vw, env(safe-area-inset-left), 14px)",
          paddingRight: "max(4vw, env(safe-area-inset-right), 14px)",
        }}>
        {/* Top bar */}
        <div className="flex shrink-0 items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-3">
            <span className="inline-flex items-center gap-2 rounded-full bg-white/10 px-3 py-1.5 text-[11px] font-bold uppercase tracking-[0.2em] ring-1 ring-white/15">
              <span className="size-2 rounded-full bg-red-500" style={reduced ? undefined : { animation: "hfx-pause-dot 1.6s ease-in-out infinite" }} />
              {ended ? "Finished" : "Paused"}
            </span>
            {duration > 0 && Number.isFinite(duration) && !ended && (
              <span className="hidden truncate text-xs tabular-nums text-white/70 sm:inline">{formatTime(time)} of {formatTime(duration)}</span>
            )}
          </div>
          <button type="button" aria-label="Close player" className={glass} onClick={close}><X /></button>
        </div>

        {/* The paused title, and the slide's title on wide screens */}
        <div className="flex min-h-0 flex-1 flex-col justify-center gap-5 py-3 lg:flex-row lg:items-center lg:justify-between lg:gap-10 [@media(max-height:500px)]:flex-row [@media(max-height:500px)]:items-center [@media(max-height:500px)]:justify-between [@media(max-height:500px)]:gap-6 [@media(max-height:500px)]:py-1">
          <div className="flex min-w-0 max-w-2xl items-end gap-4 md:gap-6 [@media(max-height:500px)]:items-center [@media(max-height:500px)]:gap-3">
            <button type="button" aria-label="Resume from poster" onClick={resume}
              className="group relative hidden shrink-0 overflow-hidden rounded-xl shadow-2xl ring-1 ring-white/25 min-[360px]:block">
              <img src={poster} alt="" className="aspect-[2/3] w-[clamp(56px,min(13vw,20vh),190px)] object-cover"
                onError={e => { e.currentTarget.parentElement?.setAttribute("hidden", ""); }} />
              <span className="absolute inset-0 grid place-items-center bg-black/40 opacity-0 transition group-hover:opacity-100 group-focus-visible:opacity-100">
                <Play className="size-8 fill-current" />
              </span>
            </button>
            <div className="flex min-w-0 flex-1 flex-col gap-2 md:gap-3 [@media(max-height:500px)]:gap-1.5">
              <span className="text-[11px] font-semibold uppercase tracking-[0.18em] text-white/60">{ended ? "You finished" : "You're watching"}</span>
              <TitleArt as="h2" title={title} logo={logo || ""}
                className="max-h-[clamp(36px,7vh,96px)] max-w-[min(70vw,420px)] md:max-h-[clamp(48px,10vh,110px)] [@media(max-height:500px)]:max-h-[40px]"
                textClass="text-[clamp(22px,4.2vw,44px)] font-bold [@media(max-height:500px)]:text-xl" />
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm font-medium text-white/85">
                {!!year && <span>{year}</span>}
                {episode && <span>S{media.season_number} E{media.episode_number}</span>}
                {!!rating && <span className="text-amber-300">★ {rating.toFixed(1)}</span>}
                {genre && <span className="break-words">{genre}</span>}
              </div>
              {episode && media.episode_title && media.episode_title !== title &&
                <p className="line-clamp-1 text-sm font-semibold md:text-base">{media.episode_title}</p>}
              {description && <p className="hidden break-words text-sm leading-relaxed text-white/70 md:line-clamp-2 [@media(max-height:700px)]:!hidden">{description}</p>}
              {duration > 0 && Number.isFinite(duration) && (
                <div className="flex items-center gap-3 text-xs tabular-nums text-white/80">
                  <div className="h-1 max-w-md flex-1 overflow-hidden rounded-full bg-white/25">
                    <div className="h-full rounded-full bg-red-500" style={{ width: Math.min(time / duration * 100, 100) + "%" }} />
                  </div>
                  <span>{formatTime(Math.max(duration - time, 0))} left</span>
                </div>
              )}
              <div className="flex flex-wrap items-center gap-2.5 pt-1">
                <button type="button" className="inline-flex h-11 items-center justify-center gap-2 rounded-full bg-white px-6 font-semibold text-black transition hover:bg-white/85 focus-visible:outline-none focus-visible:ring-4 focus-visible:ring-white/40" onClick={resume}>
                  <Play className="size-5 fill-current" />{ended ? "Replay" : "Resume"}
                </button>
                {next && <button type="button" className={glass} aria-label="Next episode" title="Next episode" onClick={next}><SkipForward /></button>}
              </div>
            </div>
          </div>

          {slide && (
            <div key={slide.key} data-pause-keep="" aria-roledescription="slide" aria-label={`${slide.badge.toLowerCase()}: ${slide.title}`}
              className="flex min-w-0 max-w-xl flex-col items-start gap-2 lg:items-end lg:text-right [@media(max-height:500px)]:max-w-[42%] [@media(max-height:500px)]:items-end [@media(max-height:500px)]:text-right"
              style={reduced ? undefined : { animation: "hfx-pause-rise 700ms ease-out both" }}
              {...holdProps}>
              <div className="flex flex-wrap items-center gap-2 lg:justify-end">
                <Badge item={slide} />
                {slide.source_label && <span className="rounded border border-white/40 px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-[0.12em] text-white/90">{slide.source_label}</span>}
                {slide.note && <span className="text-xs font-medium text-white/75">{slide.note}</span>}
              </div>
              <button type="button" onClick={() => void openTitle(slide)} aria-label={`Open ${slide.title}`}
                className="flex max-w-full flex-col items-start rounded-md text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white lg:items-end lg:text-right">
                <TitleArt title={slide.title} logo={pauseArt(slide.logo, "logo")} className="max-h-[clamp(44px,11vh,120px)] max-w-[min(80vw,420px)] lg:object-right [@media(max-height:500px)]:max-h-[56px] [@media(max-height:500px)]:max-w-full"
                  textClass="text-[clamp(22px,3.4vw,40px)] [@media(max-height:500px)]:text-lg" />
              </button>
              <div className="flex flex-wrap items-center gap-x-2.5 text-xs font-medium text-white/75 md:text-sm lg:justify-end [@media(max-height:700px)]:max-lg:hidden [@media(max-height:500px)]:hidden">
                {meta(slide).map(m => <span key={m}>{m}</span>)}
                {!!slide.rating && slide.rating >= 1 && <span className="text-amber-300">★ {slide.rating.toFixed(1)}</span>}
              </div>
              {slide.overview && <p className="hidden max-w-lg text-sm leading-relaxed text-white/70 lg:line-clamp-2 [@media(max-height:760px)]:!hidden">{slide.overview}</p>}
              <button type="button" onClick={() => void openTitle(slide)}
                className="mt-1 inline-flex h-9 items-center gap-1 rounded-full bg-white/15 px-4 text-sm font-semibold ring-1 ring-white/25 transition-colors hover:bg-white/25 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white [@media(max-height:700px)]:max-lg:hidden [@media(max-height:500px)]:hidden">
                {slide.source === "tmdb" ? "More info" : "Watch next"}<ChevronRight className="size-4" />
              </button>
            </div>
          )}
        </div>

        {/* Slide indicators, the rows, and the cards */}
        {(slides.length > 1 || row) && (
          <div data-pause-keep="" className="shrink-0" {...holdProps}>
            <div className="mb-2 flex items-center justify-between gap-4">
              {rows.length > 1 ? (
                <div role="tablist" aria-label="New titles" data-pause-scroll=""
                  className="hfx-noscroll flex min-w-0 gap-1.5 overflow-x-auto overflow-y-hidden [@media(max-height:500px)]:hidden">
                  {rows.map(r => (
                    <button key={r.id} type="button" role="tab" aria-selected={row?.id === r.id} onClick={() => setTab(r.id)}
                      className={`shrink-0 rounded-full px-3 py-1.5 text-xs font-semibold transition md:text-sm ${row?.id === r.id ? "bg-white text-black" : "bg-white/10 text-white/85 ring-1 ring-white/15 hover:bg-white/20"}`}>
                      {r.title}
                    </button>
                  ))}
                </div>
              ) : <h3 className="text-sm font-semibold md:text-base [@media(max-height:500px)]:hidden">{row?.title}</h3>}
              {slides.length > 1 && (
                <div className="ml-auto flex shrink-0 items-center gap-1.5" aria-label="Slides">
                  {slides.map((s, i) => (
                    <button key={s.key} type="button" aria-label={`Show ${s.title} (${i + 1} of ${slides.length})`} aria-current={i === index}
                      onClick={() => go(i)} className="group py-2">
                      <span className={`relative block h-1 overflow-hidden rounded-full bg-white/30 transition-all ${i === index ? "w-8 md:w-10" : "w-2.5 group-hover:bg-white/60"}`}>
                        {i === index && (
                          <span key={index} className="absolute inset-0 origin-left rounded-full bg-white"
                            style={{ animation: `hfx-pause-fill ${slideMs}ms linear forwards`, animationPlayState: still ? "paused" : "running" }}
                            onAnimationEnd={() => go(index + 1)} />
                        )}
                      </span>
                    </button>
                  ))}
                </div>
              )}
            </div>
            {row && (
              <div data-pause-scroll="" role="tabpanel" aria-label={row.title}
                className="hfx-noscroll -mx-1 flex snap-x gap-2.5 overflow-x-auto overflow-y-hidden overscroll-x-contain px-1 pb-2 pt-2 md:gap-3 [@media(max-height:360px)]:hidden">
                {row.items.map(it => (
                  <button type="button" key={row.id + it.key} aria-label={`${it.title}, ${it.badge.toLowerCase()}`} onClick={() => void openTitle(it)}
                    className={`group relative aspect-[2/3] w-[clamp(84px,24vw,104px)] shrink-0 snap-start overflow-hidden rounded-lg bg-white/10 text-left ring-1 transition duration-300 hover:-translate-y-1 hover:ring-white/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white sm:w-[clamp(96px,13vw,150px)] lg:w-[min(9.5vw,17vh)] [@media(max-height:500px)]:w-[min(18vh,76px)] ${slide?.key === it.key ? "ring-white/80" : "ring-white/10"}`}>
                    <img alt="" loading="lazy" decoding="async" src={pauseArt(it.poster, "poster")}
                      className="size-full object-cover transition-transform duration-500 group-hover:scale-105"
                      onError={e => { e.currentTarget.style.visibility = "hidden"; }} />
                    <span className="absolute left-1.5 top-1.5"><Badge item={it} small /></span>
                    <span className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black via-black/70 to-transparent px-2 pb-1.5 pt-8">
                      <span className="line-clamp-2 text-xs font-semibold leading-tight text-white">{it.title}</span>
                      {it.note && <span className="mt-0.5 line-clamp-1 text-[10px] text-white/65">{it.note}</span>}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </section>
  );
}
