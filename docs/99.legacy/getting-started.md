---
title: "Legacy: Getting Started"
description: "Archivierte Fassung des früheren GoArchive-Einstiegs vom lokalen Build bis zur Prüfung und Wiederherstellung eines Archivs."
---

Diese Anleitung erstellt ein lokales Repository, archiviert Beispieldaten,
prüft das Ergebnis und stellt es in einem neuen Verzeichnis wieder her.

## Voraussetzungen

- Go 1.26.1 oder neuer
- ein lokaler Checkout dieses Repositories
- ausreichend freier Speicher für Quelldaten, ZIP-Parts, S3-Spooling und Restore

Alle folgenden Befehle werden im Projektverzeichnis ausgeführt.

## 1. Bauen

```bash
go test ./...
mkdir -p bin
go build -o bin/goarchive .
```

Während der Entwicklung kann statt `./bin/goarchive` auch `go run .`
verwendet werden.

## 2. Konfiguration anlegen

Die mitgelieferte Beispielkonfiguration kann direkt kopiert werden:

```bash
cp .goarchive.example.yaml .goarchive.yaml
```

Für einen rein lokalen Start genügt folgende Datei:

```yaml
log_level: info
working_dir: ./.goarchive-work
default_repository: local-main

repositories:
  local-main:
    description: Lokales Testarchiv
    backend: local
    local:
      path: ./archives
    archive:
      format: zip
      compression: deflate
      level: 6
      part_size: 1GiB
```

Relative Repository-Pfade werden relativ zum Speicherort der geladenen
Konfigurationsdatei aufgelöst. Dadurch verweist `./archives` auch dann auf
dasselbe Repository, wenn die CLI aus einem anderen Arbeitsverzeichnis
gestartet wird.

Die geladene Konfiguration und die verfügbaren Repositories lassen sich prüfen:

```bash
./bin/goarchive config
./bin/goarchive repository list
./bin/goarchive repository show local-main
```

Alternativ kann die erste Konfiguration vollständig über die CLI erzeugt und
das lokale Repository sofort initialisiert werden. Wenn noch keine
`.goarchive.yaml` existiert, wird sie im aktuellen Verzeichnis angelegt und das
erste Repository automatisch als Standard gesetzt:

```bash
./bin/goarchive repository add local-main \
  --path ./archives \
  --description "Lokales Testarchiv" \
  --init
```

Bei dieser Variante ist der folgende Initialisierungsschritt bereits erledigt.

In einem interaktiven Terminal geht es auch ohne Optionen. Der Wizard fragt
Name, Provider, Ziel und Archiveinstellungen ab und bietet die direkte
Initialisierung an:

```bash
./bin/goarchive repository add
```

Neben lokalen Verzeichnissen stehen Presets für Amazon S3, Hetzner Object
Storage und eigene S3-kompatible Endpoints zur Auswahl. Für Automatisierung
bleibt die nachfolgend gezeigte flag-basierte Form vorgesehen; `--no-input`
stellt sicher, dass ein Lauf niemals auf eine Eingabe wartet.

Für S3 kann das Repository ebenfalls vollständig über die CLI angelegt werden.
Die AWS-Zugangsdaten kommen aus der Standard-Credential-Chain und nicht aus der
GoArchive-Konfiguration:

```bash
AWS_PROFILE=archive ./bin/goarchive repository add s3-cold \
  --backend s3 \
  --bucket my-archive-bucket \
  --prefix goarchive \
  --region eu-central-1 \
  --init
```

Für einen kompatiblen Dienst kann zusätzlich `--endpoint` gesetzt werden;
`--path-style` aktiviert bei Bedarf Path-Style-Adressierung. Der Bucket muss
bereits existieren. Das gewählte Prefix muss bei der Initialisierung leer sein.
Eine konkrete Einrichtung für Hetzner inklusive Credentials, Endpoint,
Lifecycle-Regel und Smoke-Test beschreibt
[Hetzner Object Storage einrichten](/docs/legacy/hetzner-object-storage).

## 3. Repository initialisieren

```bash
./bin/goarchive repository init local-main
./bin/goarchive repository check local-main
```

`repository init` legt das Zielverzeichnis bei Bedarf an und schreibt dessen
Identität in `repository.json`. Ein vorhandenes, nicht leeres Verzeichnis wird
absichtlich nicht übernommen. So kann nicht versehentlich ein anderes
Verzeichnis in ein Repository umgewandelt werden.

Bei einem S3-Repository wird entsprechend `repository.json` unter dem Prefix
geschrieben. `repository check` liest dieselbe Identität und zählt die dort
gespeicherten Objekte.

Die Angabe `local-main` kann entfallen, wenn `default_repository` gesetzt ist:

```bash
./bin/goarchive repository check
```

## 4. Quelldaten untersuchen

Vor der Archivierung können Verteilung, Größe, Formate und mögliche Duplikate
untersucht werden:

```bash
./bin/goarchive inspect stats ./photos ./documents
./bin/goarchive inspect stats ./photos --checksums
./bin/goarchive inspect formats ./photos
./bin/goarchive inventory create ./photos ./documents --output ./inventory.csv
./bin/goarchive inventory create ./photos --type png --min-size 10MiB --duplicates \
  --output ./large-duplicate-pngs.csv
./bin/goarchive inventory compare ./old.csv ./new.csv --output ./inventory-changes.csv
./bin/goarchive modernize policy list
./bin/goarchive modernize scan ./photos
./bin/goarchive modernize scan ./videos --policy-file ./modernize-policy.yaml
```

`--checksums` liest den vollständigen Dateiinhalt und kann bei großen
Datenmengen entsprechend lange dauern. Symlinks werden nur mit
`--follow-symlinks` verfolgt.

In einem interaktiven Terminal zeigt GoArchive beim Scan laufende Eintrags- und
Dateizähler. Formaterkennung und Hashing erscheinen als eigene Statusphasen;
beim Hashing wird die bereits gelesene Datenmenge angezeigt. Der Scanner macht
dafür keinen zusätzlichen Vorab-Durchlauf, weshalb der zunächst unbekannte
Gesamtumfang bewusst als Spinner dargestellt wird.

`inventory create` erzeugt einen zeilenweisen Dateikatalog mit Pfad, Größe,
inhaltsbasiertem Format und Medientyp, SHA-256, Duplikatstatus, Änderungszeit
und Dateimodus. Ohne Pfad und lokale Optionen führt ein Terminal-Wizard durch
Quellen, Filter und CSV-Ziel. Für Skripte stehen unter anderem `--type`,
`--min-size`, `--max-size`, `--duplicates`, `--unique` und `--output` bereit.
Eine vorhandene CSV wird nur mit `--force` ersetzt. Mit
`--duplicate-details` kommen zusätzliche Aufräumspalten und eine rein
empfehlende Keeper-Markierung hinzu; ohne das Flag bleibt der bisherige
CSV-Header unverändert.

`inventory compare` liest zwei solcher CSV-Snapshots und schreibt eine zentrale
Vergleichs-CSV. Hinzugefügte, entfernte, inhaltlich geänderte und anhand der
SHA-256 verschobene Dateien sowie Änderungen an Duplikatgruppen werden über die
Spalte `change` unterschieden.

Der Standardlauf erstellt mit dem Profil `compatible` einen vollständigen
Zielbaum. BMP wird verlustfrei nach PNG, unkomprimiertes Audio nach M4A/AAC und
erkannte Legacy-Videos nach MP4 modernisiert. Bereits passende H.264- und
Audiospuren werden nur umverpackt; sonst wird nach H.264/AAC transkodiert.
Übrige reguläre Dateien werden bytegenau kopiert:

```bash
./bin/goarchive modernize run ./photos --target ./modernized
```

GoArchive behält dabei die Originale, verlangt ein leeres Ziel und legt
Prüfsummen, Konverterparameter und Validierungsergebnisse in
`modernization.json` ab. `--profile archive` erzeugt bewusst große,
dekodierverlustfreie FFV1/FLAC-Master. `--profile balanced` verwendet
HEVC/AAC für bessere Kompression, `--profile compact` AV1/Opus.
`--compression-level 1..9` steuert H.264-, HEVC- und AV1-Videos sowie bei
`compact` die WebP-Konvertierung statischer Bilder; Standard ist `5`. Codec und
Container lassen sich unabhängig vom Profil wählen. Für aktuelle Macs ist
beispielsweise `--video-codec hevc --video-container mp4` geeignet.
Häufig verwendete Einstellungen lassen sich als mehrere benannte Policies in
der `modernize`-Sektion von `.goarchive.yaml` speichern. Ein eigenständiger
Katalog mit verpflichtendem `schema_version: 1` wird über `--policy-file`
geladen:

```yaml
schema_version: 1
default_policy: mac-compatible
policies:
  archive-master:
    extends: archive
  mac-compatible:
    extends: balanced
    compression_level: 7
    video_codec: hevc
    video_container: mp4
    rules:
      wav: flac
  maximum-compression:
    extends: compact
    compression_level: 9
    video_codec: av1
    video_container: mp4
```

```bash
./bin/goarchive modernize policy validate ./modernize-policy.yaml
./bin/goarchive modernize policy list --policy-file ./modernize-policy.yaml
./bin/goarchive modernize policy show mac-compatible \
  --policy-file ./modernize-policy.yaml

./bin/goarchive modernize run ./medien \
  --policy-file ./modernize-policy.yaml \
  --policy mac-compatible \
  --mode suffix
```

`default_policy` gilt ohne Auswahl; `--policy` wechselt auf eine andere
benannte Strategie. Jede Policy erweitert über `extends` genau ein eingebautes
Profil. Flags überschreiben anschließend einzelne Werte. Eine explizite
Policy-Datei ersetzt den Policy-Katalog der normalen Config, damit das Ergebnis
nicht von lokalen persönlichen Defaults abhängt. `policy validate` prüft die
Datei strikt und unabhängig von `.goarchive.yaml`; `list` und `show` machen die
verfügbaren Namen und effektiven Werte vor dem eigentlichen Scan sichtbar.
Mit `--mode suffix` entstehen Kopien wie `video_archive.mp4`;
`--mode replace --yes` ersetzt Quellen erst nach vollständigem Staging und
Validierung. PDF/A
benötigt Ghostscript und ein sRGB-ICC-Profil. Die CLI validiert eine Baseline
selbst; `--strict-pdfa` verlangt zusätzlich veraPDF. Details stehen in der
[Modernisierungsdokumentation](/docs/legacy/modernization).

RTF → ODT/PDF und DOCX → PDF funktionieren direkt im GoArchive-Binary ohne
LibreOffice. Aktuelle Office-Dateien brauchen weiterhin eine explizite Regel:

```bash
./bin/goarchive modernize scan ./dokumente
./bin/goarchive modernize run ./alt.rtf --mode suffix
./bin/goarchive modernize run ./alt.rtf --mode suffix --rule rtf=pdf
./bin/goarchive modernize run ./bericht.docx --mode suffix --rule docx=pdf
```

Für alte DOC/XLS/PPT-Dateien, RTF → DOCX, DOCX → ODT sowie Tabellen- und
Präsentationskonvertierungen nutzt GoArchive weiterhin LibreOffice im
Headless-Modus. Auf macOS kann es mit `brew install --cask libreoffice`
installiert werden:

```bash
./bin/goarchive modernize run ./bericht.docx --mode suffix --rule docx=odt
```

Alle Office-Ausgaben bleiben `review`: Inhaltsformat und Lesbarkeit werden
technisch geprüft, Layout, Schriften, Formeln, Makros, Links und eingebettete
Objekte müssen aber fachlich mit dem Original verglichen werden.

## 5. Archiv erstellen

In einem interaktiven Terminal kann der geführte Ablauf Repository,
Quelldateien oder -verzeichnisse und einen optionalen Archivnamen abfragen:

```bash
./bin/goarchive archive create
```

Der direkte, skriptfähige Aufruf bleibt unverändert:

```bash
./bin/goarchive archive create ./photos ./documents --name first-backup
./bin/goarchive archive list
```

Die Ausgabe von `archive create` enthält die Archiv-ID. Sie wird für Prüfung
und Restore benötigt und ist auch über `archive list` abrufbar. Reguläre
Dateien werden in unabhängige ZIP-Parts gebündelt; Verzeichnisse und Symlinks
werden im Manifest erfasst. Die Quelldaten bleiben unverändert.

GoArchive verhindert unter anderem, dass das Repository selbst als Quelle
archiviert wird oder dass sich mehrere Quellen überlappen und dieselben
Einträge erzeugen.

Bei S3 werden ZIP-Parts zunächst im konfigurierten `working_dir` gespult und
danach hochgeladen. Große Objekte verwenden Multipart-Upload. Nach einem
fehlgeschlagenen Versuch können bereits geprüfte Parts beim erneuten Upload
desselben Object Keys wiederverwendet werden. Plane im Working Directory daher
mindestens Platz für das größte erzeugte ZIP-Part ein.

Ein anderes konfiguriertes Repository wird über das globale Flag ausgewählt:

```bash
./bin/goarchive --repository local-secondary archive create ./photos
```

## 6. Archiv prüfen

Ohne ID bietet das Terminal eine gefilterte Auswahl der vollständigen Archive:

```bash
./bin/goarchive archive verify
```

Alternativ ersetze `<archive-id>` durch die ausgegebene ID:

```bash
./bin/goarchive archive verify <archive-id>
```

Die vollständige Prüfung validiert:

- Manifest und Repository-Layout,
- Größe und SHA-256 aller ZIP-Parts,
- ZIP-Struktur und CRC,
- Größe und SHA-256 aller enthaltenen Dateien.

Für eine schnellere Prüfung ohne Dekomprimierung der einzelnen Dateien:

```bash
./bin/goarchive archive verify <archive-id> --artifacts-only
```

Dieser Modus beweist die Integrität der gespeicherten ZIP-Parts, prüft aber
nicht jede Manifest-Datei separat.

## 7. Wiederherstellen

Der interaktive Ablauf fragt Repository, Archiv, Ziel und Sicherheitsoptionen
ab:

```bash
./bin/goarchive restore
```

Für einen direkten ersten Restore sollte ein neues Zielverzeichnis verwendet
werden:

```bash
./bin/goarchive restore <archive-id> --target ./restored
```

Standardmäßig führt GoArchive zunächst die vollständige Archivprüfung aus,
prüft die Datei-Checksums beim Schreiben erneut und verweigert das
Überschreiben vorhandener Dateien oder Symlinks. Bereits vorhandene Ziele
können bewusst ersetzt werden:

```bash
./bin/goarchive restore <archive-id> --target ./restored --overwrite
```

Mit `--verify=false` wird nur die vollständige Vorprüfung übersprungen. Die
SHA-256-Prüfung jeder tatsächlich geschriebenen Datei bleibt aktiv.

## Häufige Probleme

`no repository selected`
: In der Konfiguration fehlt `default_repository` und es wurde kein
  `--repository <name>` angegeben.

`repository directory ... is not empty`
: Das Ziel von `repository init` enthält bereits Daten. Verwende ein leeres
  Verzeichnis oder konfiguriere einen anderen Pfad.

`... cannot run: missing ...`
: Der Scan hat eine gültige Empfehlung gefunden, aber FFmpeg/ffprobe,
  LibreOffice für eine nicht nativ abgedeckte Office-Konvertierung,
  Ghostscript, bei `--strict-pdfa` veraPDF, ein ICC-Profil oder ein benötigter Encoder fehlt. Mit
  `modernize scan` wird die konkrete Abhängigkeit angezeigt.

`file already exists`
: Der Restore würde einen vorhandenen Pfad ersetzen. Prüfe das Ziel und nutze
  `--overwrite` nur, wenn die Ersetzung beabsichtigt ist.

Weitere Details stehen in der [Konfigurationsdokumentation](/docs/legacy/configuration)
und der [CLI-Referenz](/docs/legacy/cli-reference).
