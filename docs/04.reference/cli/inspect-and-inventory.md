---
title: "inspect und inventory"
description: "inspect liefert Zusammenfassungen auf Standardausgabe. inventory erzeugt und vergleicht weiterverarbeitbare CSV-Snapshots. Alle Befehle sind read-only gegenüber den untersuchten Quelldateien."
---
## `inspect stats <path>...`

```bash
goarchive inspect stats ./photos ./documents
goarchive inspect stats ./photos --checksums
```

Zählt Dateien, Verzeichnisse, Symlinks und andere Einträge und gruppiert nach
Endung und Größe. Überlappende Quellen werden einmal gezählt.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--checksums` | `false` | SHA-256 lesen, checksum-identische Duplikate und potenzielle Ersparnis zeigen |
| `--follow-symlinks` | `false` | Symlinks traversieren |

Hashing liest alle regulären Dateien vollständig. Der Scanner macht keinen
Vorab-Pass nur für eine Prozentanzeige; der zunächst unbekannte Umfang erscheint
im TTY als Spinner mit laufenden Bytes.

## `inspect formats <path>...`

```bash
goarchive inspect formats ./photos
```

Erkennt Inhaltstypen über Magic Bytes, Struktur und Container und gruppiert
Format, Medientyp, Anzahl und Größe. Die Endung wird nicht verwendet.
Nicht eindeutige Inhalte heißen `unknown`.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--follow-symlinks` | `false` | Symlinks traversieren |

ZIP-Central-Directory-Analyse differenziert Office Open XML,
OpenDocument, EPUB, Java-/Android-Pakete, KMZ, 3MF, XPS, IPA, Wheels, NuGet und
weitere Containerfamilien. Einzelheiten stehen im
[Inventar-Leitfaden](/docs/guides/inventory).

## `inventory create [path]...`

```bash
goarchive inventory create ./photos ./documents --output inventory.csv
```

Der Befehl traversiert rekursiv, erkennt das Inhaltsformat, berechnet SHA-256,
bestimmt Duplikatgruppen und filtert erst danach den Export.

### Ausgabeoptionen

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--output`, `-o <datei>` | `inventory.csv` | CSV-Ziel; `-` schreibt auf stdout |
| `--force`, `-f` | `false` | vorhandene Ziel-CSV ersetzen |
| `--duplicate-details` | `false` | zusätzliche Duplikat-/Keeper-Spalten ergänzen |

Das kompakte Schema enthält absoluten Pfad, Verzeichnis, Name, Endung, Größe,
Typ, Format, Medientyp, SHA-256, `duplicate`, `duplicate_copies`,
Änderungszeit und Modus. Detailspalten sind opt-in, damit das Standardschema
stabil bleibt.

### Typ- und Größenfilter

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--type`, `-t <wert>` | alle | Format, Kategorie, Medientyp oder Endung einschließen; wiederholbar |
| `--include-type <wert>` | alle | explizites Alias für einschließenden Typfilter |
| `--exclude-type <wert>` | keiner | dieselben Werte ausschließen; wiederholbar |
| `--min-size <größe>` | keiner | minimale Dateigröße |
| `--max-size <größe>` | keiner | maximale Dateigröße |
| `--duplicates` | `false` | nur SHA-256-Gruppen mit mehr als einer Kopie |
| `--unique` | `false` | nur Dateien mit einmaliger SHA-256 |

Typwerte sind case-insensitive. Mehrere Werte sind als wiederholtes Flag oder
kommasepariert möglich. Ausschlüsse gewinnen. `MB`/`GB` sind dezimal,
`MiB`/`GiB` binär.

### Pfad- und Ignore-Filter

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--exclude-dir <muster>` | keiner | Verzeichnisname oder relativen Pfad samt Inhalt früh überspringen |
| `--include-path <muster>` | alle | wurzelrelatives Muster; unterstützt `**` |
| `--exclude-path <muster>` | keiner | wurzelrelatives Ausschlussmuster; unterstützt `**` |
| `--exclude-name <muster>` | keiner | nur Basisnamen ausschließen |
| `--ignore-file <datei>` | keiner | gitignore-artige Regeldatei; wiederholbar |
| `--ignore-hidden` | `false` | versteckte Einträge und bekannte OS-Metadateien ignorieren |

Ignore-Dateien werden nicht automatisch geladen. Regeln gelten relativ zum
Ort ihrer Datei, unterstützen Negation und werden in Eingabereihenfolge
ausgewertet. Shell-Muster sollten zitiert werden.

### Traversierung und Fehler

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--follow-symlinks` | `false` | Symlinks verfolgen |
| `--on-error <fail\|skip>` | `fail` | bei nicht lesbaren oder defekten Einträgen abbrechen oder fortfahren |
| `--error-output <datei>` | keiner | separate CSV `path,operation,error`; erfordert `skip` |

Ungültige Filter, nicht lesbare explizite Ignore-Dateien und Abbruchsignale
bleiben auch im `skip`-Modus fatal.

### Beispiele

```bash
goarchive inventory create ./photos \
  --type png --min-size 10MiB --duplicates \
  --output large-duplicate-pngs.csv

goarchive inventory create . \
  --include-path 'photos/**' \
  --exclude-name '*.tmp' \
  --ignore-file .gitignore \
  --ignore-file .archiveignore \
  --output photos.csv

goarchive inventory create /data \
  --follow-symlinks \
  --on-error skip \
  --error-output inventory-errors.csv \
  --output inventory.csv

goarchive inventory create /data \
  --duplicates --duplicate-details \
  --output duplicate-review.csv
```

### Wizard

Ohne Pfade und lokale Optionen öffnet ein TTY den Inventar-Wizard. Wenn nur
Optionen angegeben sind oder kein TTY existiert, ist `.` die Standardquelle.
Eine vorhandene CSV wird bei direkten Aufrufen nie ohne `--force` ersetzt.

## `inventory compare <old.csv> <new.csv>`

```bash
goarchive inventory compare old.csv new.csv >changes.csv
goarchive inventory compare old.csv new.csv --output changes.csv
goarchive inventory compare old.csv new.csv --change modified,moved
```

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--output`, `-o <datei>` | `-` | zentrale Vergleichs-CSV oder stdout |
| `--change <typ>` | alle | Änderungstyp filtern; wiederholbar oder kommasepariert |
| `--force`, `-f` | `false` | vorhandenes CSV-Ziel ersetzen |

Gültige Änderungstypen:

- `added`
- `removed`
- `modified`
- `moved`
- `duplicate_created`
- `duplicate_removed`
- `duplicate_copies_added`
- `duplicate_copies_removed`

Die Ausgabe enthält alte und neue Pfade, gemeinsame oder alte/neue SHA-256,
Größen und Kopienzahlen. Unveränderte Dateien werden weggelassen. Mehrere
identische Verschiebungen werden deterministisch nach Pfad gepaart.
