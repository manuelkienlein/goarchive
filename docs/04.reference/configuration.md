---
title: "Konfigurationsreferenz"
description: "GoArchive führt Standardwerte, YAML, Umgebungsvariablen und globale Flags zu einer effektiven Konfiguration zusammen. Repository-Zugangsdaten sind bewusst nicht Teil dieses Schemas."
---
## Suchreihenfolge der Datei

Ohne `--config` sucht GoArchive nach `.goarchive.yaml`:

1. im aktuellen Arbeitsverzeichnis,
2. unter `goarchive/` im betriebssystemspezifischen
   Benutzer-Konfigurationsverzeichnis.

Das Benutzerverzeichnis stammt aus Go `os.UserConfigDir()`. Typische Orte:

- Linux: `$XDG_CONFIG_HOME/goarchive` oder der plattformspezifische Fallback,
- macOS: `~/Library/Application Support/goarchive`,
- Windows: das entsprechende `AppData`-Verzeichnis.

Eine bestimmte Datei wird direkt geladen:

```bash
goarchive --config /path/to/archive.yaml config
```

Wurde keine Datei gefunden, laufen read-only Befehle soweit möglich mit
Defaults und Umgebungsvariablen. `repository add` ist der einzige
Config-Mutationsbefehl, der bei fehlender Datei eine neue `.goarchive.yaml` im
aktuellen Verzeichnis anlegt.

## Priorität

Von hoher zu niedriger Priorität:

1. Kommandozeilen-Flags,
2. Umgebungsvariablen,
3. Konfigurationsdatei,
4. Standardwerte.

```bash
GOARCHIVE_LOG_LEVEL=debug \
goarchive --working-dir /tmp/goarchive-work config
```

## Globale Werte

| YAML | Umgebungsvariable | Flag | Standard | Bedeutung |
| --- | --- | --- | --- | --- |
| `log_level` | `GOARCHIVE_LOG_LEVEL` | `--log-level` | `info` | Log-Stufe |
| `working_dir` | `GOARCHIVE_WORKING_DIR` | `--working-dir` | `./.goarchive-work` | temporäre lokale Daten |
| `default_repository` | `GOARCHIVE_DEFAULT_REPOSITORY` | `--repository` | keiner | Repository-Auswahl |

`--repository` wird intern als Auswahl für den aktuellen Prozess behandelt und
nicht als Änderung von `default_repository` gespeichert. Dauerhaft ändert
`repository default <name>` die YAML-Datei.

## Vollständiges Beispiel

```yaml
log_level: info
working_dir: ./.goarchive-work
default_repository: local-main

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
      exclude_formats:
        - pdf
      # pdfa_icc_profile: ./profiles/srgb.icc
      strict_pdfa: false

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

  s3-cold:
    description: S3-Langzeitspeicher
    backend: s3
    s3:
      bucket: my-archive-bucket
      prefix: goarchive
      region: eu-central-1
      # endpoint: https://s3.example.com
      # path_style: true
    archive:
      format: zip
      compression: deflate
      level: 6
      part_size: 1GiB
```

Ein ausführliches Muster liegt im Repository unter
[`../.goarchive.example.yaml`](/examples/goarchive.example.yaml).

## Pfadauflösung

Relative Werte in `local.path`, `working_dir` und der in der Hauptconfig
angegebene `modernize.*.pdfa_icc_profile` werden relativ zur tatsächlich
geladenen Config-Datei aufgelöst. Das Ziel bleibt damit stabil, wenn GoArchive
aus einem anderen Arbeitsverzeichnis gestartet wird.

Wurde keine Datei geladen, ist das aktuelle Arbeitsverzeichnis die Basis.
Absolute Pfade werden bereinigt, aber nicht umgebogen.

## Repository-Schema

`repositories` ist ein Mapping von frei gewähltem Namen zu genau einem
Backend.

| Feld | Pflicht | Bedeutung |
| --- | --- | --- |
| `description` | nein | Freitext |
| `backend` | ja | `local` oder `s3` |
| `local.path` | für `local` | lokales Zielverzeichnis |
| `s3.bucket` | für `s3` | Bucket-Name |
| `s3.prefix` | nein | Object-Prefix im Bucket |
| `s3.region` | nein | Region des S3-Diensts |
| `s3.endpoint` | nein | absolute HTTP(S)-Basis-URL |
| `s3.path_style` | nein | Path-Style statt Virtual-Host-Adressierung |
| `archive` | nein | repository-spezifische Packagingwerte |

Der Name darf nicht leer sein. `default_repository` muss auf einen definierten
Namen verweisen. Ein S3-Bucket darf keinen umgebenden Whitespace enthalten.
Das Prefix muss kanonisch sein: relativ, ohne umgebende Slashes und ohne
unsichere Traversierung. Ein Endpoint benötigt `http` oder `https` und einen
Host.

### Lokales Repository

```yaml
repositories:
  workstation:
    backend: local
    local:
      path: ./archives/workstation
```

Das Ziel wird erst durch `repository init` zum Repository. Ein vorhandenes
nicht leeres Verzeichnis und eine Symlink-Wurzel werden abgelehnt.

### Amazon S3

```yaml
repositories:
  aws-archive:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: goarchive/family
      region: eu-central-1
```

### S3-kompatibler Dienst

```yaml
repositories:
  compatible:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: goarchive
      region: region-1
      endpoint: https://s3.example.com
      path_style: true
```

Für einen lokalen Testdienst kann der Endpoint beispielsweise
`http://127.0.0.1:9000` lauten. Ob TLS, Region und Path-Style benötigt werden,
bestimmt der konkrete Dienst.

`path_style: true` ist nur zu setzen, wenn der Anbieter es benötigt. AWS und
Hetzner verwenden in der Regel Virtual-Host-Adressierung.

## S3-Credentials

Credentials haben kein YAML-Feld. Das AWS SDK nutzt seine Standardkette, zum
Beispiel:

- `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, optional
  `AWS_SESSION_TOKEN`,
- das mit `AWS_PROFILE` gewählte Profil,
- Credentials/Rollen der Laufzeitumgebung.

Objekte ab 16 MiB werden als Multipart-Upload mit Parts von mindestens 16 MiB
übertragen. Die Part-Größe wächst bei Bedarf, um das Limit von 10.000 Parts
einzuhalten. Abgebrochene Uploads bleiben für checksum-geprüften Resume
vorhanden und sollten später per Bucket-Lifecycle-Regel abgeräumt werden.

## Archiv-Einstellungen

| Feld | Standard | Werte | Bedeutung |
| --- | --- | --- | --- |
| `archive.format` | `zip` | `zip` | Format der Daten-Parts |
| `archive.compression` | `deflate` | `deflate`, `store`, `none` | ZIP-Kompression |
| `archive.level` | `6` | gültige Deflate-Stufe | Kompressionsstufe |
| `archive.part_size` | `1GiB` | Byte-/Größenwert | Zielgröße je Part |

`store` und `none` sind gleichbedeutend. `part_size` akzeptiert beispielsweise
`500MB`, `1.5GB`, `512MiB` oder `2GiB`. Die Zuordnung basiert auf
unkomprimierter Dateigröße. Dateien werden nicht geteilt; eine übergroße Datei
erhält ein eigenes Part.

Fehlende Archivwerte werden für jedes Repository einzeln ergänzt.

## Mehrere Repositorys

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

Auswahlmöglichkeiten:

```bash
goarchive archive list                         # default_repository
goarchive --repository external-disk archive list
goarchive repository check external-disk      # optionaler Name im Befehl
```

## `modernize`-Abschnitt

Die Hauptconfig kann mehrere benannte Policies enthalten:

```yaml
modernize:
  schema_version: 1
  default_policy: mac-compatible
  policies:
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
```

Die Hauptconfig wird exakt dekodiert. Tippfehler und veraltete Felder wie ein
direktes `modernize.profile` sind Fehler und werden nicht still ignoriert. Das
Policy-Schema ist vollständig unter
[Modernize-Policy-Schema](/docs/reference/modernize-policy) dokumentiert.

Ortsabhängige oder destruktive Laufparameter wie `mode`, `target`, `suffix`,
`report` und `yes` sind nicht konfigurierbar.

## Konfiguration über die CLI ändern

```bash
goarchive repository add workstation --path ./archives --init
goarchive repository add external --path /Volumes/Archive/goarchive
goarchive repository add s3-cold \
  --backend s3 --bucket archive-bucket --prefix goarchive --init
goarchive repository default external
goarchive repository remove workstation
```

Die Datei wird atomar geschrieben, YAML-Kommentare bleiben erhalten.
`repository remove` löscht nur den Config-Eintrag, nie Repository-Daten.

## Effektive Werte prüfen

```bash
goarchive config
goarchive repository list
goarchive repository show local-main
goarchive modernize policy list
goarchive modernize policy show mac-compatible
```

Eine nur per `--policy-file` geladene Policy erscheint nicht in `config`. Ihre
Werte zeigen `modernize policy show --policy-file` und `modernize scan`.
