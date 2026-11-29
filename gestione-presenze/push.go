package main

// Notifiche push Web Push (RFC 8030/8291/8292) con la sola libreria standard.
// Funzionano quando l'app è aperta tramite HTTPS (es. link internet) e,
// su iPhone, quando l'app è stata aggiunta alla schermata Home (iOS 16.4+).

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var b64u = base64.RawURLEncoding

func decodeB64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	return b64u.DecodeString(s)
}

var vapidKey *ecdsa.PrivateKey

// da chiamare con dbMu acquisito
func ensureVapid() {
	if db.Settings.VapidD != "" {
		if d, err := decodeB64(db.Settings.VapidD); err == nil {
			if k, err := ecdsaFromD(d); err == nil {
				vapidKey = k
				return
			}
		}
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Printf("Chiavi push non generate: %v", err)
		return
	}
	vapidKey = k
	db.Settings.VapidD = b64u.EncodeToString(k.D.FillBytes(make([]byte, 32)))
}

func ecdsaFromD(d []byte) (*ecdsa.PrivateKey, error) {
	k := new(ecdsa.PrivateKey)
	k.Curve = elliptic.P256()
	k.D = new(big.Int).SetBytes(d)
	k.X, k.Y = k.Curve.ScalarBaseMult(d)
	if k.X == nil {
		return nil, errors.New("chiave non valida")
	}
	return k, nil
}

func vapidPublicBytes() []byte {
	if vapidKey == nil {
		return nil
	}
	pk, err := vapidKey.PublicKey.ECDH()
	if err != nil {
		return nil
	}
	return pk.Bytes()
}

func vapidPublicKey() string { return b64u.EncodeToString(vapidPublicBytes()) }

func hkdfExtract(salt, ikm []byte) []byte {
	m := hmac.New(sha256.New, salt)
	m.Write(ikm)
	return m.Sum(nil)
}

func hkdfExpand(prk, info []byte, n int) []byte {
	m := hmac.New(sha256.New, prk)
	m.Write(info)
	m.Write([]byte{1})
	return m.Sum(nil)[:n]
}

// encryptPush cifra il messaggio secondo RFC 8291 (aes128gcm).
func encryptPush(plain, uaPub, authSecret []byte, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	uaKey, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, fmt.Errorf("chiave del dispositivo non valida: %w", err)
	}
	shared, err := asPriv.ECDH(uaKey)
	if err != nil {
		return nil, err
	}
	asPub := asPriv.PublicKey().Bytes()
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm := hkdfExpand(hkdfExtract(authSecret, shared), keyInfo, 32)
	prk := hkdfExtract(salt, ikm)
	cek := hkdfExpand(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpand(prk, []byte("Content-Encoding: nonce\x00"), 12)
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, nonce, append(append([]byte{}, plain...), 2), nil)
	hdr := make([]byte, 0, 16+4+1+len(asPub)+len(ct))
	hdr = append(hdr, salt...)
	hdr = binary.BigEndian.AppendUint32(hdr, 4096)
	hdr = append(hdr, byte(len(asPub)))
	hdr = append(hdr, asPub...)
	return append(hdr, ct...), nil
}

func vapidJWT(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	hdr := b64u.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]interface{}{
		"aud": u.Scheme + "://" + u.Host,
		"exp": time.Now().Add(12 * time.Hour).Unix(),
		"sub": "mailto:notifiche@gestione-presenze.app",
	})
	input := hdr + "." + b64u.EncodeToString(claims)
	h := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, vapidKey, h[:])
	if err != nil {
		return "", err
	}
	sig := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	return input + "." + b64u.EncodeToString(sig), nil
}

var pushClient = &http.Client{Timeout: 20 * time.Second}

// sendPush invia un messaggio; restituisce gone=true se l'iscrizione non è più valida.
func sendPush(s PushSub, payload []byte) (gone bool, err error) {
	if vapidKey == nil {
		return false, errors.New("chiavi push non disponibili")
	}
	uaPub, err := decodeB64(s.P256dh)
	if err != nil {
		return true, err
	}
	authSecret, err := decodeB64(s.Auth)
	if err != nil {
		return true, err
	}
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return false, err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	body, err := encryptPush(payload, uaPub, authSecret, eph, salt)
	if err != nil {
		return true, err
	}
	jwt, err := vapidJWT(s.Endpoint)
	if err != nil {
		return false, err
	}
	req, _ := http.NewRequest("POST", s.Endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+vapidPublicKey())
	resp, err := pushClient.Do(req)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	if resp.StatusCode == 404 || resp.StatusCode == 410 {
		return true, fmt.Errorf("iscrizione scaduta (%d)", resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		return false, fmt.Errorf("servizio push: risposta %d", resp.StatusCode)
	}
	return false, nil
}

func sendPushAll(subs []PushSub, msg map[string]string) (sent int) {
	payload, _ := json.Marshal(msg)
	var expired []string
	for _, s := range subs {
		gone, err := sendPush(s, payload)
		if err != nil {
			log.Printf("Notifica push non consegnata (%s): %v", s.Device, err)
			if gone {
				expired = append(expired, s.Endpoint)
			}
			continue
		}
		sent++
	}
	if len(expired) > 0 {
		dbMu.Lock()
		keep := db.PushSubs[:0]
		for _, s := range db.PushSubs {
			drop := false
			for _, e := range expired {
				if s.Endpoint == e {
					drop = true
				}
			}
			if !drop {
				keep = append(keep, s)
			}
		}
		db.PushSubs = keep
		saveDB()
		dbMu.Unlock()
	}
	return
}

// POST {action:"subscribe"|"unsubscribe"|"test", endpoint, keys:{p256dh,auth}, device}
func hPush(w http.ResponseWriter, r *http.Request, u *User) {
	if r.Method == http.MethodGet {
		n := 0
		for _, s := range db.PushSubs {
			if s.User == u.Username {
				n++
			}
		}
		writeJSON(w, 200, map[string]interface{}{"publicKey": vapidPublicKey(), "devices": n})
		return
	}
	var req struct {
		Action, Endpoint, Device string
		Keys                     struct{ P256dh, Auth string }
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, 400, "Richiesta non valida")
		return
	}
	switch req.Action {
	case "subscribe":
		if !strings.HasPrefix(req.Endpoint, "https://") || req.Keys.P256dh == "" || req.Keys.Auth == "" {
			fail(w, 400, "Iscrizione non valida")
			return
		}
		for i, s := range db.PushSubs {
			if s.Endpoint == req.Endpoint {
				db.PushSubs = append(db.PushSubs[:i], db.PushSubs[i+1:]...)
				break
			}
		}
		db.PushSubs = append(db.PushSubs, &PushSub{User: u.Username, Endpoint: req.Endpoint, P256dh: req.Keys.P256dh, Auth: req.Keys.Auth,
			Device: limit(req.Device, 80), Added: time.Now().Format("2006-01-02 15:04")})
		saveDB()
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "unsubscribe":
		for i, s := range db.PushSubs {
			if s.Endpoint == req.Endpoint {
				db.PushSubs = append(db.PushSubs[:i], db.PushSubs[i+1:]...)
				break
			}
		}
		saveDB()
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "test":
		var subs []PushSub
		for _, s := range db.PushSubs {
			if s.User == u.Username {
				subs = append(subs, *s)
			}
		}
		if len(subs) == 0 {
			fail(w, 400, "Nessun dispositivo iscritto alle notifiche")
			return
		}
		dbMu.Unlock()
		n := sendPushAll(subs, map[string]string{"title": "Gestione Presenze", "body": "Le notifiche funzionano correttamente.", "url": "/#notifiche", "tag": "test"})
		dbMu.Lock()
		if n == 0 {
			fail(w, 502, "Notifica non consegnata: controllare la connessione internet del computer")
			return
		}
		writeJSON(w, 200, map[string]int{"sent": n})
	default:
		fail(w, 400, "Azione non valida")
	}
}
