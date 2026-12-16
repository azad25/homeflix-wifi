// The connect screen: reconnect to the last server, else look on the home
// network, else let the user pick or type an address.
(() => {
  const invoke = (cmd, args) => window.__TAURI__.core.invoke(cmd, args);
  const $ = (id) => document.getElementById(id);
  const changing = new URLSearchParams(location.search).has("change");
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  let saved = null;

  const show = (id) => {
    for (const p of document.querySelectorAll(".panel")) p.classList.toggle("is-active", p.id === id);
  };
  const splash = (text) => {
    $("splash-text").textContent = text;
    show("splash");
  };
  const hostOf = (url) => {
    try {
      return new URL(url).host;
    } catch (_) {
      return url;
    }
  };

  // Keeps the splash up long enough to read, so it never flickers.
  const atLeast = async (ms, promise) => {
    const [result] = await Promise.allSettled([promise, sleep(ms)]);
    if (result.status === "rejected") throw result.reason;
    return result.value;
  };

  async function connect(address, label) {
    splash(`Connecting to ${label || hostOf(address)}`);
    await atLeast(700, invoke("connect", { address }));
    // The window now loads HomeFlix; nothing more to do here.
  }

  function picker(servers, message) {
    const list = $("servers");
    list.replaceChildren();
    for (const s of servers) {
      const li = document.createElement("li");
      const b = document.createElement("button");
      b.type = "button";
      b.className = "server" + (saved && hostOf(saved) === hostOf(s.url) ? " is-last" : "");
      b.innerHTML = '<span class="badge">H</span><span class="meta"><span class="name"></span><span class="addr"></span></span><span class="go">›</span>';
      b.querySelector(".name").textContent = s.name;
      b.querySelector(".addr").textContent = hostOf(s.url);
      b.addEventListener("click", () => attempt(s.url, s.name));
      li.appendChild(b);
      list.appendChild(li);
    }
    $("picker-title").textContent = servers.length ? "Choose your HomeFlix" : "Connect to HomeFlix";
    $("picker-hint").textContent = servers.length
      ? "Found on your home network"
      : "No server answered on this network. Type its address below.";
    $("error").textContent = message || "";
    if (!$("address").value) $("address").value = saved ? hostOf(saved) : "";
    show("picker");
    if (!servers.length) $("address").focus();
  }

  let lastServers = [];
  async function attempt(address, label) {
    try {
      await connect(address, label);
    } catch (e) {
      picker(lastServers, String(e));
    }
  }

  async function search(auto) {
    splash("Looking for HomeFlix on your network");
    let servers = [];
    try {
      servers = await atLeast(900, invoke("find_servers"));
    } catch (e) {
      console.warn("discovery failed", e);
    }
    lastServers = servers;
    if (auto && servers.length === 1) return attempt(servers[0].url, servers[0].name);
    picker(servers);
  }

  $("manual").addEventListener("submit", async (e) => {
    e.preventDefault();
    const address = $("address").value.trim();
    if (!address) {
      $("error").textContent = "Type the address of your HomeFlix server.";
      return;
    }
    $("connect").disabled = true;
    try {
      await attempt(address);
    } finally {
      $("connect").disabled = false;
    }
  });
  $("again").addEventListener("click", () => search(false));

  (async () => {
    try {
      saved = await invoke("saved_server");
    } catch (_) {}
    if (saved && !changing) {
      try {
        await connect(saved);
        return;
      } catch (_) {
        // The saved server is off or moved; look for it.
      }
    }
    await search(!changing);
  })();
})();
