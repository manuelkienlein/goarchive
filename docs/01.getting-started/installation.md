---
title: "Installation"
description: "GoArchive wird derzeit aus dem Quellcode gebaut. Das Ergebnis ist ein einzelnes Binary; optionale externe Konverter werden nur für bestimmte Modernisierungsziele benötigt."
---
## Voraussetzungen

- Go **1.26.4** oder neuer, entsprechend der `go`-Direktive in `go.mod`
- Git zum Auschecken des Repositorys
- genügend Speicher für Build, Arbeitsverzeichnis, Archive und Restore

Die Kernfunktionen für lokale Repositorys, Analyse, Inventare, Archivierung,
Prüfung und Restore benötigen außer Go keine zusätzlichen Programme. Für ein
S3-Repository werden Zugangsdaten über die AWS Credential Chain bereitgestellt;
die AWS CLI selbst ist optional.

## Aus dem Quellcode bauen

Im Wurzelverzeichnis des ausgecheckten Projekts:

```bash
go test ./...
mkdir -p bin
go build -o bin/goarchive .
```

Danach sollte der Build antworten:

```bash
./bin/goarchive version
./bin/goarchive --help
```

Während der Entwicklung kann jeder Beispielaufruf auch mit `go run .` beginnen:

```bash
go run . version
go run . repository list
```

In den übrigen Seiten steht der kompakte Programmname `goarchive`. Ersetze ihn
bei einem lokalen Build durch `./bin/goarchive` oder während der Entwicklung
durch `go run .`.

## Reproduzierbare Versionsinformationen einbauen

Ohne Linker-Flags meldet ein Entwicklungsbuild die im Code hinterlegten
Standardwerte. Release- oder CI-Builds können Version und Commit setzen:

```bash
go build \
  -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=abc1234" \
  -o bin/goarchive .
```

Mit einem Git-Checkout kann der Commit dynamisch eingefügt werden:

```bash
go build \
  -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=$(git rev-parse --short HEAD)" \
  -o bin/goarchive .
```

Bewahre für langfristige Archive die Ausgabe von `goarchive version` und
möglichst das verwendete Binary zusammen mit der Betriebsdokumentation auf.

## Shell-Completion

Cobra stellt Completion-Skripte für Bash, Zsh, Fish und PowerShell bereit.
Die jeweils aktuelle Installationsanweisung zeigt die Unterkommando-Hilfe:

```bash
goarchive completion bash --help
goarchive completion zsh --help
goarchive completion fish --help
goarchive completion powershell --help
```

Beispiel für die aktuelle Zsh-Sitzung:

```bash
source <(goarchive completion zsh)
```

## Optionale Programme für `modernize`

Welche Abhängigkeit benötigt wird, hängt vom Quell- und Zielformat ab. Ein
`modernize scan` bleibt ohne diese Programme lesbar und zeigt `READY=no`; ein
`modernize run` bricht vor dem Schreiben ab, falls ein benötigtes Backend fehlt.

| Programm | Benötigt für |
| --- | --- |
| `ffmpeg` und `ffprobe` | Audio, Video, zusätzliche Legacy-Bildformate und die Dekodierung von `compact`-Bildern |
| passende FFmpeg-Encoder | AAC/FLAC, H.264, HEVC, AV1, Opus, FFV1 und PNG je nach Profil |
| Ghostscript (`gs`) | PDF/PostScript nach PDF/A-2b |
| sRGB-ICC-Profil | PDF/A-Ausgabe; GoArchive sucht übliche Installationsorte oder akzeptiert einen expliziten Pfad |
| veraPDF | optionale formale PDF/A-Prüfung; mit `--strict-pdfa` verpflichtend |
| LibreOffice | alte DOC/XLS/PPT-Formate und nicht nativ unterstützte Writer-/Calc-/Impress-Ziele |

BMP → PNG, WebP-Encoding, RTF → ODT/PDF und DOCX → PDF sind im Binary
implementiert. Für diese konkreten Pfade ist kein separates Office- oder
WebP-Programm erforderlich. Die vollständige Matrix steht unter
[Modernisierung: Voraussetzungen](/docs/guides/modernization#abhängigkeiten-und-backends).

macOS-Beispiel für optionale Dokumentwerkzeuge:

```bash
brew install ghostscript
brew install verapdf
brew install --cask libreoffice
```

Anschließend die tatsächlich gefundenen Programme kontrollieren:

```bash
ffmpeg -version
ffprobe -version
gs --version
verapdf --version
"/Applications/LibreOffice.app/Contents/MacOS/soffice" --version
```

## Nächster Schritt

Der [Quickstart](/docs/getting-started/quickstart) führt durch Konfiguration, Repository-Aufbau,
Archivierung, Prüfung und einen sicheren Test-Restore.
