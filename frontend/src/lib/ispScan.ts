// One interactive scan. The queue and candidates are transient until review.
export type Result<T> = { page: string; title: string; pages: string[]; entries: T[]; limited: boolean };
export type ScanStatus = {
  phase: "Scanning" | "Completed" | "Stopped" | "Partial" | "Failed";
  current: string;
  checked: number;
  failed: number;
  found: number;
  pending: number;
  started: number;
  finished?: number;
};
export async function scanPages<T extends { path: string }>(
  initial: Result<T>,
  linked: boolean,
  visited: Set<string>,
  controller: AbortController,
  getPage: (path: string, signal: AbortSignal) => Promise<Result<T>>,
  update: (status: ScanStatus) => void,
  pause = 500,
) {
  const queue = linked ? [...initial.pages] : [initial.page];
  const found = new Map(initial.entries.map((e) => [e.path, e]));
  const failures: string[] = [];
  const started = Date.now();
  const signal = controller.signal;
  let checked = 0,
    limited = initial.limited,
    title = initial.title,
    page = initial.page;
  const report = (phase: ScanStatus["phase"], current = "") => {
    update({
      phase,
      current,
      checked,
      failed: failures.length,
      found: found.size,
      pending: queue.length,
      started,
      finished: phase === "Scanning" ? undefined : Date.now(),
    });
  };
  while (queue.length && checked < (linked ? 10 : 1) && found.size < 100 && !signal.aborted) {
    const next = queue.shift()!;
    if (visited.has(next)) continue;
    report("Scanning", next.split("?")[0]);
    try {
      const data = await getPage(next, signal);
      if (signal.aborted) {
        queue.unshift(next);
        break;
      }
      visited.add(next);
      visited.add(data.page);
      if (!linked) {
        title = data.title;
        page = data.page;
      }
      limited ||= data.limited;
      for (const entry of data.entries) {
        if (found.size >= 100) {
          limited = true;
          break;
        }
        if (!found.has(entry.path)) found.set(entry.path, entry);
      }
      for (const link of data.pages) {
        if (visited.has(link) || queue.includes(link)) continue;
        if (queue.length >= 100) {
          limited = true;
          break;
        }
        if (link.includes("/watch/")) queue.unshift(link);
        else queue.push(link);
      }
    } catch (e) {
      if (signal.aborted) {
        queue.unshift(next);
        break;
      }
      failures.push(linked ? next : e instanceof Error ? e.message : "Could not read page");
      visited.add(next);
    }
    checked++;
    if (failures.length >= 3) break;
    if (linked && checked < 10 && queue.length && !signal.aborted) {
      report("Scanning");
      if (pause) await new Promise((resolve) => setTimeout(resolve, pause));
    }
  }
  const phase = signal.aborted
    ? "Stopped"
    : failures.length === checked && checked > 0
      ? "Failed"
      : failures.length
        ? "Partial"
        : "Completed";
  report(phase);
  return { result: { page, title, entries: Array.from(found.values()), pages: queue, limited }, failures };
}
