# Gestione Presenze

App per iPhone e Android (web app installabile) per le presenze del personale amministrativo.

- **Presenza automatica**: nei giorni lavorativi (lun–ven, esclusi festivi e chiusure) il personale risulta presente senza fare nulla.
- **Assenze**: il personale segnala ferie, permessi, malattia o altro, anche su più giorni.
- **Notifiche agli amministratori** a ogni assenza segnalata o annullata: nell'app, push sul telefono e via email (SMTP).
- **Amministratori**: presenti e assenti del giorno, calendario per persona, correzioni, festivi e chiusure modificabili, report Excel.

## Provare subito (demo)

**https://rocco981-stack.github.io/progetto_Rocco/gestione-presenze/web/**

Link da mandare su WhatsApp. Accesso con `Rosalia.Riccardi` (personale) o `Veronica.Scutari` (amministratore), password uguale al nome utente. Nella demo i dati restano su ogni telefono.

## Uso reale

Il programma (`GestionePresenze.exe`, senza installazione) gira su un computer dell'ufficio e conserva i dati; il personale usa solo l'app. Lo ZIP pronto si scarica da **Actions → Gestione Presenze → Artifacts** (o dalle release `presenze-v*`). Istruzioni complete: [`LEGGIMI.txt`](LEGGIMI.txt).

Per un link internet (WhatsApp, uso fuori ufficio, notifiche push) si mette accanto al programma `cloudflared` scaricato dal sito ufficiale di Cloudflare: il programma lo avvia e mostra il link `https://….trycloudflare.com` nella pagina di avvio.

## Struttura

| Percorso | Contenuto |
|---|---|
| `*.go` | Server (Go, solo libreria standard): API, report Excel, notifiche push (RFC 8291) ed email, tunnel |
| `web/index.html` | L'app (interfaccia unica per telefono) |
| `web/demo.js` | Modalità dimostrativa: simula il server nel browser su `*.github.io` o con `?demo=1` |
| `web/avvio.html` | Pagina di avvio sul computer: QR code e link WhatsApp |
| `web/sw.js`, `web/manifest.webmanifest` | Installazione come app e notifiche push |

```bash
cd gestione-presenze
go test ./...
go build -o GestionePresenze .                                   # Linux/macOS
GOOS=windows GOARCH=amd64 go build -o GestionePresenze.exe .     # Windows
```

Componenti di terze parti: font Poppins e Inter (SIL Open Font License, `web/fonts/`), qrcode-generator di Kazuhiko Arase (MIT, `web/vendor/qrcode.js`).
