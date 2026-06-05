---
title: "Repository- und Archivformat"
description: "Lokale und S3-Backends verwenden dieselben relativen Object Keys. Das dauerhafte Format ist dadurch unabhängig von der Speicherimplementierung."
---
## Layout

```text
<repository>/
├── repository.json
└── archives/
    └── YYYY/
        └── MM/
            └── <archive-id>/
                ├── manifest.json
                └── data/
                    ├── part-0001.zip
                    ├── part-0002.zip
                    └── ...
```

Bei S3 steht dieses Layout unter dem konfigurierten Prefix. Jahr und Monat
stammen aus der Archiv-Erstellungszeit und halten große Object-Listen
übersichtlich.

## `repository.json`

`repository init` schreibt diese Datei genau einmal. Sie identifiziert die
Destination unabhängig von ihrem aktuellen lokalen Pfad oder Bucketzugriff.

```json
{
  "schema_version": 1,
  "id": "0123456789abcdef0123456789abcdef",
  "name": "local-main",
  "description": "Lokales Archiv",
  "created_at": "2026-08-26T12:00:00Z"
}
```

`repository check` validiert Schema, ID, Namen und Object-Layout. Eine andere
konfigurierte Identität wird nicht still akzeptiert.

## `manifest.json`

Neue Manifeste verwenden Schema-Version 2. Das Manifest enthält:

- Schema-Version, Archiv-ID, Name und Erstellungszeit,
- Repository-Name und Tool-Version,
- Quellen und deren eindeutige Archivpräfixe,
- Artifacts mit Key, Größe, Format, Kompression und SHA-256,
- Dateien, Verzeichnisse und Symlinks,
- pro regulärer Datei Artifact, internen Pfad, Größe, Metadaten, Format und
  SHA-256,
- pro Symlink das Linkziel,
- zusammengefasste Statistiken.

Gekürztes Beispiel:

```json
{
  "schema_version": 2,
  "archive_id": "20260826T120000Z-0123456789ab",
  "name": "first-backup",
  "repository": "local-main",
  "created_at": "2026-08-26T12:00:00Z",
  "tool": {
    "name": "goarchive",
    "version": "dev"
  },
  "sources": [
    {
      "path": "/data/photos",
      "archive_prefix": "photos"
    }
  ],
  "artifacts": [
    {
      "key": "data/part-0001.zip",
      "size": 123456,
      "format": "zip",
      "compression": "deflate",
      "checksums": {
        "sha256": "..."
      }
    }
  ],
  "entries": [
    {
      "path": "photos/example.jpg",
      "type": "file",
      "size": 120000,
      "mode": 420,
      "modified_at": "2026-08-20T08:30:00Z",
      "media_type": "image/jpeg",
      "format": "jpg",
      "artifact": "data/part-0001.zip",
      "artifact_path": "photos/example.jpg",
      "checksums": {
        "sha256": "..."
      }
    }
  ],
  "statistics": {
    "files": 1,
    "directories": 1,
    "symlinks": 0,
    "bytes": 120000
  }
}
```

Echte SHA-256-Werte sind vollständig. Optionale Metadaten können weitere
Felder ergänzen.

## Pfadregeln

Manifestpfade:

- verwenden `/` als Trenner,
- sind relativ und bereinigt,
- dürfen keine absoluten Pfade enthalten,
- dürfen keine `..`-Traversierung enthalten.

Die Regeln werden schon im Domänenmodell validiert und beim Restore erneut
kontrolliert.

`artifact` referenziert den `key` eines Artifact-Eintrags. `artifact_path` ist
der Name im Container. Beide sind getrennt, obwohl der interne ZIP-Pfad derzeit
meist dem logischen Zielpfad entspricht. Diese Trennung erlaubt später andere
interne Namen oder Speicherformen, ohne Restore-Pfade umzudeuten.

Jede reguläre Datei muss genau ein existierendes Artifact referenzieren. Ein
`artifact_path` darf innerhalb eines Artifacts nur einmal vorkommen.
Verzeichnisse und Symlinks besitzen keine Artifact-Referenz.

## ZIP-Parts

Reguläre Dateien werden in `part-0001.zip`, `part-0002.zip` und weitere
eigenständige ZIP-Dateien geschrieben. `archive.part_size` ist ein Zielwert
anhand der unkomprimierten Eingangsgrößen.

- Dateien werden nicht zwischen Parts aufgeteilt.
- Eine einzelne übergroße Datei erhält ein eigenes größeres Part.
- Die komprimierte Größe kann vom Zielwert abweichen.
- Verzeichnisse und Symlinks werden aus dem Manifest rekonstruiert und müssen
  nicht im ZIP liegen.

Die Artifact-SHA-256 schützt die gespeicherten komprimierten Bytes. Die
Entry-SHA-256 schützt den ursprünglichen unkomprimierten Dateiinhalt unabhängig
von seiner Verpackung.

## Commit- und Vollständigkeitsmodell

```text
Daten-Parts schreiben
  → Größen und Checksums erfassen
  → Manifest vollständig validieren
  → manifest.json zuletzt schreiben
```

Das Manifest ist der Commit-Marker. `archive list` ignoriert einen
abgebrochenen Versuch mit Parts, aber ohne gültiges Manifest.

Beide Object Stores verweigern das Überschreiben existierender Keys:

- Lokal wird in eine temporäre Datei im Zielverzeichnis gestreamt, gehasht,
  auf Größe und SHA-256 geprüft, synchronisiert und atomar veröffentlicht.
- S3 nutzt bedingte Writes; große Objekte werden aus checksum-geprüften
  Multipart-Parts zusammengesetzt.

Archive sind nach Veröffentlichung unveränderlich.

## Löschmodell

`archive delete` validiert den Snapshot und entfernt zuerst das Manifest. Das
Archiv gilt ab diesem Zeitpunkt nicht mehr als veröffentlicht. Danach werden
die referenzierten Parts entfernt. Ein Fehler kann Orphan-Parts hinterlassen,
die in `archive list` nicht sichtbar sind. Ein künftiger Garbage-Collection-
Workflow kann solche Objekte gezielt behandeln; aktuell ist keiner vorhanden.

## Versionierung

Repository-Metadaten verwenden Schema 1, neue Manifeste Schema 2. Version 2
ergänzt die direkte Datei-zu-Artifact-Zuordnung. Manifeste in Version 1 bleiben
lesbar; bei ihnen wird die Zuordnung über identische logische Pfade und
ZIP-Eintragsnamen abgeleitet.

Unbekannte Versionen werden abgelehnt statt möglicherweise falsch
interpretiert. Bei sehr großen Archiven kann ein einzelnes JSON-Manifest
umfangreich werden. Ein späterer kompakter oder geshardeter Index könnte
hinzukommen, ohne bestehende Manifeste zu ändern.
