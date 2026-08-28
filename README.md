<p align="center">
  <img src="docs/.docs-site/public/logo-default.png" alt="GoArchive" width="760">
</p>

<h1 align="center">GoArchive</h1>

<p align="center">
  <strong>Langzeitarchivierung, die sich prüfen lässt.</strong><br>
  Analysieren · Inventarisieren · Modernisieren · Archivieren · Verifizieren · Wiederherstellen
</p>

<p align="center">
  <a href="https://github.com/manuelkienlein/goarchive/actions/workflows/test.yml"><img src="https://img.shields.io/github/actions/workflow/status/manuelkienlein/goarchive/test.yml?branch=main&amp;style=flat-square&amp;label=Tests" alt="Build- und Teststatus"></a>
  <img src="https://img.shields.io/badge/Go-1.26.4-00ADD8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.26.4">
  <img src="https://img.shields.io/badge/Plattform-Linux%20%7C%20macOS%20%7C%20Windows-253858?style=flat-square" alt="Linux, macOS und Windows">
  <img src="https://img.shields.io/badge/Storage-lokal%20%7C%20S3-8A2BE2?style=flat-square" alt="Lokale und S3-Repositories">
</p>

<p align="center">
  <a href="#in-60-sekunden-zum-ersten-archiv">Quickstart</a> ·
  <a href="docs/01.getting-started/01.introduction.md">Dokumentation</a> ·
  <a href="docs/07.reference/01.cli-reference.md">CLI-Referenz</a> ·
  <a href="docs/02.archiving/03.concepts-and-safety.md">Sicherheitskonzept</a> ·
  <a href="https://goarchive-cli.com">goarchive-cli.com</a>
</p>

---

GoArchive bringt den vollständigen Lebenszyklus eines Dateiarchivs in eine
einzige CLI: Bestände untersuchen, als CSV erfassen, veraltete Formate
kontrolliert modernisieren, unveränderlich lokal oder in S3 speichern, per
SHA-256 verifizieren und sicher wiederherstellen.

Interaktive Wizards machen den Einstieg angenehm. Explizite Flags,
maschinenlesbare Ausgaben und saubere `stdout`-/`stderr`-Trennung machen
dieselben Abläufe zuverlässig automatisierbar.

## Warum GoArchive?

| | |
| --- | --- |
| **🔐 Nachweisbare Integrität**<br>SHA-256 für jedes gespeicherte ZIP-Part und jede Originaldatei. | **☁️ Lokal oder S3**<br>Ein Workflow für lokale Verzeichnisse, Amazon S3 und kompatible Object Stores. |
| **🔎 Verstehen vor dem Archivieren**<br>Formate anhand ihres Inhalts erkennen, Duplikate finden und Inventare vergleichen. | **♻️ Formate zukunftsfähig machen**<br>Bilder, Audio, Video, Office-Dokumente und PDF/A über Profile oder eigene Policies modernisieren. |
| **🧭 Für Menschen und Automation**<br>Geführte Terminal-Wizards sowie reproduzierbare, nicht-interaktive Befehle. | **📦 Portables Speichermodell**<br>Unabhängige ZIP-Parts, ein versioniertes Manifest und dokumentierte dauerhafte Formate. |

## In 60 Sekunden zum ersten Archiv

Voraussetzung für den Build aus dem Quellcode ist Go **1.26.4** oder neuer.

```bash
git clone https://github.com/manuelkienlein/goarchive.git
cd goarchive
go build -o ./bin/goarchive .

mkdir -p ./demo/source
printf 'Mein erstes GoArchive\n' > ./demo/source/readme.txt

./bin/goarchive repository add local-main \
  --path ./demo/repository \
  --default \
  --init

./bin/goarchive inspect stats ./demo/source
./bin/goarchive archive create ./demo/source --name first-backup
./bin/goarchive archive list
./bin/goarchive archive verify <ARCHIVE-ID>
./bin/goarchive restore <ARCHIVE-ID> --target ./demo/restore-test
```

`<ARCHIVE-ID>` wird von `archive create` ausgegeben und erscheint jederzeit
erneut in `archive list`. Wer lieber geführt startet, kann die Argumente
weglassen:

```bash
./bin/goarchive repository add
./bin/goarchive archive create
./bin/goarchive archive verify
./bin/goarchive restore
```

Der ausführliche [lokale und S3-Quickstart](docs/01.getting-started/03.quickstart.md)
erklärt jeden Schritt und enthält einen sicheren Test-Restore.

## Installation

### Release-Binary

Versionierte Archive für Linux, macOS und Windows sowie eine zentrale
`checksums.txt` stehen unter [GitHub Releases](https://github.com/manuelkienlein/goarchive/releases)
bereit. Nach dem Entpacken genügt:

```bash
./goarchive version
./goarchive --help
```

### Container

Das Multi-Arch-Image für Linux (`amd64` und `arm64`) läuft standardmäßig ohne
Root-Rechte:

```bash
docker run --rm ghcr.io/manuelkienlein/goarchive:latest version

docker run --rm \
  --user "$(id -u):$(id -g)" \
  --volume "$PWD:/data" \
  ghcr.io/manuelkienlein/goarchive:latest inspect stats .
```

### Aus dem Quellcode

```bash
go test ./...
go build -o ./bin/goarchive .
./bin/goarchive version
```

Details zu Prüfsummen, Shell-Completion, Containerbetrieb und optionalen
Konvertern stehen in der [Installationsanleitung](docs/01.getting-started/02.installation.md).

## Der typische Workflow

```mermaid
flowchart LR
    A["Inspect"] --> B["Inventory"]
    B --> C{"Legacy-Formate?"}
    C -- "ja" --> D["Modernize"]
    C -- "nein" --> E["Archive"]
    D --> E
    E --> F["Verify"]
    F --> G["Test-Restore"]
```

| Aufgabe | Beispiel |
| --- | --- |
| Bestand überblicken | `goarchive inspect stats ./photos --checksums` |
| Inhaltsformate erkennen | `goarchive inspect formats ./documents` |
| CSV-Inventar erstellen | `goarchive inventory create ./data --output inventory.csv` |
| Inventare vergleichen | `goarchive inventory compare old.csv new.csv --output changes.csv` |
| Modernisierung planen | `goarchive modernize scan ./media --profile compatible` |
| Kontrolliert konvertieren | `goarchive modernize run ./media --target ./modernized` |
| Snapshot archivieren | `goarchive archive create ./photos ./documents --name 2026-08` |
| Archiv vollständig prüfen | `goarchive archive verify <ARCHIVE-ID>` |
| Sicher wiederherstellen | `goarchive restore <ARCHIVE-ID> --target ./restore-test` |

Alle Befehle und Optionen sind in der
[CLI-Referenz](docs/07.reference/01.cli-reference.md) dokumentiert.

## Sicherheit ist kein nachträglicher Schritt

GoArchive behandelt Integrität als Teil des Archivformats:

- `manifest.json` wird erst veröffentlicht, wenn alle Artifacts vollständig
  und validiert gespeichert sind.
- ZIP-Parts erhalten eigene SHA-256-Prüfsummen; reguläre Dateien zusätzlich
  Prüfsummen ihres Originalinhalts.
- `archive verify` prüft Manifest, Part-Checksums, ZIP-Struktur, CRC und jede
  enthaltene Datei.
- Restore schreibt Dateien zunächst temporär, prüft sie und veröffentlicht sie
  atomar. Vorhandene Ziele werden ohne `--overwrite` nicht ersetzt.
- Leere Verzeichnisse und Symlinks bleiben erhalten; Symlinks werden beim
  Archivieren standardmäßig nicht verfolgt.
- Destruktive Befehle und der `modernize`-Modus `replace` verlangen eine
  explizite Bestätigung.

| Prüfung | Was wird gelesen? | Aussage |
| --- | --- | --- |
| `archive verify --artifacts-only` | Manifest und vollständige ZIP-Parts | Die gespeicherten Artifacts stimmen in Größe und SHA-256. |
| `archive verify` | Zusätzlich alle dekomprimierten Einträge | ZIP/CRC sowie Größe und SHA-256 jeder Originaldatei stimmen. |
| `restore` | Jeder tatsächlich wiederhergestellte Eintrag | Geschriebene Dateien werden immer geprüft, auch mit `--verify=false`. |

Mehr dazu: [Konzepte und Sicherheit](docs/02.archiving/03.concepts-and-safety.md).

## Dokumentation

| Bereich | Einstieg |
| --- | --- |
| Erste Schritte | [Einführung](docs/01.getting-started/01.introduction.md) · [Installation](docs/01.getting-started/02.installation.md) · [Quickstart](docs/01.getting-started/03.quickstart.md) |
| Archivierung | [Archive](docs/02.archiving/01.archiving.md) · [Repositorys und S3](docs/02.archiving/02.repositories.md) · [Sicherheitsmodell](docs/02.archiving/03.concepts-and-safety.md) |
| Analyse und Inventar | [Analyse & Duplikate](docs/03.inventory/01.analysis-and-duplicates.md) · [Inventare](docs/03.inventory/02.inventories.md) |
| Modernisierung | [Funktion & Profile](docs/04.modernize/01.function-and-profiles.md) · [Converter](docs/04.modernize/02.converters.md) · [Policies](docs/04.modernize/03.execution-and-policies.md) |
| Betrieb | [Automatisierung](docs/05.automation/01.automation-and-workflows.md) · [Konfiguration](docs/06.configuration/01.configuration.md) · [Umgebungsvariablen](docs/06.configuration/02.environment-variables.md) |
| Nachschlagen | [CLI-Referenz](docs/07.reference/01.cli-reference.md) · [Formate & Exit-Codes](docs/07.reference/02.formats-and-exit-codes.md) · [Troubleshooting](docs/09.help/02.troubleshooting.md) |
| Entwicklung | [Entwicklungsumgebung](docs/08.developers/01.development.md) · [Architektur](docs/08.developers/02.architecture-and-modules.md) · [Prozessflüsse](docs/08.developers/03.process-flows.md) |

## Konfiguration und Automation

GoArchive sucht `.goarchive.yaml` im aktuellen Verzeichnis und im
betriebsspezifischen Benutzer-Konfigurationsverzeichnis. Eine vollständige
Vorlage liegt in [`.goarchive.example.yaml`](.goarchive.example.yaml). Die
Priorität ist immer:

```text
Flags > Umgebungsvariablen > Konfigurationsdatei > Standardwerte
```

Für Skripte, Cronjobs und CI stehen unter anderem `--no-input`,
`--no-progress`, `--no-color` und `--repository` bereit:

```bash
goarchive --no-input --no-progress \
  --repository s3-cold \
  archive create /data --name nightly
```

S3-Zugangsdaten bleiben außerhalb der YAML-Datei und werden über die AWS
Credential Chain geladen.

## Entwicklung

```bash
go test ./...
go vet ./...
go build -o ./bin/goarchive .
```

Die Tests laufen in GitHub Actions auf Linux, macOS und Windows. Hinweise zu
Projektstruktur, Erweiterungspunkten und dauerhaften Schemata enthält die
[Entwicklungsdokumentation](docs/08.developers/01.development.md).

## Maintainer

| Name | Rolle | Kontakt |
| --- | --- | --- |
| Manuel Kienlein | Founder & Core Maintainer | [manuel.kienlein@ulinky.de](mailto:manuel.kienlein@ulinky.de) |
