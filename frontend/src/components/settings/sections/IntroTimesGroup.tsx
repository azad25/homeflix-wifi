"use client";

import React, { useCallback, useEffect, useState } from "react";
import { KeyRound, ListVideo } from "lucide-react";
import { getApiUrl } from "@/lib/api";
import { Badge, Button, Group, Notice, Row, Toggle, inputClass } from "../ui";

// Server side of Skip Intro / Next Episode (docs/SKIP_INTRO.md): the lookup
// switch and the user's own TheIntroDB API key. The key goes to the server
// once and is never sent back: the page only learns whether one is saved.

interface View {
  enabled: boolean;
  key_set: boolean;
  key_hint?: string;
  env_off: boolean;
  key_note?: string;
}

export default function IntroTimesGroup() {
  const [view, setView] = useState<View | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [key, setKey] = useState("");
  const [saving, setSaving] = useState<string | null>(null);
  const [note, setNote] = useState<{ text: string; ok: boolean } | null>(null);

  const load = useCallback(async () => {
    try {
      const res = await fetch(`${getApiUrl()}/api/admin/segments`, { cache: "no-store" });
      if (!res.ok) throw new Error(String(res.status));
      const data = await res.json();
      setView(data.settings);
      setError(null);
    } catch {
      setError("Couldn't load the intro and credits settings. Is the server up to date?");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const save = async (patch: { enabled?: boolean; api_key?: string; remove_key?: boolean }, what: string) => {
    setSaving(what);
    setNote(null);
    try {
      const res = await fetch(`${getApiUrl()}/api/admin/segments`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(patch),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok || !data?.ok) throw new Error(data?.error || "Couldn't save.");
      setView(data.settings);
      return true;
    } catch (e: any) {
      setNote({ text: e?.message || "Couldn't save.", ok: false });
      return false;
    } finally {
      setSaving(null);
    }
  };

  if (error && !view) {
    return (
      <Group title="Intro and credits times">
        <div className="p-4">
          <Notice tone="danger">{error}</Notice>
        </div>
      </Group>
    );
  }
  if (!view) return null;

  const off = view.env_off;
  return (
    <Group
      title="Intro and credits times"
      footer="Times come from TheIntroDB and IntroDB, two community databases, and are looked up once per episode. Only the show's ids and the episode number are sent. A key is optional: without one TheIntroDB allows fewer lookups."
    >
      {off && (
        <div className="p-4">
          <Notice tone="warning" title="Lookups are off on this server">
            The server was started with HOMEFLIX_SKIP_INTRO=off, so no times are looked up.
          </Notice>
        </div>
      )}
      <Row icon={<ListVideo />} title="Look up intro and credits times" description="For every device: the TV app and the web player get Skip Intro and the Next Episode countdown at the credits.">
        <Toggle
          label="Look up intro and credits times"
          checked={view.enabled}
          disabled={saving !== null || off}
          onChange={(v) => save({ enabled: v }, "enabled")}
        />
      </Row>
      <div className="space-y-3 px-4 py-4 md:px-5">
        <div className="flex items-center gap-3.5">
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px] bg-white/[0.08] text-white/80 [&>svg]:h-[18px] [&>svg]:w-[18px]">
            <KeyRound />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block text-[15px] text-[var(--tv-text)]">TheIntroDB API key</span>
            <span className="mt-0.5 block text-[13px] leading-snug text-[var(--tv-text-secondary)]">
              Kept on the server only. It is never shown again, logged or sent to the TV app.
            </span>
          </span>
          {view.key_set ? (
            <Badge tone="success">Saved{view.key_hint ? ` ••••${view.key_hint}` : ""}</Badge>
          ) : (
            <Badge>Not set</Badge>
          )}
        </div>
        <form
          className="flex flex-col gap-2 sm:flex-row"
          onSubmit={async (e) => {
            e.preventDefault();
            if (!key.trim()) return;
            if (await save({ api_key: key.trim() }, "key")) {
              setKey("");
              setNote({ text: "Key saved.", ok: true });
            }
          }}
        >
          <input
            type="password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={view.key_set ? "Paste a new key to replace the saved one" : "Paste your TheIntroDB API key"}
            autoComplete="off"
            spellCheck={false}
            aria-label="TheIntroDB API key"
            className={inputClass}
            disabled={saving !== null || off}
          />
          <div className="flex gap-2">
            <Button type="submit" variant="primary" loading={saving === "key"} disabled={!key.trim() || off}>
              Save
            </Button>
            {view.key_set && (
              <Button
                variant="danger"
                loading={saving === "remove"}
                disabled={off}
                onClick={async () => {
                  if (await save({ remove_key: true }, "remove")) setNote({ text: "Key removed.", ok: true });
                }}
              >
                Remove
              </Button>
            )}
          </div>
        </form>
        {view.key_note && <Notice tone="warning">{view.key_note} Check the key on theintrodb.org, then paste it again.</Notice>}
        {note && <Notice tone={note.ok ? "success" : "danger"}>{note.text}</Notice>}
      </div>
    </Group>
  );
}
