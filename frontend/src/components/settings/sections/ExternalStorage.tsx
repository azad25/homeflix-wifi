"use client";

import { useState } from "react";
import { Server } from "lucide-react";
import { getApiUrl } from "@/lib/api";
import { Button, Field, Group, inputClass } from "../ui";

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
  const [notice, setNotice] = useState("");

  const safePage =
    !open || window.isSecureContext || ["localhost", "127.0.0.1"].includes(window.location.hostname);

  function clearSelection() {
    setSelected(null);
    setPage(null);
    setFilter(initialFilter);
    setInput("");
    setReview(null);
  }

  async function request(path = "", method = "GET", body?: unknown, art = false) {
    const base = new URL(getApiUrl(), window.location.href);
    if (!["localhost", "127.0.0.1"].includes(base.hostname) && base.protocol !== "https:") {
      throw new Error("Use an SSH tunnel to localhost for private administration.");
    }
    const response = await fetch(base.origin + "/api/admin/external" + path, {
      method,
      cache: "no-store",
      redirect: "error",
      credentials: "omit",
      headers: {
        Authorization: "Bearer " + token.trim(),
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
      signal: AbortSignal.timeout(20000),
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
    const params = new URLSearchParams({ ...filters, page: String(n) });
    const data = await request("/" + source.id + "/browse?" + params);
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
    const value = raw.trim();
    const batch = value.startsWith("/") ? { manifest: value } : { entries: JSON.parse(value) };
    const result: Review = await request("/" + selected.id + (approve ? "/import" : "/review"), "POST", {
      ...batch,
      approval: approve ? review?.digest : undefined,
    });
    if (!approve) {
      setReview(result);
      return;
    }
    await inspect(selected);
    setNotice("Added " + result.new.length + " external entries. Local library unchanged.");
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
                Off by default. Set HOMEFLIX_EXTERNAL_ADMIN_TOKEN on the server to a random value of at least
                32 characters and HOMEFLIX_EXTERNAL_DIR to a dedicated absolute directory. Restart the
                backend. Use localhost over SSH. External entries are saved in a separate SQLite file.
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
                      })
                    }
                  >
                    {source.enabled ? "Disable" : "Enable"}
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
                      {page && (
                        <ExternalCatalog
                          key={selected.id + "-" + page.source.preference}
                          page={page}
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
                      {selected.enabled && (
                        <>
                          <h4 className="pt-3 font-medium">Scan and import</h4>
                          <ExternalDiscovery
                            scan={async (path) => {
                              setBusy(true);
                              setReview(null);
                              setNotice("");
                              try {
                                return await request("/" + selected.id + "/discover", "POST", { page: path });
                              } finally {
                                setBusy(false);
                              }
                            }}
                            review={prepare}
                          />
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
                                    {e.title} {e.episode ? "S" + e.season + " E" + e.episode : ""} {e.quality}{" "}
                                    {e.tmdb_id ? " · TMDB " + e.tmdb_id : ""} · {e.path}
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
