# Log-Analyse auf Unraid

Alloy liest die Docker-Logs von mAIrchen, Loki speichert sie 30 Tage, Grafana zeigt sie an. Voraussetzung: mAIrchen läuft auf demselben Unraid-Server, und der Container-Name enthält "mairchen" (Groß-/Kleinschreibung egal).

## Einrichten

### 1. Loki (App "GrafanaLoki")

1. [`local-config.yaml`](local-config.yaml) nach `/mnt/user/appdata/loki/conf/` kopieren, **bevor** der Container startet. Die in der App-Beschreibung verlinkte Datei wird nicht gebraucht.
2. App installieren und dabei zwei Felder ändern:
   - **Repository**: `grafana/loki:latest` statt `grafana/loki:master`. Der Tag `master` ist ein Stand von 2021 und startet mit dieser Konfiguration nicht.
   - **Extra Parameters** (unter "Advanced View"): `--user 99:100`. Sonst darf Loki nicht in den appdata-Ordner schreiben und beendet sich mit `permission denied`.
3. Prüfen: `http://UNRAID-IP:3100/ready` zeigt nach etwa 30 Sekunden `ready`.

### 2. Alloy (App "Alloy")

1. In [`config.alloy`](config.alloy) ganz unten `UNRAID-IP` durch die IP des Servers ersetzen.
2. Datei nach `/mnt/user/appdata/alloy/conf/` kopieren, dann die App installieren. Den Port 514 (Syslog) braucht mAIrchen nicht.

### 3. Grafana

1. **Connections → Data sources → Add data source → Loki**, URL `http://UNRAID-IP:3100`, dann "Save & test".
2. **Dashboards → New → Import** und [`grafana-dashboard.json`](grafana-dashboard.json) hochladen.

Neue Logs erscheinen nach spätestens einer Minute. Bleibt das Dashboard leer, zeigt **Explore** mit der Abfrage `{app="mairchen"}`, ob überhaupt etwas ankommt.

Loki (Port 3100) und Alloy (Port 12345) haben keine Anmeldung. Beide nur im Heimnetz lassen und nicht über den Reverse Proxy veröffentlichen.

## Was geloggt wird

Das Backend schreibt pro Anfrage für eine Geschichte eine JSON-Zeile:

```json
{"time":"…","level":"INFO","msg":"story","ergebnis":"ok","klassenstufe":"34","laenge":5,"modell":"gemma4:latest","titel_ms":2100,"dauer_ms":31000,"tokens":1800,"zeichen":3900}
```

| Feld | Bedeutung |
|------|-----------|
| `level` | `ERROR` bei `fehler`, `WARN` bei `abgelehnt`, sonst `INFO` |
| `ergebnis` | `ok`, `fehler`, `abbruch` (Seite vorher geschlossen) oder `abgelehnt` (Rate-Limit, Tageslimit, Budget) |
| `titel_ms` | Wartezeit bis zum Titel, fehlt wenn keiner kam |
| `dauer_ms` | Gesamtdauer, fehlt bei `abgelehnt` |
| `tokens`, `zeichen` | nur bei `ok` |
| `grund` | Fehlertext, fehlt bei `ok` |

Start, Verbindungsprobleme zum Modell und andere Backend-Meldungen sind ebenfalls JSON-Zeilen mit `level`.

Eingaben, Geschichten und IP-Adressen stehen nicht darin. Zugriffs-Logs schreibt mAIrchen nicht mehr; Alloy verwirft sie trotzdem, falls ein älteres Image läuft; im Fehler-Log von Nginx ersetzt Alloy die IP.
