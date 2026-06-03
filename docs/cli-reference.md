# CLI-Referenz

Die allgemeine Form eines Aufrufs lautet:

```text
goarchive [globale Optionen] <kommando> [optionen] [argumente]
```

Alle Detail-Hilfen sind auch direkt über `goarchive <kommando> --help`
verfügbar. Fehler werden auf Standardfehler ausgegeben und führen zu einem
Exit-Code ungleich null.

## Globale Optionen

| Option | Bedeutung |
| --- | --- |
| `--config <datei>` | Bestimmte YAML-Konfiguration laden |
| `--log-level <level>` | Log-Stufe überschreiben |
| `--working-dir <pfad>` | Arbeitsverzeichnis überschreiben |
| `--repository <name>` | Repository für den Aufruf auswählen |

## Repository-Verwaltung

### `repository add <name>`

Fügt der YAML-Konfiguration ein lokales oder ein S3-Repository hinzu. Das erste
Repository wird automatisch Standard. Mit `--init` wird die Destination im
selben Aufruf initialisiert.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--backend <local\|s3>` | `local` | Backend auswählen |
| `--path <pfad>` | keiner | Pflichtpfad für ein lokales Repository |
| `--bucket <name>` | keiner | Pflichtangabe für ein S3-Repository |
| `--prefix`, `--region`, `--endpoint` | leer | Weitere S3-Einstellungen |
| `--path-style` | `false` | Path-Style-Adressierung für S3 aktivieren |
| `--description <text>` | leer | Beschreibung |
| `--format <format>` | `zip` | Archivformat |
| `--compression <methode>` | `deflate` | `deflate`, `store` oder `none` |
| `--compression-level <n>` | `6` | Kompressionsstufe |
| `--part-size <größe>` | `1GiB` | Zielgröße je Part |
| `--default` | `false` | Als Standard speichern |
| `--init` | `false` | Destination direkt initialisieren |

### `repository default [name]`

Ohne Namen wird das aktuell effektive Standard-Repository ausgegeben. Mit
einem Namen wird die Auswahl in der YAML-Datei gespeichert. Das Alias
`repository use <name>` ist gleichbedeutend. `--unset` entfernt die persistente
Standardauswahl.

### `repository remove <name>`

Entfernt einen Repository-Eintrag aus der YAML-Konfiguration, ohne gespeicherte
Daten anzufassen. Das aktuelle Standard-Repository kann nur nach vorherigem
Wechsel oder mit `--unset-default` entfernt werden.

### `repository list`

Listet alle konfigurierten Repositories einschließlich Backend, Ziel und
Kennzeichnung des Standard-Repositories. Das Alias `repo list` ist ebenfalls
gültig.

### `repository show <name>`

Zeigt die aufgelöste Konfiguration eines Repositories.

### `repository init [name]`

Initialisiert ein konfiguriertes lokales oder S3-Repository. Ohne Namen wird
das Standard-Repository verwendet. Ein lokales Ziel muss fehlen oder ein
leeres, reguläres Verzeichnis sein; Symlinks als Repository-Wurzel werden
abgelehnt. Ein S3-Prefix muss leer sein und die nötigen List-, Lese-, Schreib-
und Löschrechte besitzen.

### `repository check [name]`

Validiert `repository.json` und die konfigurierte Repository-Identität. Die
Ausgabe enthält außerdem Objektanzahl und Gesamtgröße.

### `repository delete <name>`

Löscht die initialisierte Destination dauerhaft, behält aber ihren
Config-Eintrag. Der Befehl verlangt immer `--yes`. Ein Repository mit Archiven
oder anderen Objekten wird nur mit zusätzlichem `--force` gelöscht. Bei S3
werden die Objekte unter dem Prefix gelöscht, nicht der Bucket. In einem
versionierten Bucket können ältere Objektversionen weiterhin Speicher belegen.

## Analyse

### `inspect stats <path>...`

Zählt Dateien, Verzeichnisse, Symlinks und andere Einträge und gruppiert Dateien
nach Endung und Größe.

| Option | Bedeutung |
| --- | --- |
| `--checksums` | SHA-256 berechnen und mögliche Duplikate ausweisen |
| `--follow-symlinks` | Symlinks bei der Traversierung verfolgen |

Überlappende Eingabepfade werden nur einmal gezählt.

### `inspect formats <path>...`

Erkennt grundlegende Dateiformate anhand ihres Inhalts und gruppiert Ergebnis,
Medientyp, Anzahl und Größe. Bei ZIP-Containern werden unter anderem Office
Open XML, OpenDocument, EPUB, JAR und APK unterschieden.

| Option | Bedeutung |
| --- | --- |
| `--follow-symlinks` | Symlinks bei der Traversierung verfolgen |

## Archive

### `archive create <path>...`

Inventarisiert die Quellen, erstellt ZIP-Parts und veröffentlicht danach ein
`manifest.json`. Das Repository muss zuvor initialisiert worden sein.

| Option | Bedeutung |
| --- | --- |
| `--name <text>` | Lesbarer Name des Archivs |

Mehrere Quellen werden im Archiv unter eindeutigen Präfixen abgelegt.
Symlinks werden erfasst, aber nicht verfolgt. Leere Verzeichnisse bleiben im
Manifest erhalten. Für S3 werden erzeugte Objekte zunächst im Working Directory
gespult, damit Größe und SHA-256 vor der Veröffentlichung feststehen.

### `archive list`

Listet die vollständigen Archive des ausgewählten Repositories, absteigend nach
Erstellungszeit. Ein Archiv ohne gültiges Manifest gilt als unvollständig und
wird nicht gelistet.

### `archive verify <archive-id>`

Prüft standardmäßig Manifest, Layout, Artifact-Prüfsummen, ZIP-Struktur, CRC
und die SHA-256-Prüfsummen jeder Datei.

| Option | Bedeutung |
| --- | --- |
| `--artifacts-only` | Nur Manifest und gespeicherte ZIP-Parts prüfen |

### `archive delete <archive-id>`

Löscht genau ein Archiv aus dem ausgewählten Repository. `--yes` ist als
explizite Bestätigung verpflichtend. Das Repository selbst und andere Archive
bleiben erhalten.

## Wiederherstellung

### `restore <archive-id>`

Stellt ein Archiv in ein lokales Zielverzeichnis wieder her. Reguläre Dateien
werden atomar geschrieben; Verzeichnisse und Metadaten werden angewendet,
Symlinks zuletzt erstellt. Unsichere Pfade und Symlink-Komponenten im Ziel
werden abgelehnt.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--target <pfad>` | `.` | Restore-Ziel |
| `--verify=<bool>` | `true` | Vollständige Vorprüfung aktivieren |
| `--overwrite` | `false` | Vorhandene Dateien und Symlinks ersetzen |

Auch mit `--verify=false` wird jede restaurierte reguläre Datei gegen ihre
Manifest-Prüfsumme geprüft.

## Modernisierung

### `modernize plan <path>...`

Erkennt Legacy-Kandidaten anhand des Dateiinhalts und gruppiert Empfehlungen
nach Quellformat, Ziel, Sicherheitsstufe und Profil. Der Befehl verändert keine
Dateien. `input_bytes` zählt nur die vorgeschlagenen Kandidaten; `skipped`
enthält bereits moderne, unbekannte oder nicht durch eine Policy abgedeckte
Dateien.

| Option | Bedeutung |
| --- | --- |
| `--target-format <format>` | Policy-Ziel überschreiben; abweichende Ziele werden als `review` markiert |
| `--follow-symlinks` | Symlinks bei der Analyse verfolgen |
| `--target <pfad>` | Reserviertes Ziel für einen späteren Run |

Details zu den eingebauten Regeln stehen in der
[Modernisierungsdokumentation](modernization.md).

### `modernize run <path>... --target <pfad>`

Führt registrierte, sichere Konverter in einem separaten Ziel aus. Derzeit ist
BMP→PNG verfügbar. Verzeichnisquellen erhalten im Ziel ein Verzeichnis mit dem
Namen der Quelle; eine einzelne Datei wird direkt unter dem Ziel abgelegt.
Nicht unterstützte Formate werden gezählt und übersprungen.

Jede Ausgabe wird zunächst temporär geschrieben, erneut dekodiert und Pixel
für Pixel mit dem BMP verglichen. Erst danach wird sie atomar ohne
Überschreiben veröffentlicht. `modernization.json` wird zuletzt als
Provenance-Bericht geschrieben. Schlägt ein Lauf fehl, entfernt GoArchive die
von diesem Lauf bereits veröffentlichten Bilddateien wieder.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--target <pfad>` | – | Separates Ziel; erforderlich und außerhalb aller Quellen |
| `--target-format <format>` | Policy-Ziel | Explizites Ziel; beim Run ist derzeit nur `png` für BMP registriert |
| `--follow-symlinks` | `false` | Symlinks beim Scan verfolgen |
| `--keep-originals=<bool>` | `true` | Muss aktiviert bleiben; Quelllöschung ist nicht implementiert |

## Sonstige Kommandos

### `config`

Zeigt geladene Datei, globale Werte und die konfigurierten Repositories. Das
ist besonders hilfreich, um Flag- und Umgebungsvariablen-Overrides zu prüfen.

### `version`

Gibt Version und Commit des Builds aus. Die Werte können beim Bauen per
Linker-Flags gesetzt werden:

```bash
go build \
  -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=abc1234" \
  -o bin/goarchive .
```

## Noch nicht ausführbare Funktionen

Modernisierungsziele ohne registrierten Konverter werden vor dem Schreiben
ausdrücklich abgelehnt.
