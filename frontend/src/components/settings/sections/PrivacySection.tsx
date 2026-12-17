"use client";

import React, { useCallback, useEffect, useState } from "react";
import { getApiUrl } from "@/lib/api";
import { PRIVACY_KEY } from "@/lib/privacy";
import { Badge, Button, Field, Group, Notice, Row, SectionHeader, Toggle, inputClass } from "../ui";

// Privacy guard (docs/PRIVACY_GUARD.md): what HomeFlix tells other sites,
// and a short log of which sites the server talked to.

interface Settings {
  strip_referrer: boolean;
  strip_tracking_params: boolean;
  plain_user_agent: boolean;
  proxy: string;
  doh: boolean;
  doh_url: string;
  connection_log: boolean;
  admin_guard: boolean;
  image_proxy: boolean;
  nocookie_youtube: boolean;
  block_web_fonts: boolean;
}

interface HostCount {
  host: string;
  count: number;
  failures: number;
  last: string;
  purpose?: string;
}

interface View {
  settings: Settings;
  env_off: boolean;
  hosts: HostCount[];
  image_cache: { files: number; bytes: number };
}

type BoolKey = { [K in keyof Settings]: Settings[K] extends boolean ? K : never }[keyof Settings];

const size = (b: number) =>
  b >= 1 << 30 ? `${(b / (1 << 30)).toFixed(1)} GB` : b >= 1 << 20 ? `${(b / (1 << 20)).toFixed(0)} MB` : `${Math.round(b / 1024)} KB`;

const ago = (iso: string) => {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return `${Math.floor(s / 86400)} d ago`;
};

export default function PrivacySection() {
  const [view, setView] = useState<View | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState<string | null>(null);
  const [proxy, setProxy] = useState("");
  const [dohUrl, setDohUrl] = useState("");
  const [note, setNote] = useState<{ text: string; ok: boolean } | null>(null);

  const apply = useCallback((v: View) => {
    setView(v);
    setProxy(v.settings.proxy || "");
    setDohUrl(v.settings.doh_url || "");
    // The browser-side switches take effect on the next page load.
    try {
      localStorage.setItem(
        PRIVACY_KEY,
        JSON.stringify({
          image_proxy: v.settings.image_proxy,
          nocookie_youtube: v.settings.nocookie_youtube,
          block_web_fonts: v.settings.block_web_fonts,
        })
      );
    } catch {}
  }, []);

  const load = useCallback(async () => {
    try {
      const res = await fetch(`${getApiUrl()}/api/admin/privacy`, { cache: "no-store" });
      if (!res.ok) throw new Error(String(res.status));
      apply(await res.json());
      setError(null);
    } catch {
      setError("Couldn't load the privacy settings. Is the server up to date?");
    }
  }, [apply]);

  useEffect(() => {
    load();
    const t = setInterval(load, 15000);
    return () => clearInterval(t);
  }, [load]);

  const save = async (patch: Partial<Settings> & { reset?: boolean }, key: string) => {
    setSaving(key);
    setNote(null);
    try {
      const res = await fetch(`${getApiUrl()}/api/admin/privacy`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(patch),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok || !data?.ok) throw new Error(data?.error || "Couldn't save.");
      apply(data);
      return true;
    } catch (e: any) {
      setNote({ text: e?.message || "Couldn't save.", ok: false });
      return false;
    } finally {
      setSaving(null);
    }
  };

  const clearLog = async () => {
    setSaving("log");
    try {
      const res = await fetch(`${getApiUrl()}/api/admin/privacy/log`, { method: "DELETE" });
      if (res.ok) apply(await res.json());
    } finally {
      setSaving(null);
    }
  };

  if (error && !view) {
    return (
      <div className="space-y-10">
        <SectionHeader title="Privacy" description="What HomeFlix tells other sites." />
        <Notice tone="danger">{error}</Notice>
      </div>
    );
  }
  if (!view) {
    return (
      <div className="space-y-10">
        <SectionHeader title="Privacy" description="What HomeFlix tells other sites." />
      </div>
    );
  }

  const s = view.settings;
  const sw = (key: BoolKey, title: string, description: string, reload = false) => (
    <Row title={title} description={description}>
      <Toggle
        label={title}
        checked={s[key]}
        disabled={saving !== null || view.env_off}
        onChange={async (v) => {
          if ((await save({ [key]: v } as Partial<Settings>, key)) && reload) {
            setNote({ text: "Reload the page to apply this in your browser.", ok: true });
          }
        }}
      />
    </Row>
  );

  return (
    <div className="space-y-10">
      <SectionHeader
        title="Privacy"
        description="Keeps outside sites from learning what you watch, and shows which sites the server talks to."
      />

      {view.env_off && (
        <Notice tone="warning" title="The privacy guard is off">
          The server was started with HOMEFLIX_PRIVACY=off, so none of these switches apply.
        </Notice>
      )}
      {note && <Notice tone={note.ok ? "success" : "danger"}>{note.text}</Notice>}

      <Group title="In your browser" footer="Off by default. These apply on every device that opens HomeFlix, from its next page load.">
        {sw(
          "image_proxy",
          "Load posters through HomeFlix",
          `Browsers get TMDB pictures from this server, which keeps a copy, so TMDB never sees your devices. A poster's first view goes through the server. Cached: ${view.image_cache.files} pictures, ${size(view.image_cache.bytes)}.`,
          true
        )}
        {sw("nocookie_youtube", "Privacy-enhanced YouTube", "Trailers play from youtube-nocookie.com, which sets no tracking cookies until you press play.", true)}
        {sw("block_web_fonts", "Block Google Fonts", "Genre titles use fonts already on your device instead of asking Google.", true)}
      </Group>

      <Group title="On the server" footer="Applies to TMDB, YouTube, news, subtitles and other outside sites. Your ISP's own catalog and devices on your network are left as they are.">
        {sw("strip_referrer", "Hide where requests come from", "Removes referrer and forwarded-address headers before the server contacts another site.")}
        {sw("strip_tracking_params", "Remove tracking tags from links", "Drops utm, fbclid, gclid and similar tags from addresses the server opens.")}
        {sw("plain_user_agent", "Don't name HomeFlix to other sites", "Leaves the HomeFlix name and repository link out of the server's browser name. Subtitle and GitHub requests keep it, since they need it.")}
        {sw("admin_guard", "Block admin actions from other websites", "Stops a web page you visit elsewhere from changing settings or running commands on this server.")}
      </Group>

      <Group title="Network" footer="Off by default. A wrong proxy stops outside lookups (posters, trailers, subtitles) until you clear it." padded>
        <div className="space-y-5">
          <Field
            label="Outbound proxy"
            hint="For example socks5://127.0.0.1:9050 or http://user:pass@host:8080. Leave empty for a direct connection. Not used for your ISP's catalog, devices on your network, or Live TV."
          >
            <div className="flex gap-2">
              <input
                value={proxy}
                onChange={(e) => setProxy(e.target.value)}
                placeholder="socks5://127.0.0.1:9050"
                spellCheck={false}
                autoComplete="off"
                className={`${inputClass} font-mono`}
                disabled={view.env_off}
              />
              <Button
                loading={saving === "proxy"}
                disabled={view.env_off || proxy === (s.proxy || "")}
                onClick={async () => {
                  if (await save({ proxy }, "proxy")) setNote({ text: proxy ? "Proxy saved." : "Proxy removed.", ok: true });
                }}
              >
                Save
              </Button>
            </div>
          </Field>
          <Row
            title="Encrypted DNS lookups"
            description="Looks up outside sites over DNS-over-HTTPS so your network's DNS server doesn't see them. Falls back to normal DNS if the lookup service can't be reached."
            className="!px-0"
          >
            <Toggle label="Encrypted DNS lookups" checked={s.doh} disabled={saving !== null || view.env_off} onChange={(v) => save({ doh: v }, "doh")} />
          </Row>
          {s.doh && (
            <Field label="Lookup service" hint="Must answer JSON queries (Cloudflare and Google do).">
              <div className="flex gap-2">
                <input value={dohUrl} onChange={(e) => setDohUrl(e.target.value)} spellCheck={false} className={`${inputClass} font-mono`} />
                <Button loading={saving === "doh_url"} disabled={dohUrl === s.doh_url} onClick={() => save({ doh_url: dohUrl }, "doh_url")}>
                  Save
                </Button>
              </div>
            </Field>
          )}
        </div>
      </Group>

      <Group
        title="Sites the server contacted"
        description="Host names only, since the server started. Nothing is sent anywhere."
        actions={
          <div className="flex items-center gap-2">
            <Toggle label="Keep a connection log" checked={s.connection_log} disabled={saving !== null || view.env_off} onChange={(v) => save({ connection_log: v }, "connection_log")} />
            <Button size="sm" variant="ghost" loading={saving === "log"} onClick={clearLog}>
              Clear
            </Button>
          </div>
        }
      >
        {view.hosts.length === 0 ? (
          <Row title="Nothing yet" description={s.connection_log ? "Sites appear here as the server contacts them." : "The log is off."} />
        ) : (
          view.hosts.slice(0, 40).map((h) => (
            <Row key={h.host} title={<span className="font-mono text-[14px]">{h.host}</span>} description={`${h.purpose ? `${h.purpose} · ` : ""}last ${ago(h.last)}`}>
              {h.failures > 0 && <Badge tone="warning">{h.failures} failed</Badge>}
              <Badge>{h.count}</Badge>
            </Row>
          ))
        )}
      </Group>

      <div>
        <Button variant="ghost" loading={saving === "reset"} disabled={view.env_off} onClick={() => save({ reset: true }, "reset")}>
          Restore defaults
        </Button>
      </div>
    </div>
  );
}
