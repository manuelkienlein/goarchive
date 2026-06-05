---
title: "modernize"
description: "modernize analysiert und migriert Legacy-Formate. scan ist read-only; run erzeugt validierte Ausgaben und einen Provenance-Bericht."
---
## `modernize policy list`

```bash
goarchive modernize policy list
goarchive modernize policy list --policy-file ./policy.yaml
```

Listet Policy-Namen alphabetisch, markiert `default_policy` mit `*` und zeigt
Basisprofil, effektiven Level, Video-Codec/-Container sowie Anzahl eigener
Regeln und Ausschlüsse. Ein leerer Katalog ist ein erfolgreicher Zustand mit
Exit-Code `0`.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--policy-file <datei>` | Katalog aus Hauptconfig | eigenständigen Katalog verwenden |

## `modernize policy show <name>`

```bash
goarchive modernize policy show mac-compatible
goarchive modernize policy show mac-compatible --policy-file ./policy.yaml
```

Zeigt Quelle, Basisprofil, geerbte skalare Werte und eigene Regeln/Ausschlüsse
in stabiler Reihenfolge. Ein unbekannter Name liefert einen Fehler und nennt
verfügbare Namen.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--policy-file <datei>` | Hauptconfig | eigenständigen Katalog verwenden |

## `modernize policy validate <policy.yaml>`

```bash
goarchive modernize policy validate ./policy.yaml
```

Validiert eine eigenständige Datei strikt und isoliert. Die lokale
`.goarchive.yaml` wird bewusst nicht geladen. Bei Erfolg erscheinen absoluter
Pfad, Schema-Version, Standardpolicy und Policy-Anzahl.

Abgelehnt werden unter anderem unbekannte Felder, mehrere YAML-Dokumente,
fehlendes oder falsches `schema_version: 1`, ungültige/reservierte Namen,
fehlendes `extends`, ungültige Level und Codec-/Container-Kombinationen.

## Gemeinsame Analyseoptionen

`scan` und `run` teilen folgende Optionen:

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--profile <name>` | `compatible` oder Policy-`extends` | `compatible`, `archive`, `balanced`, `compact` |
| `--policy <name>` | `default_policy` oder keine | benannte Policy auswählen |
| `--policy-file <datei>` | Config-Katalog | strikter portabler Katalog; ersetzt Config-Katalog |
| `--compression-level <1..9>` | effektiv `5` | Stärke für H.264/HEVC/AV1 und `compact`-WebP; explizit erzwingt Video-Neukodierung |
| `--video-codec <codec>` | Profildefault | `h264`, `hevc`, `av1`, `ffv1` |
| `--video-container <format>` | Profildefault | `mp4`, `webm`, `mkv` |
| `--rule <source=target>` | keine | registrierte Regel überschreiben; wiederholbar |
| `--exclude-format <format>` | keine | erkanntes Format ausnehmen; wiederholbar |
| `--pdfa-icc-profile <pfad>` | automatische Suche | sRGB-ICC-Profil für PDF/A |
| `--strict-pdfa` | `false` | veraPDF-Validierung mit Profil `2b` verlangen |
| `--follow-symlinks` | `false` | Symlinks traversieren |

Policy-Priorität: explizite Flags, `--policy`, `default_policy`, eingebautes
Profil. Eine Policy kann keinen Ausgabemodus oder `--yes` setzen.

## `modernize scan <path>...`

```bash
goarchive modernize scan ./altbestand
goarchive modernize plan ./altbestand --profile archive
goarchive modernize scan ./videos \
  --profile balanced --compression-level 7
```

Analysiert Formate und Video-Codecs, gruppiert Empfehlungen, erklärt die
Sicherheitsstufe und prüft Converter-/Encoder-Verfügbarkeit. Es werden keine
Quelldateien oder Berichte geschrieben. `plan` ist ein Alias.

## `modernize run <path>...`

```bash
goarchive modernize run ./altbestand --target ./modernisiert
goarchive modernize run ./altbestand --mode suffix
goarchive modernize run ./altbestand --mode replace --yes
```

Zusätzliche Laufoptionen:

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--mode <directory\|suffix\|replace>` | `directory` | Veröffentlichungsmodus; `in-place`/`inplace` sind Aliase für `replace` |
| `--target <pfad>` | – | leeres Ziel; im `directory`-Modus Pflicht |
| `--suffix <text>` | `_archive` | Dateinamenszusatz im `suffix`-Modus |
| `--report <pfad>` | modusabhängig | expliziter Provenance-Pfad |
| `--yes` | `false` | Quellersetzung in `replace` bestätigen |

`directory` spiegelt alle regulären Dateien, konvertiert Kandidaten und kopiert
den Rest bytegenau. `suffix` schreibt nur konvertierte Kandidaten neben die
Quellen. `replace` ersetzt nach vollständigem Staging und Validierung und
benötigt `--yes`.

Vorhandene Ziele, Kollisionen und Überlappungen werden vor dem Schreiben
abgelehnt. Alle Ausgaben werden temporär erzeugt, validiert und erst danach
veröffentlicht. `modernization.json` wird zuletzt geschrieben.

## Zielnamen für `--rule`

Unterstützte Namen und Aliase:

- `png`, `webp`, `flac`
- `m4a` oder `aac` → `m4a-aac`
- `mp4`, `h264` oder `avc` → Video `mp4-h264`
- `h265`, `hevc` oder `mp4-hevc` → HEVC in MP4
- `mp4-av1` → AV1 in MP4
- `mkv` oder `ffv1` → `mkv-ffv1`
- `webm` oder `av1` → `webm-av1`
- `pdf`, `pdf-a` oder `pdfa` → `pdfa-2b`, wenn Quelle PDF/PostScript ist
- `odt`, `docx` oder `pdf` für Writer-Dokumente
- `ods`, `xlsx` oder `pdf` für Calc-Tabellen
- `odp`, `pptx` oder `pdf` für Impress-Präsentationen
- `odf`, `open-document`, `opendocument` → ODT/ODS/ODP nach Dokumentfamilie

Bei Office-Quellen ist `pdf` eine normale Dokument-PDF-Ausgabe, nicht PDF/A.
Für PDF/A sind zwei kontrollierte Läufe nötig: Office → PDF, danach PDF →
PDF/A-2b. Aktuelle Office-/ODF-Formate bleiben ohne explizite Regel `current`.

Ein unbekanntes oder für die erkannte Medienfamilie nicht registriertes Ziel
ist ein Fehler. Ein Ausschluss gewinnt gegen eine Regel derselben Quelle.

## Office-Beispiele

```bash
goarchive modernize run ./legacy.rtf --mode suffix
goarchive modernize run ./legacy.rtf --mode suffix --rule rtf=pdf
goarchive modernize run ./bericht.docx --mode suffix --rule docx=pdf
goarchive modernize run ./bericht.docx --mode suffix --rule docx=odt
goarchive modernize run ./tabellen --mode suffix --rule xlsx=ods
goarchive modernize run ./folien --mode suffix --rule pptx=pdf
```

RTF → ODT/PDF und DOCX → PDF sind nativ. Andere Office-Ziele verwenden
LibreOffice. Alle Office-Ausgaben bleiben wegen möglicher Layout- und
Semantikänderungen `review`.

Profile, Abhängigkeiten, Validierung und Grenzen erklärt der
[Modernisierungsleitfaden](/docs/guides/modernization). Das Policy-Schema
steht in der [Policy-Referenz](/docs/reference/modernize-policy).
