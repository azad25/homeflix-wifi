"use client";

import React from "react";

/** "COMING SOON" beside a red bar (the TV home and screen saver tag), with the release date under it. */
export default function ComingSoonHeroTag({ date, className = "" }: { date?: string; className?: string }) {
  return (
    <div className={`flex items-stretch ${className}`}>
      <span aria-hidden="true" className="w-[5px] shrink-0 bg-[#e50914]" />
      <div className="py-0.5 pl-3 [text-shadow:0_2px_10px_rgba(0,0,0,0.85)]">
        <div className="text-[11px] font-black uppercase tracking-[0.16em] text-white/90">Coming Soon</div>
        {date && <div className="text-[17px] font-bold leading-tight text-white md:text-[19px]">{date}</div>}
      </div>
    </div>
  );
}
