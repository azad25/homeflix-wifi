"use client";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { SaveTitle, virtualId } from "./SaveTitle";
import { createPortal } from "react-dom";
import { extractYouTubeKey } from "@/lib/youtube";
import StreamPreview, { streamSample, useTrailer } from "./ISPTrailer";
import { getApiUrl } from "@/lib/api";

type Info = {
  title: string; href: string; image?: string | null;
  trailer?: string; match?: number;
  previewId?: number; stream?: string; mediaId?: number; series?: boolean;
};
function Preview({ info }: { info: Info }) {
  const trailer = useTrailer(extractYouTubeKey(info.trailer), info.match, !!info.series);
  const sample = info.stream || streamSample(info.mediaId);
  const id = virtualId(info.href);
  const local = info.previewId ? getApiUrl()+"/api/preview-clips/"+info.previewId : !info.series && info.mediaId && info.mediaId < 1600000000
    ? getApiUrl() + "/api/preview-clips/" + info.mediaId : undefined;
  return <div className="relative"><a href={info.href} className="block">
    <div className="relative aspect-video overflow-hidden bg-cover bg-center" style={info.image ? {backgroundImage: 'url("' + info.image + '")'} : undefined}>
      <StreamPreview trailer={trailer} src={sample || local} clip={!sample}/>
    </div>
    <span className="block truncate pl-5 pr-16 py-4 font-semibold">{info.title}</span>
  </a>{id && <div className="absolute right-3 bottom-2"><SaveTitle id={id} compact/></div>}</div>;
}

// Render outside the horizontal scroller so a magnified card isn't clipped.
export default function StreamHover({children, ...info}: Info & {children: ReactNode}) {
  const anchor = useRef<HTMLDivElement>(null);
  const timer = useRef<number | undefined>(undefined);
  const [box,setBox] = useState<{top:number;left:number;width:number}>();
  const cancel = () => window.clearTimeout(timer.current);
  function leave() {
    cancel();
    timer.current = window.setTimeout(() => setBox(undefined), 140);
  }
  function enter() {
    cancel();
    if (box || !matchMedia("(hover:hover) and (pointer:fine) and (prefers-reduced-motion:no-preference)").matches) return;
    timer.current = window.setTimeout(() => {
      const rect = anchor.current?.getBoundingClientRect();
      if (!rect || innerWidth < 400 || innerHeight < 360) return;
      const width = Math.min(Math.max(460,rect.width*1.12), innerWidth-32, (innerHeight-86)*16/9);
      const height = width*9/16+60;
      window.dispatchEvent(new Event("homeflix-hover-close"));
      setBox({width, left: Math.max(16,Math.min(innerWidth-width-16,rect.left+(rect.width-width)/2)),
        top: Math.max(12,Math.min(innerHeight-height-12,rect.top+(rect.height-height)/2))});
    }, 420);
  }
  useEffect(() => {
    setBox(undefined);
    return () => window.clearTimeout(timer.current);
  }, [info.href]);
  useEffect(() => {
    if (!box) return;
    const close = () => setBox(undefined);
    const escape = (event: KeyboardEvent) => {if (event.key==="Escape") close();};
    window.addEventListener("scroll",close,true);
    window.addEventListener("resize",close);
    window.addEventListener("homeflix-hover-close",close);
    window.addEventListener("keydown",escape);
    return () => {
      window.removeEventListener("scroll",close,true);
      window.removeEventListener("resize",close);
      window.removeEventListener("homeflix-hover-close",close);
      window.removeEventListener("keydown",escape);
    };
  },[box]);
  return <div ref={anchor} onMouseEnter={enter} onMouseLeave={leave} className="min-w-0 shrink-0">
    {children}
    {box && createPortal(<div style={box} data-hfx-trailer onMouseEnter={cancel} onMouseLeave={leave}
      className="fixed z-[100] transition-[opacity,transform] duration-300 starting:scale-90 starting:opacity-0 overflow-hidden rounded-2xl bg-zinc-950 text-white shadow-2xl ring-1 ring-white/15">
      <Preview info={info}/>
    </div>,document.body)}
  </div>;
}
