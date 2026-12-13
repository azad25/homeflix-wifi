"use client";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Play } from "lucide-react";
import ISPTrailer, { useTrailer } from "./ISPTrailer";

type Info = {
  title: string; href: string; image?: string | null; trailer?: string; match?: number; tv: boolean;
};
function Preview({ info }: { info: Info }) {
  const id = useTrailer(info.trailer, info.match, info.tv);
  return <>
    <div className="aspect-video min-h-[200px] bg-cover bg-center" style={info.image ? {backgroundImage: 'url("' + info.image + '")'} : undefined}>
      {id && <ISPTrailer key={id} title={info.title} videoId={id} preview />}
    </div>
    <a href={info.href} className="flex items-center gap-3 px-5 py-4 font-semibold hover:underline">
      <Play size={18} fill="currentColor"/><span className="truncate">{info.title}</span>
    </a>
  </>;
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
      const width = Math.min(460, innerWidth-32);
      const height = width*9/16+60;
      window.dispatchEvent(new Event("homeflix-hover-close"));
      setBox({width, left: Math.max(16,Math.min(innerWidth-width-16,rect.left+(rect.width-width)/2)),
        top: Math.max(12,Math.min(innerHeight-height-12,rect.top+(rect.height-height)/2))});
    }, 420);
  }
  useEffect(() => () => window.clearTimeout(timer.current), []);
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
      className="fixed z-[100] overflow-hidden rounded-2xl bg-zinc-950 text-white shadow-2xl ring-1 ring-white/15">
      <Preview info={info}/>
    </div>,document.body)}
  </div>;
}
