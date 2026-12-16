// Injected by the HomeFlix desktop app into every page its window loads.
// It changes nothing on the server; it only makes the web app sit well in a
// native window: no scrollbars, room for the macOS window buttons, dragging
// from the top bar, and play/pause from media keys and the menus.
(() => {
  if (window.__hfx) return;

  const builtIn = location.protocol === "tauri:" || location.hostname === "tauri.localhost";
  const mac = /Mac/i.test(navigator.platform || navigator.userAgent);
  const invoke = (cmd, args) => {
    const t = window.__TAURI_INTERNALS__;
    if (t && typeof t.invoke === "function") return t.invoke(cmd, args).catch(() => {});
  };

  // ---- Media: the video that matters is the one with sound ----
  let lastChange = 0;
  const videos = () => Array.from(document.querySelectorAll("video"));
  const pick = () => {
    const all = videos();
    return (
      all.find((v) => !v.paused && !v.muted) ||
      all.filter((v) => !v.muted && v.currentTime > 0).sort((a, b) => b.currentTime - a.currentTime)[0] ||
      all.find((v) => !v.paused) ||
      null
    );
  };
  const media = (action) => {
    const v = pick();
    if (!v) return;
    if (action === "toggle") {
      // The system may already have handled this key through Now Playing;
      // a second toggle a moment later would undo it.
      if (Date.now() - lastChange < 400) return;
      if (v.paused) v.play().catch(() => {});
      else v.pause();
    } else if (action === "forward") {
      v.currentTime = Math.min((v.duration || Infinity) - 1, v.currentTime + 10);
    } else if (action === "back") {
      v.currentTime = Math.max(0, v.currentTime - 10);
    } else if (action === "mute") {
      v.muted = !v.muted;
    }
  };
  window.__hfx = { media };

  if (builtIn) return; // the connect screen styles itself

  // ---- Look ----
  const css = `
    html { scrollbar-width: none; background-color: #141414; }
    ::-webkit-scrollbar { width: 0 !important; height: 0 !important; background: transparent !important; }
    html, body { overscroll-behavior: none; }
    img, a { -webkit-user-drag: none; }
    ::selection { background: rgba(229, 9, 20, 0.45); }
    ${mac ? `
    /* Room for the window buttons, which sit over the top-left of the page. */
    nav.fixed.top-0 > div:first-child { padding-left: 92px !important; }
    ` : ""}
  `;
  const style = document.createElement("style");
  style.id = "hfx-desktop";
  style.textContent = css;
  const addStyle = () => {
    if (document.getElementById("hfx-desktop")) return;
    (document.head || document.documentElement).appendChild(style);
  };
  if (document.documentElement) addStyle();
  document.addEventListener("DOMContentLoaded", addStyle, { once: true });

  // ---- Drag the window from the top bar (macOS draws no title bar) ----
  const TOP = 56;
  const interactive = "a,button,input,textarea,select,video,iframe,label,summary,[role=button],[role=link],[role=tab],[role=menuitem],[contenteditable],[data-no-drag]";
  const onBar = (e) => e.clientY <= TOP && !(e.target instanceof Element && e.target.closest(interactive));
  document.addEventListener(
    "mousedown",
    (e) => {
      if (e.button !== 0 || e.detail > 1 || !onBar(e)) return;
      invoke("plugin:window|start_dragging", { label: "main" });
    },
    true
  );
  document.addEventListener(
    "dblclick",
    (e) => {
      if (onBar(e)) invoke("plugin:window|toggle_maximize", { label: "main" });
    },
    true
  );

  // Links that would open a new tab stay in the app window.
  document.addEventListener(
    "click",
    (e) => {
      const a = e.target instanceof Element ? e.target.closest("a[target=_blank]") : null;
      if (!a || !a.href) return;
      try {
        if (new URL(a.href).origin === location.origin) {
          e.preventDefault();
          location.href = a.href;
        }
      } catch (_) {}
    },
    true
  );

  // ---- Now Playing / media keys through the system media controls ----
  const session = navigator.mediaSession;
  const titleOf = () =>
    (document.title || "HomeFlix").replace(/\s*[|·\-–]\s*HomeFlix.*$/i, "").trim() || "HomeFlix";
  const artOf = (v) => {
    const og = document.querySelector('meta[property="og:image"]');
    const src = v.poster || (og && og.content) || "";
    return src ? [{ src: new URL(src, location.href).href, sizes: "512x512" }] : [];
  };
  const describe = (v) => {
    if (!session || typeof MediaMetadata === "undefined") return;
    try {
      session.metadata = new MediaMetadata({ title: titleOf(), artist: "HomeFlix", artwork: artOf(v) });
      const set = (name, fn) => {
        try {
          session.setActionHandler(name, fn);
        } catch (_) {}
      };
      set("play", () => v.play().catch(() => {}));
      set("pause", () => v.pause());
      set("seekbackward", (d) => (v.currentTime = Math.max(0, v.currentTime - ((d && d.seekOffset) || 10))));
      set("seekforward", (d) => (v.currentTime = v.currentTime + ((d && d.seekOffset) || 10)));
      set("seekto", (d) => d && typeof d.seekTime === "number" && (v.currentTime = d.seekTime));
    } catch (_) {}
  };
  let lastPosition = 0;
  document.addEventListener(
    "play",
    (e) => {
      const v = e.target;
      if (!(v instanceof HTMLVideoElement) || v.muted) return;
      lastChange = Date.now();
      describe(v);
      if (session) session.playbackState = "playing";
    },
    true
  );
  document.addEventListener(
    "pause",
    (e) => {
      const v = e.target;
      if (!(v instanceof HTMLVideoElement) || v.muted) return;
      lastChange = Date.now();
      if (session) session.playbackState = "paused";
    },
    true
  );
  document.addEventListener(
    "timeupdate",
    (e) => {
      const v = e.target;
      if (!session || !(v instanceof HTMLVideoElement) || v.muted || typeof session.setPositionState !== "function") return;
      if (Date.now() - lastPosition < 5000) return;
      lastPosition = Date.now();
      if (isFinite(v.duration) && v.duration > 0) {
        try {
          session.setPositionState({ duration: v.duration, position: Math.min(v.currentTime, v.duration), playbackRate: v.playbackRate || 1 });
        } catch (_) {}
      }
    },
    true
  );
})();
