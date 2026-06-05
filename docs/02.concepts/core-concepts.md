---
title: "Kernkonzepte"
description: "GoArchive trennt logische Snapshots, physische Speicherobjekte und lokale Arbeitsdaten. Diese Begriffe erleichtern das Lesen von Konfiguration, Manifesten und Fehlermeldungen."
---
## Quelle

Eine Datei oder ein Verzeichnis, das analysiert, archiviert oder modernisiert
wird. Mehrere Quellen sind erlaubt, dürfen sich aber nicht überlappen. Bei
einem Archiv erhält jede Quelle ein eindeutiges Präfix.

## Repository

Eine benannte logische Archiv-Destination aus `.goarchive.yaml`. Das Backend
ist `local` oder `s3`; Packagingparameter gehören ebenfalls zum Eintrag.

Konfiguration und initialisierte Destination sind getrennt:

- `repository add` erzeugt den Config-Eintrag.
- `repository init` schreibt `repository.json` in ein leeres Ziel.
- `repository remove` entfernt nur den Eintrag.
- `repository delete` löscht die Destination, aber nicht den Eintrag.

## Archiv

Ein unveränderlicher Snapshot einer oder mehrerer Quellen. Seine ID besteht
aus UTC-Zeit und einem zufälligen Anteil. Der optionale Name ist nur für
Menschen; die ID ist der technische Schlüssel für Verify, Restore und Delete.

Ein Archiv wird durch das abschließend veröffentlichte `manifest.json`
vollständig. Ohne gültiges Manifest erscheint es nicht in `archive list`.

## Artifact

Ein physisches Datenobjekt eines Archivs, aktuell ein eigenständiges ZIP-Part
wie `data/part-0001.zip`. Ein Part ist kein Segment eines nur gemeinsam
lesbaren Split-ZIPs. Es kann selbstständig geöffnet, geprüft und übertragen
werden.

## Entry

Ein logischer Datei-, Verzeichnis- oder Symlink-Eintrag im Manifest. Reguläre
Dateien referenzieren über `artifact` und `artifact_path` genau ein Artifact
und einen Namen darin. Verzeichnisse und Symlinks benötigen kein ZIP-Objekt.

## Manifest

Die versionierte, maschinenlesbare Beschreibung des Snapshots. Es hält
Quellen, Tool-Version, Artifacts, Entries, Prüfsummen und Statistiken fest.
Manifest- und Repository-Schemata werden unabhängig versioniert.

## Working Directory

Lokaler temporärer Bereich für Scan-, Paket-, S3-Spool- und Downloaddaten. Er
ist nicht das Repository und enthält keine veröffentlichte Wahrheit. Bei S3
muss er mindestens das größte ZIP-Part aufnehmen können.

## Repository-Identität und Config-Name

`repository.json` bindet die Destination an eine ID und einen Namen. Ein
Config-Eintrag ist nur eine Adresse. `repository check` vergleicht beides,
damit ein Pfad- oder Bucketwechsel nicht stillschweigend auf ein anderes
Repository zeigt.

## Inhaltsformat und Dateiendung

GoArchive erkennt Formate anhand des Inhalts. Das Feld `format` verwendet die
empfohlene Endung ohne Punkt oder, falls keine existiert, den MIME-Subtype. Eine
falsche Dateiendung ändert nicht das erkannte Format. Nicht eindeutige Inhalte
bleiben `unknown`.

## Prüfungsebenen

- **Artifact-Prüfung:** Größe und SHA-256 der gespeicherten ZIP-Bytes.
- **Vollprüfung:** zusätzlich ZIP-Struktur, CRC sowie Größe und SHA-256 jeder
  Originaldatei.
- **Restore-Prüfung:** jede tatsächlich geschriebene Datei wird immer geprüft,
  auch wenn die vollständige Vorprüfung deaktiviert wurde.

## Modernize-Profil, Policy und Provenance

- Ein **Profil** ist eine eingebaute Strategie (`compatible`, `archive`,
  `balanced`, `compact`).
- Eine **Policy** erweitert ein Profil deklarativ mit kontrollierten
  Overrides.
- **Provenance** ist der JSON-Nachweis eines Runs mit Ein- und
  Ausgangsprüfsummen, Parametern und Validierungsschritten.

Modernisierung und Archivierung sind getrennte Workflows. Ein modernisierter
Bestand wird nicht automatisch archiviert; eine bewährte Reihenfolge ist
Original archivieren, Migration ausführen, Ergebnis prüfen und anschließend
bei Bedarf ebenfalls archivieren.
