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

  // Hero illustrations: one animated scene per slide, drawn as SVG.
  const ART_THEMES = {
    network: { bg: ["#07060f", "#120d24"], glow: "#e50914", glow2: "#6366f1", accent: "#ff7a7f" },
    living:  { bg: ["#05090d", "#0b1c22"], glow: "#2dd4bf", glow2: "#e50914", accent: "#9ff0dc" },
    desktop: { bg: ["#08061a", "#17113a"], glow: "#8b5cf6", glow2: "#e50914", accent: "#d9b8ff" },
    library: { bg: ["#0c0605", "#24120a"], glow: "#f59e0b", glow2: "#e50914", accent: "#ffc58a" },
  };
  const POSTER = ["#e50914", "#f59e0b", "#2dd4bf", "#8b5cf6", "#ec4899", "#38bdf8", "#84cc16", "#f97316"];
  const poster = (x, y, w, h, k, extra = "") =>
    `<g ${extra}><rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${Math.max(2, w / 10)}" fill="${POSTER[k % POSTER.length]}" opacity=".9"/>` +
    `<circle cx="${x + w * 0.62}" cy="${y + h * 0.38}" r="${w * 0.2}" fill="#fff" opacity=".55"/>` +
    `<path d="M${x} ${y + h * 0.78} Q ${x + w * 0.5} ${y + h * 0.58} ${x + w} ${y + h * 0.74} V ${y + h} H ${x} Z" fill="#000" opacity=".35"/></g>`;
  // A small HomeFlix screen: hero band plus a row of posters
  const appUI = (x, y, w, h, k = 0) => {
    const pw = w / 6.2, ph = pw * 1.45, gap = pw * 0.22;
    let row = "";
    for (let i = 0; i < 5; i++) row += poster(x + w * 0.06 + i * (pw + gap), y + h * 0.58, pw, Math.min(ph, h * 0.36), i + k);
    return `<rect x="${x}" y="${y}" width="${w}" height="${h}" fill="#0b0b10"/>` +
      `<rect x="${x}" y="${y}" width="${w}" height="${h * 0.52}" fill="url(#hero${k})"/>` +
      `<rect x="${x + w * 0.06}" y="${y + h * 0.2}" width="${w * 0.32}" height="${h * 0.07}" rx="3" fill="#fff" opacity=".9"/>` +
      `<rect x="${x + w * 0.06}" y="${y + h * 0.31}" width="${w * 0.22}" height="${h * 0.035}" rx="2" fill="#fff" opacity=".45"/>` +
      `<rect x="${x + w * 0.06}" y="${y + h * 0.4}" width="${w * 0.1}" height="${h * 0.07}" rx="${h * 0.035}" fill="#fff"/>` + row;
  };
  const defs = (t) => `<defs>
      <linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${t.bg[0]}"/><stop offset="1" stop-color="${t.bg[1]}"/></linearGradient>
      <radialGradient id="g1"><stop offset="0" stop-color="${t.glow}" stop-opacity=".45"/><stop offset="1" stop-color="${t.glow}" stop-opacity="0"/></radialGradient>
      <radialGradient id="g2"><stop offset="0" stop-color="${t.glow2}" stop-opacity=".3"/><stop offset="1" stop-color="${t.glow2}" stop-opacity="0"/></radialGradient>
      <linearGradient id="hero0" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#3b0a14"/><stop offset="1" stop-color="#e50914"/></linearGradient>
      <linearGradient id="hero1" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#0b2a2c"/><stop offset="1" stop-color="#2dd4bf"/></linearGradient>
      <linearGradient id="hero2" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#1c1440"/><stop offset="1" stop-color="#8b5cf6"/></linearGradient>
      <linearGradient id="hero3" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#3a1d06"/><stop offset="1" stop-color="#f59e0b"/></linearGradient>
      <linearGradient id="beam" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="${t.glow}" stop-opacity=".35"/><stop offset="1" stop-color="${t.glow}" stop-opacity="0"/></linearGradient>
    </defs>
    <rect width="1600" height="900" fill="url(#bg)"/>
    <circle class="orb" cx="1180" cy="430" r="460" fill="url(#g1)"/>
    <circle class="orb o2" cx="1450" cy="760" r="360" fill="url(#g2)"/>
    <g class="fit" transform="translate(110 25) scale(.85)">`;
  const flow = (d, k, dur = 3.2) =>
    `<path d="${d}" fill="none" stroke="rgba(255,255,255,.18)" stroke-width="2" stroke-dasharray="6 10"><animate attributeName="stroke-dashoffset" from="64" to="0" dur="1.6s" repeatCount="indefinite"/></path>` +
    [0, 1, 2].map((j) => `<g>${poster(-9, -13, 18, 26, k + j)}<animateMotion dur="${dur}s" begin="${(-j * dur) / 3}s" repeatCount="indefinite" rotate="0" path="${d}"/></g>`).join("");
  const server = (x, y) => {
    let bays = "";
    for (let i = 0; i < 4; i++) {
      bays += `<rect x="${x + 18}" y="${y + 52 + i * 40}" width="104" height="28" rx="6" fill="#1d1d26" stroke="rgba(255,255,255,.08)"/>` +
        `<circle cx="${x + 108}" cy="${y + 66 + i * 40}" r="4" fill="#22c55e"><animate attributeName="opacity" values="1;.2;1" dur="${0.8 + i * 0.35}s" repeatCount="indefinite"/></circle>` +
        `<rect x="${x + 30}" y="${y + 63 + i * 40}" width="46" height="5" rx="2" fill="rgba(255,255,255,.18)"/>`;
    }
    return `<g class="bob"><rect x="${x}" y="${y}" width="140" height="230" rx="18" fill="#13131a" stroke="rgba(255,255,255,.14)"/>` +
      `<rect x="${x + 18}" y="${y + 18}" width="22" height="22" rx="6" fill="#e50914"/><path d="M${x + 26} ${y + 24} l9 5 -9 5z" fill="#fff"/>` +
      `<rect x="${x + 48}" y="${y + 24}" width="60" height="9" rx="4" fill="rgba(255,255,255,.5)"/>${bays}</g>`;
  };

  const ART = {
    // 1. Your movies on every screen: the server streams to a laptop, a TV and a phone
    network: () => {
      const t = ART_THEMES.network;
      return defs(t) + `
      ${flow("M1190 450 C 1100 380 1020 360 990 330", 0)}
      ${flow("M1250 420 C 1300 330 1330 300 1370 270", 2)}
      ${flow("M1250 520 C 1320 580 1360 600 1400 620", 4, 2.6)}
      ${server(1150, 360)}
      <g class="bob b2">
        <rect x="830" y="190" width="250" height="160" rx="12" fill="#0f0f14" stroke="rgba(255,255,255,.16)"/>
        ${appUI(842, 202, 226, 136, 0)}
        <path d="M800 350 H1110 L1090 372 H820 Z" fill="#1c1c24" stroke="rgba(255,255,255,.12)"/>
      </g>
      <g class="bob b3">
        <rect x="1320" y="130" width="250" height="150" rx="10" fill="#0f0f14" stroke="rgba(255,255,255,.16)"/>
        ${appUI(1330, 140, 230, 130, 1)}
        <rect x="1435" y="280" width="20" height="30" fill="#1c1c24"/><rect x="1395" y="306" width="100" height="8" rx="4" fill="#1c1c24"/>
      </g>
      <g class="bob">
        <rect x="1380" y="560" width="96" height="180" rx="16" fill="#0f0f14" stroke="rgba(255,255,255,.18)"/>
        ${appUI(1388, 580, 80, 140, 2)}
      </g>
      <text x="1220" y="640" text-anchor="middle" font-family="Inter, sans-serif" font-size="15" fill="rgba(255,255,255,.55)" letter-spacing="3">YOUR SERVER</text>`;
    },
    // 2. Made for the big screen: a living room, two people on the couch, HomeFlix on the TV
    living: () => {
      const t = ART_THEMES.living;
      let rowA = "";
      for (let i = 0; i < 12; i++) rowA += poster(1030 + i * 74, 372, 62, 88, i);
      return defs(t) + `
      <rect x="760" y="700" width="900" height="200" fill="#04070a"/>
      <rect x="760" y="698" width="900" height="3" fill="rgba(255,255,255,.06)"/>
      <polygon class="beam" points="1010,470 1490,470 1600,900 860,900" fill="url(#beam)"/>
      <rect x="990" y="150" width="520" height="320" rx="14" fill="#08080b" stroke="rgba(255,255,255,.2)" stroke-width="3"/>
      <clipPath id="tvclip"><rect x="1004" y="164" width="492" height="292" rx="6"/></clipPath>
      <g clip-path="url(#tvclip)">
        <rect x="1004" y="164" width="492" height="292" fill="#0b0b10"/>
        <rect x="1004" y="164" width="492" height="190" fill="url(#hero1)"/>
        <circle cx="1390" cy="250" r="60" fill="#c9fff2" opacity=".7"><animate attributeName="cy" values="250;238;250" dur="6s" repeatCount="indefinite"/></circle>
        <path d="M1004 330 Q 1150 290 1300 320 T 1496 300 V 354 H 1004 Z" fill="#06201f"/>
        <rect x="1030" y="210" width="150" height="20" rx="4" fill="#fff"/>
        <rect x="1030" y="240" width="110" height="9" rx="4" fill="rgba(255,255,255,.55)"/>
        <rect x="1030" y="262" width="64" height="22" rx="11" fill="#fff"/><rect x="1102" y="262" width="80" height="22" rx="11" fill="rgba(255,255,255,.25)"/>
        <g>${rowA}<animateTransform attributeName="transform" type="translate" values="0 0; -444 0; 0 0" dur="18s" repeatCount="indefinite"/></g>
        <rect x="1028" y="368" width="66" height="96" rx="7" fill="none" stroke="#fff" stroke-width="3"><animate attributeName="x" values="1028;1102;1176;1102;1028" dur="8s" repeatCount="indefinite"/></rect>
      </g>
      <rect x="1220" y="470" width="60" height="12" fill="#121218"/>
      <g>
        <path d="M900 660 Q 900 600 960 600 H 1500 Q 1560 600 1560 660 V 760 H 900 Z" fill="#1a1216"/>
        <rect x="880" y="690" width="700" height="90" rx="26" fill="#241820"/>
        <rect x="860" y="650" width="70" height="140" rx="28" fill="#2c1d27"/><rect x="1530" y="650" width="70" height="140" rx="28" fill="#2c1d27"/>
      </g>
      <g class="viewer">
        <circle cx="1120" cy="560" r="46" fill="#0a0a0d"/>
        <path d="M1040 690 Q 1040 610 1120 610 Q 1200 610 1200 690 Z" fill="#0a0a0d"/>
        <path d="M1078 532 Q 1120 505 1162 532" stroke="${t.accent}" stroke-opacity=".5" stroke-width="3" fill="none"/>
      </g>
      <g class="viewer v2">
        <circle cx="1330" cy="572" r="42" fill="#0a0a0d"/>
        <path d="M1255 690 Q 1255 620 1330 620 Q 1405 620 1405 690 Z" fill="#0a0a0d"/>
        <path d="M1292 545 Q 1330 520 1368 545" stroke="${t.accent}" stroke-opacity=".5" stroke-width="3" fill="none"/>
        <path d="M1395 650 L 1440 560" stroke="#0a0a0d" stroke-width="22" stroke-linecap="round"/>
        <g class="popcorn"><path d="M1420 520 L 1470 520 L 1462 570 L 1428 570 Z" fill="#e50914"/><path d="M1432 520 V570 M1446 520 V570 M1458 520 V570" stroke="#fff" stroke-width="4" opacity=".8"/>
          <circle cx="1430" cy="514" r="9" fill="#fde68a"/><circle cx="1446" cy="508" r="10" fill="#fef3c7"/><circle cx="1462" cy="515" r="9" fill="#fde68a"/></g>
      </g>
      <g class="kernel"><circle cx="1450" cy="500" r="5" fill="#fef3c7"/></g>`;
    },
    // 3. Press pause, find more: the web player on a desktop with Skip Intro and the pause screen
    desktop: () => {
      const t = ART_THEMES.desktop;
      let cards = "";
      for (let i = 0; i < 5; i++) cards += poster(950 + i * 104, 395, 88, 126, i + 3);
      return defs(t) + `
      <rect x="760" y="720" width="900" height="180" fill="#07060f"/>
      <rect x="880" y="150" width="660" height="420" rx="16" fill="#0d0d12" stroke="rgba(255,255,255,.18)" stroke-width="3"/>
      <rect x="896" y="166" width="628" height="34" rx="8" fill="#16161e"/>
      <circle cx="914" cy="183" r="5" fill="#ff5f57"/><circle cx="932" cy="183" r="5" fill="#febc2e"/><circle cx="950" cy="183" r="5" fill="#28c840"/>
      <rect x="1080" y="174" width="260" height="18" rx="9" fill="#0d0d12"/>
      <text x="1210" y="188" text-anchor="middle" font-family="Inter, sans-serif" font-size="11" fill="rgba(255,255,255,.5)">HomeFlix</text>
      <clipPath id="vclip"><rect x="896" y="206" width="628" height="350" rx="6"/></clipPath>
      <g clip-path="url(#vclip)">
        <rect x="896" y="206" width="628" height="350" fill="url(#hero2)"/>
        <path d="M896 470 Q 1050 410 1200 450 T 1524 430 V 556 H 896 Z" fill="#120c28"/>
        <circle cx="1380" cy="300" r="54" fill="#f5e1ff" opacity=".75"/>
        <g class="pause-layer">
          <rect x="896" y="206" width="628" height="350" fill="#06050d" opacity=".72"/>
          <text x="930" y="262" font-family="Inter, sans-serif" font-size="12" letter-spacing="3" fill="rgba(255,255,255,.6)">PAUSED</text>
          <rect x="930" y="280" width="250" height="22" rx="4" fill="#fff"/>
          <rect x="930" y="312" width="180" height="9" rx="4" fill="rgba(255,255,255,.5)"/>
          <rect x="930" y="340" width="88" height="28" rx="14" fill="#fff"/>
          <g class="cards">${cards}</g>
        </g>
        <g class="skip"><rect x="1390" y="476" width="110" height="34" rx="8" fill="rgba(255,255,255,.95)"/>
          <text x="1445" y="498" text-anchor="middle" font-family="Inter, sans-serif" font-size="13" font-weight="700" fill="#000">Skip Intro</text></g>
        <rect x="920" y="530" width="580" height="5" rx="3" fill="rgba(255,255,255,.25)"/>
        <rect x="920" y="530" width="10" height="5" rx="3" fill="#e50914"><animate attributeName="width" values="40;560;40" dur="14s" repeatCount="indefinite"/></rect>
      </g>
      <path d="M1170 570 H1250 L1270 660 H1150 Z" fill="#15151c"/>
      <rect x="1080" y="660" width="260" height="14" rx="7" fill="#1b1b24"/>
      <rect x="1000" y="690" width="300" height="26" rx="8" fill="#14141b" stroke="rgba(255,255,255,.06)"/>
      <g class="steam"><rect x="1380" y="660" width="44" height="50" rx="8" fill="#2a1f3d"/><path d="M1424 672 q 18 0 18 14 q 0 14 -18 14" stroke="#2a1f3d" stroke-width="6" fill="none"/>
        <path d="M1394 650 q -8 -14 0 -26 q 8 -12 0 -24" stroke="rgba(255,255,255,.25)" stroke-width="3" fill="none"/></g>`;
    },
    // 4. Your library, organised: drives feed the server, which turns files into a wall of artwork
    library: () => {
      const t = ART_THEMES.library;
      let wall = "", files = "";
      for (let r = 0; r < 3; r++) for (let c = 0; c < 5; c++) {
        const k = r * 5 + c;
        wall += `<g class="tile-in" style="--k:${k}">${poster(1140 + c * 84, 170 + r * 120, 70, 102, k)}</g>`;
      }
      for (let j = 0; j < 4; j++) {
        files += `<g><rect x="-16" y="-20" width="32" height="40" rx="5" fill="#f5f5f7" opacity=".85"/><path d="M-8 -4 l12 6 -12 6z" fill="#e50914"/>` +
          `<animateMotion dur="3.6s" begin="${-j * 0.9}s" repeatCount="indefinite" path="M985 548 C 1020 500 1050 470 1110 440"/>` +
          `<animate attributeName="opacity" values="0;1;1;0" dur="3.6s" begin="${-j * 0.9}s" repeatCount="indefinite"/></g>`;
      }
      const drive = (x, y, lbl) => `<g class="bob"><rect x="${x}" y="${y}" width="150" height="56" rx="12" fill="#1a1512" stroke="rgba(255,255,255,.14)"/>` +
        `<circle cx="${x + 128}" cy="${y + 28}" r="5" fill="#f59e0b"><animate attributeName="opacity" values="1;.25;1" dur="1.1s" repeatCount="indefinite"/></circle>` +
        `<text x="${x + 20}" y="${y + 34}" font-family="Inter, sans-serif" font-size="14" fill="rgba(255,255,255,.7)">${lbl}</text></g>`;
      return defs(t) + `
      ${drive(830, 520, "Movies")}${drive(830, 592, "TV Shows")}${drive(830, 664, "USB drive")}
      <path d="M985 548 C 1020 500 1050 470 1110 440" fill="none" stroke="rgba(255,255,255,.16)" stroke-width="2" stroke-dasharray="6 10"><animate attributeName="stroke-dashoffset" from="64" to="0" dur="1.6s" repeatCount="indefinite"/></path>
      ${files}
      <rect x="1120" y="150" width="440" height="400" rx="20" fill="rgba(255,255,255,.03)" stroke="rgba(255,255,255,.08)"/>
      ${wall}
      <g class="bob b2"><rect x="1150" y="580" width="380" height="80" rx="16" fill="#15110e" stroke="rgba(255,255,255,.12)"/>
        <text x="1176" y="614" font-family="Inter, sans-serif" font-size="15" font-weight="700" fill="#fff">Matched with TMDB</text>
        <text x="1176" y="640" font-family="Inter, sans-serif" font-size="13" fill="rgba(255,255,255,.55)">Posters, cast, trailers, seasons</text>
        <circle cx="1500" cy="620" r="14" fill="#22c55e"/><path d="M1493 620 l5 5 9 -10" stroke="#fff" stroke-width="3" fill="none"/></g>`;
    },
  };
  const art = (name) => `<svg viewBox="0 0 1600 900" preserveAspectRatio="xMaxYMid slice" xmlns="http://www.w3.org/2000/svg"><g class="kb">${ART[name]().replace(/id="(\w+)"/g, `id="${name}-$1"`).replace(/url\(#(\w+)\)/g, `url(#${name}-$1)`)}</g></g></svg>`;

  $$(".spot-scene").forEach((el, k) => el.insertAdjacentHTML("afterbegin", `<div class="scene active">${scene(el.dataset.theme, 101 + k)}</div>`));

  const hero = $(".hero");
  if (hero) {
    const scenes = $$(".scene", hero);
    scenes.forEach((el) => (el.innerHTML = art(el.dataset.art)));
    if (reduced) $$("svg", hero).forEach((svg) => svg.pauseAnimations && svg.pauseAnimations());
    const slides = $$(".slide", hero);
    const thumbs = $$(".thumb-btn", hero);
    const DURATION = 8000;
    let i = 0, start = 0, paused = false, elapsed = 0;

    const show = (n) => {
      i = (n + slides.length) % slides.length;
      [scenes, slides, thumbs].forEach((list) => list.forEach((el, k) => el.classList.toggle("active", k === i)));
      thumbs.forEach((b, k) => ($("b", b).style.width = k < i ? "100%" : "0"));
      hero.style.setProperty("--accent", ART_THEMES[scenes[i].dataset.art].accent);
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
