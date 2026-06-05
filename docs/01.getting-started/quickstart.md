---
title: "Quickstart: ein lokales Archiv erstellen und wiederherstellen"
description: "Diese Anleitung führt durch den vollständigen lokalen Archiv-Lifecycle. Am Ende existieren ein initialisiertes Repository, ein geprüftes Archiv und ein separater Test-Restore."
---
::tip
Der Quickstart arbeitet ausschließlich mit kleinen Testdaten in einem eigenen
`demo`-Verzeichnis. Er kann gefahrlos durchgespielt und anschließend wieder
entfernt werden.
::

## 1. Eine Arbeitsumgebung anlegen

Die Beispiele gehen von einem gebauten Binary im Projektverzeichnis aus:

```bash
mkdir -p demo/source/photos
printf 'erste Beispieldatei\n' > demo/source/notes.txt
printf 'zweite Beispieldatei\n' > demo/source/photos/index.txt
```

`printf` dient nur zum Erzeugen kleiner Testdaten. Für produktive Läufe werden
natürlich vorhandene Dateien und Verzeichnisse als Quellen angegeben.

## 2. Repository konfigurieren und initialisieren

Mit einem direkten, skriptfähigen Aufruf:

```bash
./bin/goarchive repository add local-main \
  --path ./demo/repository \
  --description "Lokales Testarchiv" \
  --part-size 1GiB \
  --default \
  --init
```

Wenn noch keine Konfiguration existiert, legt `repository add` im aktuellen
Verzeichnis `.goarchive.yaml` an. Das erste Repository wird auch ohne
`--default` zur Standardauswahl. `--init` erstellt das Ziel und schreibt die
Repository-Identität als `repository.json`.

In einem interaktiven Terminal kann derselbe Vorgang geführt erfolgen:

```bash
./bin/goarchive repository add
```

Der Wizard fragt Repository-Name, Provider, Ziel, Archiveinstellungen und die
optionale direkte Initialisierung ab. Für Skripte und CI sollte stattdessen die
explizite Form zusammen mit `--no-input` verwendet werden.

## 3. Effektive Konfiguration prüfen

```bash
./bin/goarchive config
./bin/goarchive repository list
./bin/goarchive repository show local-main
./bin/goarchive repository check local-main
```

`repository check` verifiziert `repository.json`, die konfigurierte Identität
und das Object-Layout. Es nennt außerdem Anzahl und Gesamtgröße der vorhandenen
Objekte.

## 4. Quellen vorab analysieren

```bash
./bin/goarchive inspect stats ./demo/source
./bin/goarchive inspect stats ./demo/source --checksums
./bin/goarchive inspect formats ./demo/source
./bin/goarchive inventory create ./demo/source \
  --output ./demo/inventory-before.csv
```

`inspect stats` ist der schnelle Überblick. Mit `--checksums` wird jede Datei
vollständig gelesen, um mögliche Duplikate zu erkennen. `inspect formats`
verwendet den Inhalt und nicht die Endung. `inventory create` schreibt einen
dauerhaften CSV-Snapshot mit Pfad, Größe, Format, Medientyp, SHA-256,
Duplikatstatus, Änderungszeit und Modus.

Alle vier Aufrufe sind read-only. Symlinks werden nur mit
`--follow-symlinks` verfolgt.

## 5. Archiv erstellen

```bash
./bin/goarchive archive create ./demo/source --name quickstart
```

Die Zusammenfassung enthält eine eindeutige Archiv-ID, beispielsweise
`20260828T120000Z-a1b2c3`. Notiere sie als `<ARCHIVE-ID>` für die nächsten
Schritte. Sie kann jederzeit erneut gelistet werden:

```bash
./bin/goarchive archive list
```

Beim Erstellen passiert konzeptionell Folgendes:

1. Quellen werden normalisiert und auf Überschneidungen geprüft.
2. Dateien, Verzeichnisse und Symlinks werden inventarisiert.
3. Reguläre Dateien werden gehasht und unabhängigen ZIP-Parts zugeordnet.
4. Die Parts werden unveränderlich im Repository veröffentlicht.
5. Das validierte `manifest.json` wird zuletzt als Commit-Marker geschrieben.

Quelldateien werden nicht geändert. Leere Verzeichnisse und Symlinks bleiben
im Manifest erhalten; Symlinks werden nicht verfolgt.

## 6. Archiv vollständig prüfen

```bash
./bin/goarchive archive verify <ARCHIVE-ID>
```

Die vollständige Prüfung arbeitet von außen nach innen:

- Manifest und Object-Layout,
- Größe und SHA-256 jedes ZIP-Parts,
- ZIP-Struktur und CRC,
- Größe und SHA-256 jeder enthaltenen Originaldatei.

Eine schnellere Prüfung der gespeicherten Artifacts ohne Dekomprimierung der
einzelnen Dateien ist ebenfalls möglich:

```bash
./bin/goarchive archive verify <ARCHIVE-ID> --artifacts-only
```

Dieser Modus beweist die Integrität der gespeicherten ZIP-Bytes, prüft aber
nicht jeden Manifest-Eintrag separat.

## 7. In ein neues Ziel wiederherstellen

```bash
./bin/goarchive restore <ARCHIVE-ID> --target ./demo/restored
```

GoArchive führt standardmäßig zuerst die vollständige Archivprüfung aus. Jede
reguläre Datei wird beim Schreiben nochmals gegen ihre Manifest-Prüfsumme
kontrolliert und erst danach atomar veröffentlicht. Verzeichnisse und Metadaten
werden rekonstruiert; Symlinks entstehen zuletzt.

Vergleiche anschließend Quelle und Restore beispielsweise mit einem neuen
Inventar:

```bash
./bin/goarchive inventory create ./demo/restored \
  --output ./demo/inventory-restored.csv
```

Die Pfade unterscheiden sich wegen der Restore-Wurzel; Inhalte lassen sich über
die SHA-256-Spalte vergleichen.

Vorhandene Dateien werden standardmäßig nicht ersetzt. Nur wenn das Ziel
bewusst überschrieben werden soll:

```bash
./bin/goarchive restore <ARCHIVE-ID> \
  --target ./demo/restored \
  --overwrite
```

`--verify=false` überspringt lediglich die vollständige Vorprüfung. Die
Prüfsumme jeder tatsächlich restaurierten Datei bleibt verpflichtend.

## 8. Ein anderes Repository wählen

Bei mehreren Repositorys verwendet GoArchive `default_repository`. Für genau
einen Aufruf überschreibt das globale Flag die Auswahl:

```bash
./bin/goarchive --repository local-secondary archive list
./bin/goarchive --repository local-secondary archive create ./demo/source
```

## Danach weiterlesen

- [Häufige Workflows und Use Cases](/docs/guides/common-workflows)
- [Repository- und Archivbefehle](/docs/reference/cli/archive-and-restore)
- [Speicherformat](/docs/concepts/storage-format)
- [Integrität und Restore-Sicherheit](/docs/concepts/integrity-and-safety)
