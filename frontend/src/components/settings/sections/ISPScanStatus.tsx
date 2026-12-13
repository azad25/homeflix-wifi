"use client";
import { useEffect, useState } from "react";
import type { ScanStatus } from "@/lib/ispScan";
import { Button } from "../ui";

export default function ISPScanStatus({
  enabled,
  status,
  onStop,
  stage,
  imported,
}: {
  enabled: boolean;
  status: ScanStatus | null;
  onStop: () => void;
  stage: string;
  imported?: string;
}) {
  const active = status?.phase === "Scanning";
  const [, tick] = useState(0);
  useEffect(() => {
    if (!active) return;
    const timer = setInterval(() => tick((n) => n + 1), 1000);
    return () => clearInterval(timer);
  }, [active]);
  const label = !enabled ? "Disabled" : stage || status?.phase || "Idle";
  const elapsed = status ? Math.floor(((status.finished ?? Date.now()) - status.started) / 1000) : 0;
  return (
    <section
      className="space-y-2 rounded-xl border border-white/10 bg-black/20 p-3"
      aria-label="ISP scan status"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h4 className="mr-auto font-medium">ISP scan status</h4>
        <span
          role="status"
          className={
            label === "Failed" || label === "Partial"
              ? "text-amber-200"
              : active
                ? "text-sky-300"
                : "text-white/80"
          }
        >
          {label}
        </span>
        {active && (
          <Button size="sm" variant="danger" onClick={onStop}>
            Stop scan
          </Button>
        )}
      </div>
      {active && <progress aria-label="Scanning ISP pages" className="block h-1 w-full accent-sky-400" />}
      {status && (
        <>
          <div className="grid grid-cols-2 gap-2 text-xs text-white/70 sm:grid-cols-4">
            {[
              [status.checked, "Pages checked"],
              [status.found, "Videos found"],
              [status.pending, "Queued links"],
              [status.failed, "Failed pages"],
            ].map(([n, k]) => (
              <span key={k}>
                <strong className="block text-base text-white tabular-nums">{n}</strong>
                {k}
              </span>
            ))}
          </div>
          <p className="break-all text-xs text-white/65">
            {elapsed}s ·{" "}
            {active
              ? status.current || "Waiting for the next page"
              : "Batch ended " + new Date(status.finished ?? status.started).toLocaleTimeString()}
          </p>
          {!active && status.pending > 0 && (
            <p className="text-xs text-white/65">
              More links are available. A completed batch covers up to 10 linked pages.
            </p>
          )}
        </>
      )}
      {!enabled ? (
        <p className="text-xs text-white/60">Test and enable this server to start scanning.</p>
      ) : (
        !status &&
        !stage && <p className="text-xs text-white/60">No scan running. Start one in Scan and import.</p>
      )}
      {imported && (
        <p className="text-xs text-white/60">Last approved import · {new Date(imported).toLocaleString()}</p>
      )}
    </section>
  );
}
