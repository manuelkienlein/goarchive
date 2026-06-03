# GoArchive

GoArchive wird eine CLI zum Analysieren, Bündeln, Archivieren, Prüfen und
Wiederherstellen von Dateien. Das Projekt besitzt derzeit das Architektur- und
CLI-Grundgerüst mit [Cobra](https://github.com/spf13/cobra) und
[Viper](https://github.com/spf13/viper).

## Starten

```bash
go run . --help
go run . version
go run . config
go run . repository list
go run . repository show local-main
go run . inspect stats ./photos
go run . inspect stats ./photos --checksums
go run . inspect formats ./photos
```

Eine Beispielkonfiguration liegt in `.goarchive.example.yaml`. Die Anwendung
sucht automatisch nach `.goarchive.yaml` im aktuellen Verzeichnis und unter
`$XDG_CONFIG_HOME/goarchive`. Alternativ kann eine Datei explizit angegeben
werden:

```bash
go run . config --config ./config.yaml
```

Die globalen Werte können auch per Umgebungsvariable oder Flag überschrieben
werden:

```bash
GOARCHIVE_LOG_LEVEL=debug go run . config --working-dir ./work
go run . repository list --repository s3-cold
```

Die Priorität ist: Flags, Umgebungsvariablen, Konfigurationsdatei, Standardwerte.

## Vorbereiteter Command-Baum

```text
goarchive
├── repository list|show
├── archive create|list|verify
├── restore
├── inspect stats|formats
├── modernize plan|run
├── config
└── version
```

`repository`, `config`, `version` sowie `inspect stats/formats` funktionieren
bereits. Der lokale Scanner zählt Dateien, Verzeichnisse und Symlinks, gruppiert
Größen nach Endung und erkennt grundlegende Formate anhand ihres Inhalts. Mit
`--checksums` werden SHA-256-Prüfsummen gelesen und mögliche Duplikate
ausgewiesen. Überlappende Eingabepfade werden nur einmal gezählt; Symlinks werden
nur mit `--follow-symlinks` verfolgt.

Archivierung, Restore und Modernisierung sind bis zu testbaren
Service-Interfaces verdrahtet und geben momentan eine eindeutige
`not implemented`-Meldung zurück. S3 und externe Konverter sind noch nicht
eingebunden.

Das geplante Repository-Layout, Manifest-Schema, Sicherheitsentscheidungen und
die Roadmap stehen in [`docs/architecture.md`](docs/architecture.md).

## Bauen und testen

```bash
go test ./...
mkdir -p bin
go build -o bin/goarchive .
```

Versionsinformationen lassen sich beim Build setzen:

```bash
mkdir -p bin
go build -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=$(git rev-parse --short HEAD)" -o bin/goarchive .
```
