---
title: "Globale Optionen und Terminalverhalten"
description: "Globale Optionen gelten für alle Unterkommandos und dürfen vor oder nach dem Unterkommando stehen. Für Skripte ist die Position vor dem Kommando meist eindeutiger."
---
| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--config <datei>` | automatische Suche | bestimmte YAML-Konfiguration laden |
| `--log-level <debug\|info\|warn\|error>` | Config oder `info` | Log-Stufe überschreiben |
| `--working-dir <pfad>` | Config oder `./.goarchive-work` | temporären Arbeitsbereich überschreiben |
| `--repository <name>` | `default_repository` | Repository für den Aufruf auswählen |
| `--no-input` | `false` | alle interaktiven Prompts deaktivieren |
| `--no-progress` | `false` | dynamische Fortschrittsanzeige deaktivieren |
| `--accessible` | `false` | zeilenorientierte, screenreader-freundliche Prompts verwenden |
| `--color <auto\|always\|never>` | `auto` | Farbausgabe steuern |
| `-h`, `--help` | – | Hilfe für den aktuellen Befehl anzeigen |

Beispiele:

```bash
goarchive --config /etc/goarchive.yaml config
goarchive --repository s3-cold archive list
goarchive archive list --repository s3-cold
GOARCHIVE_LOG_LEVEL=debug goarchive --working-dir /tmp/goarchive-work config
```

Die Auflösungspriorität für konfigurierbare Werte ist: Flags,
Umgebungsvariablen, YAML, Standardwert. Details stehen in der
[Konfigurationsreferenz](/docs/reference/configuration).

## Interaktive Prompts

Ein TTY aktiviert geführte Abläufe, wenn erforderliche Positionsargumente
fehlen:

- `repository add` führt durch Provider und Ziel,
- `archive create` durch Repository, Quellen und Namen,
- `archive verify` und `archive delete` durch Repository- und Archivauswahl,
- `restore` zusätzlich durch Ziel und Sicherheitsoptionen,
- `inventory create` durch Quellen, Filter und Ausgabe.

Explizite Argumente haben Vorrang. `--no-input` erzwingt
nicht-interaktives Verhalten; dann müssen verpflichtende Werte angegeben sein.
Destruktive Bestätigungen sind im Wizard mit „Nein“ vorbelegt.

## Fortschritt

Lange Phasen erscheinen auf Standardfehler, fachliche Resultate auf
Standardausgabe. Dadurch bleiben CSV- und andere Resultate pipe-fähig.

Mögliche Phasen sind:

- Verbindung und Listing,
- Traversierung und Formaterkennung,
- Hashing und Inventarisierung,
- Konvertierung und Veröffentlichung,
- Packaging und S3-Spooling,
- Upload und Download,
- Verify, Restore und Löschung.

Soweit ein Gesamtumfang bekannt ist, zeigt die Oberfläche Fortschritt,
Datenrate und ETA. Ein Scan führt keinen zusätzlichen Vorab-Pass nur für eine
Prozentanzeige aus; bei unbekanntem Umfang erscheint daher ein Spinner mit
laufenden Zählern oder Bytes.

Packaging, Spooling und Upload desselben ZIP-Parts werden über dessen Namen in
einer `Archive part`-Zeile korreliert. Der abgeschlossene Packstatus bleibt
während Multipart-Vorbereitung und Upload sichtbar.

Die Anzeige wird ohne TTY, bei `TERM=dumb` oder mit `--no-progress`
deaktiviert. `Ctrl+C` beendet die Oberfläche und cancelt den Service-Context.

## Farben und Barrierefreiheit

- `--color auto` richtet sich nach Terminal und Umgebung.
- `--color never` oder `NO_COLOR` deaktiviert Farbe.
- `--color always` erzwingt ANSI-Farben, auch bei Umleitung.
- `--accessible` verwendet lineare Prompts statt interaktiver Vollbild- oder
  Auswahloberflächen, soweit eine Eingabe nötig ist.

Für CI ist meist folgende Kombination geeignet:

```bash
goarchive --no-input --no-progress --color never archive list
```
