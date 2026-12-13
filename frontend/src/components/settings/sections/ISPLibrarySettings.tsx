"use client";

import { useState, useEffect } from "react";
import { Button } from "../ui";

export type Visibility = {
  published: boolean; home: boolean; search: boolean; recommendations: boolean;
  tv: boolean; prefer_local: boolean; daily: boolean; enrich: boolean;
};

export default function ISPLibrarySettings({ value, automatic, save, source, ispOnly }: {
  source: number; ispOnly: boolean; value: Visibility; automatic: boolean; save: (v: Visibility) => void;
}) {
  const [draft,set] = useState<Visibility>(value);
  const [status,setStatus] = useState<{ configured: boolean; health_at: number; failures: number; offline: boolean; metadata: {checked: number; matched: number} }>();
  useEffect(() => {
    const controller = new AbortController();
    const refresh = async () => {
      try {
        const response = await fetch("/api/admin/external/" + source + "/discovery", {cache:"no-store", signal:controller.signal});
        if (response.ok && !controller.signal.aborted) setStatus(await response.json());
      } catch { /* retain the last successful status */ }
    };
    void refresh();
    const timer = setInterval(refresh, 30000);
    return () => {controller.abort();clearInterval(timer);};
  }, [source,value.enrich,value.published]);
  const options: [keyof Visibility,string][] = [
    ["published","Show in HomeFlix"],["home","Home screen"],["search","Global search"],
    ["recommendations","Personalized and top-rated recommendations"],["prefer_local","Prefer matching local versions"],
    ["tv","Include in TV feed"],
  ];
  if (automatic) options.push(["daily","Refresh the catalog daily"]);
  if (!ispOnly) options.push(["enrich","Automatically match titles with TMDB"]);
  return <section className="space-y-3 rounded-xl border border-white/10 p-4">
    <h4 className="font-semibold">Library visibility</h4>
    <p className="text-xs text-white/65">Publishing lets anyone who can reach HomeFlix browse and stream this server without the Settings PIN. Local media stays separate.</p>
    <div className="grid gap-3 sm:grid-cols-2">
      {options.map(([key,label])=><label key={key} className="flex items-center gap-2">
        <input type="checkbox" checked={!!draft[key]} disabled={key==="enrich" ? !status?.configured && !draft.enrich : !draft.published && key!=="published" && key!=="daily"}
          onChange={e=>set({...draft,...(key==="published" && e.target.checked && !value.published ?
            {home:true,search:true,prefer_local:true,recommendations:true} : {}),[key]:e.target.checked})} />
        {label}
      </label>)}
    </div>
    <div className="space-y-1 text-xs text-white/70" aria-live="polite">
      {automatic && value.published && <p>Server · {status?.health_at ? (status.offline ? "Offline · hidden from feeds" : status.failures ? "Retrying" : "Online") + " · " + new Date(status.health_at*1000).toLocaleString() : "Waiting for the first check"}</p>}
      {ispOnly ? <p>ISP only mode disables TMDB matching.</p> : status && !status.configured ? <p>Configure TMDB_API_KEY on the server to enable matching.</p> :
        <p>Matching sends title searches or IDs to TMDB and stores metadata in the separate ISP catalog. Ambiguous matches are skipped.</p>}
      {value.enrich && status && <p>Enrichment · {status.metadata.checked.toLocaleString()} versions checked · {status.metadata.matched.toLocaleString()} matched</p>}
      {draft.recommendations && <p>HomeFlix uses shared ISP watch history alongside local viewing to suggest titles.</p>}
    </div>
    <div className="flex flex-wrap items-center gap-4">
      <Button variant="primary" disabled={JSON.stringify(draft)===JSON.stringify(value)} onClick={()=>save(draft)}>Save visibility</Button>
      {value.published && <a href="/isp" className="underline">Open ISP library</a>}
    </div>
  </section>;
}
