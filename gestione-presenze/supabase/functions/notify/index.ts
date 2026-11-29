// Funzione cloud "notify": invia la notifica push agli amministratori.
// La chiama il database (trigger gp_notify) a ogni assenza segnalata o annullata.
import { sendWebPush, type Vapid } from "./webpush.ts";

const URL_ = Deno.env.get("SUPABASE_URL")!;
const KEY = Deno.env.get("SUPABASE_SERVICE_ROLE_KEY")!;
const H = { apikey: KEY, Authorization: `Bearer ${KEY}`, "Content-Type": "application/json" };

async function rest(path: string, init: RequestInit = {}) {
  const r = await fetch(`${URL_}/rest/v1/${path}`, { ...init, headers: { ...H, ...(init.headers || {}) } });
  if (!r.ok) throw new Error(`${path}: ${r.status} ${await r.text()}`);
  return r.status === 204 ? null : r.json();
}

const LABEL: Record<string, string> = { ferie: "Ferie", permesso: "Permesso", malattia: "Malattia", assenza: "Altra assenza" };
const it = (d: string) => d.split("-").reverse().join("/");

function text(n: any): { title: string; body: string } {
  if (n.kind === "test") return { title: "Gestione Presenze", body: "Le notifiche funzionano correttamente." };
  const typ = (LABEL[n.type] || n.type).toLowerCase();
  const period = n.dfrom === n.dto ? `il ${it(n.dfrom)}` : `dal ${it(n.dfrom)} al ${it(n.dto)}`;
  const days = `${n.days} ${n.days === 1 ? "giorno lavorativo" : "giorni lavorativi"}`;
  if (n.kind === "annullata") return { title: `${n.name} ha annullato un'assenza`, body: `Assenza (${typ}) annullata ${period} (${days}): torna presente.` };
  return { title: `${n.name}: ${LABEL[n.type] || n.type}`, body: `${n.name} ha segnalato ${typ} ${period} (${days}).${n.note ? " Note: " + n.note : ""}` };
}

Deno.serve(async (req) => {
  try {
    const cfg = Object.fromEntries(((await rest("gp_config?select=key,value")) as any[]).map((r) => [r.key, r.value]));
    if (!cfg.function_secret || req.headers.get("x-gp-secret") !== cfg.function_secret) return new Response("forbidden", { status: 403 });
    const { id } = await req.json();
    const [n] = (await rest(`gp_notifications?id=eq.${Number(id)}&select=*`)) as any[];
    if (!n) return new Response("not found", { status: 404 });

    // destinatari: tutti gli amministratori (per la prova, solo chi l'ha chiesta)
    const admins = ((await rest("gp_users?role=eq.admin&select=username")) as any[]).map((u) => u.username);
    const targets = n.kind === "test" ? [n.username] : admins;
    const subs = (await rest(`gp_push_subs?select=endpoint,p256dh,auth,username&username=in.(${targets.map((u) => `"${u}"`).join(",")})`)) as any[];

    const vapid: Vapid = { publicKey: cfg.vapid_public, privateJwk: JSON.parse(cfg.vapid_private_jwk), subject: cfg.vapid_subject || "mailto:notifiche@gestione-presenze.app" };
    const t = text(n);
    const payload = JSON.stringify({ title: t.title, body: t.body, url: "./#notifiche", tag: `gp-${n.id}` });
    let sent = 0;
    await Promise.all(subs.map(async (s) => {
      try {
        const st = await sendWebPush(s, payload, vapid);
        if (st === 404 || st === 410) await rest(`gp_push_subs?endpoint=eq.${encodeURIComponent(s.endpoint)}`, { method: "DELETE" });
        else if (st < 300) sent++;
        else console.log("push", st, s.endpoint.slice(0, 40));
      } catch (e) { console.log("push errore", String(e)); }
    }));
    return new Response(JSON.stringify({ sent, of: subs.length }), { headers: { "Content-Type": "application/json" } });
  } catch (e) {
    console.log("notify errore", String(e));
    return new Response(JSON.stringify({ error: String(e) }), { status: 500 });
  }
});
