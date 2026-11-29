// Gestione Presenze del Personale
// Server web autonomo: nessuna installazione richiesta.
// Avvio: doppio clic sull'eseguibile; si apre il browser su http://localhost:8080
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

// ---------- Modello dati ----------

type User struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     string `json:"role"` // "admin" | "staff"
	Salt     string `json:"salt"`
	Hash     string `json:"hash"`
}

// Entry registra un'eccezione alla presenza automatica: un'assenza oppure
// (solo amministratori) una presenza in un giorno festivo/non lavorativo.
type Entry struct {
	User      string `json:"user"`
	Date      string `json:"date"` // YYYY-MM-DD
	Type      string `json:"type"`
	Note      string `json:"note"`
	UpdatedAt string `json:"updatedAt"`
	UpdatedBy string `json:"updatedBy"`
}

type CalDay struct {
	Date string `json:"date"`
	Kind string `json:"kind"` // "festivo" | "chiusura"
	Desc string `json:"desc"`
}

type Session struct {
	User    string    `json:"user"`
	Expires time.Time `json:"expires"`
}

type Notification struct {
	ID     string          `json:"id"`
	Time   string          `json:"time"`
	User   string          `json:"user"`
	Name   string          `json:"name"`
	Kind   string          `json:"kind"` // "inserita" | "annullata"
	Type   string          `json:"type"`
	From   string          `json:"from"`
	To     string          `json:"to"`
	Days   int             `json:"days"`
	Note   string          `json:"note"`
	ReadBy map[string]bool `json:"readBy"`
}

type PushSub struct {
	User     string `json:"user"`
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
	Device   string `json:"device"`
	Added    string `json:"added"`
}

type Settings struct {
	SMTPHost    string            `json:"smtpHost"`
	SMTPPort    int               `json:"smtpPort"`
	SMTPUser    string            `json:"smtpUser"`
	SMTPPass    string            `json:"smtpPass"`
	SMTPFrom    string            `json:"smtpFrom"`
	AdminEmails map[string]string `json:"adminEmails"`
	VapidD      string            `json:"vapidD"`
	Internet    *bool             `json:"internet"`
}

type DB struct {
	Users         []*User             `json:"users"`
	Entries       map[string]*Entry   `json:"entries"`  // chiave user|date
	Calendar      map[string]*CalDay  `json:"calendar"` // chiave date
	Sessions      map[string]*Session `json:"sessions"`
	Notifications []*Notification     `json:"notifications"`
	PushSubs      []*PushSub          `json:"pushSubs"`
	Settings      Settings            `json:"settings"`
}

var EntryTypes = map[string]string{
	"ferie":     "Ferie",
	"permesso":  "Permesso",
	"malattia":  "Malattia",
	"assenza":   "Altra assenza",
	"presenza":  "Presenza",
	"smart":     "Smart working",
	"trasferta": "Trasferta",
}

// assenze che il personale può segnalare
var absenceTypes = map[string]bool{"ferie": true, "permesso": true, "malattia": true, "assenza": true}

// tipi che indicano lavoro effettivo
var workTypes = map[string]bool{"presenza": true, "smart": true, "trasferta": true}

var defaultUsers = []struct{ U, N, R string }{
	{"Veronica.Scutari", "Veronica Scutari", "admin"},
	{"Gaetano.Scutari", "Gaetano Scutari", "admin"},
	{"Rosalia.Riccardi", "Rosalia Riccardi", "staff"},
	{"Federica.Cosenza", "Federica Cosenza", "staff"},
	{"Lucrezia.Leonetti", "Lucrezia Leonetti", "staff"},
}

var (
	db      *DB
	dbMu    sync.Mutex
	dbPath  string
	baseDir string
	port    int
)

func hashPw(salt, pw string) string {
	h := sha256.Sum256([]byte(salt + ":" + pw))
	return hex.EncodeToString(h[:])
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func loadDB() {
	db = &DB{}
	if b, err := os.ReadFile(dbPath); err == nil {
		if err := json.Unmarshal(b, db); err != nil {
			log.Fatalf("Errore lettura archivio %s: %v", dbPath, err)
		}
	}
	if db.Entries == nil {
		db.Entries = map[string]*Entry{}
	}
	if db.Calendar == nil {
		db.Calendar = map[string]*CalDay{}
	}
	if db.Sessions == nil {
		db.Sessions = map[string]*Session{}
	}
	if db.Settings.AdminEmails == nil {
		db.Settings.AdminEmails = map[string]string{}
	}
	for k, x := range db.Sessions {
		if time.Now().After(x.Expires) {
			delete(db.Sessions, k)
		}
	}
	for _, du := range defaultUsers {
		if findUser(du.U) == nil {
			salt := randHex(8)
			db.Users = append(db.Users, &User{Username: du.U, Name: du.N, Role: du.R, Salt: salt, Hash: hashPw(salt, du.U)})
		}
	}
	y := time.Now().Year()
	if len(db.Calendar) == 0 {
		addItalianHolidays(y)
		addItalianHolidays(y + 1)
	}
	// con la presenza automatica, una "presenza" in un giorno lavorativo è superflua
	for k, e := range db.Entries {
		if workTypes[e.Type] && isWorkingDay(e.Date) {
			delete(db.Entries, k)
		}
	}
	ensureVapid()
	saveDB()
}

func saveDB() {
	b, _ := json.MarshalIndent(db, "", "  ")
	tmp := dbPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		log.Printf("ERRORE salvataggio: %v", err)
		return
	}
	if err := os.Rename(tmp, dbPath); err != nil {
		log.Printf("ERRORE salvataggio: %v", err)
	}
}

func findUser(u string) *User {
	for _, x := range db.Users {
		if strings.EqualFold(x.Username, u) {
			return x
		}
	}
	return nil
}

func easter(y int) time.Time {
	a := y % 19
	b := y / 100
	c := y % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.Local)
}

func addItalianHolidays(y int) int {
	e := easter(y)
	list := []CalDay{
		{fmt.Sprintf("%d-01-01", y), "festivo", "Capodanno"},
		{fmt.Sprintf("%d-01-06", y), "festivo", "Epifania"},
		{e.Format("2006-01-02"), "festivo", "Pasqua"},
		{e.AddDate(0, 0, 1).Format("2006-01-02"), "festivo", "Lunedì dell'Angelo"},
		{fmt.Sprintf("%d-04-25", y), "festivo", "Festa della Liberazione"},
		{fmt.Sprintf("%d-05-01", y), "festivo", "Festa del Lavoro"},
		{fmt.Sprintf("%d-06-02", y), "festivo", "Festa della Repubblica"},
		{fmt.Sprintf("%d-08-15", y), "festivo", "Ferragosto"},
		{fmt.Sprintf("%d-11-01", y), "festivo", "Ognissanti"},
		{fmt.Sprintf("%d-12-08", y), "festivo", "Immacolata Concezione"},
		{fmt.Sprintf("%d-12-25", y), "festivo", "Natale"},
		{fmt.Sprintf("%d-12-26", y), "festivo", "Santo Stefano"},
	}
	if y >= 2026 { // festa nazionale ripristinata dalla L. 151/2025
		list = append(list, CalDay{fmt.Sprintf("%d-10-04", y), "festivo", "San Francesco d'Assisi"})
	}
	n := 0
	for _, d := range list {
		if _, ok := db.Calendar[d.Date]; !ok {
			dd := d
			db.Calendar[d.Date] = &dd
			n++
		}
	}
	return n
}

// ---------- Utilità ----------

var reDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func validDate(s string) bool {
	if !reDate.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func today() string { return time.Now().Format("2006-01-02") }

// giorno lavorativo: dal lunedì al venerdì, non festivo né chiusura
func isWorkingDay(ds string) bool {
	t, err := time.Parse("2006-01-02", ds)
	if err != nil {
		return false
	}
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		return false
	}
	_, closed := db.Calendar[ds]
	return !closed
}

func dateIT(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return t.Format("02/01/2006")
}

func limit(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > n {
		return string([]rune(s)[:n])
	}
	return s
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func currentUser(r *http.Request) *User {
	c, err := r.Cookie("sid")
	if err != nil {
		return nil
	}
	x, ok := db.Sessions[c.Value]
	if !ok || time.Now().After(x.Expires) {
		return nil
	}
	return findUser(x.User)
}

type handler func(w http.ResponseWriter, r *http.Request, u *User)

func auth(adminOnly bool, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dbMu.Lock()
		defer dbMu.Unlock()
		u := currentUser(r)
		if u == nil {
			fail(w, 401, "Sessione scaduta: effettuare di nuovo l'accesso")
			return
		}
		if adminOnly && u.Role != "admin" {
			fail(w, 403, "Funzione riservata agli amministratori")
			return
		}
		h(w, r, u)
	}
}

func publicUser(u *User) map[string]interface{} {
	return map[string]interface{}{"username": u.Username, "name": u.Name, "role": u.Role}
}

// ---------- Accesso ----------

type failInfo struct {
	n     int
	last  time.Time
	until time.Time
}

var (
	failMu   sync.Mutex
	failures = map[string]*failInfo{}
)

func hLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username, Password string
		Remember           bool
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, 400, "Richiesta non valida")
		return
	}
	key := strings.ToLower(strings.TrimSpace(req.Username))
	failMu.Lock()
	if f := failures[key]; f != nil && time.Now().Before(f.until) {
		failMu.Unlock()
		fail(w, 429, "Troppi tentativi errati: riprovare tra qualche minuto")
		return
	}
	failMu.Unlock()

	dbMu.Lock()
	u := findUser(key)
	ok := u != nil && hashPw(u.Salt, req.Password) == u.Hash
	if !ok {
		dbMu.Unlock()
		failMu.Lock()
		f := failures[key]
		if f == nil || time.Since(f.last) > 15*time.Minute {
			f = &failInfo{}
			failures[key] = f
		}
		f.n++
		f.last = time.Now()
		if f.n >= 8 {
			f.until = time.Now().Add(10 * time.Minute)
			f.n = 0
		}
		failMu.Unlock()
		time.Sleep(600 * time.Millisecond)
		fail(w, 401, "Nome utente o password errati")
		return
	}
	defer dbMu.Unlock()
	failMu.Lock()
	delete(failures, key)
	failMu.Unlock()
	tok := randHex(24)
	ck := &http.Cookie{Name: "sid", Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
	exp := time.Now().Add(12 * time.Hour)
	if req.Remember {
		exp = time.Now().Add(60 * 24 * time.Hour)
		ck.Expires = exp
	}
	db.Sessions[tok] = &Session{User: u.Username, Expires: exp}
	saveDB()
	http.SetCookie(w, ck)
	log.Printf("Accesso: %s", u.Username)
	writeJSON(w, 200, publicUser(u))
}

func hLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("sid"); err == nil {
		dbMu.Lock()
		delete(db.Sessions, c.Value)
		saveDB()
		dbMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: "sid", Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func hMe(w http.ResponseWriter, r *http.Request, u *User) {
	writeJSON(w, 200, map[string]interface{}{
		"user":            publicUser(u),
		"types":           EntryTypes,
		"today":           today(),
		"defaultPassword": hashPw(u.Salt, u.Username) == u.Hash,
	})
}

func hPassword(w http.ResponseWriter, r *http.Request, u *User) {
	var req struct{ Old, New string }
	json.NewDecoder(r.Body).Decode(&req)
	if hashPw(u.Salt, req.Old) != u.Hash {
		fail(w, 400, "La password attuale non è corretta")
		return
	}
	if len(req.New) < 6 {
		fail(w, 400, "La nuova password deve avere almeno 6 caratteri")
		return
	}
	u.Salt = randHex(8)
	u.Hash = hashPw(u.Salt, req.New)
	saveDB()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func hUsers(w http.ResponseWriter, r *http.Request, u *User) {
	out := []map[string]interface{}{}
	for _, x := range db.Users {
		out = append(out, publicUser(x))
	}
	writeJSON(w, 200, out)
}

func hResetPassword(w http.ResponseWriter, r *http.Request, u *User) {
	var req struct{ Username string }
	json.NewDecoder(r.Body).Decode(&req)
	t := findUser(req.Username)
	if t == nil {
		fail(w, 404, "Utente non trovato")
		return
	}
	t.Salt = randHex(8)
	t.Hash = hashPw(t.Salt, t.Username)
	for k, s := range db.Sessions {
		if s.User == t.Username {
			delete(db.Sessions, k)
		}
	}
	saveDB()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- Presenze e assenze ----------

func entriesInRange(user, from, to string) []*Entry {
	out := []*Entry{}
	for _, e := range db.Entries {
		if (user == "" || strings.EqualFold(e.User, user)) && e.Date >= from && e.Date <= to {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].User < out[j].User
	})
	return out
}

func monthRange(m string) (string, string, bool) {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return "", "", false
	}
	return t.Format("2006-01-02"), t.AddDate(0, 1, -1).Format("2006-01-02"), true
}

func calInRange(from, to string) []*CalDay {
	out := []*CalDay{}
	for _, c := range db.Calendar {
		if c.Date >= from && c.Date <= to {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

func hEntries(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	switch r.Method {
	case http.MethodGet:
		from, to := q.Get("from"), q.Get("to")
		if m := q.Get("month"); m != "" {
			var ok bool
			if from, to, ok = monthRange(m); !ok {
				fail(w, 400, "Mese non valido")
				return
			}
		}
		if !validDate(from) || !validDate(to) {
			fail(w, 400, "Periodo non valido")
			return
		}
		target := u.Username
		if u.Role == "admin" {
			target = q.Get("user") // vuoto = tutti
		}
		writeJSON(w, 200, map[string]interface{}{"entries": entriesInRange(target, from, to), "calendar": calInRange(from, to)})

	case http.MethodPut: // solo amministratori: imposta una singola giornata
		if u.Role != "admin" {
			fail(w, 403, "Funzione riservata agli amministratori")
			return
		}
		var e Entry
		if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
			fail(w, 400, "Richiesta non valida")
			return
		}
		tu := findUser(e.User)
		if tu == nil || !validDate(e.Date) {
			fail(w, 400, "Dati non validi")
			return
		}
		key := tu.Username + "|" + e.Date
		if e.Type == "presenza" && isWorkingDay(e.Date) {
			delete(db.Entries, key) // torna alla presenza automatica
			saveDB()
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		if !absenceTypes[e.Type] && e.Type != "presenza" {
			fail(w, 400, "Tipo non valido")
			return
		}
		db.Entries[key] = &Entry{User: tu.Username, Date: e.Date, Type: e.Type, Note: limit(e.Note, 500), UpdatedAt: time.Now().Format("2006-01-02 15:04"), UpdatedBy: u.Username}
		saveDB()
		writeJSON(w, 200, db.Entries[key])

	case http.MethodDelete: // solo amministratori: ripristina la situazione automatica
		if u.Role != "admin" {
			fail(w, 403, "Funzione riservata agli amministratori")
			return
		}
		if t := findUser(q.Get("user")); t != nil {
			delete(db.Entries, t.Username+"|"+q.Get("date"))
			saveDB()
		}
		writeJSON(w, 200, map[string]bool{"ok": true})

	default:
		fail(w, 405, "Metodo non consentito")
	}
}

// POST: segnala un'assenza su un intervallo di date. DELETE: annulla le assenze nell'intervallo.
func hAbsences(w http.ResponseWriter, r *http.Request, u *User) {
	var req struct {
		User, From, To, Type, Note string
	}
	if r.Method == http.MethodDelete {
		q := r.URL.Query()
		req.User, req.From, req.To = q.Get("user"), q.Get("from"), q.Get("to")
	} else if r.Method == http.MethodPost {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, 400, "Richiesta non valida")
			return
		}
	} else {
		fail(w, 405, "Metodo non consentito")
		return
	}
	tu := u
	if u.Role == "admin" && req.User != "" {
		if tu = findUser(req.User); tu == nil {
			fail(w, 400, "Utente non valido")
			return
		}
	}
	if req.To == "" {
		req.To = req.From
	}
	if !validDate(req.From) || !validDate(req.To) || req.To < req.From {
		fail(w, 400, "Date non valide")
		return
	}
	start, _ := time.Parse("2006-01-02", req.From)
	end, _ := time.Parse("2006-01-02", req.To)
	if end.Sub(start).Hours()/24 > 366 {
		fail(w, 400, "Intervallo troppo ampio (massimo un anno)")
		return
	}
	now := time.Now().Format("2006-01-02 15:04")

	if r.Method == http.MethodDelete {
		var days []string
		var typ string
		for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
			k := tu.Username + "|" + d.Format("2006-01-02")
			if e, ok := db.Entries[k]; ok && absenceTypes[e.Type] {
				typ = e.Type
				days = append(days, e.Date)
				delete(db.Entries, k)
			}
		}
		if len(days) == 0 {
			fail(w, 404, "Nessuna assenza da annullare nel periodo")
			return
		}
		if u.Role != "admin" {
			addNotification(tu, "annullata", typ, days[0], days[len(days)-1], len(days), "")
		}
		saveDB()
		log.Printf("Assenza annullata per %s dal %s al %s", tu.Username, days[0], days[len(days)-1])
		writeJSON(w, 200, map[string]int{"days": len(days)})
		return
	}

	if !absenceTypes[req.Type] {
		fail(w, 400, "Tipo di assenza non valido")
		return
	}
	req.Note = limit(req.Note, 500)
	if req.Type == "assenza" && req.Note == "" {
		fail(w, 400, "Indicare il motivo dell'assenza")
		return
	}
	days := []string{}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if ds := d.Format("2006-01-02"); isWorkingDay(ds) {
			days = append(days, ds)
		}
	}
	if len(days) == 0 {
		fail(w, 400, "Nel periodo indicato non ci sono giorni lavorativi (solo weekend, festivi o chiusure)")
		return
	}
	for _, ds := range days {
		db.Entries[tu.Username+"|"+ds] = &Entry{User: tu.Username, Date: ds, Type: req.Type, Note: req.Note, UpdatedAt: now, UpdatedBy: u.Username}
	}
	if u.Role != "admin" {
		addNotification(tu, "inserita", req.Type, days[0], days[len(days)-1], len(days), req.Note)
	}
	saveDB()
	log.Printf("Assenza %s per %s dal %s al %s (%d giorni)", req.Type, tu.Username, days[0], days[len(days)-1], len(days))
	writeJSON(w, 200, map[string]int{"days": len(days)})
}

// ---------- Calendario ----------

func hCalendar(w http.ResponseWriter, r *http.Request, u *User) {
	switch r.Method {
	case http.MethodGet:
		y := r.URL.Query().Get("year")
		writeJSON(w, 200, calInRange(y+"-01-01", y+"-12-31"))
	case http.MethodPost:
		if u.Role != "admin" {
			fail(w, 403, "Funzione riservata agli amministratori")
			return
		}
		var c struct{ From, To, Kind, Desc string }
		json.NewDecoder(r.Body).Decode(&c)
		if c.To == "" {
			c.To = c.From
		}
		if !validDate(c.From) || !validDate(c.To) || c.To < c.From {
			fail(w, 400, "Date non valide")
			return
		}
		if c.Kind != "festivo" && c.Kind != "chiusura" {
			fail(w, 400, "Tipo non valido")
			return
		}
		if strings.TrimSpace(c.Desc) == "" {
			fail(w, 400, "Inserire una descrizione")
			return
		}
		d, _ := time.Parse("2006-01-02", c.From)
		end, _ := time.Parse("2006-01-02", c.To)
		if end.Sub(d).Hours()/24 > 400 {
			fail(w, 400, "Intervallo troppo ampio")
			return
		}
		n := 0
		for !d.After(end) {
			ds := d.Format("2006-01-02")
			d = d.AddDate(0, 0, 1)
			if old, ok := db.Calendar[ds]; ok && old.Kind == "festivo" && c.From != c.To {
				continue // in un intervallo, i festivi esistenti non vengono sovrascritti
			}
			db.Calendar[ds] = &CalDay{Date: ds, Kind: c.Kind, Desc: limit(c.Desc, 120)}
			n++
		}
		saveDB()
		writeJSON(w, 200, map[string]int{"added": n})
	case http.MethodDelete:
		if u.Role != "admin" {
			fail(w, 403, "Funzione riservata agli amministratori")
			return
		}
		delete(db.Calendar, r.URL.Query().Get("date"))
		saveDB()
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

func hHolidays(w http.ResponseWriter, r *http.Request, u *User) {
	var req struct{ Year int }
	json.NewDecoder(r.Body).Decode(&req)
	if req.Year < 2000 || req.Year > 2100 {
		fail(w, 400, "Anno non valido")
		return
	}
	n := addItalianHolidays(req.Year)
	saveDB()
	writeJSON(w, 200, map[string]int{"added": n})
}

func hReport(w http.ResponseWriter, r *http.Request, u *User) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if !validDate(from) || !validDate(to) || to < from {
		fail(w, 400, "Intervallo di date non valido")
		return
	}
	data, err := buildReport(from, to, r.URL.Query().Get("user"))
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	name := fmt.Sprintf("Report_Presenze_%s_%s.xlsx", from, to)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(data)
}

// ---------- Indirizzi e condivisione ----------

func lanIPs() []string {
	out := []string{}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ip, ok := a.(*net.IPNet); ok && !ip.IP.IsLoopback() && ip.IP.To4() != nil && !ip.IP.IsLinkLocalUnicast() {
			out = append(out, ip.IP.String())
		}
	}
	return out
}

func hInfo(w http.ResponseWriter, r *http.Request, u *User) {
	lan := []string{}
	for _, ip := range lanIPs() {
		lan = append(lan, fmt.Sprintf("http://%s:%d", ip, port))
	}
	writeJSON(w, 200, map[string]interface{}{"lan": lan, "tunnel": tunnelStatus()})
}

func hTunnel(w http.ResponseWriter, r *http.Request, u *User) {
	var req struct{ Enable bool }
	json.NewDecoder(r.Body).Decode(&req)
	v := req.Enable
	db.Settings.Internet = &v
	saveDB()
	if v {
		go startTunnel()
	} else {
		go stopTunnel()
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- Avvio ----------
// L'app si usa solo dal telefono: sul computer si apre unicamente la pagina
// di avvio con il QR code e il link da condividere.

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Start()
}

func staticHandler() http.Handler {
	sub, _ := fs.Sub(webFS, "web")
	fsrv := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		if strings.HasPrefix(r.URL.Path, "/fonts/") || strings.HasPrefix(r.URL.Path, "/icons/") {
			w.Header().Set("Cache-Control", "public, max-age=604800")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		fsrv.ServeHTTP(w, r)
	})
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		exe = "."
	}
	exe, _ = filepath.EvalSymlinks(exe)
	baseDir = filepath.Dir(exe)
	dir := filepath.Join(baseDir, "dati")
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Fatal(err)
	}
	dbPath = filepath.Join(dir, "presenze.json")
	logf, err := os.OpenFile(filepath.Join(dir, "registro.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err == nil {
		log.SetOutput(multiWriter{os.Stdout, logf})
	}
	loadDB()

	mux := http.NewServeMux()
	mux.Handle("/", staticHandler())
	mux.HandleFunc("/api/login", hLogin)
	mux.HandleFunc("/api/logout", hLogout)
	mux.HandleFunc("/api/me", auth(false, hMe))
	mux.HandleFunc("/api/password", auth(false, hPassword))
	mux.HandleFunc("/api/entries", auth(false, hEntries))
	mux.HandleFunc("/api/absences", auth(false, hAbsences))
	mux.HandleFunc("/api/calendar", auth(false, hCalendar))
	mux.HandleFunc("/api/holidays", auth(true, hHolidays))
	mux.HandleFunc("/api/users", auth(true, hUsers))
	mux.HandleFunc("/api/reset-password", auth(true, hResetPassword))
	mux.HandleFunc("/api/report", auth(true, hReport))
	mux.HandleFunc("/api/notifications", auth(true, hNotifications))
	mux.HandleFunc("/api/settings", auth(true, hSettings))
	mux.HandleFunc("/api/settings/test-email", auth(true, hTestEmail))
	mux.HandleFunc("/api/push", auth(true, hPush))
	mux.HandleFunc("/api/info", auth(true, hInfo))
	mux.HandleFunc("/api/tunnel", auth(true, hTunnel))
	mux.HandleFunc("/api/setup", hSetup)

	port = 8080
	if p := os.Getenv("PORTA"); p != "" {
		port, _ = strconv.Atoi(p)
	}
	var ln net.Listener
	for i := 0; i < 20; i++ {
		ln, err = net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err == nil {
			break
		}
		var opErr *net.OpError
		if errors.As(err, &opErr) {
			port++
			continue
		}
		log.Fatal(err)
	}
	if ln == nil {
		log.Fatal("Nessuna porta disponibile")
	}
	url := fmt.Sprintf("http://localhost:%d/avvio.html", port)
	fmt.Println("==============================================================")
	fmt.Println("   GESTIONE PRESENZE DEL PERSONALE - in esecuzione")
	fmt.Println("==============================================================")
	fmt.Println("  Pagina di avvio (QR code e link WhatsApp):", url)
	for _, ip := range lanIPs() {
		fmt.Printf("  Telefoni e PC in rete:   http://%s:%d\n", ip, port)
	}
	fmt.Println("  Archivio dati:          ", dbPath)
	fmt.Println()
	fmt.Println("  NON chiudere questa finestra finché il programma è in uso.")
	fmt.Println("==============================================================")

	dbMu.Lock()
	internet := db.Settings.Internet == nil || *db.Settings.Internet
	dbMu.Unlock()
	if internet && os.Getenv("INTERNET") != "0" {
		go startTunnel()
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		<-sig
		stopTunnel()
		os.Exit(0)
	}()

	if os.Getenv("NO_BROWSER") == "" {
		go func() {
			time.Sleep(700 * time.Millisecond)
			openBrowser(url)
		}()
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 15 * time.Second}
	log.Fatal(srv.Serve(ln))
}

type multiWriter struct{ a, b *os.File }

func (m multiWriter) Write(p []byte) (int, error) {
	m.a.Write(p)
	return m.b.Write(p)
}
