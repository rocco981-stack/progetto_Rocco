package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// ---------- Notifiche agli amministratori ----------

func notifText(n *Notification) (title, body string) {
	typ := strings.ToLower(EntryTypes[n.Type])
	period := "il " + dateIT(n.From)
	if n.From != n.To {
		period = fmt.Sprintf("dal %s al %s", dateIT(n.From), dateIT(n.To))
	}
	days := fmt.Sprintf("%d giorn%s lavorativ%s", n.Days, map[bool]string{true: "o", false: "i"}[n.Days == 1], map[bool]string{true: "o", false: "i"}[n.Days == 1])
	if n.Kind == "annullata" {
		title = fmt.Sprintf("%s ha annullato un'assenza", n.Name)
		body = fmt.Sprintf("Assenza (%s) annullata %s (%s): torna presente.", typ, period, days)
	} else {
		title = fmt.Sprintf("%s: %s", n.Name, EntryTypes[n.Type])
		body = fmt.Sprintf("%s ha segnalato %s %s (%s).", n.Name, typ, period, days)
		if n.Note != "" {
			body += " Note: " + n.Note
		}
	}
	return
}

// da chiamare con dbMu acquisito
func addNotification(u *User, kind, typ, from, to string, days int, note string) {
	n := &Notification{
		ID: randHex(8), Time: time.Now().Format("2006-01-02 15:04"),
		User: u.Username, Name: u.Name, Kind: kind, Type: typ,
		From: from, To: to, Days: days, Note: note, ReadBy: map[string]bool{},
	}
	db.Notifications = append([]*Notification{n}, db.Notifications...)
	if len(db.Notifications) > 500 {
		db.Notifications = db.Notifications[:500]
	}
	title, body := notifText(n)

	// copie per l'invio asincrono (senza tenere il lucchetto)
	cfg := db.Settings
	var emails []string
	for _, a := range db.Users {
		if a.Role == "admin" {
			if e := strings.TrimSpace(cfg.AdminEmails[a.Username]); e != "" {
				emails = append(emails, e)
			}
		}
	}
	var subs []PushSub
	for _, s := range db.PushSubs {
		if x := findUser(s.User); x != nil && x.Role == "admin" {
			subs = append(subs, *s)
		}
	}
	go func() {
		if cfg.SMTPHost != "" && len(emails) > 0 {
			msg := body + "\n\nApri l'app Gestione Presenze per i dettagli.\n"
			if err := sendMail(cfg, emails, "[Presenze] "+title, msg); err != nil {
				log.Printf("Email di notifica NON inviata: %v", err)
			} else {
				log.Printf("Email di notifica inviata a %s", strings.Join(emails, ", "))
			}
		}
		sendPushAll(subs, map[string]string{"title": title, "body": body, "url": "/#notifiche", "tag": n.ID})
	}()
}

func hNotifications(w http.ResponseWriter, r *http.Request, u *User) {
	switch r.Method {
	case http.MethodGet:
		unread := 0
		for _, n := range db.Notifications {
			if !n.ReadBy[u.Username] {
				unread++
			}
		}
		if r.URL.Query().Get("count") != "" {
			writeJSON(w, 200, map[string]int{"unread": unread})
			return
		}
		list := db.Notifications
		if len(list) > 200 {
			list = list[:200]
		}
		out := []map[string]interface{}{}
		for _, n := range list {
			t, b := notifText(n)
			out = append(out, map[string]interface{}{"id": n.ID, "time": n.Time, "user": n.User, "name": n.Name, "kind": n.Kind, "type": n.Type,
				"from": n.From, "to": n.To, "days": n.Days, "note": n.Note, "title": t, "body": b, "read": n.ReadBy[u.Username]})
		}
		writeJSON(w, 200, map[string]interface{}{"unread": unread, "items": out})
	case http.MethodPost: // segna come lette
		var req struct{ ID string }
		json.NewDecoder(r.Body).Decode(&req)
		for _, n := range db.Notifications {
			if req.ID == "" || n.ID == req.ID {
				if n.ReadBy == nil {
					n.ReadBy = map[string]bool{}
				}
				n.ReadBy[u.Username] = true
			}
		}
		saveDB()
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		fail(w, 405, "Metodo non consentito")
	}
}

// ---------- Impostazioni ----------

func hSettings(w http.ResponseWriter, r *http.Request, u *User) {
	s := &db.Settings
	if r.Method == http.MethodPost {
		var req struct {
			SMTPHost, SMTPUser, SMTPPass, SMTPFrom string
			SMTPPort                               int
			Email                                  *string
			UpdateSMTP                             bool
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, 400, "Richiesta non valida")
			return
		}
		if req.Email != nil {
			e := strings.TrimSpace(*req.Email)
			if e != "" {
				if _, err := mail.ParseAddress(e); err != nil {
					fail(w, 400, "Indirizzo email non valido")
					return
				}
			}
			s.AdminEmails[u.Username] = e
		}
		if req.UpdateSMTP {
			s.SMTPHost = strings.TrimSpace(req.SMTPHost)
			s.SMTPPort = req.SMTPPort
			if s.SMTPPort == 0 {
				s.SMTPPort = 587
			}
			s.SMTPUser = strings.TrimSpace(req.SMTPUser)
			s.SMTPFrom = strings.TrimSpace(req.SMTPFrom)
			if req.SMTPPass != "" {
				s.SMTPPass = req.SMTPPass
			}
			if s.SMTPHost == "" {
				s.SMTPPass = ""
			}
		}
		saveDB()
	}
	writeJSON(w, 200, map[string]interface{}{
		"smtpHost": s.SMTPHost, "smtpPort": s.SMTPPort, "smtpUser": s.SMTPUser, "smtpFrom": s.SMTPFrom,
		"smtpPassSet": s.SMTPPass != "", "email": s.AdminEmails[u.Username],
		"vapidPublic": vapidPublicKey(),
	})
}

func hTestEmail(w http.ResponseWriter, r *http.Request, u *User) {
	cfg := db.Settings
	to := strings.TrimSpace(cfg.AdminEmails[u.Username])
	if cfg.SMTPHost == "" {
		fail(w, 400, "Configurare prima il server di posta (SMTP)")
		return
	}
	if to == "" {
		fail(w, 400, "Inserire prima il proprio indirizzo email")
		return
	}
	dbMu.Unlock() // l'invio può richiedere qualche secondo
	err := sendMail(cfg, []string{to}, "[Presenze] Email di prova", "Le notifiche email di Gestione Presenze funzionano correttamente.\n")
	dbMu.Lock()
	if err != nil {
		fail(w, 400, "Invio non riuscito: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"sent": to})
}

// ---------- Invio email (SMTP) ----------

func sendMail(cfg Settings, to []string, subject, body string) error {
	host := cfg.SMTPHost
	port := cfg.SMTPPort
	if port == 0 {
		port = 587
	}
	from := cfg.SMTPFrom
	if from == "" {
		from = cfg.SMTPUser
	}
	fa, err := mail.ParseAddress(from)
	if err != nil {
		return fmt.Errorf("mittente non valido (%s)", from)
	}
	addr := net.JoinHostPort(host, fmt.Sprint(port))
	tlsCfg := &tls.Config{ServerName: host}
	var conn net.Conn
	if port == 465 {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: 20 * time.Second}, "tcp", addr, tlsCfg)
	} else {
		conn, err = net.DialTimeout("tcp", addr, 20*time.Second)
	}
	if err != nil {
		return err
	}
	conn.SetDeadline(time.Now().Add(45 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return err
			}
		}
	}
	if cfg.SMTPUser != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, host)); err != nil {
			return fmt.Errorf("autenticazione rifiutata: %v", err)
		}
	}
	if err := c.Mail(fa.Address); err != nil {
		return err
	}
	for _, t := range to {
		if err := c.Rcpt(t); err != nil {
			return err
		}
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", (&mail.Address{Name: "Gestione Presenze", Address: fa.Address}).String())
	fmt.Fprintf(&b, "To: %s\r\n", strings.Join(to, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	if _, err := wc.Write([]byte(b.String())); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}
