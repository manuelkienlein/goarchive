---
title: "archive und restore"
description: "Diese Befehle bilden den vollständigen Archiv-Lifecycle: Snapshot erzeugen, auflisten, prüfen, wiederherstellen und bei Bedarf löschen."
---
## `archive create [path]...`

```bash
goarchive archive create ./photos ./documents --name first-backup
```

Der Befehl inventarisiert Quellen, erzeugt unabhängige ZIP-Parts und schreibt
`manifest.json` zuletzt. Das Repository muss initialisiert sein.

| Option | Bedeutung |
| --- | --- |
| `--name <text>` | menschenlesbarer Name im Manifest |

Ohne Pfade öffnet ein TTY einen Wizard für Repository, primäre und weitere
Quellen, Namen und Bestätigung. Bei expliziten Pfaden erfolgt kein Wizard.

Verhalten:

- Mehrere Quellen erhalten eindeutige Präfixe.
- Überlappende Quellen werden abgelehnt.
- Das lokale Repository selbst darf weder Quelle sein noch in einer Quelle
  liegen.
- Reguläre Dateien werden genau einem Part zugeordnet.
- Eine Datei größer als `part_size` erhält allein ein größeres Part.
- Leere Verzeichnisse und Symlinks stehen im Manifest.
- Symlinks werden nicht verfolgt.
- Sockets und andere Spezialdateien werden abgelehnt.
- Ändern sich Größe oder Änderungszeit zwischen Inventur und Lesen, bricht der
  Lauf ab.
- Quellen bleiben unverändert.

Für S3 wird jedes komprimierte Objekt vor Upload in `working_dir` gespult. Die
Zusammenfassung nennt Archiv-ID, Dateien, Verzeichnisse, Symlinks, Quell- und
Artifact-Größe, Parts und Dauer.

## `archive list`

```bash
goarchive archive list
goarchive --repository s3-cold archive list
```

Listet Archive absteigend nach Erstellungszeit. Nur Snapshots mit
vollständigem, gültigem Manifest gelten als veröffentlicht. Zurückgebliebene
Parts eines abgebrochenen Laufs erscheinen nicht.

## `archive verify [archive-id]`

Vollständige Prüfung:

```bash
goarchive archive verify <ARCHIVE-ID>
```

Geprüft werden Manifest, Object-Layout, Artifact-Größe und -SHA-256,
ZIP-Struktur, ZIP-CRC sowie Größe und Original-SHA-256 jeder Datei.

Schnellere Artifact-Prüfung:

```bash
goarchive archive verify <ARCHIVE-ID> --artifacts-only
```

| Option | Bedeutung |
| --- | --- |
| `--artifacts-only` | gespeicherte ZIP-Bytes prüfen, Inhalte nicht dekomprimieren |

Ohne ID kann ein TTY zunächst Repository und dann ein vollständiges Archiv
auswählen.

## `archive delete [archive-id]`

```bash
goarchive archive delete <ARCHIVE-ID> --yes
```

Entfernt genau ein geprüftes Archiv. Das Manifest wird als Commit-Marker zuerst
gelöscht; danach folgen referenzierte Artifacts. Während der Bereinigung ist
der Snapshot damit nicht mehr in `archive list` sichtbar. Bei einem späteren
Fehler können unveröffentlichte Orphan-Parts zurückbleiben.

| Option | Bedeutung |
| --- | --- |
| `--yes` | Sicherheitsabfrage überspringen; nicht-interaktiv verpflichtend |

Ohne ID bietet ein TTY eine Auswahl. Die Bestätigung ist mit „Nein“ vorbelegt.
Das Repository und andere Archive bleiben erhalten.

## `restore [archive-id]`

```bash
goarchive restore <ARCHIVE-ID> --target ./restored
```

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--target <pfad>` | `.` | lokales Restore-Ziel |
| `--verify=<bool>` | `true` | vollständige Vorprüfung ein-/ausschalten |
| `--overwrite` | `false` | vorhandene Dateien oder Symlinks bewusst ersetzen |

Ohne ID führt ein TTY durch Repository, Archiv, Ziel, Vorprüfung,
Überschreibverhalten und Bestätigung.

Restore-Verhalten:

1. Standardmäßig wird das gesamte Archiv vorab vollständig geprüft.
2. Manifest-Pfade werden erneut normalisiert und gegen Traversierung geprüft.
3. Reguläre Dateien entstehen temporär im Zielbereich.
4. Größe, ZIP-CRC und SHA-256 werden beim Schreiben geprüft.
5. Erst danach wird die Datei atomar veröffentlicht.
6. Verzeichnisse und Metadaten werden angewendet.
7. Symlinks werden nach allen regulären Dateien erzeugt.

Absolute Pfade, `..`, Zielpfade im oder oberhalb eines lokalen Repositorys und
bereits vorhandene Symlinks in Ziel-Pfadkomponenten werden abgelehnt.

`--verify=false` überspringt nur die vollständige Vorprüfung. Die SHA-256 jeder
tatsächlich restaurierten Datei bleibt verpflichtend.

## Repository-Auswahl

Alle Befehle verwenden standardmäßig `default_repository`. Eine Auswahl für
genau einen Aufruf:

```bash
goarchive --repository local-secondary archive create ./photos
goarchive --repository s3-cold restore <ARCHIVE-ID> --target ./restored
```
