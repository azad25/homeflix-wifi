"use client";

import { useState, useRef, useEffect } from "react";
import { Server } from "lucide-react";
import { getApiUrl } from "@/lib/api";
import { Button, Field, Group, inputClass } from "../ui";

import ExternalPlayer, { type Selection, type Playback } from "./ExternalPlayer";
import ProviderIndex from "./ProviderIndex";
import ISPScanStatus from "./ISPScanStatus";
import type { ScanStatus } from "@/lib/ispScan";
import ExternalDiscovery from "./ExternalDiscovery";
import ExternalCatalog, {
  ManualEntry,
  initialFilter,
  type Entry,
  type Page,
  type Filter,
} from "./ExternalCatalog";

type Source = { id: number; name: string; address: string; ip: string; enabled: boolean };
type Review = { new: Entry[]; skipped: number; local_movies: number; digest: string };
const blank = { name: "", address: "", ip: "" };

function externalBase() {
  // Production builds may set NEXT_PUBLIC_API_URL to a Docker gateway. Keep
  // admin credentials on the loopback tunnel when using the local settings UI.
  if (["localhost", "127.0.0.1"].includes(window.location.hostname)) {
    return new URL("http://" + window.location.hostname + ":8252");
  }
  return new URL(getApiUrl(), window.location.href);
}

export default function ExternalStorage() {
  const [open, setOpen] = useState(false);
  const [token, setToken] = useState("");
  const [sources, setSources] = useState<Source[] | null>(null);
  const [form, setForm] = useState(blank);
  const [selected, setSelected] = useState<Source | null>(null);
  const [page, setPage] = useState<Page | null>(null);
  const [filter, setFilter] = useState<Filter>(initialFilter);
  const [input, setInput] = useState("");
  const [review, setReview] = useState<Review | null>(null);
  const [busy, setBusy] = useState(false);
  const [player, setPlayer] = useState<{ selection: Selection; playback: Playback } | null>(null);
  const playerBox = useRef<HTMLDivElement>(null);
  const [scanStatus, setScanStatus] = useState<ScanStatus | null>(null);
  const controller = useRef<AbortController | null>(null);
  const [stage, setStage] = useState("");
  const automatic = selected?.enabled && selected.address === "https://dhakamovie.com";
  const scanning = scanStatus?.phase === "Scanning";
  const [notice, setNotice] = useState("");

  const safePage =
    !open || window.isSecureContext || ["localhost", "127.0.0.1"].includes(window.location.hostname);

  const cleanup = useRef<null | (() => Promise<void>)>(null);
  const closing = useRef(Promise.resolve());
  useEffect(
    () => () => {
      void cleanup.current?.();
    },
    [],
  );
  function closePlayer() {
    setPlayer(null);
    if (cleanup.current) {
      closing.current = cleanup.current();
      cleanup.current = null;
    }
    return closing.current;
  }

  const browseVersion = useRef(0);
  function clearSelection() {
    browseVersion.current++;
    void closePlayer();
    controller.current?.abort();
    controller.current = null;
    setScanStatus(null);
    setStage("");
    setSelected(null);
    setPage(null);
    setFilter(initialFilter);
    setInput("");
    setReview(null);
  }

  async function request(path = "", method = "GET", body?: unknown, art = false, signal?: AbortSignal) {
    const base = externalBase();
    if (!["localhost", "127.0.0.1"].includes(base.hostname) && base.protocol !== "https:") {
      throw new Error("Use an SSH tunnel to localhost for private administration.");
    }
    const response = await fetch(base.origin + "/api/admin/external" + path, {
      method,
      cache: "no-store",
      redirect: "error",
      credentials: path.endsWith("/stream") ? "include" : "omit",
      headers: {
        Authorization: "Bearer " + token.trim(),
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
      signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(20000)]) : AbortSignal.timeout(20000),
    });
    if (!response.ok) {
      const message = (await response.json().catch(() => null))?.error;
      throw new Error(
        message ||
          (
            {
              401: "Check your external server token.",
              403: "Use a direct local connection. Proxies are blocked.",
              404: "Feature disabled or item unavailable. Check the backend configuration.",
            } as Record<number, string>
          )[response.status] ||
          "Request failed (" + response.status + ")",
      );
    }
    if (art) return response.blob();
    if (response.status !== 204) return response.json();
  }

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setNotice("");
    try {
      await action();
    } catch (e) {
      setNotice(e instanceof Error ? e.message : "Connection failed");
    } finally {
      setBusy(false);
    }
  }

  async function load() {
    clearSelection();
    setSources(await request());
  }

  async function browse(source: Source, filters: Filter, n: number) {
    const version = ++browseVersion.current;
    const params = new URLSearchParams({ ...filters, page: String(n) });
    const data = await request("/" + source.id + "/browse?" + params);
    if (version !== browseVersion.current) return;
    setPage(data);
    setFilter(filters);
  }

  async function inspect(source: Source) {
    clearSelection();
    await browse(source, initialFilter, 1);
    setSelected(source);
  }

  async function submit(approve: boolean, raw = input) {
    if (!selected) return;
    setStage(approve ? "Importing" : "Reviewing");
    try {
      const value = raw.trim();
      const batch = value.startsWith("/") ? { manifest: value } : { entries: JSON.parse(value) };
      const result: Review = await request("/" + selected.id + (approve ? "/import" : "/review"), "POST", {
        ...batch,
        approval: approve ? review?.digest : undefined,
      });
      if (!approve) {
        setStage(result.new.length ? "Awaiting approval" : "No new entries");
        setReview(result);
        return;
      }
      await browse(selected, initialFilter, 1);
      setReview(null);
      setInput("");
      setStage("Imported");
      setNotice("Added " + result.new.length + " external entries. Local library unchanged.");
    } catch (e) {
      setStage("Failed");
      throw e;
    }
  }

  async function play(selection: Selection) {
    if (!selected) return;
    await closePlayer();
    const root = "/" + selected.id + "/items/" + selection.item.id;
    const path = root + "/stream";
    await request(path, "POST");
    cleanup.current = async () => {
      try {
        await request(path, "DELETE");
      } catch {
        /* Cookie expires independently. */
      }
    };
    setPlayer({
      selection,
      playback: {
        url: externalBase().origin + "/api/admin/external" + path,
        caption: (i) => request(root + "/subtitles?track=" + i, "GET", undefined, true),
      },
    });
    requestAnimationFrame(() => playerBox.current?.scrollIntoView({ block: "nearest" }));
  }

  function prepare(entries: Entry[]) {
    const json = JSON.stringify(entries);
    setInput(json);
    setReview(null);
    run(() => submit(false, json));
  }

  return (
    <Group
      title="External Media Servers"
      description="Optional ISP catalog · Separate from local files"
      actions={
        <Button
          disabled={busy}
          icon={<Server size={15} />}
          onClick={() => {
            setOpen(!open);
            setToken("");
            setSources(null);
            clearSelection();
            setNotice("");
            setForm(blank);
          }}
        >
          {open ? "Close & lock" : "Manage"}
        </Button>
      }
    >
      {open && (
        <fieldset disabled={busy} className="space-y-4 p-4 text-sm disabled:opacity-70">
          {!safePage ? (
            <div className="space-y-2">
              <p>
                Open Settings through an SSH tunnel to protect the administrator token on this HTTP network.
              </p>
              <code className="block break-all text-xs">
                ssh -N -L 3008:127.0.0.1:3008 -L 8252:127.0.0.1:8252 user@{window.location.hostname}
              </code>
              <p>
                Replace user with your SSH username, then open{" "}
                <a className="underline" href="http://localhost:3008/settings?tab=storage">
                  Storage on localhost
                </a>
                .
              </p>
            </div>
          ) : !sources ? (
            <>
              <p className="text-white/60">
                The ISP build includes DhakaMovie as a disabled preset. Use the administrator token from
                backend/.env.isp.local or your backend environment. The catalog uses a separate SQLite file.
              </p>
              <Field label="Administrator token">
                <input
                  className={inputClass}
                  type="password"
                  autoComplete="off"
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                />
              </Field>
              <Button disabled={token.trim().length < 32} onClick={() => run(load)}>
                Unlock
              </Button>
            </>
          ) : (
            <>
              {sources.map((source) => (
                <div
                  key={source.id}
                  className="flex flex-wrap items-center gap-2 border-b border-white/10 pb-3"
                >
                  <div className="mr-auto min-w-0">
                    <strong>{source.name}</strong>
                    <p className="break-all text-xs text-white/60">
                      {source.address} · {source.ip} · {source.enabled ? "Enabled" : "Disabled"}
                    </p>
                  </div>
                  <Button
                    size="sm"
                    aria-expanded={selected?.id === source.id}
                    onClick={() =>
                      selected?.id === source.id ? clearSelection() : run(() => inspect(source))
                    }
                  >
                    {selected?.id === source.id ? "Close overview" : "ISP overview"}
                  </Button>
                  <Button
                    size="sm"
                    onClick={() =>
                      run(async () => {
                        await request("/" + source.id, "PUT", { enabled: !source.enabled });
                        await load();
                        if (!source.enabled) await inspect({ ...source, enabled: true });
                      })
                    }
                  >
                    {source.enabled ? "Disable" : "Test & enable"}
                  </Button>
                  <Button
                    size="sm"
                    variant="danger"
                    onClick={() => {
                      if (
                        window.confirm(
                          "Remove " + source.name + " and its external entries? Local files stay intact.",
                        )
                      )
                        run(async () => {
                          await request("/" + source.id, "DELETE");
                          await load();
                        });
                    }}
                  >
                    Remove
                  </Button>
                  {selected?.id === source.id && (
                    <div className="w-full min-w-0 space-y-3 rounded-xl bg-white/5 p-3">
                      <strong>ISP overview · {selected.name}</strong>
                      {automatic ? (
                        <ProviderIndex
                          key={selected.id}
                          request={(method) => request("/" + selected.id + "/index", method)}
                          refresh={() => browse(selected, filter, page?.page ?? 1)}
                        />
                      ) : (
                      <ISPScanStatus
                        enabled={selected.enabled}
                        status={scanStatus}
                        onStop={() => controller.current?.abort()}
                        stage={stage}
                        imported={page?.source.last_import}
                      />
                      )}
                      <div ref={playerBox}>
                        {player && (
                          <ExternalPlayer
                            selection={player.selection}
                            playback={player.playback}
                            onClose={() => void closePlayer()}
                          />
                        )}
                      </div>
                      <fieldset disabled={scanning} className="min-w-0">
                        {page && (
                          <ExternalCatalog
                            key={selected.id + "-" + page.source.preference}
                            page={page}
                            play={(selection) => run(() => play(selection))}
                            filter={filter}
                            enabled={selected.enabled}
                            browse={(f, n) => run(() => browse(selected, f, n))}
                            refresh={(id) =>
                              run(async () => {
                                await request("/" + selected.id + "/items/" + id + "/metadata", "POST");
                                await browse(selected, filter, page.page);
                                setNotice("TMDB details saved in the external catalog.");
                              })
                            }
                            preference={(value) =>
                              run(async () => {
                                await request("/" + selected.id, "PUT", { preference: value });
                                setReview(null);
                                await browse(selected, initialFilter, 1);
                              })
                            }
                            artwork={(id, asset) =>
                              request(
                                "/" + selected.id + "/items/" + id + "/art/" + asset,
                                "GET",
                                undefined,
                                true,
                              )
                            }
                            probe={(id, title) =>
                              run(async () => {
                                const result = await request(
                                  "/" + selected.id + "/items/" + id + "/probe",
                                  "POST",
                                );
                                await browse(selected, filter, page.page);
                                setNotice(
                                  title +
                                    (result.passed
                                      ? " returned all 1,024 requested bytes."
                                      : " failed the byte-range test."),
                                );
                              })
                            }
                          />
                        )}
                      </fieldset>
                      {selected.enabled && (
                        <>
                          <details open={!automatic}>
                          <summary className="cursor-pointer pt-3 font-medium">{automatic ? "Manual discovery and import" : "Scan and import"}</summary>
                          {automatic && (scanStatus || stage) && (
                            <ISPScanStatus enabled status={scanStatus} stage={stage} onStop={() => controller.current?.abort()} />
                          )}
                          <ExternalDiscovery
                            progress={(status, ctrl) => {
                              controller.current = ctrl;
                              setScanStatus(status);
                              setStage("");
                            }}
                            scan={async (path, signal) => {
                              setReview(null);
                              setNotice("");
                              return request(
                                "/" + selected.id + "/discover",
                                "POST",
                                { page: path },
                                false,
                                signal,
                              );
                            }}
                            review={prepare}
                          />
                          <fieldset disabled={scanning} className="space-y-3">
                            <ManualEntry review={(entry) => prepare([entry])} />
                            <Field
                              label="Catalog JSON or same-server manifest path"
                              hint="Up to 500 entries per batch. Use an authorized feed or enter titles manually."
                            >
                              <textarea
                                className={inputClass}
                                rows={3}
                                value={input}
                                placeholder={'[{"title":"Sample","path":"/media/sample.mp4"}]'}
                                onChange={(e) => {
                                  setStage("");
                                  setInput(e.target.value);
                                  setReview(null);
                                }}
                              />
                            </Field>
                            <Button disabled={!input.trim()} onClick={() => run(() => submit(false))}>
                              Scan & review entries
                            </Button>
                            {review && (
                              <div className="space-y-2">
                                <p>
                                  {review.new.length} new · {review.skipped} repeated paths ·{" "}
                                  {review.local_movies} local movie matches
                                </p>
                                <ul className="max-h-44 overflow-auto break-all text-xs text-white/65">
                                  {review.new.map((e) => (
                                    <li key={e.path}>
                                      {e.title} {e.episode ? "S" + e.season + " E" + e.episode : ""}{" "}
                                      {e.quality} {e.tmdb_id ? " · TMDB " + e.tmdb_id : ""} · {e.path}
                                      {e.captions?.map((t, i) => (
                                        <div key={i}>
                                          Subtitles · {t.language} · {t.path}
                                        </div>
                                      ))}
                                      {e.poster_path && <div>Poster · {e.poster_path}</div>}
                                      {e.banner_path && <div>Banner · {e.banner_path}</div>}
                                    </li>
                                  ))}
                                </ul>
                                <Button
                                  variant="primary"
                                  disabled={!review.new.length}
                                  onClick={() => run(() => submit(true))}
                                >
                                  Add reviewed entries to external catalog
                                </Button>
                              </div>
                            )}
                          </fieldset>
                          </details>
                        </>
                      )}
                    </div>
                  )}
                </div>
              ))}
              <p className="font-semibold">Add a server</p>
              <div className="grid gap-3 md:grid-cols-3">
                {(["name", "address", "ip"] as const).map((key, i) => (
                  <Field key={key} label={["Name", "HTTPS address", "Approved IPv4"][i]}>
                    <input
                      className={inputClass}
                      placeholder={["My server", "https://media.example.org", "192.0.2.1"][i]}
                      value={form[key]}
                      onChange={(e) => {
                        setForm({ ...form, [key]: e.target.value });
                        setNotice("");
                      }}
                    />
                  </Field>
                ))}
              </div>
              <p className="text-xs text-white/60">
                Approve only a trusted server. Connections use this exact IP on port 443 and verify the
                hostname.
              </p>
              <div className="flex flex-wrap gap-2">
                <Button
                  onClick={() =>
                    run(async () => {
                      await request("/test", "POST", form);
                      setNotice("HTTPS connection succeeded. Nothing saved.");
                    })
                  }
                >
                  Test connection
                </Button>
                <Button
                  variant="primary"
                  onClick={() =>
                    run(async () => {
                      await request("", "POST", form);
                      setForm(blank);
                      await load();
                    })
                  }
                >
                  Test & add server
                </Button>
              </div>
            </>
          )}
          <p role="status" className="break-words text-white/80">
            {busy ? "Working…" : notice}
          </p>
        </fieldset>
      )}
    </Group>
  );
}
