---
title: "Legacy: Repository- und Archivformat"
description: "Archivierte Fassung der früheren Beschreibung von Repository-Layout, Manifest, ZIP-Parts und Vollständigkeitsmodell."
---

Das Speicherformat ist unabhängig vom Storage-Backend aufgebaut. Ein lokales
Repository bildet Objekt-Keys direkt als relative Pfade ab; das S3-Backend
verwendet dieselben Keys unter dem konfigurierten Bucket-Prefix.

## Repository-Layout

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

Die Archiv-ID ist eindeutig. Jahr und Monat stammen aus der Erstellungszeit
und halten große Repositories übersichtlich.

## `repository.json`

Diese Datei wird einmal durch `repository init` erzeugt. Sie identifiziert das
Repository unabhängig von seinem aktuellen Pfad.

```json
{
  "schema_version": 1,
  "id": "0123456789abcdef0123456789abcdef",
  "name": "local-main",
  "description": "Lokales Archiv",
  "created_at": "2026-08-26T12:00:00Z"
}
```

`repository check` validiert Schema, ID, Namen und Object-Layout. Eine
abweichende konfigurierte Identität wird nicht stillschweigend akzeptiert.

## `manifest.json`

Das Manifest ist die dauerhafte, maschinenlesbare Beschreibung eines Archivs.
Es enthält:

- `schema_version`, Archiv-ID, Name und Erstellungszeit,
- Repository-Name und erzeugende Tool-Version,
- Quellen und deren eindeutige Präfixe im Archiv,
- alle ZIP-Parts mit Größe, Format, Kompression und SHA-256,
- alle Dateien, Verzeichnisse und Symlinks,
- für jede Datei das zugehörige Artifact und den Eintragspfad darin,
- für Dateien Größe, Modus, Zeitstempel, Format und SHA-256,
- für Symlinks das Link-Ziel,
- zusammengefasste Statistiken.

Ein gekürztes Beispiel:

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
      "modified_at": "2026-08-20T08:30:00Z",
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

Das echte Manifest enthält vollständige SHA-256-Werte und bei vorhandenen
Metadaten weitere Felder. Pfade im Manifest verwenden immer `/`, sind relativ
und dürfen weder Traversierungssegmente noch absolute Pfade enthalten.

`artifact` referenziert den `key` eines Artifact-Eintrags. `artifact_path`
bezeichnet den Namen der Datei innerhalb dieses Containers. Beide Werte sind
getrennt, obwohl `artifact_path` bei ZIP-Archiven derzeit dem logischen `path`
entspricht. Damit kann GoArchive später andere interne Namen, Verschlüsselung
oder Deduplizierung ergänzen, ohne die Restore-Zielpfade umzudeuten.

Die Manifest-Validierung stellt sicher, dass jede reguläre Datei genau ein
existierendes Artifact referenziert und dass ein `artifact_path` innerhalb
eines Artifacts nur einmal vergeben ist. Verzeichnisse und Symlinks besitzen
keine Artifact-Referenz.

## ZIP-Parts

Reguläre Dateien werden in `part-0001.zip`, `part-0002.zip` und folgende Parts
geschrieben. Die konfigurierte `part_size` ist ein Zielwert auf Basis der
unkomprimierten Dateigrößen. Dateien werden nicht zwischen Parts geteilt. Ist
eine einzelne Datei größer als der Zielwert, wird sie allein in einem größeren
Part gespeichert.

Jedes Part ist ein eigenständig lesbares ZIP-Archiv. Die SHA-256-Prüfsumme im
Artifact-Eintrag schützt die gespeicherten Bytes; die Prüfsummen der Entries
schützen den ursprünglichen Dateiinhalt unabhängig von der Verpackung.

Verzeichnisse und Symlinks werden nicht als ZIP-Inhalt benötigt. Sie werden im
Manifest festgehalten und beim Restore daraus rekonstruiert.

## Commit- und Vollständigkeitsmodell

GoArchive schreibt zuerst alle Daten-Parts unter ihrer endgültigen Archiv-ID
und `manifest.json` zuletzt. Das Manifest dient damit als Commit-Marker:

```text
Daten-Parts schreiben -> Checksums erfassen -> Manifest validieren -> Manifest schreiben
```

`archive list` berücksichtigt nur Verzeichnisse mit einem vollständigen,
gültigen Manifest. Ein abgebrochener Lauf kann Daten-Parts hinterlassen, wird
aber nicht als erfolgreiches Archiv angezeigt.

Beide Object Stores verweigern das Überschreiben bestehender Objekte. Lokal
werden temporäre Dateien atomar veröffentlicht. S3 verwendet bedingte Writes;
große Objekte werden aus checksum-geprüften Multipart-Parts zusammengesetzt.
Archive sind dadurch nach ihrer Veröffentlichung unveränderlich.

Eine Löschung ist ein separater, expliziter Workflow. `archive delete` prüft
zuerst Manifest und Object-Layout und entfernt dann das Manifest als
Commit-Marker, bevor die referenzierten Parts gelöscht werden. Dadurch erscheint
das Archiv während der Löschung nicht mehr in `archive list`. Sollte die
Bereinigung eines Parts fehlschlagen, können nicht veröffentlichte Orphan-Parts
zurückbleiben; ein späteres Garbage-Collection-Kommando ist dafür vorgesehen.

## Prüfung und Restore-Sicherheit

Die vollständige Prüfung arbeitet von außen nach innen: zuerst Manifest und
Layout, dann Größe und SHA-256 der ZIP-Parts, anschließend ZIP/CRC und zuletzt
Größe und SHA-256 jeder Datei.

Beim Restore werden Manifest-Pfade erneut validiert. Absolute Pfade,
`..`-Traversierung, Zielpfade innerhalb oder oberhalb des Repositorys und
vorhandene Symlink-Komponenten werden abgelehnt. Reguläre Dateien entstehen
zunächst temporär und werden erst nach erfolgreicher Prüfsumme veröffentlicht.

## Versionierung

`schema_version` versioniert Repository-Metadaten und Manifest unabhängig
voneinander. Repository-Metadaten verwenden aktuell Version `1`, neue
Manifeste Version `2`. Version 2 ergänzt die direkte Zuordnung von Dateien zu
Artifacts. Manifeste der Version 1 bleiben lesbar; bei ihnen wird die
Zuordnung aus den identischen logischen Pfaden und ZIP-Eintragsnamen ermittelt.
Unbekannte Schema-Versionen werden abgelehnt, statt potenziell falsch
interpretiert zu werden.

Weitere Designentscheidungen und geplante Erweiterungen beschreibt die
[Architekturdokumentation](/docs/legacy/architecture).
