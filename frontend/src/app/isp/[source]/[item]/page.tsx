"use client";

import { RelatedStreams } from "@/components/isp/ISPShelf";
import StreamPreview, { usePreviewSound, TrailerLink, useTrailer } from "@/components/isp/ISPTrailer";
import { useEffect, useRef, useState } from "react";
import { useParams, useRouter } from "next/navigation";
import { ArrowLeft, Check, Play, Plus, Tv } from "lucide-react";
import Navbar from "@/components/Navbar";
import VideoPlayer from "@/components/VideoPlayer";
import ExternalPlayer from "@/components/settings/sections/ExternalPlayer";
import { getApiUrl } from "@/lib/api";
import { activity, ispData, ispItem, type ISPDetails, type ISPTitle } from "@/lib/ispLibrary";
import type { Media } from "@/types/media";

const selectStyle = "max-w-full rounded-xl border border-white/15 bg-zinc-900 px-4 py-3 text-sm";
function score(item: ISPTitle) {
  const q = item.quality?.toLowerCase() ?? "";
  return (q.includes("4k") ? 2160 : Number(q.match(/2160|1440|1080|720|576|480|360/)?.[0]) || 0) * 10 + (item.format === "mp4" ? 1 : 0);
}

function Stream({ item, preview, close, progress }: {
  item: ISPTitle; preview: boolean; close: () => void; progress: (position: number, duration: number) => void;
}) {
  const root = ispItem(item);
  const [playback] = useState(() => ({
    url: root + "/stream",
    caption: async (track: number) => {
      const lang = item.exact_subtitles?.[track - (item.captions?.length ?? 0)];
      const query = lang ? "exact=" + encodeURIComponent(lang) : "track=" + track;
      const r = await fetch(root + "/subtitles?" + query, { cache:"no-store" });
      if (lang && r.status === 404) throw new Error(item.auto_subtitles ? "No subtitles found for this title." : "No exact match for this release.");
      if (lang && r.status === 429) throw new Error("Subtitles are busy right now. Try again in a moment.");
      if (lang && r.status === 504) throw new Error("Finding subtitles took too long. Try again.");
      if (!r.ok) throw new Error("Subtitle unavailable");
      return r.blob();
    },
  }));
  const captions = [...(item.captions || []), ...(item.exact_subtitles || [])].map(language => ({language, path:""}));
  return <ExternalPlayer selection={{item:{...item,path:"",captions},preview}} playback={playback} exactStart={item.captions?.length ?? 0} autoSubs={!!item.auto_subtitles}
    onClose={close} startAt={item.position} onProgress={progress} />;
}

function Details({ data, requested }: {data: ISPDetails; requested: number}) {
  const {versions, local, prefer_local} = data;
  const first = versions.find(v => v.id === requested) || versions[0];
  const [pick,setPick] = useState(first);
  const [version,setVersion] = useState(first.position > 0 ? String(first.id) : "");
  const [playing,setPlaying] = useState<"preview"|"full"|null>(null);
  const [localMedia,setLocal] = useState<Media | null>(null);
  const [notice,setNotice] = useState("");
  const [saving,setSaving] = useState(false);
  const [saved,setSaved] = useState(versions.some(i=>i.saved));
  const [progress,setProgress] = useState<Record<number,number>>({});
  const box = useRef<HTMLDivElement>(null);
  const tv = first.episode != null;
  const seasons = Array.from(new Set(versions.map(v=>v.season)));
  const episodes = Array.from(new Set(versions.filter(v=>v.season===pick.season).map(v=>v.episode)));
  const group = versions.filter(v=>v.season===pick.season && v.episode===pick.episode).sort((a,b)=>score(b)-score(a));
  const localOptions = (local||[]).filter(v=>!tv || (v.season===pick.season && v.episode===pick.episode));
  const selected = version || (prefer_local && localOptions.length ? "local-"+localOptions[0].id : String(group[0].id));
  const item = group.find(v=>String(v.id)===selected) || group[0];
  const logo = item.logo || versions.find(v => v.logo)?.logo;
  const [loadedLogo, setLoadedLogo] = useState<string>();
  const previewSound = usePreviewSound();
  const trailer = useTrailer(item.trailer || versions.find(v => v.trailer)?.trailer, item.trailer_match, tv);
  const position = progress[item.id] ?? item.position;
  const isLocal = selected.startsWith("local-");
  const savedItem = versions.find(v=>v.saved) || versions.reduce((a,b)=>a.id<b.id?a:b);
  const label = [item.year || "",tv ? "S"+item.season+" · E"+item.episode : "Movie",item.runtime && item.runtime+" min",item.rating && "★ "+item.rating.toFixed(1),item.release_date].filter(Boolean).join("  ·  ");
  function choose(next: ISPTitle) {
    setPlaying(null); setPick(next); setVersion(""); setNotice("");
  }
  async function toggle() {
    setSaving(true);
    try { await activity(savedItem,{saved:!saved}); setSaved(!saved); setNotice(""); }
    catch { setNotice("Could not update My List."); }
    finally { setSaving(false); }
  }
  async function play(preview: boolean) {
    setNotice("");
    if (!preview && isLocal) {
      try {
        const r = await fetch(getApiUrl()+"/api/media/"+selected.slice(6));
        if (!r.ok) throw new Error();
        setLocal(await r.json());
      } catch {setNotice("Local copy unavailable. Select an ISP version to stream.");}
      return;
    }
    setPlaying(preview ? "preview" : "full");
    requestAnimationFrame(()=>box.current?.scrollIntoView({block:"center"}));
  }
  return <main className="relative min-h-screen overflow-hidden bg-black pb-20 text-white">
    {(item.banner||item.poster) && <div aria-hidden className="absolute inset-x-0 top-0 h-[80vh] bg-cover bg-center opacity-40" style={{backgroundImage:'url("'+(item.banner||item.poster)+'")'}} />}
    {!playing && !localMedia && <div data-hfx-hero="" className="pointer-events-none absolute inset-x-0 top-0 h-[80vh]">
      <StreamPreview hero trailer={trailer} src={ispItem(item) + "/stream"} {...previewSound.props} />
    </div>}
    <div className="absolute inset-0 bg-gradient-to-t from-black via-black/85 to-black/25" />
    <section className="tv-gutter relative mx-auto max-w-7xl pt-28">
      <a href="/isp" className="inline-flex items-center gap-2 text-sm font-medium text-white/80"><ArrowLeft size={16}/> Streaming Library</a>
      <div className="mt-10 flex flex-col gap-7 sm:flex-row sm:items-end">
        {item.poster && <img alt="" src={item.poster} className="w-36 rounded-2xl shadow-2xl sm:w-52" />}
        <div className="min-w-0 flex-1 space-y-4">
          <p className="flex items-center gap-2 text-sm text-white/75"><Tv size={16}/>Stream on demand</p>
          <h1 className="relative text-4xl font-bold tracking-tight sm:text-6xl">
            <span className={logo && loadedLogo === logo ? "sr-only" : undefined}>{item.title}</span>
            {logo && <img key={logo} src={logo} alt="" decoding="async"
              onLoad={() => setLoadedLogo(logo)}
              onError={() => setLoadedLogo(undefined)}
              className={`max-h-24 max-w-full object-contain object-left drop-shadow-lg sm:max-h-32 sm:max-w-[min(100%,26rem)] ${loadedLogo === logo ? "block" : "absolute left-0 top-0 invisible"}`} />}
          </h1>
          <p className="text-sm text-white/75">{label}</p>
          {([["Genre","genre",item.genres],["Language","language",item.language],["Cast","actor",item.actors],["Director","director",item.directors]] as const).map(([label,key,values]) => values && (
            <div key={key} className="flex flex-wrap gap-2 text-sm">
              <span className="text-white/60">{label}</span>
              {values.split(/[,·|]/).map(v=>v.trim()).filter(Boolean).map((v,i)=><a className="underline decoration-white/30 underline-offset-4 hover:decoration-white" key={i} href={"/isp?"+key+"="+encodeURIComponent(v)}>{v}</a>)}
            </div>
          ))}
          {item.description && <p className="max-w-3xl text-base leading-relaxed text-white/85">{item.description}</p>}
          <div className="flex flex-wrap gap-3">
            {tv && <>
              <select aria-label="Season" className={selectStyle} value={pick.season} onChange={e=>choose(versions.find(v=>v.season===Number(e.target.value))!)}>
                {seasons.map(n=><option key={n} value={n}>Season {n}</option>)}
              </select>
              <select aria-label="Episode" className={selectStyle} value={pick.episode} onChange={e=>choose(versions.find(v=>v.season===pick.season && v.episode===Number(e.target.value))!)}>
                {episodes.map(n=><option key={n} value={n}>Episode {n}</option>)}
              </select>
            </>}
            <select aria-label="Playback source" className={selectStyle} value={selected} onChange={e=>{setPlaying(null);setVersion(e.target.value);}}>
              {localOptions.map((v,i)=><option key={v.id} value={"local-"+v.id}>Local copy {i+1}</option>)}
              {group.map((v,i)=><option key={v.id} value={v.id}>Stream · {v.quality||"Original"} {v.format?.toUpperCase()} {group.length>1?"· "+(i+1):""}</option>)}
            </select>
          </div>
          <div className="flex flex-wrap gap-3">
            <button className="tv-btn tv-btn-primary" onClick={()=>play(false)}><Play size={17} fill="currentColor"/>{!isLocal && position>0?"Resume":"Play"}</button>
            <button className="tv-btn tv-btn-secondary" onClick={()=>play(true)}>Preview</button>
            <TrailerLink id={trailer}/>{previewSound.button}
            <button disabled={saving} className="tv-btn tv-btn-secondary" onClick={toggle}>{saved?<Check size={17}/>:<Plus size={17}/>} {saved?"In My List":"My List"}</button>
          </div>
          {notice && <p role="alert" className="text-amber-200">{notice}</p>}
        </div>
      </div>
      <div ref={box} className="mt-8">
        {playing && <Stream key={item.id+playing} item={{...item,position}} preview={playing==="preview"} close={()=>setPlaying(null)}
          progress={(seconds,duration)=>{
            setProgress(prev=>({...prev,[item.id]:seconds>=duration*.95?0:seconds}));
            void activity(item,{position:seconds,duration}).catch(()=>setNotice("Could not save playback progress."));
          }} />}
      </div>
      {tv && <div className="mt-8 space-y-3">
        <h2 className="tv-shelf-title">Season {pick.season}</h2>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6">{episodes.map(n=>{
          const v=versions.find(v=>v.season===pick.season && v.episode===n)!;
          return <button key={n} aria-pressed={n===pick.episode} onClick={()=>choose(v)} className={"rounded-xl p-4 text-left "+(n===pick.episode?"bg-white text-black":"bg-white/10 hover:bg-white/20")}>
            Episode {n}<span className="block text-xs opacity-70">{v.quality} {v.runtime ? "· "+v.runtime+" min":""}</span>
          </button>;
        })}</div>
      </div>}
    </section>
    <RelatedStreams item={item.id} />
    {localMedia && <VideoPlayer media={localMedia} isOpen onClose={()=>setLocal(null)} onPlayNext={setLocal}/>}
  </main>;
}

export default function ISPTitlePage() {
  const params = useParams<{source:string;item:string}>();
  const source = params?.source;
  const item = params?.item;
  const [result,setResult] = useState<ISPDetails|null>();
  const router = useRouter();
  useEffect(()=>{
    setResult(undefined);
    if (source == null || item == null) return;
    const controller=new AbortController();
    if (!/^\d+$/.test(source)||!/^\d+$/.test(item)) {setResult(null);return;}
    ispData<ISPDetails>(source+"/items/"+item,controller.signal)
      .then(data=>{
        if(controller.signal.aborted) return;
        // Old links and bookmarks open the regular HomeFlix page when the title is bridged.
        if(data.href && /^\/(movie|tv-series)\/\d+$/.test(data.href)) {router.replace(data.href); return;}
        setResult(data.versions.length ? data : null);
      })
      .catch(()=>{if(!controller.signal.aborted)setResult(null);});
    return ()=>controller.abort();
  },[source,item,router]);
  return <><Navbar/>{result ? <Details key={source+"-"+item} data={result} requested={Number(item)} /> :
    <p className="tv-gutter pt-32 text-white">{result===undefined?"Loading title…":"This ISP title is unavailable."} <a href="/browse" className="underline">Library</a></p>}</>;
}
