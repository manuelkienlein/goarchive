---
title: "Automatisierung, Skripte und CI"
description: "GoArchive trennt fachliche Ausgabe auf Standardausgabe von Fortschritt und Fehlern auf Standardfehler. Explizite Argumente und globale UI-Flags machen die CLI für Cronjobs, Shell-Skripte und CI geeignet."
---
## Robuster nicht-interaktiver Aufruf

```bash
goarchive \
  --config /etc/goarchive/archive.yaml \
  --repository s3-cold \
  --no-input \
  --no-progress \
  --color never \
  archive list
```

- `--no-input` verhindert, dass ein Wizard auf Eingabe wartet.
- `--no-progress` deaktiviert dynamische Statusanzeigen.
- `--color never` hält Logs und gespeicherte Ausgaben frei von ANSI-Sequenzen.
- `--config` vermeidet Abhängigkeit vom aktuellen Verzeichnis.
- `--repository` macht die Zielauswahl im Job sichtbar.

Ohne TTY oder bei `TERM=dumb` wird der interaktive Fortschritt ohnehin
deaktiviert. `NO_COLOR` unterdrückt Farben ebenfalls.

## Exit-Codes und Streams

Erfolgreiche Befehle enden mit Exit-Code `0`. Validierungs-, I/O-,
Integritäts- und Konfigurationsfehler liefern einen Exit-Code ungleich null.
Fehler stehen auf Standardfehler. CSV auf `--output -` oder eine
weiterverarbeitbare Resultatausgabe bleibt auf Standardausgabe.

Beispiel:

```bash
if goarchive --no-input archive verify "$archive_id" >verify.out 2>verify.err; then
  printf 'Archiv ist gültig\n'
else
  printf 'Prüfung fehlgeschlagen; siehe verify.err\n' >&2
  exit 1
fi
```

## Konfiguration vor einem Job sichtbar machen

```bash
goarchive --config /etc/goarchive/archive.yaml config
goarchive --config /etc/goarchive/archive.yaml repository check s3-cold
```

Die Konfigurationspriorität lautet Flags, Umgebungsvariablen,
Konfigurationsdatei, Standardwerte. Ein unbeabsichtigtes
`GOARCHIVE_DEFAULT_REPOSITORY` kann daher den YAML-Wert überschreiben; ein
explizites `--repository` ist für kritische Jobs klarer.

## S3-Credentials in CI

GoArchive verwendet die AWS Credential Chain. Übergib Secrets über die
geschützte Laufzeitumgebung, nicht über YAML oder eingecheckte Skripte:

```bash
AWS_ACCESS_KEY_ID="$CI_ARCHIVE_ACCESS_KEY" \
AWS_SECRET_ACCESS_KEY="$CI_ARCHIVE_SECRET_KEY" \
goarchive --no-input --repository s3-cold repository check
```

Temporäre Credentials können zusätzlich `AWS_SESSION_TOKEN` verwenden.

## Ein zeitgestempeltes Archiv erzeugen und prüfen

```bash
archive_name="documents-$(date -u +%Y-%m-%dT%H-%M-%SZ)"
goarchive --no-input archive create /data/documents --name "$archive_name"
goarchive --no-input archive list
```

Die maschinenlesbare Archiv-ID sollte aus der tatsächlichen Befehlsausgabe
oder einem kontrollierten Listing übernommen werden. Nicht aus dem Namen eine
ID konstruieren: Die ID enthält zusätzlich einen zufälligen Anteil.

## Inventar als Pipeline

```bash
goarchive --no-progress inventory create /data --output - >inventory.csv
goarchive inventory compare previous.csv inventory.csv >changes.csv
```

`--output -` ist die definierte stdout-Variante. Bei einem Dateiziel verhindert
GoArchive Überschreiben ohne `--force`.

## Fehler tolerieren, aber dokumentieren

```bash
goarchive inventory create /data \
  --on-error skip \
  --error-output scan-errors.csv \
  --output inventory.csv
```

Dieser Modus eignet sich für heterogene Dateibäume. Ungültige Optionen,
Ignore-Dateien oder ein Prozessabbruch bleiben fatal, damit ein Job nicht
fälschlich als vollständiger Erfolg erscheint.

## Portable Modernize-Policies

Eine eigenständige Datei macht Migrationsentscheidungen unabhängig von lokalen
persönlichen Defaults:

```bash
goarchive modernize policy validate ./modernize-policy.yaml
goarchive modernize scan /data \
  --policy-file ./modernize-policy.yaml \
  --policy mac-compatible
goarchive modernize run /data \
  --policy-file ./modernize-policy.yaml \
  --policy mac-compatible \
  --mode directory \
  --target /output/modernized
```

`policy validate` lädt absichtlich keine `.goarchive.yaml`. Der Run schreibt
erst, nachdem Schema, Regeln, Zielpfade und Backends validiert wurden.

## Destruktive Aktionen

Für Automation müssen irreversible Absichten explizit im Job stehen:

```bash
goarchive archive delete "$archive_id" --yes
goarchive repository delete obsolete-repository --yes --force
goarchive modernize run /data/legacy --mode replace --yes
```

Diese Flags sollten nicht global oder unbesehen an beliebige Unterkommandos
gehängt werden. `repository remove` ist die nicht-datenlöschende Alternative
zum Entfernen eines Config-Eintrags.

## Abbruchverhalten

`Ctrl+C` beziehungsweise ein abgebrochener Context beendet Scan-, Kopier-,
Upload- und Restore-Schleifen. Temporäre lokale Dateien werden über die
Cleanup-Pfade entfernt. Ein unvollständiger S3-Multipart-Upload kann für Resume
serverseitig bestehen bleiben und sollte später durch eine Lifecycle-Regel
bereinigt werden.
