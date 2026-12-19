"use client";

import type { ReactNode } from "react";
import { Captions, Languages, Volume2 } from "lucide-react";
import { PlayerPanel, PanelRow } from "./PlayerPanel";
import { sizes, type Size } from "./subtitles";
import type { SubtitleState } from "./SubtitleOverlay";

export interface AudioTrack {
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

export const audioLabel = (t: AudioTrack) => {
  const parts = [languageName(t.language)];
  const extra = [t.title && !/^(track|audio|stereo|surround)\s*\d*$/i.test(t.title) ? t.title : null,
    t.channels && t.channels >= 6 ? "5.1" : null, t.is_default ? "Original" : null].filter(Boolean);
  return extra.length ? `${parts[0]} [${extra.join(", ")}]` : parts[0];
};

export function AudioRows({ audio, current, select }: {
  audio: AudioTrack[]; current?: number | null; select: (id: number) => void;
}) {
  const selected = current ?? audio.find(t => t.is_default)?.id ?? audio[0]?.id;
  if (!audio.length) return <PanelRow icon={Volume2} label="Default" checked />;
  return audio.map(t => (
    <PanelRow key={t.id} icon={Volume2} label={audioLabel(t)} checked={t.id === selected} onClick={() => select(t.id)} />
  ));
}

export default function AudioSubtitlesPanel({
  open, onClose, audio = [], currentAudio, onSelectAudio, subtitles, extras,
}: {
  open: boolean; onClose: () => void; audio?: AudioTrack[]; currentAudio?: number | null;
  onSelectAudio?: (id: number) => void; subtitles: SubtitleState; extras?: ReactNode;
}) {
  return (
    <PlayerPanel open={open} onClose={onClose} title={onSelectAudio ? "Audio & Subtitles" : "Subtitles"}>
      <PanelRow icon={Captions} label="Subtitles" toggle checked={subtitles.enabled} onClick={subtitles.toggle} />
      {subtitles.status && <p role="status" className="px-3 py-2 text-sm">
        {subtitles.status}
        {subtitles.error && <button className="ml-2 underline" onClick={subtitles.retry}>Retry</button>}
      </p>}
      {subtitles.tracks.map(t => (
        <PanelRow key={t.id} icon={Languages} label={t.label} checked={t === subtitles.selected}
          onClick={() => subtitles.select(t.label)} />
      ))}
      <div role="group" aria-label="Subtitle size"
        className="my-3 flex rounded-full bg-white/10 p-1 ring-1 ring-white/20 backdrop-blur-xl">
        {(Object.keys(sizes) as Size[]).map(size => (
          <button type="button" key={size} aria-pressed={size === subtitles.size}
            onClick={() => subtitles.resize(size)}
            className="h-10 flex-1 rounded-full text-sm transition hover:bg-white/20 aria-pressed:bg-white aria-pressed:text-black">{size}</button>
        ))}
      </div>
      {extras}
      {onSelectAudio && (
        <section className="border-t border-white/10">
          <h4 className="px-3 pt-3 pb-1 text-sm text-white/70">Audio</h4>
          <AudioRows audio={audio} current={currentAudio} select={onSelectAudio} />
        </section>
      )}
    </PlayerPanel>
  );
}
