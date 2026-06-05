---
title: "GoArchive-Dokumentation"
description: "GoArchive ist eine Kommandozeilenanwendung zum Analysieren, Inventarisieren, Modernisieren, Archivieren, Prüfen und Wiederherstellen von Dateibeständen. Archive können in einem lokalen Verzeichnis, in Amazon S3 oder in einem S3-kompatiblen Object Store liegen. Unabhängige ZIP-Parts, versionierte Manifeste und SHA-256-Prüfsummen machen gespeicherte Daten nachvollziehbar und prüfbar."
---
Die Kommandozeile basiert auf [Cobra](https://github.com/spf13/cobra), die
Konfigurationsauflösung auf [Viper](https://github.com/spf13/viper).

Diese Dokumentation ist als eigenständiger Markdown-Baum aufgebaut. Stabile
Links, ein zentrales [Inhaltsverzeichnis](/docs/inhaltsverzeichnis) und genau
eine von Docus gerenderte H1-Überschrift pro Seite machen ihn für Menschen,
Entwicklungswerkzeuge und KI-Systeme gleichermaßen gut nutzbar.

## Der schnellste Einstieg

1. [GoArchive installieren](/docs/getting-started/installation)
2. [In wenigen Minuten zum ersten geprüften Archiv](/docs/getting-started/quickstart)
3. [Die wichtigsten Praxisabläufe kennenlernen](/docs/guides/common-workflows)
4. Bei Bedarf in der [vollständigen CLI-Referenz](/docs/reference/cli)
   oder [Konfigurationsreferenz](/docs/reference/configuration) nachschlagen

## Was GoArchive heute kann

| Bereich | Möglichkeiten |
| --- | --- |
| Repositorys | lokal und S3 konfigurieren, initialisieren, auswählen, prüfen und löschen |
| Analyse | Dateimengen und Endungen auswerten, mehr als 200 Inhaltsformate erkennen, SHA-256-Duplikate finden |
| Inventare | gefilterte CSV-Snapshots erzeugen und Bestandsänderungen vergleichen |
| Archivierung | Dateien in unabhängige ZIP-Parts packen, Metadaten und Symlinks in einem Manifest erhalten |
| Integritätsprüfung | gespeicherte Artifacts oder zusätzlich jede Originaldatei überprüfen |
| Restore | Dateien atomar und checksum-geprüft wiederherstellen, Verzeichnisse und Symlinks rekonstruieren |
| S3 | AWS Credential Chain, kompatible Endpoints, Retry und wiederaufnehmbare Multipart-Uploads |
| Modernisierung | Bilder, Audio, Video, PDF und Office-Dokumente anhand sicherer Profile oder eigener Policies migrieren |

## Nach Aufgabe einsteigen

- **Ein lokales Backup anlegen:**
  [Erster Archiv-Lifecycle](/docs/getting-started/quickstart)
- **Einen Bucket verwenden:**
  [S3 und kompatible Object Stores](/docs/guides/s3) sowie
  [Hetzner Object Storage](/docs/guides/hetzner-object-storage)
- **Duplikate oder Bestandsänderungen finden:**
  [Dateibestände analysieren und inventarisieren](/docs/guides/inventory)
- **Veraltete Formate migrieren:**
  [Dateibestände modernisieren](/docs/guides/modernization)
- **Automatisieren:**
  [Skripte und CI](/docs/guides/automation)
- **Ein beschädigtes Archiv untersuchen:**
  [Integrität und Restore-Sicherheit](/docs/concepts/integrity-and-safety) und
  [Fehlerbehebung](/docs/help/troubleshooting)
- **Das Format oder den Code verstehen:**
  [Speicherformat](/docs/concepts/storage-format) und
  [Architektur](/docs/internals/architecture)

## Wichtige Grundsätze

- `archive create`, `inspect`, `inventory` und `modernize scan` verändern die
  Quelldateien nicht.
- Symlinks werden beim Archivieren standardmäßig nicht verfolgt, sondern als
  Links im Manifest gespeichert.
- Jede reguläre Datei und jedes gespeicherte ZIP-Part erhält eine eigene
  SHA-256-Prüfsumme.
- `manifest.json` wird als letzter Commit-Schritt geschrieben. Nur ein Archiv
  mit vollständigem, gültigem Manifest wird gelistet.
- Restore-Dateien werden temporär geschrieben, geprüft und erst danach
  atomar veröffentlicht.
- Vorhandene Restore-Ziele werden nur mit `--overwrite` ersetzt.
- Destruktive Modernisierung im Modus `replace` und Löschoperationen benötigen
  eine ausdrückliche Bestätigung.

> **Hinweis zum Formatstatus:** Das Speicherformat ist versioniert, befindet
> sich aber noch in früher Entwicklung. Für langfristig wertvolle Archive
> sollte neben den Daten immer auch die verwendete GoArchive-Version oder das
> passende Binary aufbewahrt werden.

## Vollständige Navigation

Die hierarchische Seitenübersicht steht im
[Inhaltsverzeichnis](/docs/inhaltsverzeichnis). Ein alphabetischer Einstieg ist
über den [Index](/docs/help/uebersicht) möglich.
