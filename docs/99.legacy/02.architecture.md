---
title: "Legacy: Architekturentwurf"
description: "Archivierter Architekturentwurf mit den früheren Komponenten, Sicherheitsentscheidungen und Umsetzungsschritten von GoArchive."
---

## Ziele und Grenzen

GoArchive soll Dateien und Verzeichnisse lokal untersuchen, in handhabbare
Pakete bündeln und in ein konfiguriertes Archiv-Repository schreiben. Dieselben
Archive müssen prüfbar und wiederherstellbar sein. Ein Repository kann lokal,
in S3 oder in einem S3-kompatiblen Object Store liegen.

Noch nicht Teil der aktuellen Implementierung sind weitere Bild-, Dokument-
und Video-Konverter, repository-weite Deduplizierung, Verschlüsselung und
Retention.

## Begriffe

- **Quelle:** Eine Datei oder ein Verzeichnis, das archiviert werden soll.
- **Repository:** Eine logische, benannte Archiv-Destination aus der Config.
- **Archiv:** Ein unveränderlicher Snapshot einer oder mehrerer Quellen.
- **Artifact:** Ein physisches Datenpaket, beispielsweise `part-0001.zip`.
- **Manifest:** Versionierte Beschreibung eines Archivs, seiner Originaldateien,
  Artifacts, Prüfsummen und Statistiken.
- **Working Directory:** Lokaler temporärer Bereich für Scan- und Paketdaten.

## Schichten

```text
Cobra CLI (cmd/)
        │
        ▼
Use-Case Interfaces (internal/app/)
        │
        ├── Scanner / Inspector / Inventory
        ├── Packager / Archive Service
        ├── Restore / Verify
        └── Modernization Service
                 │
                 ▼
Storage Port (internal/repository/)
        ├── Local filesystem adapter
        └── S3 adapter

Durable domain model: internal/manifest/
Configuration:        internal/config/
```

Cobra kennt keine ZIP-, S3- oder FFmpeg-Details. Die Services können deshalb
direkt getestet und auch außerhalb der CLI verwendet werden. Lokaler Speicher
und S3 implementieren dasselbe Object-Store-Interface; ein Dispatcher wählt
für Repository-Lifecycle-Operationen das konfigurierte Backend aus.

## Repository-Konfiguration

Repositories werden zunächst deklarativ in `.goarchive.yaml` angelegt. Jedes
Repository besitzt ein Backend und eigene Packaging-Einstellungen. Die Config
enthält absichtlich keine S3-Zugangsdaten; dafür wird die AWS Credential Chain
verwendet.

Relative Pfade lokaler Repositories werden relativ zum Speicherort der
Konfigurationsdatei aufgelöst, nicht relativ zum jeweiligen Aufrufverzeichnis.
Nach `repository init` enthält die Destination eine unveränderlich geschriebene
`repository.json`. `repository check` prüft Schema, Identität und vorhandene
Object Keys.

```yaml
working_dir: ./.goarchive-work
default_repository: local-main

repositories:
  local-main:
    backend: local
    local:
      path: ./archives
    archive:
      format: zip
      compression: deflate
      level: 6
      part_size: 1GiB

  s3-cold:
    backend: s3
    s3:
      bucket: archive-bucket
      prefix: family
      region: eu-central-1
      # endpoint: http://127.0.0.1:9000
      # path_style: true
```

`part_size` gruppiert Dateien nach ihrer unkomprimierten Gesamtgröße in
unabhängige Archive-Parts. Die tatsächliche komprimierte ZIP-Größe kann davon
abweichen. Unabhängige Parts sind gegenüber gesplitteten ZIP-Dateien
vorzuziehen: Ein Restore einzelner Dateien muss dann nicht das gesamte Archiv
herunterladen. Eine einzelne Datei, die größer als das Limit ist, erhält einen
eigenen Part.

## Repository-Layout

Lokale und S3-Repositories benutzen dieselben relativen Object Keys:

```text
repository.json
archives/
└── 2026/
    └── 08/
        └── 20260826T120000Z-a1b2c3/
            ├── manifest.json
            └── data/
                ├── part-0001.zip
                └── part-0002.zip
```

`repository.json` identifiziert das Repository. Die Archiv-ID besteht aus
UTC-Zeit und einem zufälligen Anteil. Artifacts werden zuerst
unter ihrer endgültigen Archiv-ID geschrieben; `manifest.json` wird zuletzt
publiziert. Ein Archiv gilt nur dann als vollständig, wenn sein Manifest
vorhanden und gültig ist. So entsteht ohne serverseitige Transaktion ein
einfaches Commit-Protokoll.

Der lokale Object Store streamt neue Objekte in eine temporäre Datei im
Zielverzeichnis. Dabei werden sie mit SHA-256 gehasht, auf erwartete Größe und
Prüfsumme geprüft und synchronisiert. Erst danach wird die Datei atomar
veröffentlicht. Bestehende Object Keys werden nie überschrieben. Unsichere Keys
mit absoluten Pfaden oder `..`, Symlinks innerhalb des Repository-Baums und
nach einem Abbruch liegengebliebene Temp-Objekte führen bei der Prüfung zu
einem Fehler.

Der S3-Adapter verwendet dieselben logischen Keys unter dem konfigurierten
Prefix. Eingehende Streams werden im lokalen `working_dir` gespult, damit Größe
und SHA-256 vor dem Upload feststehen. Kleine Objekte werden mit einem
bedingten `PutObject` unveränderlich veröffentlicht. Ab 16 MiB wird ein
Multipart-Upload mit mindestens 16-MiB-Parts verwendet; für sehr große Objekte
wächst die Part-Größe automatisch. Jeder Part trägt MD5 und SHA-256; bereits
vorhandene Parts eines unvollständigen Uploads werden vor der
Wiederverwendung gegen Größe und Prüfsumme des gespoolten Payloads geprüft.
Neben dem Standard-Retry des AWS SDK besitzt jeder Part begrenzte zusätzliche
Versuche. Ein abgebrochener Upload bleibt für einen späteren Resume erhalten.

## Manifest

Neue Manifeste verwenden Schema-Version 2. Dateipfade im Archiv sind immer
relative, bereinigte Slash-Pfade. Absolute Pfade sowie `..` werden bereits vom
Modell abgelehnt, damit ein manipuliertes Manifest beim Restore nicht aus dem
Zielverzeichnis schreiben kann. Version-1-Manifeste bleiben lesbar.

Verkürztes Beispiel:

```json
{
  "schema_version": 2,
  "archive_id": "20260826T120000Z-a1b2c3",
  "repository": "local-main",
  "created_at": "2026-08-26T12:00:00Z",
  "tool": { "name": "goarchive", "version": "0.1.0" },
  "sources": [
    { "path": "/data/photos", "archive_prefix": "photos" }
  ],
  "artifacts": [
    {
      "key": "data/part-0001.zip",
      "size": 734003200,
      "format": "zip",
      "compression": "deflate",
      "checksums": { "sha256": "..." }
    }
  ],
  "entries": [
    {
      "path": "photos/2026/image.jpg",
      "type": "file",
      "size": 4812931,
      "mode": 420,
      "modified_at": "2026-08-25T09:15:00Z",
      "media_type": "image/jpeg",
      "format": "jpg",
      "artifact": "data/part-0001.zip",
      "artifact_path": "photos/2026/image.jpg",
      "checksums": { "sha256": "..." }
    }
  ],
  "statistics": {
    "files": 1,
    "directories": 2,
    "symlinks": 0,
    "bytes": 4812931
  }
}
```

Die Dateiprüfsumme bezieht sich auf den unkomprimierten Originalinhalt. Die
Artifact-Prüfsumme bezieht sich auf die tatsächlich gespeicherten Bytes. Damit
kann `verify` wahlweise günstig nur Pakete oder vollständig auch alle
enthaltenen Dateien prüfen.

Seit Version 2 referenziert jede reguläre Datei über `artifact` genau ein
Datenpaket und über `artifact_path` ihren Namen innerhalb dieses Pakets. Verify
und Restore können diese Zuordnung dadurch direkt prüfen; ein späterer
selektiver Restore muss nur das benötigte Part öffnen. Für Version-1-Manifeste
bleibt der frühere Namensabgleich als Kompatibilitätspfad erhalten.

Bei Archiven mit Millionen Dateien kann ein einzelnes JSON-Manifest zu groß
werden. Das aktuelle Schema bleibt bewusst einfach. Später sind ein kompakter
Index oder ein geshardetes/streambares Manifest möglich, ohne alte Manifeste zu
ändern.

## Archivierungsablauf

1. Quellen normalisieren und Überschneidungen erkennen.
2. Dateien ohne Folgen von Symlinks traversieren.
3. Metadaten, Format und SHA-256 während eines Streaming-Reads erfassen.
4. Dateien nach `part_size` zu unabhängigen Paketen gruppieren.
5. Jedes Artifact atomar in das Repository schreiben und erneut prüfbar machen.
6. Vollständiges Manifest validieren und zuletzt veröffentlichen.
7. Temporäre Daten nur nach erfolgreichem Commit entfernen.

Dieser Ablauf ist für lokale und S3-basierte ZIP-Archive implementiert. Quellen werden vor dem
Schreiben vollständig inventarisiert. Überlappende Quellen, spezielle Dateien
wie Sockets sowie Quellen, die das Ziel-Repository enthalten oder darin liegen,
werden abgelehnt. Reguläre Dateien werden genau einem ZIP-Part zugeordnet;
Verzeichnisse und Symlinks werden im Manifest beschrieben. Ändert sich Größe
oder Änderungszeit einer Datei zwischen Inventarisierung und Streaming, bricht
der Vorgang ab. Erst nach allen erfolgreich gespeicherten Parts wird
`manifest.json` veröffentlicht. `archive list` ignoriert damit unvollständige
Versuche ohne Manifest.

Bei S3 kann ein erneut gestarteter Upload für denselben Object Key bereits
vollständig übertragene, checksum-identische Multipart-Parts wiederverwenden.
Die Archiv-ID wird bei einem vollständig neu gestarteten `archive create`
absichtlich neu erzeugt; Resume wirkt daher auf Wiederholungen desselben
Objekt-Uploads, nicht auf eine globale Wiederaufnahme eines gesamten
CLI-Archivlaufs.

## Terminal-UX und Fortschritt

Die interaktive Bedienung ist eine optionale Schicht im Paket `cmd`. Cobra
bleibt für Befehle und Flags zuständig; Huh bildet den Repository-Wizard ab,
Bubble Tea steuert laufende Terminalansichten und Bubbles/Lip Gloss liefern
Fortschrittskomponenten und Darstellung. Ohne TTY oder mit `--no-input` und
`--no-progress` verhalten sich die Befehle weiterhin wie eine klassische,
schlanke CLI.

Die Archiv-Workflows verwenden dieselbe optionale Schicht: `archive create`
wählt Repository und Quellen, während `archive verify`, `archive delete` und
`restore` vollständige Archive aus dem ausgewählten Repository anbieten.
Explizite Argumente und `--repository` haben weiterhin Vorrang. Destruktive
Bestätigungen starten mit einer sicheren negativen Auswahl; `--yes` bleibt der
explizite Bypass für Automatisierung.

Services und Storage-Adapter importieren keine Terminalbibliotheken. Sie
melden ausschließlich backend-neutrale Fortschrittsereignisse aus
`internal/progress`. Die CLI rendert daraus Phasen für Verbindung und Listing,
Traversierung, Formaterkennung, Hashing, Konvertierung, Veröffentlichung,
Inventarisierung, Packaging, Spooling, Upload, Download, Verify, Restore und
Löschung. So können
dieselben Services in Tests oder später in einer anderen Oberfläche mit einem
No-op- oder eigenen Reporter verwendet werden. Der Renderer schreibt auf
Standardfehler, während fachliche Resultate auf Standardausgabe bleiben.

Packaging, S3-Spooling und Upload bleiben eigenständige Service-Ereignisse.
Der Terminal-Renderer korreliert sie über den kanonischen ZIP-Part-Namen und
zeigt den Lebenszyklus eines Parts in genau einer Zeile. Packaging und lokales
S3-Spooling laufen als Pipeline; die eigentliche S3-Übertragung beginnt erst,
wenn Größe und SHA-256 des komprimierten Objekts feststehen. Bei Multipart wird
das Berechnen der Part-Prüfsummen als eigene Vorbereitungsphase angezeigt.
Der Packing-Status bleibt während Vorbereitung und Upload sichtbar. Andere
Objekte wie das abschließende Manifest werden nicht mit einem Archiv-Part
zusammengeführt. Beim Programmende leert die CLI zunächst die verwaltete
Bubble-Tea-Ansicht und schreibt abgeschlossene Zeilen nach dem Wiederherstellen
des Terminals als statische Ausgabe. Dadurch bleiben sowohl lokale als auch
entfernte Archiv-Parts als erfolgreicher Abschluss sichtbar, ohne dass der
Renderer die letzte Zeile beim Shutdown entfernt oder bei einem Fehler einen
eingefrorenen Spinner zurücklässt.

Ein Abbruch mit `Ctrl+C` beendet die Bubble-Tea-Ansicht und cancelt den an die
Services gereichten Context. Kopier-, Scan-, Upload- und Restore-Schleifen
prüfen diesen Context, sodass temporäre Dateien über die bestehenden Cleanup-
Pfade entfernt werden.

## Restore und Sicherheit

- Zielpfade werden erneut normalisiert und gegen Path Traversal geprüft.
- Bei lokalen Repositories wird ein Restore in das Repository oder in einen
  übergeordneten Pfad des Repositories abgelehnt.
- Bestehende Dateien und Symlinks werden standardmäßig nicht überschrieben.
- Symlinks werden als Symlinks gespeichert, beim Scan nicht verfolgt und beim
  Restore erst nach allen Dateien erzeugt.
- Bereits vorhandene Symlinks in Ziel-Pfadkomponenten werden abgelehnt.
- Restore schreibt zunächst temporär, prüft Größe, ZIP-CRC und SHA-256 und
  veröffentlicht die Datei danach atomar.
- Die vollständige Vorprüfung ist standardmäßig aktiv. `--verify=false`
  überspringt sie, aber jede restaurierte Datei wird weiterhin geprüft.
- Archive bleiben unveränderlich. Die explizite Löschung ist implementiert und
  erfordert `--yes`; automatische Retention bleibt ein späterer, gesonderter
  Workflow.

`archive verify` prüft im vollständigen Modus Object-Layout, Artifact-Größe und
-SHA-256 sowie jede enthaltene Datei gegen Größe, ZIP-CRC und Original-SHA-256.
Der schnellere Modus `--artifacts-only` liest alle gespeicherten Bytes und prüft
die Artifact-Checksums, dekomprimiert aber keine Dateien.

## Analyse und Modernisierung

`inspect stats` gibt bereits Anzahl und Größe nach Erweiterung aus. Optional
werden Dateien vollständig mit SHA-256 gelesen und checksum-identische
Duplikate sowie deren einsparbare Größe ausgewiesen. Das ist nur eine Analyse;
es werden keine Dateien verändert oder gelöscht.

`inspect formats` erkennt Formate anhand des Dateiinhalts; die Dateiendung wird
nicht als Erkennungsmerkmal verwendet. Die generische Basis bildet die reine
Go-Bibliothek [`gabriel-vasile/mimetype`](https://github.com/gabriel-vasile/mimetype),
die in der eingebundenen Version 204 MIME-Typen über hierarchische Magic-Byte-,
Container- und Strukturprüfungen unterscheidet. Dazu gehören unter anderem:

- Raster-, Vektor- und Arbeitsformate wie JPEG, JPEG XL, PNG/APNG, TIFF, WebP,
  AVIF, HEIF/HEIC, SVG, Photoshop, GIMP und CAD-/3D-Formate,
- Audio und Video wie MP3, FLAC, Ogg Audio/Video, WAV, AIFF, MIDI, MP4/M4A,
  QuickTime, Matroska/WebM, MPEG, AVI, FLV und 3GPP,
- ZIP, TAR, RAR, 7-Zip, gzip, bzip2, xz, zstd, CPIO, XAR, CAB, RPM und Debian-
  Pakete,
- PDF/PostScript, klassische OLE-Officeformate, Fonts, ELF/PE/Mach-O, SQLite,
  Parquet, PCAP, DICOM, WebAssembly, Java-Bytecode und weitere Binärformate,
- strukturierte Textinhalte wie JSON/GeoJSON/NDJSON, XML und dessen Untertypen,
  HTML, CSV/TSV, RTF, Kalender, vCard, E-Mail sowie erkennbare Scriptsprachen.

Eine GoArchive-eigene zweite Stufe liest bei ZIP-Dateien das vollständige
Central Directory. Dadurch werden Paketmerkmale auch dann gefunden, wenn sie
hinter dem 4-KiB-Erkennungsfenster der Basisschicht liegen. Sie differenziert
zusätzlich DOCX/DOCM/DOTX/DOTM, XLSX/XLSM/XLSB/XLTX/XLTM/XLAM,
PPTX/PPTM/POTX/POTM/PPSX/PPSM/PPAM, Visio-Pakete, die OpenDocument-Familie,
EPUB, JAR/WAR/EAR, APK/AAB/AAR, KMZ, 3MF, XPS, IPA, Python Wheels und NuGet-
Pakete. Um Dekompressionsrisiken zu begrenzen, werden dabei nur ausgewählte
Metadateneinträge geöffnet und jeweils auf 1 MiB begrenzt; Nutzdaten werden
nicht entpackt.

Optionale Parameter werden aus MIME-Werten entfernt und MIME-Typen werden in
Kleinschreibung normalisiert. Das Feld `format` verwendet die von der
Erkennungsbibliothek empfohlene Dateiendung ohne Punkt, beispielsweise `jpg`,
`psd`, `mov` oder `txt`. Hat ein Typ keine übliche Endung, wird sein MIME-
Subtype verwendet. Inhalte ohne ausreichend eindeutige Struktur bleiben
ausdrücklich `unknown`; GoArchive errät ihr Format nicht aus einer
möglicherweise falschen Endung.

`inventory create` verbindet Traversierung, Formaterkennung und SHA-256 zu einem
eigenen read-only Use Case. Der Service hält die Metadaten bis zum Abschluss
des Scans im Speicher, weil erst dann alle Mitglieder einer Duplikatgruppe
markiert und anschließend gemeinsam mit Typ- und Größenfiltern ausgewählt
werden können. Der CSV-Writer bleibt in der CLI-Schicht. So ist der
Inventarisierungsservice unabhängig von einem konkreten Ausgabeformat und in
Tests direkt nutzbar. Das gewählte CSV-Ziel wird vom Scan ausgeschlossen,
damit ein früherer Export im Quellbaum nicht Teil seines Nachfolgers wird.
Zusätzliche Aufräummetadaten werden intern berechnet, verändern das stabile
Standard-CSV-Schema aber nur bei explizitem `--duplicate-details`.

`inventory compare` ist davon als reiner Snapshot-Vergleich getrennt. Die
CLI-Schicht validiert und liest alte wie neue CSV-Dateien; die paketinterne
Vergleichslogik arbeitet anschließend nur mit Pfad, Größe und SHA-256. Gleiche
Pfade mit neuer Prüfsumme gelten als geändert. Nicht mehr beziehungsweise neu
vorhandene Pfade mit identischer Prüfsumme werden deterministisch als
Verschiebung gepaart. Änderungen der Kopienzahl werden zusätzlich als eigene
Duplikatereignisse in derselben zentralen Vergleichs-CSV ausgegeben.

Der gemeinsame Scanner meldet besuchte Einträge während seines einzigen
Durchlaufs. Formaterkennung und optionales Hashing besitzen eigene Tracker;
unbekannte Gesamtmengen werden als Spinner mit laufenden Zählern oder Bytes
dargestellt. Damit erzeugt die Fortschrittsanzeige keinen zusätzlichen
Dateisystem-Pass.

`modernize scan` kombiniert die inhaltsbasierte Formaterkennung mit einer
profilabhängigen Policy-Registry. Davor setzt die CLI die effektive Policy aus
einem eingebauten Basisprofil, einer über `--policy` oder `default_policy`
gewählten benannten Custom-Policy und Flag-Overrides zusammen. Die optionale
`modernize`-Config und eigenständige versionierte Policy-Dateien enthalten
jeweils einen Katalog mehrerer Policies. Eine Policy-Datei ersetzt den
Config-Katalog vollständig; Flags gewinnen feldweise, Regeln gewinnen je
normalisiertem Quellformat. `extends` darf nur auf ein eingebautes Profil
zeigen, wodurch Auflösung ohne rekursive Vererbung oder Zyklenerkennung möglich
bleibt. `modernize policy list|show` inspiziert den aktiven oder einen explizit
angegebenen Katalog über dieselbe Auflösung. `modernize policy validate` nutzt
den strikten Loader isoliert und überspringt die Hauptconfig, damit portable
Policy-Dateien unabhängig geprüft werden können. Video-Dateien erhalten, sofern verfügbar,
zusätzlich eine `ffprobe`-Analyse ihrer Streams. Regeln entscheiden nicht nur
über eine Endung, sondern über benannte Presets wie `mp4-copy-h264`,
`mp4-copy-hevc`, `mp4-copy-av1`, `mkv-ffv1`, `mp4-h264`, `mp4-hevc`,
`mp4-av1`, `webm-av1`,
`webp-lossy` oder `pdfa-2b`. Die Hauptconfig und Policy-Dateien verwenden dafür
ein Mapping vom inhaltsbasiert erkannten Quellformat auf das Zielpreset;
wiederholbare `source=target`-Flags überschreiben einzelne Schlüssel.
Unbekannte Felder in separaten Policies werden vor dem Scan abgelehnt. Freie
Prozessargumente und Ausgabemodi sind kein Teil des Schemas, sodass eine Policy
weder beliebige Programme starten noch Originale selbständig ersetzen kann.

Die Videozielauflösung liegt getrennt von Profil und FFmpeg-Adapter. Profile
liefern nur Defaults; `--video-codec`, `--video-container` und
`--compression-level` erzeugen daraus eine validierte Kombination. So bleiben
die stabilen Profilaufrufe kurz, während H.264/MP4, HEVC/MP4, AV1/WebM,
AV1/MP4 und FFV1/MKV explizit adressierbar sind. Ein gesetzter Level verhindert
Stream-Copy, damit die angeforderte Neukompression tatsächlich stattfindet.

Die Converter-Registry enthält interne Go-Adapter für BMP/PNG und WebP sowie
Pure-Go-Dokumentadapter für RTF → ODT/PDF und DOCX → PDF. Die RTF-Adapter
nutzen ein neutrales Rich-Document-Modell; der PDF-Adapter rendert daraus einen
reduzierten Wordprocessing-AST. Isolierte FFmpeg-Prozesse übernehmen
Bilddekodierung, Audio und Video. LibreOffice mit einem temporären
Benutzerprofil bleibt als breites, anwendungsnahes Writer-/Calc-/Impress-
Backend registriert und wird für nicht nativ abgedeckte Office-Migrationen
verwendet. Ghostscript übernimmt PDF/A-2b mit integrierter Baseline-Prüfung;
veraPDF ist eine automatisch genutzte beziehungsweise im Strict-Modus
verpflichtende zweite Validierungsstufe. Jeder Adapter beschreibt Ziel,
Parameter, Abhängigkeiten und Validierungsschritte. Die Analyse bleibt auch bei
fehlenden Programmen vollständig und markiert dann nur die Ausführbarkeit als
fehlend. Ein Run bricht dagegen vor dem Staging ab, wenn ein für seine
Kandidaten benötigtes Backend fehlt.

Nach der Modernisierungsinventur sind Kandidaten und Eingabegrößen bekannt.
Die Konvertierung kann deshalb eine echte bytebasierte Progressbar mit
aktuellem Quellpfad liefern; das abschließende Provenance-Publishing bleibt als
separate Statusphase sichtbar.

Der Scanner behandelt überlappende Eingabepfade nur einmal. Symlinks werden
gezählt, standardmäßig aber nicht verfolgt. `--follow-symlinks` aktiviert das
Folgen mit einer Erkennung bereits besuchter Verzeichnisse, damit Zyklen nicht
endlos traversiert werden.

Modernisierung ist ein eigener transaktionaler Workflow:

1. `modernize scan` erkennt Kandidaten, Codecs, Risiko und Backend-Readiness.
2. `modernize run` löst alle Quell- und Zielpfade auf und lehnt Kollisionen,
   Überlappungen sowie vorhandene Ziele vor dem Schreiben ab.
3. Sämtliche Kopien und Konvertierungen werden zunächst neben ihrem Ziel
   gestaged, gehasht und formatabhängig validiert.
4. Vor dem Commit werden alle Quellen erneut gegen ihre erfasste Prüfsumme
   geprüft.
5. `directory` veröffentlicht einen vollständigen regulären Dateibaum,
   `suffix` nur neue Kandidaten und `replace` ersetzt Quellen über temporäre
   Backups mit Rollback.
6. `modernization.json` wird zuletzt veröffentlicht; sein Schema 3 erfasst die
   effektive Policy, Profil, Modus, Operationen, Konverterparameter und beide
   SHA-256-Werte.

„Zukunftssicher“ und „kleiner“ sind nicht immer dasselbe. Beispielsweise sind
offene, gut dokumentierte Formate für Langzeitarchive oft wichtiger als die
maximale Kompression. Deshalb sollte eine Policy pro Medientyp Empfehlungen
liefern, statt pauschal jedes Legacy-Format zu ersetzen.

## Empfohlene Umsetzungsschritte

1. ~~Lokalen Scanner und `inspect stats/formats` implementieren.~~
2. ~~Lokales Repository mit `repository.json` initialisieren und prüfen.~~
3. ~~ZIP-Packager, Manifest-Erzeugung und `archive create/list` lokal implementieren.~~
4. ~~Lokales `verify` und sicheres `restore` implementieren.~~
5. ~~Integrationstests für Abbruch, beschädigte Parts und Path Traversal ergänzen.~~
6. ~~S3-Adapter mit Multipart-Upload, Retry und Resume hinzufügen.~~
7. ~~Formaterkennung und erstes read-only Policy-System ausbauen.~~
8. ~~Verlustfreie Bildkonvertierung, isolierte FFmpeg-Medienadapter,
   PDF/A-2b mit externer Konformitätsprüfung und drei sichere Ausgabemodi
   implementieren.~~
9. Anwendungsspezifische Office-Konverter mit Dokumentvergleich ergänzen, bevor
   DOC/XLS/PPT oder PSD automatisch freigeschaltet werden.
