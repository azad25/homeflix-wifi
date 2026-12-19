"use client";

import React, { useEffect, useState } from "react";
import { AnimatePresence, motion } from "framer-motion";
import { Check } from "lucide-react";
import { sizes, type Size } from "./subtitles";
import type { SubtitleState } from "./SubtitleOverlay";
import { getApiUrl } from "@/lib/api";

interface Track {
  id: number;
  language: string;
  title?: string;
  codec_name?: string;
  channels?: number;
  track_type?: string;
  is_default?: boolean;
  is_forced?: boolean;
  is_hearing_impaired?: boolean;
}

const LANGS: Record<string, string> = {
  en: "English", eng: "English", es: "Spanish", spa: "Spanish", fr: "French", fre: "French", fra: "French",
  de: "German", ger: "German", deu: "German", it: "Italian", ita: "Italian", pt: "Portuguese", por: "Portuguese",
  ru: "Russian", rus: "Russian", ja: "Japanese", jpn: "Japanese", ko: "Korean", kor: "Korean", zh: "Chinese",
  chi: "Chinese", zho: "Chinese", ar: "Arabic", ara: "Arabic", hi: "Hindi", hin: "Hindi", bn: "Bengali", ben: "Bengali",
  nl: "Dutch", dut: "Dutch", nld: "Dutch", pl: "Polish", pol: "Polish", tr: "Turkish", tur: "Turkish",
  sv: "Swedish", swe: "Swedish", da: "Danish", dan: "Danish", fi: "Finnish", fin: "Finnish", no: "Norwegian",
  nor: "Norwegian", cs: "Czech", cze: "Czech", ces: "Czech", el: "Greek", gre: "Greek", ell: "Greek",
  he: "Hebrew", heb: "Hebrew", th: "Thai", tha: "Thai", vi: "Vietnamese", vie: "Vietnamese", id: "Indonesian",
  ind: "Indonesian", ms: "Malay", may: "Malay", hu: "Hungarian", hun: "Hungarian", ro: "Romanian", rum: "Romanian",
  uk: "Ukrainian", ukr: "Ukrainian", fa: "Persian", per: "Persian", ur: "Urdu", urd: "Urdu", ta: "Tamil", tam: "Tamil",
  te: "Telugu", tel: "Telugu", und: "Unknown",
};

const languageName = (code?: string) => {
  if (!code) return "Unknown";
  const c = code.toLowerCase();
  return LANGS[c] || code.charAt(0).toUpperCase() + code.slice(1);
};

const audioLabel = (t: Track) => {
  const parts = [languageName(t.language)];
  const extra = [t.title && !/^(track|audio|stereo|surround)\s*\d*$/i.test(t.title) ? t.title : null,
    t.channels && t.channels >= 6 ? "5.1" : null, t.is_default ? "Original" : null].filter(Boolean);
  return extra.length ? `${parts[0]} [${extra.join(", ")}]` : parts[0];
};

const Row = ({ active, label, onClick }: { active: boolean; label: string; onClick: () => void }) => (
  <li>
    <button
      type="button"
      role="menuitemradio"
      aria-checked={active}
      onClick={onClick}
      className={`flex w-full items-center gap-3 rounded-lg py-2.5 pl-1 pr-3 text-left text-[17px] transition-colors md:text-[19px] ${
        active ? "text-white" : "text-white/55 hover:text-white"
      }`}
    >
      <span className="flex w-6 shrink-0 justify-center">{active && <Check className="h-5 w-5" />}</span>
      <span className="truncate">{label}</span>
    </button>
  </li>
);

interface AudioSubtitlesPanelProps {
  open: boolean;
  onClose: () => void;
  mediaId?: number;
  currentAudio?: number | null;
  onSelectAudio?: (id: number) => void;
  subtitles: SubtitleState;
  extras?: React.ReactNode;
}

export default function AudioSubtitlesPanel({
  open, onClose, mediaId, currentAudio, onSelectAudio, subtitles, extras,
}: AudioSubtitlesPanelProps) {
  const [audio, setAudio] = useState<Track[]>([]);
  useEffect(() => {
    if (!open || mediaId == null) return;
    const controller = new AbortController();
    setAudio([]);
    fetch(`${getApiUrl()}/api/media/${mediaId}/audio`, { signal: controller.signal })
      .then(r => r.ok ? r.json() : [])
      .then(rows => {
        if (!controller.signal.aborted && Array.isArray(rows)) setAudio(rows);
      }).catch(() => {});
    return () => controller.abort();
  }, [open, mediaId]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [open, onClose]);

  const selectedAudio = currentAudio ?? audio.find((a) => a.is_default)?.id ?? audio[0]?.id ?? null;

  return (
    <AnimatePresence>
      {open && (
        <>
          <motion.div
            key="tracks-backdrop"
            className="absolute inset-0 z-[55]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            onClick={onClose}
          />
          <motion.div
            key="tracks-panel"
            role="dialog"
            aria-label={onSelectAudio ? "Audio and subtitles" : "Subtitles"}
            initial={{ opacity: 0, y: "100%" }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: "100%" }}
            transition={{ duration: 0.2, ease: [0.2, 0.8, 0.2, 1] }}
            onClick={(e) => e.stopPropagation()}
            onKeyDown={e => e.stopPropagation()}
            className="absolute bottom-0 right-0 z-[56] flex h-[52%] w-[min(700px,100%)] flex-col rounded-t-2xl border border-white/10 bg-neutral-950/95 text-white shadow-2xl backdrop-blur-xl"
          >
            <div className="flex items-center justify-between border-b border-white/10 px-4 py-2">
              <h3 className="font-semibold">{onSelectAudio ? "Audio & Subtitles" : "Subtitles"}</h3>
              <button type="button" onClick={onClose} className="rounded-full bg-white/10 px-4 py-1 text-sm">Done</button>
            </div>
            <div className="flex min-h-0 flex-1">
              {onSelectAudio && (
                <section className="w-2/5 overflow-y-auto border-r border-white/10 p-3">
                  <h4 className="text-sm text-white/70">Audio</h4>
                  <ul role="menu">
                    {!audio.length && <Row active label="Default" onClick={() => undefined} />}
                    {audio.map(t => (
                      <Row key={t.id} active={t.id === selectedAudio} label={audioLabel(t)} onClick={() => onSelectAudio(t.id)} />
                    ))}
                  </ul>
                </section>
              )}
              <section className="min-w-0 flex-1 overflow-y-auto p-3">
                <button type="button" role="switch" aria-checked={subtitles.enabled} onClick={subtitles.toggle}
                  className="flex w-full items-center justify-between pb-2">
                  Subtitles <span className="text-sm">{subtitles.enabled ? "On" : "Off"}</span>
                </button>
                <div role="group" aria-label="Subtitle size" className="flex rounded-xl bg-white/10 p-1">
                  {(Object.keys(sizes) as Size[]).map(size => (
                    <button type="button" key={size} aria-pressed={size === subtitles.size}
                      onClick={() => subtitles.resize(size)}
                      className="flex-1 rounded-lg py-2 text-xs aria-pressed:bg-white aria-pressed:text-black md:text-sm">{size}</button>
                  ))}
                </div>
                {extras}
                {subtitles.status && <p role="status" className="py-2 text-sm">
                  {subtitles.status}
                  {subtitles.error && <button className="ml-2 underline" onClick={subtitles.retry}>Retry</button>}
                </p>}
                <ul role="menu" aria-label="Subtitle language">
                  {subtitles.tracks.map(t => (
                    <Row key={t.id} active={t === subtitles.selected} label={t.label} onClick={() => subtitles.select(t.label)} />
                  ))}
                </ul>
              </section>
            </div>
          </motion.div>
        </>
      )}
    </AnimatePresence>
  );
}
