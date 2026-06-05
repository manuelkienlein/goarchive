---
title: "Integrität und Restore-Sicherheit"
description: "GoArchive kombiniert Unveränderlichkeit, mehrstufige Prüfsummen und defensive Pfadbehandlung. Diese Garantien schützen vor versehentlichem Überschreiben und erkennen viele Speicher- oder Transportfehler; sie ersetzen keine Verschlüsselung, Zugriffskontrolle oder organisatorische Backup-Strategie."
---
## Zwei Prüfsummenebenen

Jedes ZIP-Part besitzt SHA-256 über die gespeicherten Bytes. Jede reguläre
Datei besitzt zusätzlich SHA-256 über ihren Originalinhalt.

| Prüfung | Gelesene Daten | Aussage |
| --- | --- | --- |
| `archive verify --artifacts-only` | Manifest und komplette ZIP-Bytes | gespeicherte Artifacts stimmen in Größe und SHA-256 |
| `archive verify` | zusätzlich dekomprimierte Entries | ZIP/CRC und jede Originaldatei stimmen mit dem Manifest |
| `restore` | tatsächlich wiederhergestellte Entries | geschriebene Dateien stimmen immer, auch bei `--verify=false` |

## Erstellung als Commit-Protokoll

Parts werden unter der endgültigen Archiv-ID unveränderlich geschrieben.
`manifest.json` folgt zuletzt. Ein Snapshot ohne Manifest ist unvollständig und
wird nicht gelistet. Das liefert ein einfaches Commit-Modell ohne
storageübergreifende Transaktion.

Vor der Archivierung werden Quellen vollständig inventarisiert. Ändern sich
Größe oder Änderungszeit während des anschließenden Reads, bricht der Lauf ab,
damit Manifest und Inhalt nicht unterschiedliche Zustände beschreiben.

## Lokale Veröffentlichung

Der lokale Store:

1. schreibt ein neues Objekt in eine temporäre Datei im Zielverzeichnis,
2. hasht während des Streams,
3. prüft erwartete Größe und SHA-256,
4. synchronisiert die Datei,
5. veröffentlicht sie atomar.

Vorhandene Keys werden nicht ersetzt. Absolute/Traversierungs-Keys, Symlinks
innerhalb des Repository-Baums und liegengebliebene Temp-Objekte machen
`repository check` fehlerhaft.

## S3-Veröffentlichung

Der S3-Store spult lokal, um Größe und SHA-256 vor Upload zu kennen. Kleine
Objekte nutzen bedingtes `PutObject`, große Multipart. Bereits vorhandene
Multipart-Parts werden nur nach Größen- und Prüfsummenvergleich wiederverwendet.
Das AWS-SDK-Retry und begrenzte zusätzliche Part-Versuche schützen vor
transienten Übertragungsfehlern.

## Pfad- und Symlink-Sicherheit

- Manifestpfade sind relativ, slash-normalisiert und ohne `..`.
- Zielpfade werden beim Restore erneut geprüft.
- Restore in ein lokales Repository oder einen übergeordneten Pfad davon wird
  abgelehnt.
- Bereits vorhandene Symlink-Komponenten im Zielpfad werden abgelehnt.
- Symlinks werden beim Archivieren standardmäßig nicht verfolgt.
- Gespeicherte Symlinks werden erst nach regulären Dateien erzeugt.
- Überlappende Quellen und eine Quelle, die das Repository enthält, werden
  abgelehnt.

Damit soll ein manipuliertes Manifest keine Datei außerhalb des Restore-Ziels
schreiben und ein vorhandener Link die Pfadprüfung nicht umlenken können.

## Überschreiben

Restore verweigert vorhandene Dateien und Symlinks. `--overwrite` erlaubt die
bewusste Ersetzung. Auch dann werden neue reguläre Dateien zunächst geprüft und
atomar veröffentlicht.

Archive und Object Keys werden nie durch einen normalen Schreibvorgang
überschrieben. Löschung ist ein eigener expliziter Workflow.

## Löschsicherheit

- `archive delete` benötigt im nicht-interaktiven Modus `--yes` und betrifft
  genau einen Snapshot.
- `repository delete` benötigt immer `--yes`; ein nicht leeres Ziel zusätzlich
  `--force`.
- `repository remove` löscht nur die Konfiguration.
- Bei S3 löscht `repository delete` Objekte unter dem Prefix, nicht den Bucket.
- Bei Bucket-Versionierung können alte Objektversionen weiter existieren.

## Modernize-Transaktion

`modernize run` prüft alle Kollisionen und Abhängigkeiten vorab, staged jede
Ausgabe, validiert sie fachlich, prüft Quellen nochmals und committet zuletzt.
Im `replace`-Modus werden Originale temporär gesichert und bei einem Fehler
zurückgerollt. Der Provenance-Bericht ist der letzte Commit-Schritt.

Das schützt vor vielen Teilzuständen, macht eine lossy oder komplexe
Dokumentkonvertierung aber nicht semantisch verlustfrei.

## Was diese Garantien nicht leisten

- keine Verschlüsselung ruhender oder lokaler Archivdaten,
- keine Signatur oder externe Vertrauenskette für Manifeste,
- keine repository-weite Deduplizierung,
- keine automatische Retention oder Garbage Collection,
- keine Garantie gegen kompromittierte Laufzeit oder gestohlene Credentials,
- keine vollständige ISO-PDF/A-Zertifizierung ohne veraPDF,
- keine semantische Gleichheit von Office- oder lossy Medienkonvertierungen.

Für wertvolle Bestände gehören getrennte Kopien, restriktive Credentials,
regelmäßige Vollprüfungen, Restore-Übungen und die Aufbewahrung der verwendeten
Programmversion zur Betriebsstrategie.
