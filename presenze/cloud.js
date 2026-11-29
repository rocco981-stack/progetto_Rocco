// Versione cloud: l'app parla direttamente con il database Supabase.
// Si attiva quando config.js definisce window.GP_CLOUD = { url, key }.
// Traduce le chiamate "api/..." dell'app nelle funzioni gp_* del database.
(function () {
  "use strict";
  const C = window.GP_CLOUD;
  if (!C || !C.url || !C.key) return;
  const TYPES = { ferie: "Ferie", permesso: "Permesso", malattia: "Malattia", assenza: "Altra assenza", presenza: "Presenza", smart: "Smart working", trasferta: "Trasferta" };
  const TK = "gp-token";
  const getTok = () => { try { return localStorage.getItem(TK) || sessionStorage.getItem(TK) || ""; } catch (_) { return ""; } };
  const setTok = (t, remember) => { try { localStorage.removeItem(TK); sessionStorage.removeItem(TK); if (t) (remember ? localStorage : sessionStorage).setItem(TK, t); } catch (_) {} };
  const dateIT = s => s ? s.split("-").reverse().join("/") : "";
  const realFetch = window.fetch.bind(window);

  const json = (code, v) => new Response(JSON.stringify(v), { status: code, headers: { "Content-Type": "application/json" } });
  class ApiError extends Error { constructor(code, msg) { super(msg); this.code = code; } }

  async function rpc(fn, args) {
    let r;
    try {
      r = await realFetch(`${C.url}/rest/v1/rpc/${fn}`, {
        method: "POST",
        // le chiavi "publishable" vanno solo in apikey; le chiavi anon (JWT) anche in Authorization
        headers: Object.assign({ apikey: C.key, "Content-Type": "application/json" }, C.key.startsWith("eyJ") ? { Authorization: `Bearer ${C.key}` } : {}),
        body: JSON.stringify(args || {}),
      });
    } catch (_) { throw new ApiError(0, "Connessione assente: controlla la rete e riprova"); }
    let data = null;
    try { data = await r.json(); } catch (_) {}
    if (!r.ok) {
      const msg = (data && (data.message || data.error)) || "Errore " + r.status;
      if (msg === "SESSIONE_SCADUTA") { setTok("", false); throw new ApiError(401, "Sessione scaduta: effettuare di nuovo l'accesso"); }
      throw new ApiError(400, msg);
    }
    if (data && data.error) throw new ApiError(401, data.error);
    return data;
  }
  function notifText(n) {
    const typ = (TYPES[n.type] || n.type).toLowerCase();
    const period = n.from === n.to ? "il " + dateIT(n.from) : `dal ${dateIT(n.from)} al ${dateIT(n.to)}`;
    const days = `${n.days} ${n.days === 1 ? "giorno lavorativo" : "giorni lavorativi"}`;
    if (n.kind === "annullata") return [`${n.name} ha annullato un'assenza`, `Assenza (${typ}) annullata ${period} (${days}): torna presente.`];
    return [`${n.name}: ${TYPES[n.type]}`, `${n.name} ha segnalato ${typ} ${period} (${days}).` + (n.note ? " Note: " + n.note : "")];
  }
  const monthRange = m => { const [y, mm] = m.split("-").map(Number); const last = new Date(y, mm, 0).getDate(); return [`${m}-01`, `${m}-${String(last).padStart(2, "0")}`]; };

  async function route(method, path, q, b) {
    const p_token = getTok();
    switch (path) {
      case "login": {
        const r = await rpc("gp_login", { p_user: b.username, p_pass: b.password, p_remember: !!b.remember });
        setTok(r.token, !!b.remember);
        return r.user;
      }
      case "logout": { if (p_token) await rpc("gp_logout", { p_token }).catch(() => {}); setTok("", false); return { ok: true }; }
      case "me": { if (!p_token) throw new ApiError(401, "Accesso richiesto"); const r = await rpc("gp_me", { p_token }); r.types = TYPES; return r; }
      case "password": return rpc("gp_password", { p_token, p_old: b.old, p_new: b.new });
      case "users": return rpc("gp_users_list", { p_token });
      case "reset-password": return rpc("gp_reset_password", { p_token, p_username: b.username });
      case "entries":
        if (method === "GET") {
          let from = q.get("from"), to = q.get("to");
          if (q.get("month")) [from, to] = monthRange(q.get("month"));
          return rpc("gp_entries_get", { p_token, p_from: from, p_to: to, p_user: q.get("user") || null });
        }
        if (method === "DELETE") return rpc("gp_entry_delete", { p_token, p_user: q.get("user"), p_date: q.get("date") });
        return rpc("gp_entry_set", { p_token, p_user: b.user, p_date: b.date, p_type: b.type, p_note: b.note || "" });
      case "absences":
        if (method === "DELETE") return rpc("gp_absence_delete", { p_token, p_user: q.get("user") || null, p_from: q.get("from"), p_to: q.get("to") || q.get("from") });
        return rpc("gp_absence_add", { p_token, p_user: b.user || null, p_from: b.from, p_to: b.to || b.from, p_type: b.type, p_note: b.note || "" });
      case "calendar":
        if (method === "GET") return rpc("gp_calendar_year", { p_token, p_year: Number(q.get("year")) });
        if (method === "DELETE") return rpc("gp_calendar_delete", { p_token, p_date: q.get("date") });
        return rpc("gp_calendar_add", { p_token, p_from: b.from || null, p_to: b.to || b.from || null, p_kind: b.kind, p_desc: b.desc || "" });
      case "holidays": return rpc("gp_holidays", { p_token, p_year: Number(b.year) });
      case "notifications": {
        if (method === "POST") return rpc("gp_notifications_read", { p_token });
        if (q.get("count")) return rpc("gp_notifications_get", { p_token, p_count_only: true });
        const r = await rpc("gp_notifications_get", { p_token, p_count_only: false });
        r.items.forEach(n => { const [t, body] = notifText(n); n.title = t; n.body = body; });
        return r;
      }
      case "push":
        if (method === "GET") return rpc("gp_push", { p_token, p_action: "key" });
        return rpc("gp_push", { p_token, p_action: b.action, p_endpoint: b.endpoint || null, p_p256dh: b.keys && b.keys.p256dh || null, p_auth: b.keys && b.keys.auth || null, p_device: b.device || null });
      case "info": return { lan: [], tunnel: { url: location.href.split("#")[0].split("?")[0], state: "cloud", found: true } };
      case "report": {
        const d = await rpc("gp_report_data", { p_token, p_from: q.get("from"), p_to: q.get("to"), p_user: q.get("user") || null });
        const blob = window.GPXLSX({ from: q.get("from"), to: q.get("to"), today: d.today, users: d.users, entries: d.entries, calendar: d.calendar });
        return new Response(blob, { status: 200, headers: { "Content-Type": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" } });
      }
    }
    throw new ApiError(404, "Funzione non disponibile");
  }

  window.GP_IS_CLOUD = true;
  window.fetch = async function (input, init) {
    const url = new URL(typeof input === "string" ? input : input.url, location.href);
    const m = url.origin === location.origin && url.pathname.match(/\/api\/(.+)$/);
    if (!m) return realFetch(input, init);
    let body = {};
    try { if (init && init.body) body = JSON.parse(init.body); } catch (_) {}
    try {
      const r = await route((init && init.method) || "GET", m[1], url.searchParams, body);
      return r instanceof Response ? r : json(200, r);
    } catch (e) {
      return json(e.code || 500, { error: e.message });
    }
  };
})();
