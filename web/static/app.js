(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const body = document.body;
  const basePath = body.dataset.basePath || "";
  const origin = body.dataset.publicUrl || window.location.origin;
  const defaultWeeks = body.dataset.defaultWeeks || "4";

  const apiKey = $("apiKey"), weeks = $("weeks"), overdue = $("overdue"), name = $("name");
  const status = $("status"), result = $("result"), url = $("url"), webcal = $("webcal"), copy = $("copy");

  let token = "";
  let lastKey = "";
  let seq = 0;
  let timer = null;

  function setStatus(text, kind) {
    status.textContent = text;
    status.className = "status" + (kind ? " " + kind : "");
  }

  function feedURL() {
    const params = new URLSearchParams();
    const w = parseInt(weeks.value, 10);
    if (w > 0 && String(w) !== defaultWeeks) params.set("weeks", String(w));
    if (overdue.value === "hide") params.set("overdue", "hide");
    const n = name.value.trim();
    if (n && n !== "tududi") params.set("name", n);
    const q = params.toString();
    return `${origin}${basePath}/cal/${token}.ics${q ? "?" + q : ""}`;
  }

  function render() {
    if (!token) {
      result.hidden = true;
      return;
    }
    const u = feedURL();
    url.value = u;
    webcal.href = u.replace(/^https?:/, "webcal:");
    result.hidden = false;
  }

  async function makeToken() {
    const key = apiKey.value.trim();
    if (key === lastKey) return;
    lastKey = key;
    token = "";
    render();
    if (!key) {
      setStatus("");
      return;
    }
    if (!key.startsWith("tt_")) {
      setStatus("A tududi API key starts with tt_", "error");
      return;
    }
    const mine = ++seq;
    setStatus("Checking the key with tududi…");
    try {
      const resp = await fetch(`${basePath}/api/link`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ apiKey: key }),
      });
      const data = await resp.json().catch(() => ({}));
      if (mine !== seq) return; // a newer key was typed meanwhile
      if (!resp.ok || !data.token) {
        setStatus(data.error || `Error ${resp.status}`, "error");
        return;
      }
      token = data.token;
      const who = data.email || data.name || "your account";
      setStatus(`Connected as ${who}${data.timezone ? " · " + data.timezone : ""}`, "ok");
      render();
    } catch (e) {
      if (mine === seq) setStatus("Could not reach the server", "error");
    }
  }

  apiKey.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(makeToken, 400);
  });
  apiKey.addEventListener("paste", () => {
    clearTimeout(timer);
    timer = setTimeout(makeToken, 50);
  });
  for (const el of [weeks, overdue, name]) {
    el.addEventListener("input", render);
    el.addEventListener("change", render);
  }
  $("form").addEventListener("submit", (e) => e.preventDefault());

  $("toggleKey").addEventListener("click", (e) => {
    const show = apiKey.type === "password";
    apiKey.type = show ? "text" : "password";
    e.currentTarget.textContent = show ? "Hide" : "Show";
  });

  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(url.value);
    } catch {
      url.select();
      document.execCommand("copy");
    }
    copy.textContent = "Copied";
    setTimeout(() => (copy.textContent = "Copy"), 1500);
  });
  url.addEventListener("focus", () => url.select());
})();
