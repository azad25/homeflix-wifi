export const sizes = { Small: 0.04, Medium: 0.048, Large: 0.058 };
export type Size = keyof typeof sizes;

export type Preferences = { enabled: boolean; size: Size; label: string };

export function readPreferences(raw: string | null): Preferences {
  let saved;
  try { saved = JSON.parse(raw || "{}"); } catch { /* Ignore invalid storage. */ }
  return {
    enabled: saved?.enabled !== false,
    size: typeof saved?.size === "string" && Object.hasOwn(sizes, saved.size) ? saved.size : "Medium",
    label: typeof saved?.label === "string" ? saved.label : "",
  };
}

export function chooseTrack<T extends { label: string; language: string }>(
  tracks: T[], prefs: Preferences,
): T | undefined {
  if (!prefs.enabled) return undefined;
  const language = prefs.label.replace(/ \d+$/, "");
  return tracks.find(t => t.label === prefs.label)
    ?? tracks.find(t => t.language === language)
    ?? tracks.find(t => t.language === "English")
    ?? tracks[0];
}

const names = new Intl.DisplayNames(["en"], { type: "language", fallback: "none" });
const aliases: Record<string, string> = {
  fre: "fr", ger: "de", dut: "nl", chi: "zh", per: "fa", cze: "cs",
  gre: "el", rum: "ro", may: "ms", eng: "en", hin: "hi",
};

function languageName(raw: string) {
  const value = raw.trim().toLowerCase();
  const code = value.split(/[-_ .(]/)[0];
  if (/^(bn|ben|bengali|bangla|বাংলা)$/.test(code)) return null;
  // Never use a title, filename or arbitrary API string as the display label.
  if (/^[a-z]{2,3}$/.test(code) && code !== "und") {
    return names.of(aliases[code] ?? code) || "Unknown";
  }
  return commonNames.get(value) || "Unknown";
}

const commonNames = new Map<string, string>();
for (const code of "en es fr de it pt ru ja ko zh ar hi nl pl tr sv da fi no cs el he th vi id ms hu ro uk fa ur ta te ml mr pa gu kn ne si tl fil ca bg hr sr sk sl et lv lt is sq sw my af".split(" ")) {
  const name = names.of(code);
  if (name) commonNames.set(name.toLowerCase(), name);
}

export function labelTracks<T extends { language?: string }>(tracks: T[]) {
  const counts = new Map<string, number>();
  return tracks.flatMap(track => {
    const language = languageName(track.language || "");
    if (!language) return [];
    const number = (counts.get(language) || 0) + 1;
    counts.set(language, number);
    return [{ ...track, language, label: number === 1 ? language : language + " " + number }];
  });
}

const entities: Record<string, string> = {
  amp: "&", lt: "<", gt: ">", nbsp: " ", quot: '"', apos: "'", lrm: "", rlm: "",
};

export function cleanCue(text: string) {
  return text.replace(/&(#x[\da-f]+|#\d+|\w+);/gi, (match, key: string) => {
    if (!key.startsWith("#")) return entities[key.toLowerCase()] ?? match;
    const n = Number(key.slice(1).replace(/^x/i, "0x"));
    return n <= 0x10ffff ? String.fromCodePoint(n) : "";
  }).replace(/<br\s*\/?\s*>/gi, "\n")
    .replace(/<\/?[a-z!][^>]*>|<[\d:.]+>|\{[^{}]*\\[^{}]*\}/gi, "")
    .replace(/\\[nN]/g, "\n").replace(/\\h/g, " ")
    .split(/\r?\n/).map(line => line.trim()).filter(Boolean).join("\n");
}

function seconds(stamp: string) {
  return stamp.replace(",", ".").split(":").reduce((n, part) => n * 60 + Number(part), 0);
}

export function parseSubtitles(source: string) {
  const cues: { start: number; end: number; text: string; latestEnd: number }[] = [];
  function add(from: string, to: string, body: string) {
    const start = seconds(from), end = seconds(to), text = cleanCue(body);
    if (text && start >= 0 && Number.isFinite(end) && end > start)
      cues.push({ start, end, text, latestEnd: end });
  }
  const input = source.replace(/^\uFEFF/, "").replace(/\r\n?/g, "\n");
  if (/^\[Events\]/im.test(input)) {
    for (const line of input.split("\n")) {
      if (!/^Dialogue:/i.test(line)) continue;
      const fields = line.split(",");
      if (fields.length >= 10) add(fields[1], fields[2], fields.slice(9).join(","));
    }
  } else {
    for (const block of input.split(/\n[ \t]*\n+/)) {
      if (/^NOTE(?:\s|$)/.test(block.trim())) continue;
      const match = /^[ \t]*([\d:.,]+)[ \t]*-->[ \t]*([\d:.,]+).*\n([\s\S]*)/m.exec(block);
      if (match) add(match[1], match[2], match[3]);
    }
  }
  cues.sort((a, b) => a.start - b.start);
  let latest = 0;
  for (const cue of cues) cue.latestEnd = latest = Math.max(latest, cue.end);
  return cues;
}

export function activeText(cues: ReturnType<typeof parseSubtitles>, time: number) {
  let lo = 0, hi = cues.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (cues[mid].start <= time) lo = mid + 1;
    else hi = mid;
  }
  const lines = [];
  for (let i = lo - 1; i >= 0 && cues[i].latestEnd > time; i--)
    if (time < cues[i].end) lines.push(cues[i].text);
  return lines.reverse().join("\n");
}
