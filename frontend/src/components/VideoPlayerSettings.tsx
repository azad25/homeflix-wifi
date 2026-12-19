"use client";

import React, { useEffect, useState } from "react";
import { Captions, Gauge, Monitor, TrendingUp, Volume2, Waves } from "lucide-react";
import { PlayerPanel, PanelRow } from "./player/PlayerPanel";
import { audioLabel, AudioRows, type AudioTrack } from "./player/AudioSubtitlesPanel";

const titles = {
  main: "Settings", audio: "Audio Track", playback: "Playback Speed", boost: "Volume Boost",
};

// Cookie utility functions
const setCookie = (name: string, value: string, days: number = 365) => {
  const expires = new Date();
  expires.setTime(expires.getTime() + days * 24 * 60 * 60 * 1000);
  document.cookie = `${name}=${value};expires=${expires.toUTCString()};path=/`;
};

const getCookie = (name: string): string | null => {
  const nameEQ = name + "=";
  const ca = document.cookie.split(';');
  for (let i = 0; i < ca.length; i++) {
    let c = ca[i];
    while (c.charAt(0) === ' ') c = c.substring(1, c.length);
    if (c.indexOf(nameEQ) === 0) return c.substring(nameEQ.length, c.length);
  }
  return null;
};

interface VideoPlayerSettingsProps {
  isOpen: boolean;
  onClose: () => void;
  audio: AudioTrack[];
  subtitleLabel?: string;
  currentAudioTrack?: number | null;
  playbackRate: number;
  onOpenSubtitles: () => void;
  onAudioTrackChange: (trackId: number) => void;
  onPlaybackRateChange: (rate: number) => void;
  stableVolumeEnabled?: boolean;
  volumeBoostEnabled?: boolean;
  volumeBoostLevel?: number;
  onStableVolumeChange?: (enabled: boolean) => void;
  onVolumeBoostChange?: (enabled: boolean, level: number) => void;
}

const VideoPlayerSettings: React.FC<VideoPlayerSettingsProps> = ({
  isOpen,
  onClose,
  audio,
  subtitleLabel,
  currentAudioTrack,
  playbackRate,
  onOpenSubtitles,
  onAudioTrackChange,
  onPlaybackRateChange,
  stableVolumeEnabled = false,
  volumeBoostEnabled = false,
  volumeBoostLevel = 1.0,
  onStableVolumeChange,
  onVolumeBoostChange
}) => {
  const [page, setPage] = useState<keyof typeof titles>("main");
  const current = audio.find(t => t.id === currentAudioTrack) ?? audio.find(t => t.is_default) ?? audio[0];

  useEffect(() => { if (!isOpen) setPage("main"); }, [isOpen]);

  // Load saved settings from cookies when settings opens
  useEffect(() => {
    const savedPlaybackRate = getCookie('homeflix_playback_rate');
    if (savedPlaybackRate) {
      const rate = parseFloat(savedPlaybackRate);
      if (!isNaN(rate) && rate >= 0.25 && rate <= 2) {
        onPlaybackRateChange(rate);
      }
    }
  }, [isOpen, onPlaybackRateChange]);

  // Save playback rate to cookie whenever it changes
  useEffect(() => {
    if (playbackRate) {
      setCookie('homeflix_playback_rate', playbackRate.toString());
    }
  }, [playbackRate]);

  return (
    <PlayerPanel open={isOpen} onClose={onClose} title={titles[page]}
      onBack={page === "main" ? undefined : () => setPage("main")}>
      {page === "main" && <>
        <PanelRow icon={Captions} label="Subtitles" value={subtitleLabel} onClick={onOpenSubtitles} />
        <PanelRow icon={Volume2} label="Audio Track" value={current ? audioLabel(current) : "Default"} onClick={() => setPage("audio")} />
        <PanelRow icon={Waves} label="Stable Volume" toggle checked={stableVolumeEnabled}
          onClick={() => onStableVolumeChange?.(!stableVolumeEnabled)} />
        <PanelRow icon={TrendingUp} label="Volume Boost" value={volumeBoostEnabled ? Math.round(volumeBoostLevel * 100) + "%" : "Off"}
          onClick={() => setPage("boost")} />
        <PanelRow icon={Gauge} label="Playback Speed" value={playbackRate + "×"} onClick={() => setPage("playback")} />
        <PanelRow icon={Monitor} label="Quality" value="Automatic" checked />
      </>}
      {page === "audio" && <AudioRows audio={audio} current={currentAudioTrack} select={onAudioTrackChange} />}
      {page === "playback" && [0.25, 0.5, 0.75, 1, 1.25, 1.5, 1.75, 2].map(rate => (
        <PanelRow key={rate} icon={Gauge} label={rate === 1 ? "1× (Normal)" : rate + "×"}
          checked={rate === playbackRate} onClick={() => onPlaybackRateChange(rate)} />
      ))}
      {page === "boost" && <>
        <PanelRow icon={TrendingUp} label="Volume Boost" toggle checked={volumeBoostEnabled}
          onClick={() => onVolumeBoostChange?.(!volumeBoostEnabled, volumeBoostLevel)} />
        {volumeBoostEnabled && <div className="space-y-3 p-3">
          <label className="block">
            Boost level · {Math.round(volumeBoostLevel * 100)}%
            <input type="range" min="1" max="3" step="0.1" value={volumeBoostLevel}
              className="mt-3 block w-full accent-white"
              onChange={e => onVolumeBoostChange?.(true, Number(e.target.value))} />
          </label>
          {volumeBoostLevel > 2 && <p className="text-sm text-amber-200">High boost levels may cause audio distortion.</p>}
        </div>}
      </>}
    </PlayerPanel>
  );
};

export default VideoPlayerSettings;
