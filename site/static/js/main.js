// HomeFlix site: nav, hero slider, rows, modal, reveal, docs helpers.
(() => {
  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;

  // Nav: glass on scroll, mobile menu
  const nav = $(".nav");
  if (nav) {
    const onScroll = () => nav.classList.toggle("scrolled", scrollY > 30);
    onScroll();
    addEventListener("scroll", onScroll, { passive: true });
    const btn = $(".menu-btn");
    btn && btn.addEventListener("click", () => nav.classList.toggle("open"));
  }

  // Hero: animated scenes in the style of the app's artwork, crossfading slides
  const THEMES = {
    dusk:    { sky: ["#0d0716", "#2e1626", "#7a3f26"], moon: "#f6c76b", edge: "#d9a04a", hills: ["#3a1d26", "#24121a", "#0d070a"], accent: "#ffc58a" },
    teal:    { sky: ["#020c12", "#06262b", "#0e4a47"], moon: "#8fe3cf", edge: "#5fbfa9", hills: ["#124541", "#0b2f2d", "#051514"], accent: "#9ff0dc" },
    violet:  { sky: ["#07061a", "#1f1745", "#4a2f6e"], moon: "#efd7ff", edge: "#c3a2e0", hills: ["#2d2160", "#1c1440", "#0b081b"], accent: "#d9b8ff" },
    crimson: { sky: ["#0c0307", "#2e0812", "#6e1620"], moon: "#ffb59e", edge: "#e08a72", hills: ["#3f101a", "#270910", "#0e0407"], accent: "#ff9a9a" },
  };
  const scene = (name, seed) => {
    const t = THEMES[name];
    let r = seed;
    const rnd = () => ((r = (r * 9301 + 49297) % 233280) / 233280);
    let stars = "";
    for (let k = 0; k < 90; k++) {
      const x = (rnd() * 1600).toFixed(0), y = (rnd() * 520).toFixed(0), s = (rnd() * 1.6 + 0.4).toFixed(2);
      stars += `<circle class="star" cx="${x}" cy="${y}" r="${s}" fill="#fff" style="--t:${(3 + rnd() * 4).toFixed(1)}s;--d:${(-rnd() * 6).toFixed(1)}s"/>`;
    }
    const id = name + seed;
    return `<svg viewBox="0 0 1600 900" preserveAspectRatio="xMidYMid slice" xmlns="http://www.w3.org/2000/svg">
      <defs>
        <linearGradient id="s${id}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${t.sky[0]}"/><stop offset=".55" stop-color="${t.sky[1]}"/><stop offset="1" stop-color="${t.sky[2]}"/></linearGradient>
        <radialGradient id="h${id}"><stop offset="0" stop-color="${t.moon}" stop-opacity=".55"/><stop offset=".4" stop-color="${t.moon}" stop-opacity=".16"/><stop offset="1" stop-color="${t.moon}" stop-opacity="0"/></radialGradient>
        <radialGradient id="m${id}" cx=".4" cy=".38" r=".7"><stop offset="0" stop-color="${t.moon}"/><stop offset=".75" stop-color="${t.moon}"/><stop offset="1" stop-color="${t.edge}"/></radialGradient>
      </defs>
      <g class="kb">
        <rect width="1600" height="900" fill="url(#s${id})"/>
        <g>${stars}</g>
        <circle class="halo" cx="1140" cy="390" r="430" fill="url(#h${id})"/>
        <circle class="moon" cx="1140" cy="390" r="150" fill="url(#m${id})"/>
        <ellipse cx="1000" cy="640" rx="900" ry="90" fill="${t.moon}" opacity=".08"/>
        <path class="hill" fill="${t.hills[0]}" d="M-100 620 C 200 540 420 600 640 585 S 1080 520 1320 560 S 1640 600 1760 570 V 900 H -100 Z"/>
        <path class="hill h2" fill="${t.hills[1]}" d="M-100 700 C 180 640 460 690 760 660 S 1220 640 1460 680 S 1700 690 1760 670 V 900 H -100 Z"/>
        <path class="hill h3" fill="${t.hills[2]}" d="M-100 780 C 260 730 560 770 880 750 S 1380 730 1760 760 V 900 H -100 Z"/>
      </g>
    </svg>`;
  };

  $$(".spot-scene").forEach((el, k) => el.insertAdjacentHTML("afterbegin", `<div class="scene active">${scene(el.dataset.theme, 101 + k)}</div>`));

  const hero = $(".hero");
  if (hero) {
    const scenes = $$(".scene", hero);
    scenes.forEach((el, k) => (el.innerHTML = scene(el.dataset.theme, 17 + k * 31)));
    const slides = $$(".slide", hero);
    const thumbs = $$(".thumb-btn", hero);
    const DURATION = 8000;
    let i = 0, start = 0, paused = false, elapsed = 0;

    const show = (n) => {
      i = (n + slides.length) % slides.length;
      [scenes, slides, thumbs].forEach((list) => list.forEach((el, k) => el.classList.toggle("active", k === i)));
      thumbs.forEach((b, k) => ($("b", b).style.width = k < i ? "100%" : "0"));
      hero.style.setProperty("--accent", THEMES[scenes[i].dataset.theme].accent);
      // restart the slow zoom on the scene that comes in
      const kb = $(".kb", scenes[i]);
      if (kb) { kb.style.animation = "none"; void kb.getBoundingClientRect(); kb.style.animation = ""; }
      elapsed = 0;
      start = performance.now();
    };
    const tick = (t) => {
      if (!paused) {
        const p = Math.min(1, (elapsed + t - start) / DURATION);
        $("b", thumbs[i]).style.width = p * 100 + "%";
        if (p >= 1) show(i + 1);
      }
      requestAnimationFrame(tick);
    };
    const pause = () => { if (!paused) { paused = true; elapsed += performance.now() - start; } };
    const resume = () => { if (paused) { paused = false; start = performance.now(); } };

    thumbs.forEach((b, k) => b.addEventListener("click", () => show(k)));
    $(".hero-content", hero).addEventListener("mouseenter", pause);
    $(".hero-content", hero).addEventListener("mouseleave", resume);
    document.addEventListener("visibilitychange", () => (document.hidden ? pause() : resume()));
    addEventListener("keydown", (e) => {
      if ($(".modal.open") || scrollY > innerHeight * 0.6) return;
      if (e.key === "ArrowRight") show(i + 1);
      if (e.key === "ArrowLeft") show(i - 1);
    });
    let x0 = null;
    hero.addEventListener("touchstart", (e) => (x0 = e.touches[0].clientX), { passive: true });
    hero.addEventListener("touchend", (e) => {
      if (x0 === null) return;
      const dx = e.changedTouches[0].clientX - x0;
      if (Math.abs(dx) > 50) show(i + (dx < 0 ? 1 : -1));
      x0 = null;
    });
    // gentle parallax of the scene while scrolling past the hero
    if (!reduced) {
      const sc = $(".scenes", hero);
      addEventListener("scroll", () => {
        if (scrollY < innerHeight) sc.style.transform = `translate3d(0, ${scrollY * 0.25}px, 0)`;
      }, { passive: true });
    }
    show(0);
    if (!reduced) requestAnimationFrame(tick);
  }

  // Row arrows
  $$("[data-row]").forEach((ctrl) => {
    const row = document.getElementById(ctrl.dataset.row);
    if (!row) return;
    const step = () => row.clientWidth * 0.8;
    $(".prev", ctrl)?.addEventListener("click", () => row.scrollBy({ left: -step(), behavior: "smooth" }));
    $(".next", ctrl)?.addEventListener("click", () => row.scrollBy({ left: step(), behavior: "smooth" }));
  });

  // Title-card modal for screenshots
  const modal = $(".modal");
  if (modal) {
    const img = $("img", modal), title = $("h3", modal), text = $("p", modal), chips = $(".meta", modal);
    let last = null;
    const open = (card) => {
      last = card;
      img.src = card.dataset.full || $("img", card).src;
      img.alt = $("img", card).alt;
      title.textContent = $("h3", card).textContent;
      text.textContent = card.dataset.desc || $("p", card).textContent;
      chips.innerHTML = "";
      (card.dataset.chips || "").split("|").filter(Boolean).forEach((c) => {
        const s = document.createElement("span");
        s.className = "chip";
        s.textContent = c;
        chips.appendChild(s);
      });
      modal.classList.add("open");
      document.body.style.overflow = "hidden";
      $(".modal-close", modal).focus();
    };
    const close = () => {
      modal.classList.remove("open");
      document.body.style.overflow = "";
      last && last.focus();
    };
    $$(".card[data-desc]").forEach((c) => c.addEventListener("click", () => open(c)));
    $(".modal-backdrop", modal).addEventListener("click", close);
    $(".modal-close", modal).addEventListener("click", close);
    addEventListener("keydown", (e) => e.key === "Escape" && modal.classList.contains("open") && close());
  }

  // Reveal on scroll
  const io = "IntersectionObserver" in window && !reduced
    ? new IntersectionObserver((es) => es.forEach((e) => e.isIntersecting && (e.target.classList.add("in"), io.unobserve(e.target))), { rootMargin: "0px 0px -8% 0px" })
    : null;
  $$(".row > .card, .row > .rank").forEach((el) => el.classList.add("rise"));
  $$(".row, .grid, .steps").forEach((list) => [...list.children].forEach((el, k) => el.style.setProperty("--i", k)));
  $$(".reveal, .rise").forEach((el) => (io ? io.observe(el) : el.classList.add("in")));

  // Docs: copy buttons and active section in the sidebar
  $$(".doc pre").forEach((pre) => {
    const b = document.createElement("button");
    b.className = "copy";
    b.type = "button";
    b.textContent = "Copy";
    b.addEventListener("click", async () => {
      const code = pre.querySelector("code")?.innerText ?? pre.innerText;
      try { await navigator.clipboard.writeText(code.replace(/\n?Copy$/, "")); b.textContent = "Copied"; }
      catch { b.textContent = "Select and copy"; }
      setTimeout(() => (b.textContent = "Copy"), 1600);
    });
    pre.appendChild(b);
  });
  const links = $$(".toc a");
  if (links.length && "IntersectionObserver" in window) {
    const map = new Map(links.map((a) => [a.getAttribute("href").slice(1), a]));
    const spy = new IntersectionObserver((es) => {
      es.forEach((e) => {
        if (e.isIntersecting) {
          links.forEach((a) => a.classList.remove("active"));
          map.get(e.target.id)?.classList.add("active");
        }
      });
    }, { rootMargin: "-20% 0px -70% 0px" });
    $$(".doc section[id]").forEach((s) => spy.observe(s));
  }
})();
