# Model Comparison Tool

Ein Go-Tool zum Vergleichen verschiedener AI-Modelle für die Generierung von Kindergeschichten.

## Features

- ✅ Nutzt die gleiche Logik wie der Hauptserver (geteilte Pakete)
- ✅ Unterstützt mehrere Provider (Ollama Local, optional Ollama Cloud und OpenAI-kompatible APIs)
- ✅ Detaillierte Analyse: Wortanzahl, Grundwortschatz, Absätze, Dialoge
- ✅ JSON- und Markdown-Reports

## Installation

```bash
cd tools
go mod tidy
go build -o model_comparison model_comparison.go
```

## Konfiguration

Erstelle eine `.env` Datei im `tools/` Ordner:

```env
# Ollama Local
OLLAMA_BASE_URL=http://localhost:11434/v1
OLLAMA_LOCAL_MODELS=gemma3:latest,llama3.2:3b

# Ollama Cloud (optional)
# OLLAMA_API_KEY=your_api_key
# OLLAMA_MODELS=gpt-oss:120b

# Andere OpenAI-kompatible API (optional)
# OPENAI_API_KEY=your_api_key
# OPENAI_BASE_URL=https://api.openai.com/v1
# OPENAI_MODELS=gpt-4o-mini
```

## Verwendung

```bash
./model_comparison
```

Die Ergebnisse werden in `test_results/` gespeichert:
- `full_results_TIMESTAMP.json` - Detaillierte JSON-Ergebnisse
- `full_report_TIMESTAMP.md` - Markdown-Report
- `latest_full_report.md` - Immer der neueste Report

## Test-Cases

Das Tool testet jedes Modell mit 5 verschiedenen Szenarien:
- Klasse 1-2: Einfache Tiergeschichte (2 Minuten)
- Klasse 1-2: Freundschaftsgeschichte (3 Minuten)
- Klasse 3-4: Freundschaftsgeschichte (3 Minuten)
- Klasse 3-4: Abenteuergeschichte (5 Minuten)
- Klasse 3-4: Zaubergeschichte (3 Minuten)

## Architektur

Das Tool importiert die Pakete aus `backend-go/pkg/`:
- `config` - Provider-Konfiguration
- `prompt` - Prompt-Generierung
- `story` - Story-Generierung
- `analysis` - Grundwortschatz-Analyse

Dadurch wird sichergestellt, dass die gleiche Logik wie im Produktionsserver verwendet wird.
