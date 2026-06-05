---
title: "Legacy: Konfiguration"
description: "Archivierte Fassung der früheren GoArchive-Konfigurationsdokumentation mit Repository-, Archiv- und Modernize-Einstellungen."
---

GoArchive verwendet Viper, um Standardwerte, YAML-Konfiguration,
Umgebungsvariablen und globale Cobra-Flags zusammenzuführen.

## Laden und Priorität

Ohne `--config` sucht GoArchive nach `.goarchive.yaml` in dieser Reihenfolge:

1. im aktuellen Arbeitsverzeichnis,
2. im Unterverzeichnis `goarchive` des betriebssystemspezifischen
   Benutzer-Konfigurationsverzeichnisses.

Das Benutzer-Konfigurationsverzeichnis wird über Go `os.UserConfigDir()`
ermittelt. Typische Orte sind `$XDG_CONFIG_HOME/goarchive` unter Linux,
`~/Library/Application Support/goarchive` unter macOS und das jeweilige
`AppData`-Verzeichnis unter Windows.

Eine bestimmte Datei kann unabhängig vom Suchpfad geladen werden:

```bash
goarchive --config /path/to/archive.yaml config
```

Die Priorität von hoch nach niedrig lautet:

1. Kommandozeilen-Flags,
2. Umgebungsvariablen,
3. Konfigurationsdatei,
4. Standardwerte.

## Globale Einstellungen

| YAML | Umgebungsvariable | Flag | Standard | Bedeutung |
| --- | --- | --- | --- | --- |
| `log_level` | `GOARCHIVE_LOG_LEVEL` | `--log-level` | `info` | Vorgesehene Log-Stufe |
| `working_dir` | `GOARCHIVE_WORKING_DIR` | `--working-dir` | `./.goarchive-work` | Arbeitsverzeichnis für temporäre Daten |
| `default_repository` | `GOARCHIVE_DEFAULT_REPOSITORY` | `--repository` | keiner | Standardmäßig ausgewähltes Repository |

Globale Flags können vor oder nach dem Unterkommando stehen. Für Skripte ist
die Position vor dem Kommando meist am deutlichsten:

```bash
goarchive --repository local-main archive list
```

## Vollständiges lokales Beispiel

```yaml
log_level: info
working_dir: ./.goarchive-work
default_repository: local-main

repositories:
  local-main:
    description: Lokales Archiv
    backend: local
    local:
      path: ./archives
    archive:
      format: zip
      compression: deflate
      level: 6
      part_size: 1GiB
```

Relative Werte in `local.path` werden relativ zur tatsächlich geladenen
Konfigurationsdatei aufgelöst. Wird keine Datei geladen, ist das aktuelle
Arbeitsverzeichnis die Basis. Dasselbe gilt für `working_dir`; S3-Uploads und
-Downloads verwenden dieses Verzeichnis für temporär gespulte Objekte.

## Modernize-Policy

Mehrere persönliche Strategien für `modernize scan` und `modernize run` können
als benannte Policies in einer optionalen `modernize`-Sektion gespeichert
werden:

```yaml
modernize:
  schema_version: 1
  default_policy: mac-compatible
  policies:
    archive-master:
      extends: archive

    mac-compatible:
      extends: balanced
      compression_level: 7
      video_codec: hevc
      video_container: mp4
      rules:
        wav: flac
        avi: mp4-hevc
      exclude_formats:
        - pdf
      pdfa_icc_profile: ./profiles/srgb.icc
      strict_pdfa: false

    maximum-compression:
      extends: compact
      compression_level: 9
      video_codec: av1
      video_container: mp4
```

Die Hauptkonfiguration wird exakt dekodiert. Unbekannte oder veraltete Felder
wie ein direkt unter `modernize` stehendes `profile` werden deshalb als Fehler
gemeldet, statt unbemerkt ignoriert zu werden.

| Katalog-Feld | Standard | Bedeutung |
| --- | --- | --- |
| `schema_version` | optional | Policy-Schema; aktuell `1` |
| `default_policy` | keine Custom-Policy | Benannte Standardauswahl ohne `--policy` |
| `policies` | keine | Mapping beliebig vieler Policy-Namen auf deren Einstellungen |

| Policy-Feld | Standard | Bedeutung |
| --- | --- | --- |
| `extends` | Pflicht | Eingebautes Basisprofil: `compatible`, `archive`, `balanced` oder `compact` |
| `compression_level` | `5` | Lossy-Kompressionsstärke `1..9` |
| `video_codec` | Profildefault | `h264`, `hevc`, `av1` oder `ffv1` |
| `video_container` | Profildefault | `mp4`, `webm` oder `mkv` |
| `rules` | keine | Mapping vom erkannten Quellformat auf ein registriertes Zielpreset |
| `exclude_formats` | keine | Vollständig ignorierte erkannte Formate |
| `pdfa_icc_profile` | automatische Suche | sRGB-ICC-Profil für PDF/A |
| `strict_pdfa` | `false` | Formale veraPDF-Prüfung verlangen |

Dokumentregeln können beispielsweise `rtf: pdf`, `docx: odt`, `docx: pdf`,
`xlsx: ods` oder `pptx: odp` auswählen. RTF → ODT/PDF und DOCX → PDF laufen
nativ in GoArchive; die übrigen Office-Ziele benötigen LibreOffice. Der Alias
`odf` wählt passend zur erkannten Dokumentfamilie ODT, ODS oder ODP. Bei einer
Office-Quelle bezeichnet `pdf` eine normale PDF-Ausgabe des ausgewählten
Dokument-Converters, während `pdfa` weiterhin das PDF/A-2b-Ziel für bereits
vorhandene PDF- oder PostScript-Quellen meint. Office-Ausgaben bleiben wegen
möglicher Layout- und Semantikänderungen immer prüfpflichtig.

Relative ICC-Pfade werden relativ zur geladenen `.goarchive.yaml` aufgelöst.
Die Standardpolicy kann pro Aufruf über `--policy <name>` gewechselt werden.
Ohne `default_policy` gilt weiterhin das eingebaute Profil `compatible`, bis
eine Custom-Policy explizit gewählt wird. `extends` darf nur auf ein
eingebautes Profil zeigen; Custom-Policies erben nicht voneinander.

Basisprofil, Videoziel und Regeln beeinflussen nur die Formatauswahl. Destruktive
oder ortsabhängige Laufparameter wie `mode`, `target`, `suffix`, `report` und
`yes` sind absichtlich nicht konfigurierbar und müssen beim jeweiligen Run
angegeben werden.

Für projektbezogene oder versionierte Policies kann stattdessen eine separate
Datei mit `--policy-file` geladen werden. Diese enthält ebenfalls mehrere
Policies und ersetzt den obigen Katalog für den Aufruf vollständig;
`--policy` wählt daraus einen Namen und CLI-Flags haben weiterhin Vorrang. Das
eigenständige Schema, die genaue Priorität und alle Regelziele beschreibt die
[Modernisierungsdokumentation](/docs/legacy/modernization#policies-config-und-einzelne-overrides).

Der konfigurierte Katalog kann direkt inspiziert werden:

```bash
goarchive modernize policy list
goarchive modernize policy show mac-compatible
```

Für eine separate Datei ergänzen `--policy-file <datei>` bei `list` und
`show` den alternativen Katalog. `goarchive modernize policy validate
<datei>` validiert ausschließlich diese eigenständige Datei und lädt dabei
absichtlich keine möglicherweise vorhandene `.goarchive.yaml`.

## Repository-Einstellungen

| Feld | Pflicht | Beschreibung |
| --- | --- | --- |
| `description` | nein | Freitext zur Verwendung des Repositories |
| `backend` | ja | `local` oder `s3` |
| `local.path` | für `local` | Zielverzeichnis des lokalen Repositories |
| `s3.bucket` | für `s3` | Bucket-Name |
| `s3.prefix` | nein | Objekt-Präfix innerhalb des Buckets |
| `s3.region` | nein | AWS-Region |
| `s3.endpoint` | nein | Endpoint für S3-kompatiblen Storage |
| `s3.path_style` | nein | Path-Style-Adressierung statt virtueller Hosts aktivieren |

Ein S3-Prefix muss ein bereinigter relativer Object-Key ohne führenden oder
abschließenden Slash sein. `endpoint` muss eine absolute HTTP(S)-URL sein.
`path_style: true` wird typischerweise für lokale oder S3-kompatible Dienste
benötigt; bei AWS S3 bleibt der Standard `false`.

Zugangsdaten gehören nicht in die YAML-Datei. GoArchive verwendet die übliche
AWS Credential Chain des AWS SDK, beispielsweise Umgebungsvariablen, lokale
AWS-Profile oder die Rolle der Laufzeitumgebung.

```yaml
repositories:
  s3-cold:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: goarchive/family
      region: eu-central-1
      # endpoint: http://127.0.0.1:9000
      # path_style: true
    archive:
      part_size: 1GiB
```

Objekte ab 16 MiB werden als Multipart-Upload mit mindestens 16-MiB-Parts
hochgeladen; bei sehr großen Objekten wächst die Part-Größe automatisch, damit
das S3-Limit von 10.000 Parts eingehalten wird. Der Adapter nutzt die
Standard-Retry-Strategie des AWS SDK und wiederholt einzelne Parts zusätzlich.
Nach einem Abbruch werden bereits vollständig übertragene Parts beim nächsten
Upload desselben Object Keys per Größe und Prüfsumme geprüft und
wiederverwendet. Unvollständige Multipart-Uploads bleiben für diesen Resume
serverseitig bestehen; eine Bucket-Lifecycle-Regel sollte sehr alte Uploads
später abbrechen.

## Archiv-Einstellungen

| Feld | Standard | Unterstützte Werte | Beschreibung |
| --- | --- | --- | --- |
| `archive.format` | `zip` | `zip` | Format der Daten-Parts |
| `archive.compression` | `deflate` | `deflate`, `store`, `none` | ZIP-Kompression |
| `archive.level` | `6` | für Deflate gültige Stufe | Kompressionsstufe |
| `archive.part_size` | `1GiB` | Größenwert | Zielgröße je Part |

`part_size` akzeptiert Byte-Werte sowie dezimale und binäre Suffixe, zum
Beispiel `500MB`, `1.5GB`, `512MiB` oder `2GiB`. Die Aufteilung basiert auf der
unkomprimierten Größe der Quelldateien. Eine einzelne Datei, die größer als das
Limit ist, erhält ein eigenes Part und wird nicht geteilt.

`store` und `none` sind gleichbedeutend und speichern ZIP-Einträge ohne
Kompression.

## Mehrere Repositories

```yaml
default_repository: workstation

repositories:
  workstation:
    backend: local
    local:
      path: ./archives/workstation

  external-disk:
    backend: local
    local:
      path: /Volumes/Archive/goarchive
    archive:
      compression: store
      part_size: 4GiB
```

Fehlende Archiv-Einstellungen werden für jedes Repository mit den
Standardwerten ergänzt. Die Auswahl erfolgt über `default_repository`, einen
optionalen Repository-Namen bei `repository init|check` oder global über
`--repository`.

Die effektiv geladene Konfiguration kann mit folgendem Befehl kontrolliert
werden:

```bash
goarchive config
```

Die Ausgabe nennt neben Repository-Anzahl und globalen Werten auch die Anzahl
definierter Policies, die Standardpolicy, deren Basisprofil,
Kompressionslevel sowie Regel- und Ausschlussanzahl. Eine nur für einen einzelnen Aufruf über
`--policy-file` geladene Datei erscheint dort nicht; deren vollständig
aufgelöste Werte zeigen `modernize policy show --policy-file` und
`modernize scan`.

## Konfiguration über die CLI ändern

Repository-Einträge und die Standardauswahl können ohne manuelle YAML-Änderung
verwaltet werden:

```bash
goarchive repository add workstation --path ./archives --init
goarchive repository add external --path /Volumes/Archive/goarchive
goarchive repository add s3-cold --backend s3 --bucket archive-bucket --prefix goarchive --init
goarchive repository default external
goarchive repository remove workstation
```

Das Alias `repository use <name>` entspricht `repository default <name>`. Das
erste hinzugefügte Repository wird automatisch Standard; `--default` erzwingt
dies auch bei weiteren Einträgen.

Die CLI schreibt die tatsächlich geladene Konfigurationsdatei atomar und erhält
vorhandene YAML-Kommentare. Wenn noch keine Konfiguration gefunden wurde, legt
nur `repository add` eine neue `.goarchive.yaml` im aktuellen Verzeichnis an.
`repository remove` entfernt ausschließlich den Config-Eintrag und löscht keine
Repository-Daten.
