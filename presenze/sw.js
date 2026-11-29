// Service worker dell'app Gestione Presenze:
// - rende l'app installabile e la apre anche con connessione lenta
// - riceve le notifiche push per gli amministratori
const CACHE = "presenze-v4";
const SHELL = ["./", "index.html", "manifest.webmanifest", "config.js", "xlsx.js", "cloud.js", "demo.js", "vendor/qrcode.js",
  "icons/icon-192.png", "icons/badge-96.png", "icons/apple-touch-icon.png",
  "fonts/poppins-latin-600-normal.woff2", "fonts/poppins-latin-700-normal.woff2",
  "fonts/inter-latin-400-normal.woff2", "fonts/inter-latin-600-normal.woff2"];

self.addEventListener("install", e => {
  e.waitUntil(caches.open(CACHE).then(c => c.addAll(SHELL).catch(() => {})).then(() => self.skipWaiting()));
});
self.addEventListener("activate", e => {
  e.waitUntil(caches.keys().then(ks => Promise.all(ks.filter(k => k !== CACHE).map(k => caches.delete(k)))).then(() => self.clients.claim()));
});
self.addEventListener("fetch", e => {
  const req = e.request;
  if (req.method !== "GET" || new URL(req.url).pathname.includes("/api/")) return; // i dati vanno sempre al server
  e.respondWith(fetch(req).then(res => {
    if (res.ok && new URL(req.url).origin === location.origin) { const copy = res.clone(); caches.open(CACHE).then(c => c.put(req, copy)); }
    return res;
  }).catch(() => caches.match(req).then(r => r || caches.match("./"))));
});

self.addEventListener("push", e => {
  let d = {};
  try { d = e.data ? e.data.json() : {}; } catch (_) { d = { body: e.data && e.data.text() }; }
  e.waitUntil(Promise.all([
    self.registration.showNotification(d.title || "Gestione Presenze", {
      body: d.body || "", tag: d.tag || undefined, icon: "icons/icon-192.png", badge: "icons/badge-96.png",
      data: { url: d.url || "./#notifiche" }, renotify: !!d.tag,
    }),
    self.navigator && self.navigator.setAppBadge ? self.navigator.setAppBadge().catch(() => {}) : null,
    self.clients.matchAll({ type: "window" }).then(cs => cs.forEach(c => c.postMessage({ type: "notifica" }))),
  ]));
});
self.addEventListener("notificationclick", e => {
  e.notification.close();
  const target = new URL(e.notification.data && e.notification.data.url || "./#notifiche", self.registration.scope).href;
  e.waitUntil(self.clients.matchAll({ type: "window", includeUncontrolled: true }).then(cs => {
    for (const c of cs) { if (c.url.startsWith(self.registration.scope)) { c.focus(); c.postMessage({ type: "apri", url: target }); return; } }
    return self.clients.openWindow(target);
  }));
});
