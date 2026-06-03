# Konfiguration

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
Arbeitsverzeichnis die Basis.

## Repository-Einstellungen

| Feld | Pflicht | Beschreibung |
| --- | --- | --- |
| `description` | nein | Freitext zur Verwendung des Repositories |
| `backend` | ja | `local` oder vorbereitetes `s3` |
| `local.path` | für `local` | Zielverzeichnis des lokalen Repositories |
| `s3.bucket` | für `s3` | Bucket-Name |
| `s3.prefix` | nein | Objekt-Präfix innerhalb des Buckets |
| `s3.region` | nein | AWS-Region |
| `s3.endpoint` | nein | Endpoint für S3-kompatiblen Storage |

Die S3-Konfiguration wird bereits validiert und angezeigt. Repository-Zugriff,
Upload und Restore über S3 sind jedoch noch nicht implementiert.

Zugangsdaten gehören nicht in die YAML-Datei. Die spätere Implementierung soll
die übliche AWS Credential Chain verwenden.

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

## Konfiguration über die CLI ändern

Repository-Einträge und die Standardauswahl können ohne manuelle YAML-Änderung
verwaltet werden:

```bash
goarchive repository add workstation --path ./archives --init
goarchive repository add external --path /Volumes/Archive/goarchive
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
