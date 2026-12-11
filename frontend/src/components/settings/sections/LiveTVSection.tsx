"use client";

import React, { useCallback, useEffect, useState } from "react";
import { RefreshCw, Activity, Tv, Check, Radio } from "lucide-react";
import { getApiUrl } from "@/lib/api";
import { useLog } from "../activity";
import { Badge, Button, Field, Group, Notice, Row, SectionHeader, Stat, Toggle, inputClass } from "../ui";

interface Settings {
  enabled: boolean;
  countries: string[];
  exclude_categories: string[];
  custom_playlists: string[];
  hide_offline: boolean;
  official_youtube?: boolean;
  free_tv?: boolean;
  sources_version?: number;
  youtube_channels?: { name: string; ref: string; country: string; category: string }[];
}

interface Status {
  updated_at: string;
  channels: number;
  online: number;
  offline: number;
  unchecked: number;
  syncing: boolean;
  checking: boolean;
  checked_done: number;
  check_total: number;
  error?: string;
}

// Countries offered in the picker, grouped by region. "INT" is not a country:
// it holds world channels (news, business, weather...) made for everyone.
const REGIONS: [string, string[]][] = [
  ["International", ["INT"]],
  ["South Asia", ["BD", "IN", "PK", "NP", "LK", "AF"]],
  ["East & Southeast Asia", ["CN", "HK", "MO", "TW", "KR", "JP", "MN", "ID", "MY", "SG", "PH", "TH", "VN", "KZ"]],
  ["Middle East & North Africa", ["SA", "AE", "QA", "KW", "BH", "OM", "EG", "LB", "JO", "IQ", "IR", "IL", "TR", "MA", "DZ", "TN"]],
  ["Europe", ["GB", "IE", "FR", "DE", "ES", "IT", "NL", "BE", "PT", "CH", "AT", "SE", "NO", "DK", "FI", "IS", "PL", "CZ", "SK", "HU", "RO", "BG", "GR", "HR", "RS", "BA", "AL", "MK", "UA", "RU", "BY", "GE", "AM", "AZ", "LT", "LV", "EE"]],
  ["Americas", ["US", "CA", "MX", "BR", "AR", "CL", "CO", "PE", "VE"]],
  ["Africa", ["NG", "KE", "ZA", "GH", "SO", "ET"]],
  ["Oceania", ["AU", "NZ"]],
];

let regionNames: Intl.DisplayNames | null = null;
const countryName = (cc: string) => {
  if (cc === "INT") return "International";
  try {
    regionNames = regionNames || new Intl.DisplayNames(["en"], { type: "region" });
    return regionNames.of(cc) || cc;
  } catch {
    return cc;
  }
};

const CATEGORIES = [
  "animation", "auto", "business", "classic", "comedy", "cooking", "culture", "documentary", "education", "entertainment", "family",
  "general", "kids", "legislative", "lifestyle", "movies", "music", "news", "outdoor", "relax", "religious", "science", "series",
  "shop", "sports", "travel", "weather",
];

const flag = (cc: string) =>
  cc.length === 2 ? String.fromCodePoint(...cc.split("").map((c) => 0x1f1e6 + c.charCodeAt(0) - 65)) : cc === "INT" ? "🌐" : "📺";
const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export default function LiveTVSection() {
  const log = useLog();
  const [settings, setSettings] = useState<Settings | null>(null);
  const [saved, setSaved] = useState<string>("");
  const [status, setStatus] = useState<Status | null>(null);
  const [saving, setSaving] = useState(false);
  const [playlists, setPlaylists] = useState("");
  const [yt, setYt] = useState({ name: "", ref: "", country: "BD", category: "news" });

  const load = useCallback(async () => {
    try {
      const r = await fetch(`${getApiUrl()}/api/admin/livetv`, { cache: "no-store" });
      const d = await r.json();
      setStatus(d.status);
      return d;
    } catch {
      return null;
    }
  }, []);

  useEffect(() => {
    load().then((d) => {
      if (!d) return;
      setSettings(d.settings);
      setSaved(JSON.stringify(d.settings));
      setPlaylists((d.settings.custom_playlists || []).join("\n"));
    });
  }, [load]);

  // Follow a running sync / check.
  useEffect(() => {
    if (!status?.syncing && !status?.checking) return;
    const t = setInterval(load, 2500);
    return () => clearInterval(t);
  }, [status?.syncing, status?.checking, load]);

  if (!settings) return <SectionHeader title="Live TV" description="Loading…" />;

  const current: Settings = { ...settings, custom_playlists: playlists.split("\n").map((s) => s.trim()).filter(Boolean) };
  const dirty = JSON.stringify(current) !== saved;

  const toggleIn = (key: "countries" | "exclude_categories", v: string) =>
    setSettings((s) => s && { ...s, [key]: s[key].includes(v) ? s[key].filter((x) => x !== v) : [...s[key], v] });

  const save = async (next: Settings = current) => {
    setSaving(true);
    try {
      const r = await fetch(`${getApiUrl()}/api/admin/livetv/settings`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(next),
      });
      const d = await r.json();
      if (!r.ok) throw new Error(d.error || r.statusText);
      setSettings(d.settings);
      setSaved(JSON.stringify(d.settings));
      setStatus(d.status);
      log("✅ Live TV settings saved - the channel list updates in the background");
    } catch (e) {
      log(`❌ Couldn't save Live TV settings: ${e}`);
    }
    setSaving(false);
  };

  const post = async (path: string, msg: string) => {
    await fetch(`${getApiUrl()}/api/admin/livetv/${path}`, { method: "POST" }).catch(() => null);
    log(msg);
    setTimeout(load, 800);
  };

  const busy = status?.syncing || status?.checking;

  return (
    <div className="space-y-10">
      <SectionHeader
        title="Live TV"
        description="Free-to-air channels from public broadcasters, checked regularly so only working channels show up."
        actions={
          <>
            <Button size="sm" icon={<Activity />} onClick={() => post("check", "🔍 Checking every channel…")} disabled={!!busy}>
              Check Channels
            </Button>
            <Button size="sm" icon={<RefreshCw className={status?.syncing ? "animate-spin" : ""} />} onClick={() => post("refresh", "🔄 Updating the channel list…")} disabled={!!busy}>
              Update List
            </Button>
          </>
        }
      />

      {status?.error && <Notice tone="danger" title="Couldn't update the channel list">{status.error}</Notice>}

      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Stat label="Channels" value={status?.channels ?? "—"} icon={<Tv />} />
        <Stat label="Working" value={status?.online ?? "—"} />
        <Stat label="Not working" value={status?.offline ?? "—"} />
        <Stat
          label={status?.checking ? "Checking" : "Last update"}
          value={
            status?.checking
              ? `${Math.round(((status.checked_done || 0) / Math.max(1, status.check_total)) * 100)}%`
              : status?.updated_at && !status.updated_at.startsWith("0001")
                ? new Date(status.updated_at).toLocaleDateString()
                : "—"
          }
          sub={status?.syncing ? "Downloading channel list…" : undefined}
        />
      </div>

      <Group title="General">
        <Row icon={<Tv />} title="Live TV" description="Show the Live TV tab and keep the channel list up to date.">
          <Toggle label="Live TV" checked={settings.enabled} onChange={(v) => save({ ...current, enabled: v })} />
        </Row>
        <Row icon={<Activity />} title="Hide channels that don't work" description="Channels that failed the last check are left out of the guide.">
          <Toggle label="Hide channels that don't work" checked={settings.hide_offline} onChange={(v) => save({ ...current, hide_offline: v })} />
        </Row>
      </Group>

      <Group title="Sources" description="Where channels come from. Every source lists only free channels, and each one can be turned off.">
        <Row
          icon={<Tv />}
          title="iptv-org"
          description="The community index of public, free-to-air streams. It's the main list and is always used."
        >
          <Badge tone="info">Always on</Badge>
        </Row>
        <Row
          icon={<Radio />}
          title="Free-TV"
          description="A hand-picked list of channels that are free for everyone: over the air in their country, or free online (Pluto TV, Samsung TV Plus, Plex). Adds backup streams for channels above and channels they don't have."
        >
          <Toggle label="Free-TV" checked={settings.free_tv !== false} onChange={(v) => save({ ...current, free_tv: v })} />
        </Row>
      </Group>

      <Group
        title="Countries"
        description={`Channels from these countries are included (${settings.countries.length} selected). International holds world news, business and weather channels.`}
        padded
      >
        <div className="space-y-5">
          {REGIONS.map(([region, codes]) => (
            <div key={region}>
              <div className="mb-2 text-[12px] font-semibold uppercase tracking-wide text-white/45">{region}</div>
              <div className="flex flex-wrap gap-2">
                {codes.map((code) => {
                  const on = settings.countries.includes(code);
                  return (
                    <button
                      key={code}
                      type="button"
                      onClick={() => toggleIn("countries", code)}
                      aria-pressed={on}
                      className={`flex items-center gap-1.5 rounded-full px-3 py-1.5 text-[13px] font-semibold transition-colors ${
                        on ? "bg-white text-black" : "bg-white/[0.08] text-white/70 hover:bg-white/[0.14]"
                      }`}
                    >
                      {on && <Check className="h-3.5 w-3.5" />}
                      {flag(code)} {countryName(code)}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      </Group>

      <Group title="Leave Out Categories" description="Adult channels are always excluded." padded>
        <div className="flex flex-wrap gap-2">
          {CATEGORIES.map((c) => {
            const off = settings.exclude_categories.includes(c);
            return (
              <button
                key={c}
                type="button"
                onClick={() => toggleIn("exclude_categories", c)}
                aria-pressed={off}
                className={`rounded-full px-3 py-1.5 text-[13px] font-semibold transition-colors ${
                  off ? "bg-danger/20 text-danger line-through" : "bg-white/[0.08] text-white/70 hover:bg-white/[0.14]"
                }`}
              >
                {cap(c)}
              </button>
            );
          })}
        </div>
      </Group>

      <Group
        title="YouTube Live Channels"
        description="Many broadcasters stream live for free on their own YouTube channels. HomeFlix checks which are live right now and plays them like any other channel."
      >
        <Row
          icon={<Tv />}
          title="Official broadcaster streams"
          description="Somoy TV, Jamuna TV, Ekattor TV, Independent TV, ATN News, ATN Bangla, Channel 24, Banglavision and NTV (for the countries selected above)."
        >
          <Toggle label="Official broadcaster streams" checked={settings.official_youtube !== false} onChange={(v) => save({ ...current, official_youtube: v })} />
        </Row>
        {(settings.youtube_channels || []).map((c, i) => (
          <Row key={c.ref + i} icon={<Tv />} title={c.name} description={`${c.ref} · ${c.country || "Other"} · ${c.category || "general"}`}>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => save({ ...current, youtube_channels: (settings.youtube_channels || []).filter((_, j) => j !== i) })}
            >
              Remove
            </Button>
          </Row>
        ))}
        <div className="grid gap-3 p-4 md:grid-cols-[1fr_1.4fr_90px_130px_auto] md:items-end md:px-5">
          <Field label="Name">
            <input className={inputClass} value={yt.name} onChange={(e) => setYt({ ...yt, name: e.target.value })} placeholder="DBC News" />
          </Field>
          <Field label="YouTube @handle, channel ID or URL">
            <input className={inputClass} value={yt.ref} onChange={(e) => setYt({ ...yt, ref: e.target.value.trim() })} placeholder="@channelname" />
          </Field>
          <Field label="Country">
            <input className={inputClass} maxLength={2} value={yt.country} onChange={(e) => setYt({ ...yt, country: e.target.value.toUpperCase() })} />
          </Field>
          <Field label="Category">
            <select className={inputClass} value={yt.category} onChange={(e) => setYt({ ...yt, category: e.target.value })}>
              {CATEGORIES.map((c) => (
                <option key={c} value={c}>
                  {cap(c)}
                </option>
              ))}
            </select>
          </Field>
          <Button
            variant="primary"
            disabled={!yt.name || !yt.ref}
            onClick={() => {
              save({ ...current, youtube_channels: [...(settings.youtube_channels || []), yt] });
              setYt({ name: "", ref: "", country: yt.country, category: yt.category });
            }}
          >
            Add
          </Button>
        </div>
      </Group>

      <Group title="Your Own Playlists" description="Optional M3U playlists, e.g. from a TV tuner on your network. They appear under My Channels." padded>
        <Field label="Playlist URLs (one per line)">
          <textarea
            value={playlists}
            onChange={(e) => setPlaylists(e.target.value)}
            rows={3}
            placeholder="http://192.168.0.50:8080/playlist.m3u"
            className={`${inputClass} h-auto py-2.5 font-mono text-[13px]`}
          />
        </Field>
      </Group>

      {dirty && (
        <div className="sticky bottom-4 z-10 flex justify-end">
          <div className="flex items-center gap-3 rounded-full bg-[#2c2c2e]/95 py-1.5 pl-4 pr-1.5 shadow-[0_12px_40px_rgba(0,0,0,0.6)] ring-1 ring-white/10 backdrop-blur-xl">
            <Badge tone="info">Unsaved changes</Badge>
            <Button variant="primary" onClick={() => save()} loading={saving}>
              Save Changes
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
