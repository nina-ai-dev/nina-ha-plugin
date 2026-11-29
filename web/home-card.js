// The Home Assistant plugin's own cards (the user, 2026-11-29: "a more abstract binding of what Nina can do in Home
// Assistant"). Both talk to Nina only through her panel (/api/state, /api/do, /api/events, /api/recent): never to
// Home Assistant, whose devices she reaches only through her rules (the user's actuation policy; nina-plugins check).
//
//   nina-home-control-card   her Settings: the home in a sentence, and what she controls, by kind and room, as her
//                            discovery found it (her panel's plugins view: market.home). Read only: what she may reach is
//                            the Home Assistant token's (its user and permissions), not a list kept here (the user, 2026-11-29).
//   nina-home-log-card       her Home page: what she did in the home, in words: the action, its effect, a refusal, an
//                            error (her home tools' results, newest first).

const panelOf = (c) => c.panel || (location.port === "8770" || location.port === "8781" ? location.origin
  : location.protocol === "https:" ? `https://${location.hostname}` : `http://${location.hostname}:8770`);
const stream = (panel) => ((window.__ninaStreams ||= {})[panel] ||= (() => {
  const t = new EventTarget();
  const open = () => {
    const es = new EventSource(`${panel}/api/events`);
    for (const k of ["ev", "status"]) es.addEventListener(k, (m) => t.dispatchEvent(new MessageEvent(k, { data: m.data })));
    es.onerror = () => { es.close(); setTimeout(open, 5000); };
  };
  open(); return t;
})());
const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// the kinds, as she and the person say them; their order in the card
const KINDS = [["light", "Lights", "lights"], ["ventilation", "Ventilation", "ventilation units"], ["heating", "Heating", "heating"],
  ["climate", "Climate", "climate"], ["tv", "TVs", "TVs"], ["media", "Music players", "music players"], ["cover", "Blinds", "blinds"],
  ["switch", "Switches", "switches"], ["sensor", "Sensors", "sensors"]];
const kindWord = Object.fromEntries(KINDS.map(([k, , w]) => [k, w]));
const kindTitle = Object.fromEntries(KINDS.map(([k, t]) => [k, t]));

const CSS = `
  :host { display: block; }
  .card { border-radius: 14px; padding: 14px 16px; color: #f3eee8; font: 14px/1.4 Roboto, "Noto Sans", system-ui, sans-serif;
          background: linear-gradient(180deg, rgba(36,30,28,.96), rgba(22,19,18,.98)); }
  h3 { margin: 0 0 2px; font-size: 16px; font-weight: 500; } .sub { opacity: .7; font-size: .85em; margin-bottom: 10px; }
  .topo { margin: 6px 0 12px; line-height: 1.45; }
  .kind { margin: 10px 0 4px; font-size: .78em; letter-spacing: .06em; text-transform: uppercase; opacity: .65; font-weight: 600; }
  .room { padding: 4px 0; border-bottom: 1px solid rgba(255,255,255,.07); }
  .room > label { font-weight: 500; }
  .devs { display: flex; flex-wrap: wrap; gap: 2px 14px; margin: 2px 0 2px 24px; font-size: .9em; opacity: .9; }
  label { cursor: pointer; } input { accent-color: #d97757; vertical-align: -2px; margin-right: 6px; }
  .muted { opacity: .5; font-size: .85em; } details { margin-top: 10px; font-size: .85em; opacity: .75; } summary { cursor: pointer; }
  .row { display: flex; gap: 8px; align-items: center; margin-top: 12px; flex-wrap: wrap; }
  button { border: 0; border-radius: 999px; padding: 7px 16px; font: inherit; cursor: pointer; background: #d97757; color: #fff; }
  button.ghost { background: rgba(255,255,255,.1); color: #f3eee8; }
  .msg { font-size: .85em; opacity: .8; }
  .line { display: flex; gap: 10px; padding: 5px 0; border-bottom: 1px solid rgba(255,255,255,.06); }
  .line .t { opacity: .6; font-variant-numeric: tabular-nums; flex: none; width: 3.2em; }
  .line .w b { font-weight: 500; } .line.refused .w { color: #f0b37e; } .line.error .w { color: #ff8a80; }
  .empty { opacity: .6; padding: 6px 0; }`;

// topology: the home in a sentence, from the candidates (rooms, what she controls, what she sees but does not)
export function topology(cands, excluded) {
  const rooms = cands.filter((c) => c.kind === "room" && c.status !== "skipped").map((c) => c.name);
  const on = {}, off = {};
  for (const c of cands) {
    if (c.kind === "room" || c.status === "skipped") continue;
    const k = kindWord[c.kind] || c.kind;
    if (c.status === "bound" && !excluded.has(c.entity)) on[k] = (on[k] || 0) + 1;
    else if (c.status === "unsupported" || c.status === "excluded" || excluded.has(c.entity)) off[k] = (off[k] || 0) + 1;
  }
  const list = (o) => Object.entries(o).map(([k, n]) => `${n} ${n === 1 ? k.replace(/s$/, "") : k}`).join(", ");
  const an = (n) => (/^(8|11|18|80)/.test(String(n)) ? "An" : "A"); // an 8-room, an 11-room
  let s = rooms.length ? `${rooms.length === 1 ? "A one-room" : `${an(rooms.length)} ${rooms.length}-room`} home (${rooms.join(", ")})` : "A home with no rooms found yet";
  s += Object.keys(on).length ? `: she controls ${list(on)}` : ": she controls nothing in it yet";
  if (Object.keys(off).length) s += `; she sees but does not control ${list(off)}`;
  return s + ".";
}

class NinaHomeControlCard extends HTMLElement {
  setConfig(c) {
    this.c = c || {};
    if (this.root) return;
    this.root = this.attachShadow({ mode: "open" });
    this.root.innerHTML = `<style>${CSS}</style><div class="card"><h3>What Nina controls</h3>
      <div class="sub">in your home, as her discovery found it through Home Assistant: what she may reach is your Home Assistant token's to give</div>
      <div class="topo"></div><div class="list"><div class="empty">Asking her panel…</div></div>
      <details class="skipped" hidden><summary></summary><div></div></details></div>`;
    this.panel = panelOf(this.c);
    fetch(`${this.panel}/api/state`).then((r) => r.json()).then((s) => this.take(s.facts?.settings?.market))
      .catch(() => (this.root.querySelector(".list").innerHTML = '<div class="empty">Her panel is not reachable.</div>'));
    stream(this.panel).addEventListener("ev", (m) => { const e = JSON.parse(m.data); if (e.ev === "settings" && e.market) this.take(e.market); });
  }
  getCardSize() { return 6; }
  take(market) {
    const q = (s) => this.root.querySelector(s);
    const home = market?.home;
    if (!home?.candidates) { q(".list").innerHTML = '<div class="empty">Her discovery has found no home yet: give Home Assistant\'s address and token in her Plugins card, then Test.</div>'; return; }
    const cands = home.candidates;
    q(".topo").textContent = topology(cands, new Set());
    const usable = cands.filter((c) => c.kind !== "room" && (c.status === "bound" || c.status === "unsupported" || c.status === "excluded"));
    const byKind = {};
    for (const c of usable) ((byKind[c.kind] ||= {})[c.room || "no room"] ||= []).push(c);
    const order = [...KINDS.map(([k]) => k), ...Object.keys(byKind).filter((k) => !kindTitle[k])];
    let h = "";
    for (const k of order.filter((k) => byKind[k])) {
      h += `<div class="kind">${esc(kindTitle[k] || k)}</div>`;
      for (const [room, ds] of Object.entries(byKind[k]))
        h += `<div class="room">in the ${esc(room)}: ` + ds.map((d) => d.status === "bound" ? esc(d.name)
          : `<span class="muted" title="${esc(d.reason || "")}">${esc(d.name)} (seen, no rules for it yet)</span>`).join(", ") + `</div>`;
    }
    q(".list").innerHTML = h || '<div class="empty">Nothing in the home she could control.</div>';
    const sk = cands.filter((c) => c.status === "skipped" || c.status === "overflow");
    const det = q(".skipped"); det.hidden = !sk.length;
    det.querySelector("summary").textContent = `${sk.length} more Home Assistant has, left out (disabled, hidden, diagnostic, no room)`;
    det.querySelector("div").innerHTML = sk.map((c) => `${esc(c.name || c.entity)} <span class="muted">${esc(c.reason || c.status)}</span>`).join("<br>");
  }
}

// her home tools, as words
const TOOL = { home_lights: "lights", home_glow: "light colour", home_air: "ventilation", home_comfort: "comfort", home_media: "TV",
  home_music: "music", home_scenes: "the home's scene", home_timers: "timer", home_habits: "habits" };

class NinaHomeLogCard extends HTMLElement {
  setConfig(c) {
    this.c = Object.assign({ max: 12 }, c || {});
    if (this.root) return;
    this.root = this.attachShadow({ mode: "open" });
    this.root.innerHTML = `<style>${CSS}</style><div class="card"><h3>What Nina did at home</h3>
      <div class="sub">what she switched and what came of it; what she refused and why</div><div class="list"><div class="empty">Nothing yet.</div></div></div>`;
    this.panel = panelOf(this.c);
    this.items = [];
    fetch(`${this.panel}/api/recent`).then((r) => r.json()).then((d) => { for (const e of (Array.isArray(d) ? d : d.events || [])) this.add(e, true); this.draw(); }).catch(() => {});
    stream(this.panel).addEventListener("ev", (m) => { const e = JSON.parse(m.data); if (this.add(e)) this.draw(); });
  }
  getCardSize() { return 4; }
  add(e) {
    if (e.ev !== "tool" || !TOOL[e.name]) return false;
    const a = e.args || {}, r = e.result || {};
    const what = [a.intent && String(a.intent).toLowerCase(), a.device || a.room || a.genre || a.subject].filter(Boolean).join(" ");
    // her result as said to the person: a note meant for her ("(Sent to the device: … Say it was asked…)") is the device's
    // state not yet confirmed, in a few words
    let text = String(r.text || ""), pending = false;
    text = text.replace(/\s*\(Sent to the device[^)]*\)\s*/i, () => { pending = true; return " "; }).trim();
    this.items.unshift({ at: e.at ? e.at * 1000 : Date.now(), tool: TOOL[e.name], what, status: r.status || "", text: text + (pending ? " · sent, the device has not confirmed yet" : "") });
    this.items.length = Math.min(this.items.length, this.c.max);
    return true;
  }
  draw() {
    const list = this.root.querySelector(".list");
    if (!this.items.length) { list.innerHTML = '<div class="empty">Nothing yet.</div>'; return; }
    list.innerHTML = this.items.map((i) => {
      const t = new Date(i.at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
      const how = i.status === "refused" ? "refused" : i.status === "error" ? "failed" : "";
      return `<div class="line ${esc(i.status)}"><span class="t">${t}</span><span class="w"><b>${esc(i.tool)}${i.what ? ": " + esc(i.what) : ""}</b>${how ? ` (${how})` : ""} · ${esc(i.text)}</span></div>`;
    }).join("");
  }
}

if (!customElements.get("nina-home-control-card")) customElements.define("nina-home-control-card", NinaHomeControlCard);
if (!customElements.get("nina-home-log-card")) customElements.define("nina-home-log-card", NinaHomeLogCard);
