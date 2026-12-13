"use client";

import { Check, LoaderCircle, Plus } from "lucide-react";
import { useEffect, useState } from "react";
import { getApiUrl } from "@/lib/api";

export function virtualId(href: string) {
  const id = Number(href.match(/^\/(?:movie|tv-series)\/(\d+)$/)?.[1]);
  return id >= 1600000002 && id <= 2147483647 ? id : undefined;
}

type Change = { id: number; saved: boolean };
export function SaveTitle({id, compact, initial, onChange}: {
  id: number; compact?: boolean; initial?: boolean; onChange?: (saved: boolean) => void;
}) {
  const [saved, setSaved] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const base = getApiUrl() + "/api/mylist/";
  useEffect(() => {
    const abort = new AbortController();
    const update = (e: Event) => {
      const change = (e as CustomEvent<Change>).detail;
      if (change.id === id) {
        abort.abort();
        setSaved(change.saved);
        setError(false);
        onChange?.(change.saved);
      }
    };
    setSaved(initial);
    setError(false);
    if (initial === undefined) fetch(base + "check/" + id, {signal:abort.signal, cache:"no-store"})
      .then(async res => {
        if (!res.ok) throw Error();
        const state = await res.json();
        if (!abort.signal.aborted) setSaved(Boolean(state.in_list));
      }).catch(() => { if (!abort.signal.aborted) setError(true); });
    window.addEventListener("homeflix-list-change", update);
    return () => { abort.abort(); window.removeEventListener("homeflix-list-change",update); };
  }, [base,id,initial,onChange]);
  async function toggle() {
    setBusy(true);
    try {
      if (saved === undefined) {
        const check = await fetch(base+"check/"+id,{cache:"no-store"});
        if (!check.ok) throw Error();
        setSaved(Boolean((await check.json()).in_list));
        setError(false);
        return;
      }
      const res = await fetch(base + id, {method:saved ? "DELETE" : "POST", headers:{"Content-Type":"application/json"}, body:"{}"});
      if (!res.ok) throw Error();
      window.dispatchEvent(new CustomEvent<Change>("homeflix-list-change",{detail:{id,saved:!saved}}));
    } catch { setError(true); } finally { setBusy(false); }
  }
  const label = error ? "Retry My List" : saved ? "Remove from My List" : "Add to My List";
  return <button type="button" title={label} aria-label={label} aria-pressed={!!saved}
    disabled={busy || (saved===undefined && !error)} onClick={toggle}
    className={`inline-flex shrink-0 items-center justify-center gap-2 rounded-full text-sm font-semibold text-white backdrop-blur-xl transition hover:bg-white/30 disabled:opacity-60 ${error ? "bg-red-800" : "bg-white/15"} ${compact ? "h-10 w-10" : "h-10 px-4"}`}>
    {busy ? <LoaderCircle size={18} className="animate-spin"/> : error ? "!" : saved ? <Check size={18}/> : <Plus size={18}/>}
    {!compact && (error ? "Retry" : saved ? "In My List" : "My List")}
  </button>;
}
