// Prova con il vettore ufficiale RFC 8291 (Appendice A). Esecuzione: node webpush_test.ts  oppure  deno run webpush_test.ts
import { b64uDecode, b64uEncode, encryptPush, generateVapid } from "./webpush.ts";

const asPub = b64uDecode("BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8");
const jwk = { kty: "EC", crv: "P-256", d: "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw", x: b64uEncode(asPub.slice(1, 33)), y: b64uEncode(asPub.slice(33, 65)) };
const priv = await crypto.subtle.importKey("jwk", jwk, { name: "ECDH", namedCurve: "P-256" }, true, ["deriveBits"]);
const pub = await crypto.subtle.importKey("raw", asPub, { name: "ECDH", namedCurve: "P-256" }, true, []);
const out = await encryptPush(new TextEncoder().encode("When I grow up, I want to be a watermelon"),
  b64uDecode("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
  b64uDecode("BTBZMqHH6r4Tts7J_aSIgg"), { privateKey: priv, publicKey: pub } as CryptoKeyPair, b64uDecode("DGv6ra1nlYgDCS1FRnbzlw"));
const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN";
if (b64uEncode(out) !== want) throw new Error("cifratura diversa dal vettore RFC 8291: " + b64uEncode(out));

// chiavi VAPID: firma e verifica
const v = await generateVapid();
const k = await crypto.subtle.importKey("jwk", v.privateJwk, { name: "ECDSA", namedCurve: "P-256" }, false, ["sign"]);
const pk = await crypto.subtle.importKey("raw", b64uDecode(v.publicKey), { name: "ECDSA", namedCurve: "P-256" }, false, ["verify"]);
const data = new TextEncoder().encode("prova");
const sig = await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, k, data);
if (!(await crypto.subtle.verify({ name: "ECDSA", hash: "SHA-256" }, pk, sig, data)) || sig.byteLength !== 64) throw new Error("firma VAPID non valida");
console.log("OK: vettore RFC 8291 e firma VAPID");
