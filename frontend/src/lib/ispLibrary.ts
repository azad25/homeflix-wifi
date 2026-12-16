export type ISPTitle = {
  id: number; source_id: number; provider: string; title: string; year: number;
  season?: number; episode?: number; quality?: string; format?: string;
  rating?: number; genres?: string; description?: string; language?: string;
  actors?: string; directors?: string; release_date?: string; added?: number;
  runtime?: number; poster?: string; banner?: string; captions?: string[]; exact_subtitles?: string[]; auto_subtitles?: boolean;
  saved: boolean; position: number; duration: number; played: number;
  /** Regular HomeFlix page for this title, when the server can bridge it. */
  href?: string; logo?: string; trailer?: string; trailer_match?: number;
};
export type ISPDetails = {
  versions: ISPTitle[];
  local: {id: number; season: number; episode: number}[] | null;
  prefer_local: boolean;
  /** Regular HomeFlix page for this title, when the server can bridge it. */
  href?: string;
};
export type ISPPage = { items: ISPTitle[]; more: boolean };
export type ISPQuery = { surface?: string; kind?: string; q?: string; year?: string;
  actor?: string; director?: string; language?: string; genre?: string; source?: string; sort?: string; rating?: string; page?: string };
export function queryString(params: ISPQuery) {
  const query = new URLSearchParams();
  for (const [k,v] of Object.entries(params)) if (v && v !== "all") query.set(k, v);
  return query.toString();
}
export function ispHref(i: ISPTitle) { return i.href || ispKey(i); }
export function ispKey(i: ISPTitle) { return "/isp/" + i.source_id + "/" + i.id; }
export function ispItem(i: ISPTitle) { return "/api/isp/" + i.source_id + "/items/" + i.id; }
export async function ispData<T>(path: string, signal?: AbortSignal): Promise<T> {
  const timeout = AbortSignal.timeout(15000);
  const r = await fetch("/api/isp/" + path, {
    cache: "no-store", signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
  });
  if (!r.ok) throw new Error("This ISP library is unavailable.");
  return r.json();
}
export async function activity(item: ISPTitle, value: { saved: boolean } | { position: number; duration: number }) {
  const r = await fetch(ispItem(item) + "/activity", {
    method: "PUT", keepalive: true, headers: { "Content-Type": "application/json", "X-HomeFlix-Viewer": "1" },
    body: JSON.stringify(value),
  });
  if (!r.ok) throw new Error("Could not save activity.");
}
