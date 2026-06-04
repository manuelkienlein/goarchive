# GoArchive

GoArchive ist eine CLI zum Analysieren, Bündeln, Archivieren, Prüfen und
Wiederherstellen von Dateien. Die Kommandozeile basiert auf
[Cobra](https://github.com/spf13/cobra), die Konfiguration auf
[Viper](https://github.com/spf13/viper). Lokale Repositories und S3-Backends
sind nutzbar; große S3-Objekte werden per wiederaufnehmbarem Multipart-Upload
übertragen. Die Modernisierung unterstützt als ersten ausführbaren Konverter
BMP nach PNG.

## Dokumentation

- [Dokumentationsübersicht](docs/README.md)
- [Getting Started](docs/getting-started.md)
- [Konfiguration](docs/configuration.md)
- [Hetzner Object Storage](docs/hetzner-object-storage.md)
- [CLI-Referenz](docs/cli-reference.md)
- [Modernisierungsplanung](docs/modernization.md)
- [Repository- und Archivformat](docs/storage-format.md)
- [Architektur und Roadmap](docs/architecture.md)

## Starten

```bash
go run . --help
go run . version
go run . config
go run . repository add
go run . repository add local-main --path ./archives --init
go run . repository add s3-cold --backend s3 --bucket my-archive-bucket --prefix goarchive --init
go run . repository list
go run . repository default local-main
go run . repository show local-main
go run . repository check local-main
go run . archive create
go run . archive create ./photos ./documents --name first-backup
go run . archive list
go run . archive verify
go run . archive verify <archive-id>
go run . archive verify <archive-id> --artifacts-only
go run . archive delete
go run . archive delete <archive-id> --yes
go run . restore
go run . restore <archive-id> --target ./restored
go run . inspect stats ./photos
go run . inspect stats ./photos --checksums
go run . inspect formats ./photos
go run . inventory create ./photos --output ./inventory.csv
go run . inventory create ./photos --type png --min-size 10MiB --duplicates --output ./large-duplicate-pngs.csv
go run . inventory compare ./old.csv ./new.csv --output ./inventory-changes.csv
go run . modernize plan ./photos ./documents
go run . modernize run ./photos --target ./modernized
```

Eine Beispielkonfiguration liegt in `.goarchive.example.yaml`. Die Anwendung
sucht automatisch nach `.goarchive.yaml` im aktuellen Verzeichnis und im
betriebssystemspezifischen Benutzer-Konfigurationsverzeichnis unter
`goarchive/`. Alternativ kann eine Datei explizit angegeben werden:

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

Wird `repository add` ohne Namen in einem Terminal gestartet, führt ein
interaktiver Wizard durch lokale, AWS-S3-, Hetzner- und benutzerdefinierte
S3-Konfigurationen. Auch `archive create`, `archive verify`, `archive delete`
und `restore` bieten ohne Positionsargumente geführte Abläufe mit Repository-,
Datei- oder Archivauswahl. `inventory create` öffnet ohne Pfade und lokale
Optionen einen Wizard für Quellen, Filter und CSV-Ziel. Derselbe Unterbefehl
steht vollständig flag-basiert für Skripte zur Verfügung. Längere Scan-,
Formaterkennungs-, Hashing-,
Modernisierungs-, Archiv-, Verify-, Restore- und S3-Operationen zeigen in
interaktiven Terminals Status, Fortschritt, Übertragungsrate und – soweit
berechenbar – ETA auf Standardfehler; die eigentliche Ergebnisausgabe auf
Standardausgabe bleibt dadurch weiter pipe-fähig.

## Vorbereiteter Command-Baum

```text
goarchive
├── repository add|remove|default|init|check|list|show|delete
├── archive create|list|verify|delete
├── restore
├── inspect stats|formats
├── inventory create|compare
├── modernize plan|run
├── config
└── version
```

`repository add/remove/default/init/check/list/show/delete`,
`archive create/list/verify/delete`, `restore`, `config`, `version` sowie
`inspect stats/formats`, `inventory create/compare`, `modernize plan` und die BMP→PNG-Konvertierung über
`modernize run` funktionieren bereits.
`repository add` pflegt die YAML-Konfiguration und kann mit `--init` eine neue
lokale oder S3-Destination direkt initialisieren. `repository default` beziehungsweise
das Alias `repository use` speichert die Standardauswahl. `repository remove`
entfernt nur die Konfiguration, während `repository delete` nach expliziter
Bestätigung die Repository-Daten löscht. Bei S3 bleibt der Bucket selbst
erhalten. `repository init` initialisiert eine konfigurierte Destination mit
einer versionierten `repository.json`. `repository check` validiert Identität,
Metadaten und Object-Layout. Relative Repository- und Working-Directory-Pfade
werden relativ zur Config-Datei aufgelöst.

`archive create` inventarisiert lokale Quellen, bündelt reguläre Dateien in
unabhängige ZIP-Parts und berechnet SHA-256 für Originaldateien und gespeicherte
Artifacts. Leere Verzeichnisse und Symlinks werden im Manifest erhalten, aber
Symlinks werden nicht verfolgt. `manifest.json` wird als letzter Commit-Schritt
geschrieben; `archive list` zeigt nur Archive mit einem vollständigen, gültigen
Manifest.

`archive verify` prüft standardmäßig zuerst die SHA-256-Checksums der
gespeicherten ZIP-Parts und anschließend ZIP-Struktur, CRC sowie SHA-256 jeder
Originaldatei. `--artifacts-only` beschränkt die Prüfung auf Manifest und
gespeicherte Parts, ohne deren Inhalte zu dekomprimieren.

`archive delete <archive-id> --yes` entfernt genau ein geprüftes Archiv. Das
Manifest wird zuerst entfernt, damit das Archiv während der anschließenden
Artifact-Löschung nicht mehr als vollständig veröffentlicht ist.

`restore` validiert standardmäßig das vollständige Archiv, prüft alle
Datei-Checksums beim Schreiben erneut und veröffentlicht Dateien atomar. Bereits
vorhandene Dateien oder Symlinks werden nur mit `--overwrite` ersetzt. Symlinks
aus dem Archiv werden erst nach allen regulären Dateien erstellt. Mit
`--verify=false` kann die vollständige Vorprüfung übersprungen werden; die
Checksums der tatsächlich restaurierten Dateien bleiben trotzdem verpflichtend.

Der lokale Scanner zählt Dateien, Verzeichnisse und Symlinks, gruppiert Größen
nach Endung und erkennt grundlegende Formate anhand ihres Inhalts. Mit
`--checksums` werden SHA-256-Prüfsummen gelesen und mögliche Duplikate
ausgewiesen. Überlappende Eingabepfade werden nur einmal gezählt; Symlinks werden
nur mit `--follow-symlinks` verfolgt.

`inventory create` katalogisiert reguläre Dateien rekursiv als CSV. Neben Pfad, Name,
Größe und Änderungszeit enthält jede Zeile inhaltsbasierten Typ, Format und
Medientyp, SHA-256 sowie die Anzahl identischer Kopien. Filter können Format,
Dateiendung, Medientyp, Größe und Duplikatstatus kombinieren. Eine vorhandene
Ausgabedatei wird nur mit `--force` ersetzt. `inventory compare` erzeugt aus
zwei Inventaren eine zentrale, nach Änderungstyp filterbare CSV für neue,
entfernte, geänderte und verschobene Dateien sowie Änderungen an
Duplikatgruppen.

`modernize plan` erkennt Legacy-Kandidaten anhand ihres Inhalts und liefert
konservative Zielprofile mit der Einstufung `lossless-content` oder `review`.
Die Planung verändert keine Dateien. `modernize run` konvertiert derzeit BMP
nach PNG in ein separates Ziel, vergleicht die dekodierten Rasterpixel und
schreibt Prüfsummen sowie Konverterparameter nach `modernization.json`.
Originale und bestehende Zieldateien werden nicht verändert. Weitere
Konverter sind noch nicht implementiert.

Details zum Einstieg und zur Bedienung stehen in der
[Dokumentation](docs/README.md). Das Repository-Layout, Manifest-Schema,
Sicherheitsentscheidungen und die Roadmap beschreibt die
[Architekturdokumentation](docs/architecture.md).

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
