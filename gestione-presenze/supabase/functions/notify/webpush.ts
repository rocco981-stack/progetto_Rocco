// Web Push (RFC 8291 aes128gcm + RFC 8292 VAPID) con sola WebCrypto.
// Funziona in Deno (Supabase Edge Functions) e in Node 22.

const enc = new TextEncoder();

export function b64uEncode(buf: ArrayBuffer | Uint8Array): string {
  const b = buf instanceof Uint8Array ? buf : new Uint8Array(buf);
  let s = "";
  for (const x of b) s += String.fromCharCode(x);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
export function b64uDecode(s: string): Uint8Array {
  s = s.trim().replace(/-/g, "+").replace(/_/g, "/").replace(/=+$/, "");
  while (s.length % 4) s += "=";
  return Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
}
function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) { out.set(p, o); o += p.length; }
  return out;
}
async function hmac(key: Uint8Array, data: Uint8Array): Promise<Uint8Array> {
  const k = await crypto.subtle.importKey("raw", key, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  return new Uint8Array(await crypto.subtle.sign("HMAC", k, data));
}
const hkdfExtract = (salt: Uint8Array, ikm: Uint8Array) => hmac(salt, ikm);
async function hkdfExpand(prk: Uint8Array, info: Uint8Array, len: number) {
  return (await hmac(prk, concat(info, new Uint8Array([1])))).slice(0, len);
}

/** Cifra il messaggio per il dispositivo (RFC 8291). asKeys: coppia ECDH effimera. */
export async function encryptPush(plain: Uint8Array, uaPub: Uint8Array, authSecret: Uint8Array,
  asKeys: CryptoKeyPair, salt: Uint8Array): Promise<Uint8Array> {
  const uaKey = await crypto.subtle.importKey("raw", uaPub, { name: "ECDH", namedCurve: "P-256" }, false, []);
  const shared = new Uint8Array(await crypto.subtle.deriveBits({ name: "ECDH", public: uaKey }, asKeys.privateKey, 256));
  const asPub = new Uint8Array(await crypto.subtle.exportKey("raw", asKeys.publicKey));
  const ikm = await hkdfExpand(await hkdfExtract(authSecret, shared), concat(enc.encode("WebPush: info\0"), uaPub, asPub), 32);
  const prk = await hkdfExtract(salt, ikm);
  const cek = await hkdfExpand(prk, enc.encode("Content-Encoding: aes128gcm\0"), 16);
  const nonce = await hkdfExpand(prk, enc.encode("Content-Encoding: nonce\0"), 12);
  const key = await crypto.subtle.importKey("raw", cek, "AES-GCM", false, ["encrypt"]);
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce }, key, concat(plain, new Uint8Array([2]))));
  const rs = new Uint8Array([0, 0, 0x10, 0]); // 4096
  return concat(salt, rs, new Uint8Array([asPub.length]), asPub, ct);
}

export type Vapid = { publicKey: string; privateJwk: JsonWebKey; subject: string };
export type Subscription = { endpoint: string; p256dh: string; auth: string };

async function vapidAuth(endpoint: string, v: Vapid): Promise<string> {
  const u = new URL(endpoint);
  const header = b64uEncode(enc.encode(JSON.stringify({ typ: "JWT", alg: "ES256" })));
  const claims = b64uEncode(enc.encode(JSON.stringify({ aud: `${u.protocol}//${u.host}`, exp: Math.floor(Date.now() / 1000) + 12 * 3600, sub: v.subject })));
  const key = await crypto.subtle.importKey("jwk", v.privateJwk, { name: "ECDSA", namedCurve: "P-256" }, false, ["sign"]);
  const sig = await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, key, enc.encode(`${header}.${claims}`));
  return `vapid t=${header}.${claims}.${b64uEncode(sig)}, k=${v.publicKey}`;
}

/** Invia una notifica. Restituisce lo stato HTTP del servizio push (201 = ok, 404/410 = iscrizione scaduta). */
export async function sendWebPush(sub: Subscription, payload: string, v: Vapid): Promise<number> {
  const asKeys = await crypto.subtle.generateKey({ name: "ECDH", namedCurve: "P-256" }, true, ["deriveBits"]) as CryptoKeyPair;
  const salt = crypto.getRandomValues(new Uint8Array(16));
  const body = await encryptPush(enc.encode(payload), b64uDecode(sub.p256dh), b64uDecode(sub.auth), asKeys, salt);
  const res = await fetch(sub.endpoint, {
    method: "POST",
    headers: {
      "Content-Type": "application/octet-stream", "Content-Encoding": "aes128gcm",
      TTL: "86400", Urgency: "high", Authorization: await vapidAuth(sub.endpoint, v),
    },
    body,
  });
  await res.body?.cancel();
  return res.status;
}

/** Genera le chiavi VAPID (pubblica in base64url, privata in JWK). */
export async function generateVapid(): Promise<{ publicKey: string; privateJwk: JsonWebKey }> {
  const kp = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign", "verify"]) as CryptoKeyPair;
  return {
    publicKey: b64uEncode(await crypto.subtle.exportKey("raw", kp.publicKey)),
    privateJwk: await crypto.subtle.exportKey("jwk", kp.privateKey),
  };
}
