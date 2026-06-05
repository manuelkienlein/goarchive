---
title: "Legacy: GoArchive-Dokumentation"
description: "Archivierte Fassung der früheren GoArchive-Dokumentationsübersicht vor der Aufteilung in die neue Seitenstruktur."
---

GoArchive archiviert Dateien und Verzeichnisse in versionierten Repositories.
Der aktuelle Stand unterstützt lokale und S3-Repositories, mehrteilige
ZIP-Archive, SHA-256-Prüfung und sichere Wiederherstellung. Die Architektur
trennt Speicherung und Archivformat, sodass weitere Backends und Konverter
ergänzt werden können.

## Einstieg

- [Getting Started](/docs/legacy/getting-started) führt vom Build bis zum ersten Restore.
- [Konfiguration](/docs/legacy/configuration) erklärt Suchpfade, Prioritäten und alle
  Einstellungen.
- [Hetzner Object Storage](/docs/legacy/hetzner-object-storage) führt durch Bucket,
  Credentials, S3-Konfiguration und einen vollständigen Smoke-Test.
- [CLI-Referenz](/docs/legacy/cli-reference) beschreibt die verfügbaren Kommandos und
  Optionen.
- [Modernisierungsplanung](/docs/legacy/modernization) erklärt Policies, Empfehlungen und
  Sicherheitsstufen.
- [Repository- und Archivformat](/docs/legacy/storage-format) dokumentiert das dauerhafte
  Layout sowie die Rolle von `repository.json` und `manifest.json`.
- [Architektur und Roadmap](/docs/legacy/architecture) hält Komponenten,
  Sicherheitsentscheidungen und geplante Ausbaustufen fest.

## Funktionsumfang

| Bereich | Status | Umfang |
| --- | --- | --- |
| Lokale Repositories | Verfügbar | Konfigurieren, initialisieren, anzeigen, prüfen und löschen |
| Datei-Analyse | Verfügbar | Größen, Dateitypen, Formate und Duplikat-Hinweise |
| Archiv erstellen | Verfügbar | ZIP-Parts, Metadaten und SHA-256-Prüfsummen |
| Archiv prüfen/löschen | Verfügbar | Integritätsprüfung und bestätigte Löschung |
| Wiederherstellung | Verfügbar | Dateien, Verzeichnisse, Metadaten und Symlinks |
| S3-Backend | Verfügbar | AWS Credential Chain, S3-kompatible Endpoints, Multipart, Retry und Resume |
| Modernisierung | Verfügbar | Inhaltsbasierter Scan, eingebaute und eigene versionierte Policies, transaktionale Bild-/Audio-/Video- und PDF/A-Konvertierung |

## Wichtige Eigenschaften des aktuellen Formats

- Quelldateien werden nicht verändert.
- Symlinks werden standardmäßig nicht verfolgt, sondern als Symlinks im
  Manifest gespeichert.
- Jedes ZIP-Part und jede reguläre Datei erhält eine SHA-256-Prüfsumme.
- Jeder Datei-Eintrag verweist auf sein ZIP-Part und seinen Pfad darin.
- Das Manifest wird zuletzt geschrieben und markiert dadurch ein vollständiges
  Archiv.
- Ein Restore schreibt reguläre Dateien atomar und überschreibt bestehende
  Pfade nur nach ausdrücklicher Freigabe.

Das Format befindet sich noch in der frühen Entwicklung. Für langfristig
wertvolle Archive sollte deshalb zusammen mit den Daten immer die verwendete
GoArchive-Version aufbewahrt werden.
