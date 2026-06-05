---
title: "Dateibestände analysieren und inventarisieren"
description: "GoArchive stellt drei read-only Werkzeuge bereit: schnelle Statistik, inhaltsbasierte Formaterkennung und persistente CSV-Inventare. Ein vierter Befehl vergleicht zwei Inventarsnapshots."
---
## Welches Werkzeug passt?

| Frage | Befehl |
| --- | --- |
| Wie viele Dateien und Bytes liegen hier? | `inspect stats` |
| Welche Endungen und Größen dominieren? | `inspect stats` |
| Welche tatsächlichen Inhaltsformate liegen vor? | `inspect formats` |
| Welche Dateien sind byteidentisch? | `inspect stats --checksums` oder `inventory create --duplicates` |
| Ich brauche eine weiterverarbeitbare Datei pro Fund | `inventory create` |
| Was hat sich seit dem letzten Scan geändert? | `inventory compare` |

## Statistik und Duplikatübersicht

```bash
goarchive inspect stats ./photos ./documents
goarchive inspect stats ./photos --checksums
```

Der Befehl zählt Dateien, Verzeichnisse, Symlinks und sonstige Einträge und
gruppiert reguläre Dateien nach Endung und Größe. Mit `--checksums` liest er den
vollständigen Inhalt, gruppiert gleiche SHA-256-Werte und weist potenziell
einsparbare Bytes aus. Es werden keine Dateien verändert oder gelöscht.

Überlappende Eingabepfade werden nur einmal gezählt. Standardmäßig wird ein
Symlink selbst erfasst, aber nicht verfolgt. `--follow-symlinks` folgt ihm und
schützt die Traversierung durch Erkennung bereits besuchter Verzeichnisse vor
Zyklen.

## Formate anhand des Inhalts erkennen

```bash
goarchive inspect formats ./photos
```

GoArchive erkennt über die eingebundene Version von
[`gabriel-vasile/mimetype`](https://github.com/gabriel-vasile/mimetype) 204
Datei- und MIME-Typen anhand von Magic Bytes, Containerstrukturen und
Inhaltsmerkmalen. Die Endung ist kein Erkennungskriterium. Ein als `photo.jpg`
benanntes PNG erscheint deshalb als PNG; nicht eindeutig erkennbare Daten
bleiben `unknown`.

Die Basisschicht umfasst unter anderem:

- JPEG, JPEG XL, PNG/APNG, TIFF, WebP, AVIF, HEIF/HEIC, SVG, PSD, GIMP sowie
  CAD- und 3D-Formate,
- MP3, FLAC, Ogg Audio/Video, WAV, AIFF, MIDI, MP4/M4A, QuickTime,
  Matroska/WebM, MPEG, AVI, FLV und 3GPP,
- ZIP, TAR, RAR, 7-Zip, gzip, bzip2, xz, zstd, CPIO, XAR, CAB, RPM und
  Debian-Pakete,
- PDF/PostScript, klassisches OLE-Office, Fonts, ELF/PE/Mach-O, SQLite,
  Parquet, PCAP, DICOM, WebAssembly und Java-Bytecode,
- JSON/GeoJSON/NDJSON, XML-Untertypen, HTML, CSV/TSV, RTF, Kalender, vCard,
  E-Mail und erkennbare Scriptsprachen.

Bei ZIP-Containern liest eine zweite Erkennungsstufe das Central Directory und
unterscheidet unter anderem:

- DOCX/DOCM/DOTX/DOTM, XLSX/XLSM/XLSB/XLTX/XLTM/XLAM und
  PPTX/PPTM/POTX/POTM/PPSX/PPSM/PPAM,
- Visio- und OpenDocument-Familien,
- EPUB, JAR/WAR/EAR, APK/AAB/AAR, KMZ, 3MF, XPS und IPA,
- Python Wheels und NuGet-Pakete.

Nur ausgewählte Metadateneinträge werden geöffnet und jeweils auf 1 MiB
begrenzt; Nutzdaten werden zur Erkennung nicht entpackt.

Optionale Parameter werden aus MIME-Werten entfernt und MIME-Typen in
Kleinschreibung normalisiert. Hat ein Format keine übliche Endung, verwendet
GoArchive dessen MIME-Subtype.

## Ein CSV-Inventar erzeugen

```bash
goarchive inventory create ./photos ./documents --output inventory.csv
```

Jede Zeile enthält:

- absoluten Pfad, Verzeichnis, Dateiname und Endung,
- Größe, Änderungszeit und Dateimodus,
- erkannte Typkategorie, Format und Medientyp,
- SHA-256,
- Duplikatstatus und Anzahl checksum-identischer Kopien.

Das Standardziel ist `inventory.csv`. `--output -` schreibt CSV auf
Standardausgabe. Eine vorhandene Datei wird nur mit `--force` ersetzt.

## Typ- und Größenfilter kombinieren

```bash
goarchive inventory create ./photos \
  --type png \
  --min-size 10MiB \
  --max-size 500MiB \
  --output large-pngs.csv
```

`--type` und `--include-type` vergleichen ohne Beachtung der
Groß-/Kleinschreibung mit erkanntem Format (`png`), Kategorie (`image`),
Medientyp (`image/png`) oder Endung (`.png`). Mehrere Werte können als
wiederholte Flags oder kommasepariert angegeben werden. Innerhalb eines
Filters sind sie Alternativen; unterschiedliche Filterarten werden kombiniert.

```bash
goarchive inventory create . \
  --include-type image,audio \
  --exclude-type gif \
  --output media.csv
```

Ausschlüsse haben Vorrang vor Einschlüssen.

## Pfade, Namen und Verzeichnisse filtern

```bash
goarchive inventory create . \
  --include-path 'photos/**' \
  --exclude-path '**/thumbnails/**' \
  --exclude-name '*.tmp' \
  --exclude-dir node_modules \
  --output selected.csv
```

- Pfadmuster werden relativ zu jeder Quellwurzel ausgewertet.
- `**` kann Verzeichnisgrenzen überschreiten.
- Ein Pfadmuster ohne Trenner passt auf den Dateinamen.
- `--exclude-name` vergleicht ausschließlich den Basisnamen.
- `--exclude-dir` verwirft ein passendes Verzeichnis frühzeitig samt Inhalt.
- Ein einfacher Verzeichnisname wie `node_modules` passt auf jeder Ebene.
- Ein Muster wie `cache/thumbnails` ist relativ zur jeweiligen Quellwurzel.
- Shell-Globs sollten zitiert werden, damit die Shell sie nicht vorab auflöst.

## Ignore-Dateien bewusst laden

Ignore-Dateien werden nicht automatisch verwendet:

```bash
goarchive inventory create . \
  --ignore-file .gitignore \
  --ignore-file .archiveignore \
  --output inventory.csv
```

Die Dateien verwenden gitignore-artige Regeln einschließlich Negationen. Eine
Regel gilt relativ zum Verzeichnis ihrer Ignore-Datei; mehrere Dateien werden
in der angegebenen Reihenfolge ausgewertet. Eine explizit angegebene, aber
nicht lesbare Ignore-Datei ist immer ein fataler Fehler.

## Versteckte Inhalte ausnehmen

```bash
goarchive inventory create . --ignore-hidden --output visible.csv
```

Berücksichtigt werden Namen mit führendem Punkt, das Windows-Hidden-Attribut,
macOS `UF_HIDDEN` und bekannte Systemmetadaten wie `.DS_Store` oder
`Thumbs.db`. Versteckte Verzeichnisse werden vollständig übersprungen.

## Fehler kontrolliert überspringen

Standardmäßig bricht ein nicht lesbarer Pfad, ein defekter verfolgter Symlink
oder ein Erkennungs-/Hashingfehler den Lauf ab. Für große heterogene Bestände:

```bash
goarchive inventory create /data \
  --follow-symlinks \
  --on-error skip \
  --error-output inventory-errors.csv \
  --output inventory.csv
```

Die Fehler-CSV enthält `path`, `operation` und `error` und wird auch dann mit
Header erzeugt, wenn kein Fehler auftrat. Ungültige Filter, nicht lesbare
Ignore-Dateien und Abbruchsignale bleiben fatal.

## Duplikate genauer bewerten

```bash
goarchive inventory create /data \
  --duplicates \
  --duplicate-details \
  --output duplicate-review.csv
```

Duplikatgruppen werden vor allen Exportfiltern über den vollständigen Scan
bestimmt. Alle Kopien derselben SHA-256 erhalten dieselbe Kopienzahl. Die
optionalen Details ergänzen:

| Spalte | Bedeutung |
| --- | --- |
| `duplicate_group` | stabile Kennung `sha256:<checksum>` |
| `duplicate_wasted_bytes` | Größe aller theoretisch entbehrlichen Kopien |
| `oldest_copy`, `newest_copy` | zeitliche Grenzen der Gruppe |
| `keeper_candidate` | älteste, bei Gleichstand lexikografisch erste Kopie |

`keeper_candidate` ist nur eine Empfehlung. Metadaten, Pfadsemantik und externe
Referenzen können eine andere Entscheidung erfordern. GoArchive löscht keine
Dateien.

`--unique` exportiert nur Dateien ohne identische Kopie. `--duplicates` und
`--unique` sind alternative Sichten.

## Zwei Snapshots vergleichen

```bash
goarchive inventory compare old.csv new.csv --output changes.csv
```

Ohne `--output` geht die CSV auf Standardausgabe. Unveränderte Dateien fehlen.
Die Spalte `change` unterscheidet:

| Wert | Bedeutung |
| --- | --- |
| `added` | Pfad und Inhalt nur im neuen Inventar |
| `removed` | Pfad und Inhalt nur im alten Inventar |
| `modified` | gleicher Pfad, andere SHA-256 |
| `moved` | alter und neuer Pfad anhand identischer SHA-256 gepaart |
| `duplicate_created` | eine Prüfsumme hat neu mindestens zwei Kopien |
| `duplicate_removed` | frühere Duplikatgruppe hat weniger als zwei Kopien |
| `duplicate_copies_added` | bestehende Gruppe ist gewachsen |
| `duplicate_copies_removed` | bestehende Gruppe ist kleiner geworden |

Bei mehreren identischen verschobenen Kopien erfolgt die Paarung
deterministisch nach Pfad. Einzelne Klassen lassen sich vorfiltern:

```bash
goarchive inventory compare old.csv new.csv \
  --change added,removed,modified,moved \
  --output path-and-content-changes.csv
```

Der Vergleich liest nur CSV-Dateien und verändert keine Quelldateien.

## Interaktiver Wizard

Ohne Pfade und lokale Optionen öffnet `inventory create` in einem Terminal
einen Wizard für Quellen, Filter, Symlink-Verhalten und CSV-Ziel:

```bash
goarchive inventory create
```

Im Dateidialog öffnet `Enter` oder `→` ein Verzeichnis, `Backspace` oder `←`
wechselt nach oben und die Leertaste wählt einen Eintrag. In einem
nicht-interaktiven Aufruf oder wenn nur Optionen angegeben sind, ist das
aktuelle Verzeichnis die Standardquelle.

Die vollständige Flag-Tabelle steht in der
[`inspect`-/`inventory`-Referenz](/docs/reference/cli/inspect-and-inventory).
