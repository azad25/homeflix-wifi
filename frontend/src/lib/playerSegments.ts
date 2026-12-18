// Skip Intro / Next Episode timing for the web player (docs/SKIP_INTRO.md).
// The TV app follows the same rules (SegmentCue.kt).

export interface Span {
  start: number;
  end: number;
}

export interface Segments {
  intro: Span | null;
  recap: Span | null;
  credits: Span | null;
  /** Something plays after the credits: offer Skip Credits, count down at the very end. */
  after_credits: boolean;
}

export const NO_SEGMENTS: Segments = { intro: null, recap: null, credits: null, after_credits: false };

/** Seconds the Next Episode badge counts down before playing. */
export const NEXT_COUNTDOWN = 10;

export type Cue =
  | { kind: "none" }
  | { kind: "skip"; label: "Skip Intro" | "Skip Recap" | "Skip Credits"; to: number }
  | { kind: "next" };

/** Reads the server's answer; anything odd becomes "no times". */
export function parseSegments(raw: unknown): Segments {
  if (!raw || typeof raw !== "object") return NO_SEGMENTS;
  const r = raw as Record<string, unknown>;
  const span = (v: unknown): Span | null => {
    if (!v || typeof v !== "object") return null;
    const { start, end } = v as Record<string, unknown>;
    return typeof start === "number" && typeof end === "number" && isFinite(start) && isFinite(end) && end > start && start >= 0
      ? { start, end }
      : null;
  };
  return { intro: span(r.intro), recap: span(r.recap), credits: span(r.credits), after_credits: r.after_credits === true };
}

/**
 * What to show at time t of a video of length dur.
 * - Skip Intro / Skip Recap while that part plays (up to 2 s before its end).
 * - Credits that run to the end: the Next Episode badge from the credits on.
 * - A scene after the credits: Skip Credits during them, the badge in the last 10 s.
 * - No credits time: the badge in the last 10 s.
 */
export function cueAt(seg: Segments, t: number, dur: number, opts: { hasNext: boolean; skipButtons: boolean }): Cue {
  if (!(dur > 0) || !(t >= 0)) return { kind: "none" };
  const inside = (s: Span | null) => !!s && t >= s.start && t < s.end - 2;
  if (opts.skipButtons) {
    if (seg.recap && inside(seg.recap)) return { kind: "skip", label: "Skip Recap", to: seg.recap.end };
    if (seg.intro && inside(seg.intro)) return { kind: "skip", label: "Skip Intro", to: seg.intro.end };
  }
  const tail = dur > 60 ? dur - NEXT_COUNTDOWN : Infinity;
  const credits = seg.credits && seg.credits.start < dur ? seg.credits : null;
  if (credits && !seg.after_credits && t >= credits.start && opts.hasNext) return { kind: "next" };
  if (credits && seg.after_credits && opts.skipButtons && inside(credits) && t < tail) {
    return { kind: "skip", label: "Skip Credits", to: credits.end };
  }
  if (opts.hasNext && t >= tail) return { kind: "next" };
  return { kind: "none" };
}
