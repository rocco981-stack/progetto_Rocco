// Installa Gestione Presenze su un progetto Supabase tramite la Management API.
// Uso:  SUPABASE_ACCESS_TOKEN=... node setup.mjs <project-ref> [cartella-web-di-output]
// - crea tabelle e funzioni (schema.sql), abilita pg_net
// - genera le chiavi VAPID per le notifiche push (solo la prima volta)
// - pubblica la funzione cloud "notify"
// - scrive web/config.js con indirizzo e chiave pubblica del progetto
import { readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { randomBytes } from "node:crypto";

const here = dirname(fileURLToPath(import.meta.url));
const ref = process.argv[2];
const webDir = process.argv[3] || join(here, "..", "web");
const TOKEN = process.env.SUPABASE_ACCESS_TOKEN || "";
if (!/^[a-z0-9]{20}$/.test(ref || "")) { console.error("Indicare il codice del progetto (20 caratteri), es: node setup.mjs abcdefghijklmnopqrst"); process.exit(1); }
const API = `https://api.supabase.com/v1/projects/${ref}`;
const auth = TOKEN ? { Authorization: `Bearer ${TOKEN}` } : {};

async function call(path, init = {}) {
  const r = await fetch(API + path, { ...init, headers: { ...auth, ...(init.headers || {}) } });
  const t = await r.text();
  if (!r.ok) throw new Error(`${init.method || "GET"} ${path}: ${r.status} ${t.slice(0, 400)}`);
  try { return JSON.parse(t); } catch { return t; }
}
const sql = (query) => call("/database/query", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ query }) });
const lit = (s) => "'" + String(s).replace(/'/g, "''") + "'";

console.log("1/5 Database: tabelle e funzioni…");
await sql("create extension if not exists pg_net;");
await sql(await readFile(join(here, "schema.sql"), "utf8"));

console.log("2/5 Chiavi per le notifiche push…");
const have = await sql("select key from gp_config where key in ('vapid_public','function_secret')");
const keys = new Set((have || []).map((r) => r.key));
const cfg = { function_url: `https://${ref}.supabase.co/functions/v1/notify`, vapid_subject: "mailto:notifiche@gestione-presenze.app" };
if (!keys.has("vapid_public")) {
  const kp = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign", "verify"]);
  const raw = new Uint8Array(await crypto.subtle.exportKey("raw", kp.publicKey));
  cfg.vapid_public = Buffer.from(raw).toString("base64url");
  cfg.vapid_private_jwk = JSON.stringify(await crypto.subtle.exportKey("jwk", kp.privateKey));
}
if (!keys.has("function_secret")) cfg.function_secret = randomBytes(24).toString("hex");
await sql("insert into gp_config(key, value) values " + Object.entries(cfg).map(([k, v]) => `(${lit(k)}, ${lit(v)})`).join(",") +
  " on conflict (key) do update set value = excluded.value");

console.log("3/5 Funzione cloud per le notifiche…");
const fd = new FormData();
fd.append("metadata", JSON.stringify({ name: "notify", entrypoint_path: "index.ts", verify_jwt: false }));
for (const f of ["index.ts", "webpush.ts"]) fd.append("file", new Blob([await readFile(join(here, "functions", "notify", f))], { type: "application/typescript" }), f);
await call("/functions/deploy?slug=notify", { method: "POST", body: fd });

console.log("4/5 Chiave pubblica dell'app…");
const apiKeys = await call("/api-keys?reveal=false");
const pubKey = (apiKeys.find((k) => k.type === "publishable") || apiKeys.find((k) => k.name === "anon") || {}).api_key;
if (!pubKey) throw new Error("Chiave pubblica non trovata");

console.log("5/5 Configurazione dell'app…");
await writeFile(join(webDir, "config.js"),
  `// Versione cloud: progetto Supabase ${ref}. La chiave è pubblica per natura (protetta dalle regole del database).\n` +
  `window.GP_CLOUD = { url: "https://${ref}.supabase.co", key: ${JSON.stringify(pubKey)} };\n`);
console.log("Fatto: database, notifiche e configurazione pronti.");
