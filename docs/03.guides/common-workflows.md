---
title: "Häufige Workflows und Use Cases"
description: "Diese Seite bündelt vollständige Befehlsfolgen für typische Aufgaben. Optionen und Randfälle sind in der CLI-Referenz beschrieben."
---
## Repository auswählen und Archiv erzeugen

::tabs{sync="repository-art"}
  :::tabs-item{label="Lokales Repository"}
  Einmalige Einrichtung:

  ```bash
  goarchive repository add workstation \
    --path /srv/archive/goarchive \
    --description "Lokales Hauptarchiv" \
    --default \
    --init
  goarchive repository check workstation
  ```

  Regelmäßiger Lauf:

  ```bash
  goarchive archive create "$HOME/Documents" \
    --name "documents-$(date +%Y-%m-%d)"
  goarchive archive list
  ```

  `archive create` erzeugt immer einen neuen unveränderlichen Snapshot. Es ist
  kein inkrementelles Synchronisationskommando und führt keine
  repository-weite Deduplizierung durch.
  :::

  :::tabs-item{label="S3-Repository"}
  ```bash
  AWS_PROFILE=archive goarchive repository add s3-cold \
    --backend s3 \
    --bucket my-archive-bucket \
    --prefix goarchive \
    --region eu-central-1 \
    --part-size 1GiB \
    --init

  AWS_PROFILE=archive goarchive --repository s3-cold \
    archive create /data/photos --name photos

  AWS_PROFILE=archive goarchive --repository s3-cold \
    archive verify <ARCHIVE-ID>
  ```

  Zugangsdaten werden nicht in `.goarchive.yaml` gespeichert. Plane im lokalen
  `working_dir` mindestens Platz für das größte ZIP-Part ein. Mehr Details:
  [S3 und kompatible Object Stores](/docs/guides/s3).
  :::
::

## Mehrere Quellen in einem Snapshot sichern

```bash
goarchive archive create \
  /data/photos \
  /data/documents \
  /data/projects \
  --name family-archive
```

Jede Quelle erhält ein eindeutiges oberstes Präfix. Überlappende Quellen wie
`/data` und `/data/photos` werden abgelehnt, damit ein Eintrag nicht mehrfach
archiviert wird.

## Erst analysieren, dann archivieren

```bash
goarchive inspect stats /data --checksums
goarchive inspect formats /data
goarchive inventory create /data \
  --ignore-hidden \
  --ignore-file /data/.gitignore \
  --on-error skip \
  --error-output ./inventory-errors.csv \
  --output ./inventory.csv
goarchive archive create /data --name baseline
```

Das Inventar ist ein Analyseartefakt und wird nicht automatisch in das Archiv
aufgenommen, sofern es außerhalb der Quelle liegt. Ein CSV-Ziel innerhalb der
Quelle wird vom laufenden Inventarscan ausgeschlossen, damit ein früherer
Export nicht Teil seines eigenen Nachfolgers wird.

## Nur große Dateien katalogisieren

```bash
goarchive inventory create /data \
  --min-size 1GiB \
  --output ./large-files.csv
```

`GB` ist dezimal, `GiB` binär. Auch Werte wie `500MB`, `1.5GB` oder `512MiB`
sind gültig.

## Identische Dateien für eine manuelle Bereinigung finden

```bash
goarchive inventory create /data \
  --duplicates \
  --duplicate-details \
  --output ./duplicates.csv
```

Die zusätzlichen Spalten enthalten eine stabile Duplikatgruppen-ID,
potenziell verschwendete Bytes, älteste und jüngste Kopie sowie einen
deterministischen Keeper-Vorschlag. GoArchive löscht nichts; die Empfehlung
muss geprüft werden.

## Bestandsänderungen zwischen zwei Zeitpunkten verfolgen

```bash
goarchive inventory create /data --output snapshot-old.csv
# ... zu einem späteren Zeitpunkt ...
goarchive inventory create /data --output snapshot-new.csv
goarchive inventory compare snapshot-old.csv snapshot-new.csv \
  --output changes.csv
```

Nur geänderte Klassen ausgeben:

```bash
goarchive inventory compare snapshot-old.csv snapshot-new.csv \
  --change modified,moved \
  --output content-changes.csv
```

Die Vergleichslogik erkennt hinzugefügte, entfernte und inhaltlich geänderte
Dateien, Verschiebungen über identische SHA-256-Werte sowie Änderungen an
Duplikatgruppen.

## Ein Archiv regelmäßig schnell und gelegentlich vollständig prüfen

Günstige Artifact-Prüfung:

```bash
goarchive archive verify <ARCHIVE-ID> --artifacts-only
```

Vollprüfung einschließlich Dekomprimierung und Originaldatei-Checksums:

```bash
goarchive archive verify <ARCHIVE-ID>
```

Die geeignete Frequenz hängt von Datenwert, Storage-Kosten und gewünschter
Erkennungszeit ab. `--artifacts-only` ist keine vollständige semantische
Prüfung des Manifests gegen jeden ZIP-Eintrag.

## Einen Restore üben, ohne bestehende Daten anzufassen

```bash
restore_dir="/tmp/goarchive-restore-test"
goarchive restore <ARCHIVE-ID> --target "$restore_dir"
goarchive inventory create "$restore_dir" --output restored.csv
```

Verwende ein leeres Ziel. So bleibt `--overwrite` unnötig und der Test beweist
zugleich, dass der vollständige Restore-Pfad funktioniert.

## Ein einzelnes Archiv löschen

Zuerst prüfen, danach explizit löschen:

```bash
goarchive archive verify <ARCHIVE-ID>
goarchive archive delete <ARCHIVE-ID> --yes
```

Das Manifest wird zuerst entfernt. Dadurch gilt das Archiv während der
anschließenden Part-Löschung nicht mehr als veröffentlicht. Andere Archive und
das Repository bleiben bestehen.

## Repository aus der Config entfernen, Daten aber behalten

```bash
goarchive repository default another-repository
goarchive repository remove old-repository
```

`repository remove` ändert nur die Konfiguration. Es löscht keine Daten.
`repository delete` ist dagegen dauerhaft und benötigt `--yes`; bei einem
nicht leeren Repository zusätzlich `--force`.

## Legacy-Medien zunächst nur bewerten

```bash
goarchive modernize scan /data/media --profile compatible
goarchive modernize scan /data/media --profile balanced --compression-level 7
```

Der Scan verändert nichts und zeigt Kandidaten, Zielpresets, Sicherheitsstufe
und fehlende Programme. Für einen risikoarmen ersten Lauf Kopien mit Suffix
erzeugen:

```bash
goarchive modernize run /data/media \
  --profile balanced \
  --compression-level 7 \
  --mode suffix
```

## Einen vollständigen modernisierten Zielbaum erzeugen

```bash
goarchive modernize run /data/legacy \
  --profile compatible \
  --mode directory \
  --target /data/modernized
```

Das Ziel muss leer sein und darf die Quellen nicht überlappen. Kandidaten
werden konvertiert, übrige reguläre Dateien bytegenau kopiert. Der
Provenance-Bericht `modernization.json` wird zuletzt veröffentlicht.

## Bildschirmleser-freundlich und ohne dynamische Ausgabe arbeiten

```bash
goarchive --accessible --no-progress repository add
```

Für nicht-interaktive Automation:

```bash
goarchive --no-input --no-progress --color never archive list
```
