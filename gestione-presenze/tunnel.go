package main

// Link internet per l'app tramite Cloudflare Tunnel ("quick tunnel").
// Il programma cloudflared NON è incluso: se l'utente lo scarica dal sito
// ufficiale di Cloudflare e lo mette nella cartella del programma, viene
// avviato automaticamente e fornisce un indirizzo https://....trycloudflare.com

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

var (
	tunMu      sync.Mutex
	tunCmd     *exec.Cmd
	tunURL     string
	tunState   = "spento"
	tunWanted  bool
	reTunURL   = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)
	tunRunning bool
)

func findCloudflared() string {
	names := []string{"cloudflared.exe", "cloudflared-windows-amd64.exe", "cloudflared-windows-386.exe",
		"cloudflared", "cloudflared-linux-amd64", "cloudflared-linux-arm64", "cloudflared-darwin-arm64", "cloudflared-darwin-amd64"}
	for _, d := range []string{baseDir, filepath.Join(baseDir, "dati")} {
		for _, n := range names {
			p := filepath.Join(d, n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath("cloudflared"); err == nil {
		return p
	}
	return ""
}

func tunnelStatus() map[string]interface{} {
	tunMu.Lock()
	defer tunMu.Unlock()
	return map[string]interface{}{"url": tunURL, "state": tunState, "found": findCloudflared() != "", "enabled": tunWanted}
}

func startTunnel() {
	tunMu.Lock()
	tunWanted = true
	if tunRunning {
		tunMu.Unlock()
		return
	}
	tunRunning = true
	tunMu.Unlock()
	go tunnelLoop()
}

func stopTunnel() {
	tunMu.Lock()
	tunWanted = false
	if tunCmd != nil && tunCmd.Process != nil {
		tunCmd.Process.Kill()
	}
	tunURL, tunState = "", "spento"
	tunMu.Unlock()
}

func tunnelLoop() {
	defer func() {
		tunMu.Lock()
		tunRunning = false
		tunMu.Unlock()
	}()
	wait := 5 * time.Second
	for {
		tunMu.Lock()
		if !tunWanted {
			tunMu.Unlock()
			return
		}
		path := findCloudflared()
		if path == "" {
			tunState = "non disponibile"
			tunMu.Unlock()
			// riprova periodicamente: l'utente può aggiungere cloudflared senza riavviare
			time.Sleep(15 * time.Second)
			continue
		}
		tunState = "in avvio"
		cmd := exec.Command(path, "tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://127.0.0.1:%d", port))
		hideWindow(cmd)
		stderr, _ := cmd.StderrPipe()
		cmd.Stdout = nil
		if err := cmd.Start(); err != nil {
			tunState = "errore: " + err.Error()
			tunMu.Unlock()
			time.Sleep(30 * time.Second)
			continue
		}
		tunCmd = cmd
		tunMu.Unlock()

		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			line := sc.Text()
			if m := reTunURL.FindString(line); m != "" {
				tunMu.Lock()
				if tunURL != m {
					tunURL, tunState = m, "attivo"
					fmt.Println()
					fmt.Println("  >>> LINK INTERNET DELL'APP (da condividere su WhatsApp):")
					fmt.Println("      " + m)
					fmt.Println()
					log.Printf("Link internet attivo: %s", m)
				}
				tunMu.Unlock()
				wait = 5 * time.Second
			}
		}
		cmd.Wait()
		tunMu.Lock()
		tunCmd, tunURL = nil, ""
		if tunWanted {
			tunState = "riconnessione"
		}
		tunMu.Unlock()
		time.Sleep(wait)
		if wait < 2*time.Minute {
			wait *= 2
		}
	}
}

// ---------- Pagina di avvio sul computer (solo da questo PC) ----------

func isLocalRequest(r *http.Request) bool {
	// le richieste che arrivano dal tunnel hanno intestazioni Cloudflare
	if r.Header.Get("Cf-Ray") != "" || r.Header.Get("Cf-Connecting-Ip") != "" || r.Header.Get("X-Forwarded-For") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hSetup(w http.ResponseWriter, r *http.Request) {
	if !isLocalRequest(r) {
		fail(w, 403, "Disponibile solo sul computer che esegue il programma")
		return
	}
	lan := []string{}
	for _, ip := range lanIPs() {
		lan = append(lan, fmt.Sprintf("http://%s:%d", ip, port))
	}
	dbMu.Lock()
	enabled := db.Settings.Internet == nil || *db.Settings.Internet
	dbMu.Unlock()
	st := tunnelStatus()
	st["enabled"] = enabled
	writeJSON(w, 200, map[string]interface{}{"lan": lan, "tunnel": st, "dataPath": dbPath, "folder": baseDir})
}
