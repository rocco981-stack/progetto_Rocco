// Versione dimostrativa (GitHub Pages): simula il server nel browser.
// Si attiva solo su *.github.io oppure aggiungendo ?demo=1 all'indirizzo.
// I dati restano nel telefono (localStorage); nessun dato viene inviato altrove.
(function () {
  "use strict";
  let on = location.hostname.endsWith("github.io") || /[?&]demo(=|&|$)/.test(location.search);
  try { if (/[?&]demo=0/.test(location.search)) { localStorage.removeItem("gp-demo-on"); on = false; } else if (on) localStorage.setItem("gp-demo-on", "1"); else on = localStorage.getItem("gp-demo-on") === "1"; } catch (_) {}
  if (!on || window.GP_CLOUD) return;
  window.GP_DEMO = true;

  const KEY = "gp-demo-v1";
  const pad = n => String(n).padStart(2, "0");
  const ymd = d => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  const parseD = s => { const [y, m, d] = s.split("-").map(Number); return new Date(y, m - 1, d); };
  const addDays = (s, n) => { const d = parseD(s); d.setDate(d.getDate() + n); return ymd(d); };
  const today = () => ymd(new Date());
  const nowStr = () => { const d = new Date(); return `${ymd(d)} ${pad(d.getHours())}:${pad(d.getMinutes())}`; };
  const dateIT = s => { const [y, m, d] = s.split("-"); return `${d}/${m}/${y}`; };
  const TYPES = { ferie: "Ferie", permesso: "Permesso", malattia: "Malattia", assenza: "Altra assenza", presenza: "Presenza", smart: "Smart working", trasferta: "Trasferta" };
  const ABS = ["ferie", "permesso", "malattia", "assenza"];
  const WORK = ["presenza", "smart", "trasferta"];

  function easter(y) {
    const a = y % 19, b = Math.floor(y / 100), c = y % 100, d = Math.floor(b / 4), e = b % 4, f = Math.floor((b + 8) / 25), g = Math.floor((b - f + 1) / 3);
    const h = (19 * a + b - d - g + 15) % 30, i = Math.floor(c / 4), k = c % 4, l = (32 + 2 * e + 2 * i - h - k) % 7, m = Math.floor((a + 11 * h + 22 * l) / 451);
    const month = Math.floor((h + l - 7 * m + 114) / 31), day = ((h + l - 7 * m + 114) % 31) + 1;
    return new Date(y, month - 1, day);
  }
  function holidays(db, y) {
    const e = easter(y), list = [[`${y}-01-01`, "Capodanno"], [`${y}-01-06`, "Epifania"], [ymd(e), "Pasqua"], [addDays(ymd(e), 1), "Lunedì dell'Angelo"],
      [`${y}-04-25`, "Festa della Liberazione"], [`${y}-05-01`, "Festa del Lavoro"], [`${y}-06-02`, "Festa della Repubblica"], [`${y}-08-15`, "Ferragosto"],
      [`${y}-11-01`, "Ognissanti"], [`${y}-12-08`, "Immacolata Concezione"], [`${y}-12-25`, "Natale"], [`${y}-12-26`, "Santo Stefano"]];
    if (y >= 2026) list.push([`${y}-10-04`, "San Francesco d'Assisi"]);
    let n = 0;
    list.forEach(([d, desc]) => { if (!db.calendar[d]) { db.calendar[d] = { date: d, kind: "festivo", desc }; n++; } });
    return n;
  }
  const isWork = (db, ds) => { const w = parseD(ds).getDay(); return w !== 0 && w !== 6 && !db.calendar[ds]; };
  const workDaysFrom = (db, ds, n, dir = 1) => { const out = []; let d = ds; while (out.length < n) { if (isWork(db, d)) out.push(d); d = addDays(d, dir); } return out; };

  function seed() {
    const db = {
      users: [["Veronica.Scutari", "Veronica Scutari", "admin"], ["Gaetano.Scutari", "Gaetano Scutari", "admin"], ["Rosalia.Riccardi", "Rosalia Riccardi", "staff"],
        ["Federica.Cosenza", "Federica Cosenza", "staff"], ["Lucrezia.Leonetti", "Lucrezia Leonetti", "staff"]].map(([u, n, r]) => ({ username: u, name: n, role: r, pw: u })),
      entries: {}, calendar: {}, notifications: [], session: null, emails: {},
    };
    const y = new Date().getFullYear();
    holidays(db, y); holidays(db, y + 1);
    const t = today();
    const add = (user, type, days, note) => {
      days.forEach(d => db.entries[user + "|" + d] = { user, date: d, type, note, updatedAt: nowStr(), updatedBy: user });
      const u = db.users.find(x => x.username === user);
      db.notifications.unshift(notif(u, "inserita", type, days[0], days[days.length - 1], days.length, note, true));
    };
    add("Lucrezia.Leonetti", "malattia", workDaysFrom(db, addDays(t, -3), 2, -1).reverse(), "");
    add("Federica.Cosenza", "ferie", workDaysFrom(db, addDays(t, 7), 4), "");
    add("Rosalia.Riccardi", "permesso", workDaysFrom(db, addDays(t, 2), 1), "Visita medica");
    return db;
  }
  function notif(u, kind, type, from, to, days, note, read) {
    return { id: Math.random().toString(16).slice(2, 10), time: nowStr(), user: u.username, name: u.name, kind, type, from, to, days, note: note || "",
      readBy: read ? { "Veronica.Scutari": true, "Gaetano.Scutari": true } : {} };
  }
  function notifText(n) {
    const typ = TYPES[n.type].toLowerCase();
    const period = n.from === n.to ? "il " + dateIT(n.from) : `dal ${dateIT(n.from)} al ${dateIT(n.to)}`;
    const days = `${n.days} ${n.days === 1 ? "giorno lavorativo" : "giorni lavorativi"}`;
    if (n.kind === "annullata") return [`${n.name} ha annullato un'assenza`, `Assenza (${typ}) annullata ${period} (${days}): torna presente.`];
    return [`${n.name}: ${TYPES[n.type]}`, `${n.name} ha segnalato ${typ} ${period} (${days}).` + (n.note ? " Note: " + n.note : "")];
  }
  let DB;
  try { DB = JSON.parse(localStorage.getItem(KEY)); } catch (_) {}
  if (!DB || !DB.users) DB = seed();
  const save = () => { try { localStorage.setItem(KEY, JSON.stringify(DB)); } catch (_) {} };
  save();

  const json = (code, v) => new Response(JSON.stringify(v), { status: code, headers: { "Content-Type": "application/json" } });
  const err = (code, msg) => json(code, { error: msg });
  const me = () => DB.users.find(u => u.username === DB.session);
  const pub = u => ({ username: u.username, name: u.name, role: u.role });
  const find = n => DB.users.find(u => u.username.toLowerCase() === String(n || "").trim().toLowerCase());
  const inRange = (user, from, to) => Object.values(DB.entries).filter(e => (!user || e.user === user) && e.date >= from && e.date <= to).sort((a, b) => a.date < b.date ? -1 : a.date > b.date ? 1 : a.user < b.user ? -1 : 1);
  const calRange = (from, to) => Object.values(DB.calendar).filter(c => c.date >= from && c.date <= to).sort((a, b) => a.date < b.date ? -1 : 1);
  const monthRange = m => { const [y, mm] = m.split("-").map(Number); return [`${m}-01`, ymd(new Date(y, mm, 0))]; };
  const valid = s => /^\d{4}-\d{2}-\d{2}$/.test(s || "");

  async function localNotify(n) {
    const [title, body] = notifText(n);
    try {
      if ("Notification" in window && Notification.permission === "granted" && navigator.serviceWorker) {
        const reg = await navigator.serviceWorker.ready;
        reg.showNotification(title, { body, icon: "icons/icon-192.png", badge: "icons/badge-96.png", tag: n.id, data: { url: "./#notifiche" } });
      }
    } catch (_) {}
  }

  function route(method, path, q, body) {
    const u = me();
    if (path === "login") {
      const x = find(body.username);
      if (!x || x.pw !== body.password) return err(401, "Nome utente o password errati");
      DB.session = x.username; save(); return json(200, pub(x));
    }
    if (path === "logout") { DB.session = null; save(); return json(200, { ok: true }); }
    if (!u) return err(401, "Sessione scaduta: effettuare di nuovo l'accesso");
    const admin = u.role === "admin";
    const adminOnly = () => admin ? null : err(403, "Funzione riservata agli amministratori");
    switch (path) {
      case "me": return json(200, { user: pub(u), types: TYPES, today: today(), defaultPassword: u.pw === u.username });
      case "password":
        if (body.old !== u.pw) return err(400, "La password attuale non è corretta");
        if ((body.new || "").length < 6) return err(400, "La nuova password deve avere almeno 6 caratteri");
        u.pw = body.new; save(); return json(200, { ok: true });
      case "users": return adminOnly() || json(200, DB.users.map(pub));
      case "reset-password": { const r = adminOnly(); if (r) return r; const t = find(body.username); if (t) { t.pw = t.username; save(); } return json(200, { ok: true }); }
      case "entries": {
        if (method === "GET") {
          let from = q.get("from"), to = q.get("to");
          if (q.get("month")) [from, to] = monthRange(q.get("month"));
          const target = admin ? (q.get("user") || "") : u.username;
          return json(200, { entries: inRange(target, from, to), calendar: calRange(from, to) });
        }
        const r = adminOnly(); if (r) return r;
        if (method === "DELETE") { const t = find(q.get("user")); if (t) delete DB.entries[t.username + "|" + q.get("date")]; save(); return json(200, { ok: true }); }
        const t = find(body.user); if (!t || !valid(body.date)) return err(400, "Dati non validi");
        const k = t.username + "|" + body.date;
        if (body.type === "presenza" && isWork(DB, body.date)) delete DB.entries[k];
        else DB.entries[k] = { user: t.username, date: body.date, type: body.type, note: (body.note || "").slice(0, 500), updatedAt: nowStr(), updatedBy: u.username };
        save(); return json(200, { ok: true });
      }
      case "absences": {
        let t = u;
        const req = method === "DELETE" ? { user: q.get("user"), from: q.get("from"), to: q.get("to") } : body;
        if (admin && req.user) { t = find(req.user); if (!t) return err(400, "Utente non valido"); }
        if (!req.to) req.to = req.from;
        if (!valid(req.from) || !valid(req.to) || req.to < req.from) return err(400, "Date non valide");
        if (method === "DELETE") {
          const days = []; let typ = "";
          for (let d = req.from; d <= req.to; d = addDays(d, 1)) { const k = t.username + "|" + d, e = DB.entries[k]; if (e && ABS.includes(e.type)) { typ = e.type; days.push(d); delete DB.entries[k]; } }
          if (!days.length) return err(404, "Nessuna assenza da annullare nel periodo");
          if (!admin) { const n = notif(t, "annullata", typ, days[0], days[days.length - 1], days.length, ""); DB.notifications.unshift(n); localNotify(n); }
          save(); return json(200, { days: days.length });
        }
        if (!ABS.includes(req.type)) return err(400, "Tipo di assenza non valido");
        const note = (req.note || "").trim().slice(0, 500);
        if (req.type === "assenza" && !note) return err(400, "Indicare il motivo dell'assenza");
        const days = [];
        for (let d = req.from; d <= req.to && days.length < 400; d = addDays(d, 1)) if (isWork(DB, d)) days.push(d);
        if (!days.length) return err(400, "Nel periodo indicato non ci sono giorni lavorativi (solo weekend, festivi o chiusure)");
        days.forEach(d => DB.entries[t.username + "|" + d] = { user: t.username, date: d, type: req.type, note, updatedAt: nowStr(), updatedBy: u.username });
        if (!admin) { const n = notif(t, "inserita", req.type, days[0], days[days.length - 1], days.length, note); DB.notifications.unshift(n); localNotify(n); }
        save(); return json(200, { days: days.length });
      }
      case "calendar": {
        if (method === "GET") { const y = q.get("year"); return json(200, calRange(`${y}-01-01`, `${y}-12-31`)); }
        const r = adminOnly(); if (r) return r;
        if (method === "DELETE") { delete DB.calendar[q.get("date")]; save(); return json(200, { ok: true }); }
        const to = body.to || body.from;
        if (!valid(body.from) || !valid(to) || to < body.from) return err(400, "Date non valide");
        if (!(body.desc || "").trim()) return err(400, "Inserire una descrizione");
        let n = 0;
        for (let d = body.from; d <= to && n < 400; d = addDays(d, 1)) {
          const old = DB.calendar[d];
          if (old && old.kind === "festivo" && body.from !== to) continue;
          DB.calendar[d] = { date: d, kind: body.kind, desc: body.desc.trim().slice(0, 120) }; n++;
        }
        save(); return json(200, { added: n });
      }
      case "holidays": { const r = adminOnly(); if (r) return r; const n = holidays(DB, Number(body.year)); save(); return json(200, { added: n }); }
      case "notifications": {
        const r = adminOnly(); if (r) return r;
        const unread = DB.notifications.filter(n => !n.readBy[u.username]).length;
        if (method === "POST") { DB.notifications.forEach(n => { if (!body.id || n.id === body.id) n.readBy[u.username] = true; }); save(); return json(200, { ok: true }); }
        if (q.get("count")) return json(200, { unread });
        return json(200, { unread, items: DB.notifications.slice(0, 200).map(n => { const [title, b] = notifText(n); return Object.assign({}, n, { title, body: b, read: !!n.readBy[u.username] }); }) });
      }
      case "settings": return json(200, { smtpHost: "", smtpPort: 587, smtpUser: "", smtpFrom: "", smtpPassSet: false, email: DB.emails[u.username] || "", vapidPublic: "" });
      case "push": return json(200, { publicKey: "", devices: 0 });
      case "info": return json(200, { lan: [], tunnel: { url: "", state: "demo", found: false } });
      case "report": {
        const r = adminOnly(); if (r) return r;
        const from = q.get("from"), to = q.get("to"), uf = q.get("user");
        const blob = window.GPXLSX({ from, to, today: today(), note: "versione dimostrativa",
          users: DB.users.filter(x => x.role === "staff" && (!uf || x.username === uf)),
          entries: inRange("", from, to), calendar: calRange(from, to) });
        return new Response(blob, { status: 200, headers: { "Content-Type": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" } });
      }
    }
    return err(404, "Funzione non disponibile nella versione dimostrativa");
  }

  const realFetch = window.fetch.bind(window);
  window.fetch = async function (input, init) {
    const url = new URL(typeof input === "string" ? input : input.url, location.href);
    const m = url.pathname.match(/\/api\/(.+)$/);
    if (!m) return realFetch(input, init);
    const method = (init && init.method) || "GET";
    let body = {};
    try { if (init && init.body) body = JSON.parse(init.body); } catch (_) {}
    await new Promise(r => setTimeout(r, 120));
    return route(method, m[1], url.searchParams, body);
  };

})();
