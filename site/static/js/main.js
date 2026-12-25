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

  // Hero slider with progress indicators
  const hero = $(".hero");
  if (hero) {
    const slides = $$(".slide", hero);
    const bars = $$(".indicator", hero);
    const DURATION = 7000;
    let i = 0, start = 0, raf = 0, paused = false, elapsed = 0;

    const show = (n) => {
      i = (n + slides.length) % slides.length;
      slides.forEach((s, k) => s.classList.toggle("active", k === i));
      bars.forEach((b, k) => {
        b.classList.toggle("active", k === i);
        b.classList.toggle("done", k < i);
        b.firstElementChild.style.width = k < i ? "100%" : "0";
      });
      elapsed = 0;
      start = performance.now();
    };
    const tick = (t) => {
      if (!paused) {
        const p = Math.min(1, (elapsed + t - start) / DURATION);
        bars[i].firstElementChild.style.width = p * 100 + "%";
        if (p >= 1) show(i + 1);
      }
      raf = requestAnimationFrame(tick);
    };
    const pause = () => { if (!paused) { paused = true; elapsed += performance.now() - start; } };
    const resume = () => { if (paused) { paused = false; start = performance.now(); } };

    bars.forEach((b, k) => b.addEventListener("click", () => show(k)));
    $(".arrow.prev", hero)?.addEventListener("click", () => show(i - 1));
    $(".arrow.next", hero)?.addEventListener("click", () => show(i + 1));
    hero.addEventListener("mouseenter", pause);
    hero.addEventListener("mouseleave", resume);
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
    show(0);
    if (!reduced) raf = requestAnimationFrame(tick);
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
  $$(".reveal").forEach((el) => (io ? io.observe(el) : el.classList.add("in")));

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
