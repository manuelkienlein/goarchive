---
title: "GoArchive-Dokumentation"
description: "GoArchive ist eine Kommandozeilenanwendung zum Analysieren, Inventarisieren, Modernisieren, Archivieren, Prüfen und Wiederherstellen von Dateibeständen. Archive können in einem lokalen Verzeichnis, in Amazon S3 oder in einem S3-kompatiblen Object Store liegen. Unabhängige ZIP-Parts, versionierte Manifeste und SHA-256-Prüfsummen machen gespeicherte Daten nachvollziehbar und prüfbar."
---
Die Kommandozeile basiert auf [Cobra](https://github.com/spf13/cobra), die
Konfigurationsauflösung auf [Viper](https://github.com/spf13/viper).

Diese Dokumentation ist als eigenständiger Markdown-Baum aufgebaut. Wenige,
thematisch gebündelte Seiten und stabile Links machen ihn für Menschen,
Entwicklungswerkzeuge und KI-Systeme gleichermaßen gut nutzbar.

## Der schnellste Einstieg

1. [GoArchive kennenlernen](/docs/getting-started/introduction)
2. [GoArchive installieren](/docs/getting-started/installation)
3. [In wenigen Minuten zum ersten geprüften Archiv](/docs/getting-started/quickstart#lokaler-quickstart)
4. Je nach Aufgabe bei [Repositorys](/docs/archiving/repositories),
   [Archiven](/docs/archiving/archiving) oder [Analyse und Inventaren](/docs/inventory/analysis-and-duplicates) einsteigen
5. Bei Bedarf in der [vollständigen CLI-Referenz](/docs/reference/cli-reference)
   oder [Konfigurationsreferenz](/docs/configuration/configuration) nachschlagen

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
  [Erster Archiv-Lifecycle](/docs/getting-started/quickstart#lokaler-quickstart)
- **Einen Bucket verwenden:**
  [S3 und kompatible Object Stores](/docs/archiving/repositories#amazon-s3-und-kompatible-object-stores) sowie
  [Hetzner Object Storage](/docs/archiving/repositories#hetzner-object-storage)
- **Duplikate oder Bestandsänderungen finden:**
  [Dateibestände analysieren und inventarisieren](/docs/inventory/analysis-and-duplicates)
- **Veraltete Formate migrieren:**
  [Dateibestände modernisieren](/docs/modernize/function-and-profiles)
- **Automatisieren:**
  [Skripte und CI](/docs/automation/automation-and-workflows#automatisierung)
- **Ein beschädigtes Archiv untersuchen:**
  [Integrität und Restore-Sicherheit](/docs/archiving/concepts-and-safety#integrität-und-restore-sicherheit) und
  [Fehlerbehebung](/docs/help/troubleshooting)
- **Das Format oder den Code verstehen:**
  [Speichermodell](/docs/archiving/concepts-and-safety#speichermodell-und-archivformat) und
  [Architektur](/docs/developers/architecture-and-modules#architektur)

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

## Alphabetischer Einstieg

Der [Index](/docs/help/uebersicht) führt direkt zu wichtigen Begriffen,
Befehlen, Funktionen und Problemlösungen.
