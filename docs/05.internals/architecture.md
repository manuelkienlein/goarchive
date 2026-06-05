---
title: "Architektur"
description: "GoArchive ist als geschichtete CLI mit backendneutralen Use Cases aufgebaut. CLI, dauerhafte Modelle, Storage-Adapter und Converter sind getrennt, damit Sicherheitsregeln an klaren Grenzen getestet werden können."
---
## Ziele

- lokale Dateibestände ohne Mutation untersuchen,
- Dateien in handhabbare unabhängige Pakete bündeln,
- dieselben Archive lokal oder über S3 speichern,
- veröffentlichte Snapshots vollständig prüfen und sicher restaurieren,
- Legacy-Formate erst planen und danach kontrolliert modernisieren,
- lange Operationen beobachtbar machen, ohne Services an ein Terminal zu
  koppeln.

## Schichten

```text
Cobra CLI und Terminal-UX (cmd/)
              │
              ▼
Use-Case-Ports und DTOs (internal/app/)
              │
              ├── Inspection / Inventory
              ├── Archive / Verify / Restore
              ├── Repository Lifecycle
              └── Modernization
                       │
                       ▼
Backend- und Converter-Ports
              ├── repository.Store
              │   ├── lokaler Adapter
              │   └── S3-Adapter
              └── Converter-Registry
                  ├── interne Go-Adapter
                  ├── FFmpeg / ffprobe
                  ├── Ghostscript / veraPDF
                  └── LibreOffice

Dauerhaftes Modell: internal/manifest/
Konfiguration:       internal/config/
Fortschritt:         internal/progress/
```

## Verzeichnisse und Verantwortungen

| Pfad | Verantwortung |
| --- | --- |
| `main.go` | Prozesseinstieg und Fehler-Exit |
| `cmd/` | Cobra-Baum, Flags, Wizards, Ausgabe und Fortschrittsrendering |
| `internal/app/` | Use-Case-Interfaces, Request-/Result-Typen |
| `internal/config/` | Laden, strikte Validierung, Defaults und atomare YAML-Änderung |
| `internal/inspection/` | Traversierung, Inhaltsformate, Statistik und Inventar |
| `internal/archive/` | Inventur, Packaging, Manifest, Verify und Restore |
| `internal/repository/` | backendneutraler Store-Port und Key-Regeln |
| `internal/repository/local/` | atomarer lokaler Object Store |
| `internal/repository/s3/` | S3, Spooling, Multipart, Retry und Resume |
| `internal/repository/manager/` | Init, Check und Delete über beide Backends |
| `internal/manifest/` | dauerhaftes Schema und Validierung |
| `internal/modernize/` | Profile, Policies, Converter, Transaktion und Provenance |
| `internal/inventorycompare/` | reiner Vergleich zweier Inventarsnapshots |
| `internal/progress/` | backendneutrale, nebenläufig sichere Fortschrittsereignisse |

## CLI-Schicht

`cmd.NewRootCmdWithServices` verdrahtet die Interfaces aus `internal/app` mit
den Standardimplementierungen. Tests können Fake-Services injizieren und damit
Argumentauflösung und Ausgabe prüfen, ohne ZIP, S3 oder Converter auszuführen.

Cobra kennt keine tiefen ZIP-, S3- oder FFmpeg-Details. Huh bildet geführte
Eingaben ab, Bubble Tea verwaltet laufende Terminalansichten, Bubbles und Lip
Gloss liefern Darstellungskomponenten. Ohne TTY oder mit `--no-input`/
`--no-progress` bleibt dieselbe CLI skriptfähig.

Explizite Argumente gewinnen gegen Wizard-Auswahl. Destruktive Bestätigungen
beginnen negativ; `--yes` ist der sichtbare Automatisierungsweg.

## Use-Case-Grenzen

`internal/app.Services` bündelt fünf Ports:

- `RepositoryService`: `Initialize`, `Check`, `Delete`
- `ArchiveService`: `Create`, `List`, `Verify`, `Restore`, `Delete`
- `InspectionService`: `Statistics`, `Formats`
- `InventoryService`: `Inventory`
- `ModernizationService`: `Plan`, `Execute`

Requests enthalten nur fachliche Werte, Context und optional einen
`progress.Reporter`. Dadurch können dieselben Services aus Tests oder einer
späteren anderen Oberfläche aufgerufen werden.

## Storage-Port

`repository.Store` ist absichtlich klein:

```go
type Store interface {
    Put(context.Context, PutObject) (ObjectInfo, error)
    Open(context.Context, string) (io.ReadCloser, ObjectInfo, error)
    List(context.Context, string) ([]ObjectInfo, error)
    Delete(context.Context, string) error
}
```

Alle Adapter verwenden dieselben UTF-8-Keys mit `/`. `ValidateKey` lehnt
leere, nicht kanonische, absolute, plattformspezifisch absolute oder `..`-
Pfade sowie Backslashes ab. `NormalizePrefix` wendet dieselben Regeln auf ein
optionales S3-Prefix an.

Die Store-Grenze löscht nur exakt validierte Keys. Bestätigung, Identitätscheck
und Retention bleiben Verantwortung der Use-Case-Schicht.

## Lokaler Store

Ein neues Objekt wird in eine temporäre Datei im Zielverzeichnis gestreamt,
parallel gehasht, gegen erwartete Größe/Checksum geprüft und synchronisiert.
Danach folgt atomare Veröffentlichung. Existierende Keys werden nie
überschrieben.

`repository check` betrachtet absolute/unsichere Keys, Symlinks im
Repository-Baum und verbliebene Temp-Dateien als Fehler. Eine
Repository-Symlink-Wurzel wird schon bei Initialisierung abgelehnt.

## S3-Store

Der Adapter präfixiert dieselben logischen Keys und spult eingehende Streams
ins lokale `working_dir`. Damit stehen Größe und SHA-256 vor Upload fest.

- Kleine Objekte: bedingtes `PutObject`.
- Ab 16 MiB: Multipart mit mindestens 16-MiB-Parts.
- Sehr große Objekte: dynamisch größere Parts für maximal 10.000 Stück.
- Pro Part: MD5 und SHA-256.
- Wiederverwendung: vorhandenes unvollständiges Part muss Größe und Prüfsumme
  des gespoolten Bereichs erfüllen.
- Retry: AWS-SDK-Strategie plus begrenzte zusätzliche Part-Versuche.
- Abbruch: Multipart bleibt für späteren Resume bestehen.

Ein neuer gesamter Archivlauf bekommt eine neue Archiv-ID. Resume gilt daher
für eine Wiederholung desselben Object Keys, nicht als globales
`archive create --resume`.

## Dauerhaftes Manifestmodell

`internal/manifest` importiert weder CLI, Viper noch Storage. Das Paket
validiert Repository-unabhängig:

- Schema-Version 1 oder 2,
- nicht leere Archiv- und Repository-ID,
- eindeutige Quellpräfixe, Artifact-Keys und Entry-Pfade,
- relative, sichere UTF-8-Pfade,
- nicht negative Größen und vorhandene SHA-256,
- gültige Entry-Typen,
- Linkziel für Symlinks,
- keine Artifact-Referenz für Verzeichnisse/Symlinks,
- existierende und tatsächlich referenzierte Artifacts in Schema 2,
- eindeutige `artifact_path` pro Artifact,
- keine Datei unter einem Nicht-Verzeichnis-Entry.

Schema 2 speichert die direkte Zuordnung von Datei zu Artifact. Schema 1
bleibt durch Pfadabgleich lesbar.

## Archivierungsablauf

1. Quellen normalisieren, Überschneidungen und Repository-Bezug abweisen.
2. Ohne Folgen von Symlinks traversieren.
3. Metadaten, Inhaltsformat und SHA-256 erfassen.
4. Nach unkomprimierter Größe in unabhängige Parts gruppieren.
5. Jedes Artifact unveränderlich speichern.
6. Vollständiges Manifest gegen das Domänenmodell validieren.
7. Manifest zuletzt veröffentlichen.

Spezialdateien werden abgelehnt. Eine Änderung von Größe oder Änderungszeit
zwischen Inventarisierung und Stream führt zum Abbruch.

## Verify- und Restore-Ablauf

Verify geht von außen nach innen: Identität/Layout, Manifest, Artifact-Größe
und -SHA-256, ZIP-Struktur/CRC, dann Originalgröße und -SHA-256. Der
Artifacts-only-Modus stoppt vor dem Dekomprimieren der Entries.

Restore validiert Pfade nochmals, verweigert riskante Zielbeziehungen und
Symlink-Komponenten, schreibt reguläre Dateien temporär, prüft sie und
veröffentlicht atomar. Symlinks entstehen zuletzt. Auch ohne vollständige
Vorprüfung bleibt die Datei-Prüfung aktiv.

## Scanner und Formaterkennung

Der gemeinsame Scanner normalisiert überlappende Quellen und zählt Symlinks
ohne sie standardmäßig zu verfolgen. Mit `follow` verhindert eine Menge bereits
besuchter physischer Verzeichnisse Zyklen.

Die generische Erkennung nutzt
[`gabriel-vasile/mimetype`](https://github.com/gabriel-vasile/mimetype) mit
hierarchischen Magic-Byte-, Container- und Strukturprüfungen. Eine zweite
GoArchive-Stufe untersucht ZIP-Central-Directories für feine Office-, ODF- und
Pakettypen. Sie öffnet nur ausgewählte Metadaten bis jeweils 1 MiB und entpackt
keine Nutzdaten.

MIME-Parameter werden entfernt und Typen normalisiert. `format` ist die
empfohlene Endung ohne Punkt oder der MIME-Subtype. Unklares bleibt `unknown`.

## Inventararchitektur

Der Inventory-Service hält Metadaten bis Scanende im Speicher. Erst dann sind
alle Mitglieder einer SHA-256-Gruppe bekannt und können vor Typ-/Größenfiltern
gemeinsam markiert werden. CSV-Schreiben bleibt in `cmd`, sodass der Service
kein Ausgabeformat kennen muss.

Das CSV-Ziel wird von der Traversierung ausgeschlossen. Optionale
Duplikatdetails ändern den stabilen Header nur auf Anforderung.

`inventorycompare` arbeitet nach dem CSV-Lesen nur mit Pfad, Größe und SHA-256.
Gleicher Pfad plus andere SHA-256 ist `modified`; verschwundene und neue Pfade
mit gleicher SHA-256 werden deterministisch als `moved` gepaart. Änderungen der
Kopienzahl sind zusätzliche Ereignisse derselben zentralen CSV.

## Modernisierungsarchitektur

Die CLI löst zuerst die effektive Policy aus Profil, Config/Policy-Datei und
Flags auf. `extends` zeigt nur auf ein eingebautes Profil, sodass keine
rekursive Vererbung nötig ist. Policies wählen ausschließlich registrierte
Presets.

Der Scan verbindet Inhaltserkennung mit optionaler `ffprobe`-Streamanalyse.
Ein getrenntes Video-Optionsmodell erzeugt gültige Kombinationen für
H.264/MP4, HEVC/MP4, AV1/WebM, AV1/MP4 und FFV1/MKV. Ein expliziter Level
deaktiviert Stream-Copy, damit die angeforderte Neukompression tatsächlich
stattfindet.

Interne Zielpresets unterscheiden die Operation genauer als eine Endung. Dazu
gehören `mp4-copy-h264`, `mp4-copy-hevc`, `mp4-copy-av1`, `mp4-h264`,
`mp4-hevc`, `mp4-av1`, `webm-av1`, `mkv-ffv1`, `webp-lossy` und `pdfa-2b`.
Ein Stream-Copy-Preset kann dadurch separat als `lossless` ausgewiesen werden,
obwohl sein Container derselbe wie bei einer Transkodierung ist.

Die Converter-Registry enthält:

- interne BMP/PNG- und WebP-Adapter,
- Pure-Go-RTF→ODT/PDF und DOCX→PDF,
- isolierte FFmpeg-Prozesse für weitere Bilder, Audio und Video,
- LibreOffice mit temporärem Benutzerprofil,
- Ghostscript für PDF/A und veraPDF als optionale/strikte zweite Prüfung.

Jeder Adapter beschreibt Namen, Ziel, Parameter, Abhängigkeiten und
Validierung. Planung bleibt bei fehlenden Backends möglich; Execute prüft alle
benötigten Adapter vor dem Staging.

Der transaktionale Run analysiert, löst Kollisionen, staged, validiert,
re-hasht Quellen und committet. `replace` verwendet temporäre Backups und
Rollback. Provenance-Schema 3 wird als letzter Schritt veröffentlicht.

## Fortschrittsmodell

`internal/progress` definiert Phasen und `Event` mit Objekt, Detail, aktuellem
Wert, optionalem Gesamtwert und Done-Status. Reporter müssen threadsicher sein,
weil Packaging und entfernte Übertragung überlappen können.

`Tracker` meldet monoton wachsende Werte und begrenzt Rauschen auf etwa zehn
Updates pro Sekunde. `progress.Reader` zählt gelesene Bytes, ohne dass die
fachliche Schleife Terminalwissen benötigt.

Der CLI-Renderer korreliert Part-Phasen, schreibt auf stderr und leert die
dynamische Ansicht vor statischen Abschlusszeilen. Ein `Ctrl+C` cancelt den an
die Services gereichten Context; Schleifen prüfen ihn und nutzen vorhandene
Cleanup-Pfade.

## Erweiterungsrichtungen

Die Ports erlauben neue Storage-Adapter, Darstellungen oder Converter, sofern
sie dieselben Key-, Commit-, Validierungs- und Fortschrittsverträge einhalten.
Mögliche künftige Themen wie geshardete Manifeste, selektiver Restore,
Retention oder Garbage Collection benötigen eigene versionierte Entscheidungen
und sind derzeit nicht implementiert.
