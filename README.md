# 📚 mAIrchen - Geschichten für Kinder

Eine Märchen-Schreib-App für Grundschulkinder (Klasse 1-4), die personalisierte Geschichten mit Wörtern aus dem Grundwortschatz generiert.

## ✨ Funktionen

- **Personalisierte Geschichten**: Der Nutzer gibt Thema, Personen/Tiere, Ort und Stimmung ein
- **Zufalls-Generator**: Automatische Vorschläge für alle Parameter
- **Grundwortschatz-Integration**: Geschichten enthalten Wörter aus dem Grundwortschatz der Klassen 1-4
- **Buchlayout**: Ansprechende Darstellung im Buchformat mit vergilbtem Papier-Look
- **Seitenblätter-Animation**: Geschichten erscheinen mit einer 3D-Blätter-Animation
- **Lokale KI-Modelle**: Läuft mit lokalen Modellen über Ollama; andere Modelle (Ollama Cloud oder jede OpenAI-kompatible API) lassen sich beim Selfhosting optional einbinden
- **Missbrauchsschutz**: Rate Limiting, Cost Control und Request-Validierung ohne Login
- **Single-Container**: Frontend und Backend in einem Container für einfaches Deployment
- **PWA mit Offline-Betrieb**: Installierbar auf dem Homescreen (iOS/Android), startet im Vollbild und funktioniert auch offline (siehe [PWA](#-pwa--offline-betrieb))

## 🚀 Installation

### Voraussetzungen

- Docker und Docker Compose
- [Ollama](https://ollama.com) mit einem lokalen Modell, z.B. `ollama pull gemma4`

### Setup

1. Repository klonen und in das Verzeichnis wechseln:
```bash
cd mAIrchen
```

2. Umgebungsvariablen konfigurieren:
```bash
cp .env.example .env
```

3. `.env`-Datei bei Bedarf anpassen. Standard ist ein lokales Modell über Ollama:
```env
AI_PROVIDER=ollama-local
OLLAMA_BASE_URL=http://host.docker.internal:11434/v1
OLLAMA_MODEL=gemma4:latest
```

Unter Linux muss Ollama dafür auch aus dem Container erreichbar sein (`OLLAMA_HOST=0.0.0.0`).

**Kontextgröße:** Auf dem Ollama-Server (nicht in der `.env` der App) `OLLAMA_CONTEXT_LENGTH=16384` setzen und Ollama neu starten. Der Prompt für Klasse 3/4 braucht allein rund 4400 Tokens, dazu kommt die Geschichte. Ollamas Standard sind je nach Grafikspeicher nur 4096.

**Empfohlene Ollama-Modelle für Kindergeschichten:**
- `gemma4:latest` - 🏆 Standard
- `gemma3:latest` - Schnell (7.5s), sehr gute Qualität
- `gemma3n:latest` - Etwas langsamer, exzellente Qualität (14.9s)
- `llama3.2:3b` - Klein und schnell, gute Basisqualität
- `gemma3:27b` - Beste Qualität, aber langsam (38s)

Andere Modelle sind optional, siehe [Konfiguration](#-konfiguration).

4. Container bauen & starten:
```bash
docker-compose up --build -d
```

Die App ist nun verfügbar unter:
- **Frontend**: http://localhost
- **API Info**: http://localhost/api (zeigt aktiven Provider & Modell)
- **API Stats**: http://localhost/api/stats (Monitoring)
- **Health Check**: http://localhost/health

## 📊 API Endpoints

Alle API-Endpoints sind über Port 80 (HTTP) erreichbar:

### GET /api
Zeigt aktiven AI-Provider und Modell:
```bash
curl http://localhost/api
```
```json
{
  "message": "mAIrchen API - Märchen für Kinder",
  "ai_provider": "ollama-local",
  "model": "gemma4:latest"
}
```

### GET /api/stats
Monitoring und Nutzungsstatistiken:
```bash
curl http://localhost/api/stats
```
```json
{
  "global_requests_today": 42,
  "global_limit": 1000,
  "estimated_cost_today": 0.0,
  "daily_budget": 5.0,
  "budget_remaining": 5.0,
  "rate_limit_per_ip": 10,
  "active_ips": 8
}
```

### POST /api/generate-story
Generiert eine personalisierte Geschichte:
```bash
curl -X POST http://localhost/api/generate-story \
  -H "Content-Type: application/json" \
  -d '{
    "thema": "Freundschaft",
    "personen_tiere": "Ein kleiner Igel",
    "ort": "im Wald",
    "stimmung": "herzlich",
    "laenge": 3,
    "klassenstufe": "34"
  }'
```

### GET /api/random
Zufällige Vorschläge für alle Parameter:
```bash
curl http://localhost/api/random
```

## 🔒 Sicherheit & Missbrauchsschutz

Die API ist über Port 80 erreichbar, aber durch mehrere Schutzebenen gesichert:

### Aktive Schutzmaßnahmen:
- **Rate Limiting**: 10 Anfragen/h pro IP und höchstens 3 Geschichten gleichzeitig, 1000/Tag global (IP-basiert)
- **Request-Validierung**: Max 15 Min Story-Länge, 200 Zeichen pro Feld
- **Cost Control**: Max 5€/Tag Budget mit automatischem Stop
- **CORS-Schutz**: Nur erlaubte Origins (konfigurierbar)
- **Nginx Reverse Proxy**: Backend nur intern erreichbar (127.0.0.1:8000)
- Keine User-Accounts erforderlich - Privacy-Friendly!

### Wie es funktioniert:
1. Backend läuft nur auf `127.0.0.1:8000` (nicht von außen erreichbar)
2. Nginx auf Port 80 leitet Anfragen an Backend weiter
3. Rate Limiting prüft jede Anfrage anhand der IP-Adresse
4. CORS verhindert Zugriff von fremden Websites

### Für Produktion

In der Produktion sollten Sie `ALLOWED_ORIGINS` auf Ihre echte Domain(s) setzen:

```bash
# In .env
ALLOWED_ORIGINS=https://mairchen.de,https://www.mairchen.de
```

Dies verhindert, dass andere Websites Ihre API nutzen können, auch wenn sie die URL kennen. Das Frontend kann weiterhin von Client-Geräten auf die API zugreifen, da die Requests über Ihren Server laufen.

## 🏗️ Architektur

### Single Container Setup
Frontend und Backend laufen in einem Docker-Container:
- **Nginx** serviert das Frontend (Port 80)
- **Go Backend** (Gin Framework) läuft auf Port 8000 (intern)
- Nginx fungiert als Reverse Proxy für `/api/*` Requests

### Backend (Go + Gin)
- Go-basierte REST API mit Gin Framework
- OpenAI-kompatibler Client (go-openai)
- Modular aufgebaute Package-Struktur:
  - `pkg/config` - Provider-Konfiguration
  - `pkg/data` - Eingebettete Grundwortschatz-Daten
  - `pkg/prompt` - Prompt-Generierung
  - `pkg/story` - Story-Generierung
  - `pkg/analysis` - Grundwortschatz-Analyse
- Flexible AI-Provider-Konfiguration über Umgebungsvariablen
- Rate Limiting & Cost Tracking
- Endpunkte:
  - `GET /` - API Info (Provider & Modell)
  - `GET /api/random` - Zufällige Vorschläge
  - `POST /api/generate-story` - Geschichte generieren
  - `GET /api/stats` - Monitoring & Statistiken
  - `GET /health` - Health Check

### Frontend
- Vanilla HTML/CSS/JavaScript
- Responsive Design
- 3D-Seitenblätter-Animation
- Buchlayout mit vergilbtem Papier-Effekt
- Automatische API-URL-Erkennung (funktioniert im Netzwerk)

### Projektstruktur
```
mAIrchen/
├── .env.example          # Umgebungsvariablen Template
├── .gitignore           # Git Ignore Datei
├── README.md            # Diese Datei
├── docker-compose.yml   # Container Orchestrierung
├── backend/
│   ├── main.go          # Go Backend (Gin)
│   ├── go.mod, go.sum   # Go Dependencies
│   └── pkg/
│       ├── config/      # Provider-Konfiguration
│       ├── data/        # Grundwortschatz (embedded gws.md)
│       ├── prompt/      # Prompt-Generierung
│       ├── story/       # Story-Generierung
│       └── analysis/    # Grundwortschatz-Analyse
├── frontend/
│   ├── index.html      # Haupt-HTML
│   ├── about.html      # Info-Seite
│   ├── styles.css      # Styling & Animationen
│   ├── app.js          # JavaScript Logik
│   ├── sw-register.js  # Service-Worker-Registrierung (index.html & about.html)
│   ├── sw.js           # Service Worker: App-Shell offline verfügbar machen
│   ├── fonts/          # Schriften (Quicksand, Karla), lokal statt von Google
│   └── manifest.webmanifest  # PWA-Manifest (Name, Icons, Theme-Farbe)
├── tools/
│   └── model_comparison.go  # Benchmark-Tool für Model-Vergleiche
├── monitoring/          # Log-Analyse mit Loki, Alloy und Grafana (Unraid)
└── docker/
    ├── Dockerfile              # Multi-Stage Build (Go + Nginx)
    ├── nginx-combined.conf     # Nginx Konfiguration
    └── start-go.sh             # Container Start-Script
```

## 🎯 Verwendung

1. App im Browser öffnen (http://localhost)
2. Eingabefelder ausfüllen:
   - Thema (z.B. "Freundschaft")
   - Personen/Tiere (z.B. "Ein kleiner Hase")
   - Ort (z.B. "im Wald")
   - Stimmung (z.B. "fröhlich")
   - Optional: Stil/Genre auswählen
3. Länge (Minuten) und Klassenstufe wählen
4. Auf "Zufall" klicken für automatische Vorschläge, oder direkt "Geschichte erstellen"

## 🛠️ Entwicklung

### Backend lokal starten
```bash
cd backend
# Dependencies installieren
go mod download

# Umgebungsvariablen setzen
export AI_PROVIDER=ollama-local
export OLLAMA_BASE_URL=http://localhost:11434/v1
export OLLAMA_MODEL=gemma4:latest

# Backend starten
go run main.go
```

### Tests ausführen
```bash
cd backend
# Alle Tests
go test ./...

# Mit Coverage
go test ./... -cover

# Verbose Output
go test ./... -v
```

### Linting
```bash
cd backend
golangci-lint run
```

### Frontend lokal testen
Nur die Oberfläche, ohne Backend (Vorschläge und Geschichten funktionieren so nicht):
```bash
cd frontend
python -m http.server 8080
```
Dann im Browser: http://localhost:8080. Für die ganze App `docker-compose up --build -d` nutzen.

### Container neu bauen nach Änderungen
```bash
docker-compose up --build -d
```

### Model Comparison Tool
Vergleicht verschiedene AI-Modelle für Kindergeschichten:
```bash
cd tools
go run model_comparison.go
```

## 🔧 Konfiguration

Umgebungsvariablen in `.env`:

### AI Provider
- `AI_PROVIDER`: `ollama-local`, optional `ollama-cloud` oder `openai` (Standard mit `docker-compose.yml`: ollama-local; ohne Angabe beim direkten Start von Image oder Backend: openai). Unbekannte Werte brechen den Start ab.

### Ollama Local
- `OLLAMA_BASE_URL`: URL zu lokaler Ollama-Instanz (Standard mit `docker-compose.yml`: http://host.docker.internal:11434/v1, sonst http://localhost:11434/v1)
- `OLLAMA_MODEL`: Modell (Standard: gemma4:latest)
- `OLLAMA_API_KEY`: Optional, nur nötig wenn Ollama hinter einer Authentifizierung liegt, z.B. Open WebUI (`OLLAMA_BASE_URL=https://<open-webui>/ollama/v1`)

### Optional: Ollama Cloud
- `OLLAMA_API_KEY`: Ihr Ollama Cloud API Schlüssel
- `OLLAMA_MODEL`: Modell (Standard: gpt-oss:120b)

### Optional: andere OpenAI-kompatible API
Mit `AI_PROVIDER=openai` lässt sich jeder Anbieter mit OpenAI-kompatibler API einbinden:
- `OPENAI_API_KEY`: Ihr API Schlüssel
- `OPENAI_BASE_URL`: API Basis-URL (Standard: https://api.openai.com/v1)
- `OPENAI_MODEL`: Modell (Standard: gpt-4o-mini)

### Sicherheit
- `ALLOWED_ORIGINS`: Erlaubte CORS Origins (Standard mit `docker-compose.yml`: http://localhost). Die eigene Adresse der App ist immer erlaubt.
- `RATE_LIMIT_PER_IP`: Anfragen pro Stunde pro IP (Standard: 10)
- `GLOBAL_DAILY_LIMIT`: Max Anfragen pro Tag (Standard: 1000)
- `MAX_STORY_LENGTH`: Max Story-Länge in Minuten (Standard: 15)
- `MAX_DAILY_COST`: Max Kosten pro Tag in Euro (Standard: 5.0)
- `COST_PER_1K_TOKENS`: Geschätzte Kosten in Euro pro 1000 Tokens (Standard: 0.001, ollama-cloud 0.0005, ollama-local 0)

Dezimalzahlen mit Punkt schreiben (`2.50`). Ungültige Zahlen brechen den Start ab.

**Wichtig**: Die `.env` Datei ist in `.gitignore` und wird nicht ins Repository committed!

## 📈 Log-Analyse

Fertige Konfigurationen für Loki, Alloy und ein Grafana-Dashboard samt Anleitung für Unraid liegen in [`monitoring/`](monitoring/README.md).

## 🌐 Netzwerk-Zugriff

Die App ist von anderen Geräten im Netzwerk erreichbar:
1. Finde die IP-Adresse deines Computers: `ifconfig` (Mac/Linux) oder `ipconfig` (Windows)
2. Öffne auf einem anderen Gerät: `http://<deine-ip>`

Das Frontend nutzt automatisch die richtige URL für API-Requests.

## 📱 PWA / Offline-Betrieb

mAIrchen ist eine Progressive Web App (PWA) und lässt sich auf dem Homescreen installieren. Danach startet sie im Vollbild (ohne Browserleiste). Die App-Oberfläche (HTML/CSS/JS/Icons) wird von einem Service Worker gecacht und funktioniert dadurch auch offline oder bei instabiler Verbindung - lediglich die eigentliche Geschichten-Generierung braucht (wie zuvor) eine Verbindung zum Backend, da sie ein KI-Modell aufruft.

**Android (Chrome)**: Seite öffnen → Menü (⋮) → "App installieren" bzw. der Installations-Hinweis am unteren Bildschirmrand.

**iOS (Safari)**: Seite öffnen → Teilen-Symbol → "Zum Home-Bildschirm".

Nach einem Deployment holt sich die App beim nächsten Start automatisch die neue Version; falls eine bereits geöffnete Instanz eine neue Version erkennt, erscheint unten ein Hinweis "Neue Version verfügbar" mit einem Button zum Neuladen. Der Service Worker cacht dafür die App-Oberfläche mit einer versionierten Cache-ID (`CACHE_VERSION` in `frontend/sw.js`) - diese muss bei jeder Änderung an den gecachten Dateien erhöht werden, sonst bekommen bereits installierte Clients das Update nicht mit.

## 🧪 Testing & CI/CD

Das Projekt nutzt GitHub Actions für automatisierte Tests und Builds:

### Automated Testing
- **golangci-lint**: Läuft bei jedem Pull Request und Push auf `main`
- **Unit Tests**: Alle Packages haben vollständige Test-Coverage
- **Docker Build**: Automatischer Build und Push zu GitHub Container Registry

### Lokale Tests
```bash
# Backend Tests
cd backend
go test ./pkg/... -v

# Mit Coverage Report
go test ./pkg/... -cover -coverprofile=coverage.out
go tool cover -html=coverage.out
```

## 📦 Deployment über GitHub Container Registry

Fertige Images werden bei jedem Push auf `main` automatisch nach `ghcr.io/sebastiansucker/mairchen` gebaut und veröffentlicht.

**Mit Docker:**
```bash
docker run -d -p 80:80 \
  --add-host host.docker.internal:host-gateway \
  -e AI_PROVIDER=ollama-local \
  -e OLLAMA_BASE_URL=http://host.docker.internal:11434/v1 \
  -e OLLAMA_MODEL=gemma4:latest \
  --name mairchen-app \
  ghcr.io/sebastiansucker/mairchen:latest
```

**Mit Docker Compose:**
```yaml
services:
  app:
    image: ghcr.io/sebastiansucker/mairchen:latest
    container_name: mairchen-app
    ports:
      - "80:80"
    extra_hosts:
      - "host.docker.internal:host-gateway"
    environment:
      - AI_PROVIDER=ollama-local
      - OLLAMA_BASE_URL=http://host.docker.internal:11434/v1
      - OLLAMA_MODEL=gemma4:latest
    restart: unless-stopped
```

### Manuelles Deployment (Lokaler Build)
```bash
# Auf dem Server
git clone git@github.com:sebastiansucker/mAIrchen.git
cd mAIrchen
cp .env.example .env
# .env bei Bedarf anpassen (Ollama-Adresse, Modell)
docker-compose up --build -d
```