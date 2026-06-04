# Modernisierung

`modernize plan` untersucht Dateien read-only und schlägt für ausgewählte
Legacy-Formate ein moderneres oder offeneres Zielformat vor. Der Planner ist
eine Entscheidungshilfe: Er konvertiert, verschiebt und löscht keine Dateien.

```bash
goarchive modernize plan ./photos ./documents
```

Die Erkennung verwendet eine breite Magic-Byte- und Strukturprüfung des
Dateiinhalts. Bei ZIP-Containern wertet sie zusätzlich MIME-Metadaten, Office-
Content-Types und charakteristische Paketpfade aus. Eine irreführende
Dateiendung allein löst deshalb keine Modernisierungsempfehlung aus.

In einem interaktiven Terminal werden Traversierung und Formaterkennung als
laufende Statusphasen angezeigt. Weil der Planner den Dateibaum nicht nur für
eine Prozentberechnung doppelt liest, ist der Gesamtumfang dabei zunächst
unbekannt und wird als Spinner mit Zählern dargestellt.

## Ausgabe

Der Bericht enthält:

- `candidates`: Dateien, für deren erkanntes Format eine Policy existiert,
- `skipped`: moderne, unbekannte oder noch nicht abgedeckte Dateien,
- `input_bytes`: Gesamtgröße der Kandidaten,
- eine Gruppierung nach Quellformat, Ziel, Sicherheitsstufe und Profil,
- eine Begründung je Empfehlung.

## Sicherheitsstufen

`lossless-content`
: Der wesentliche Dateiinhalt kann verlustfrei übertragen werden, etwa
  Rasterpixel oder PCM-Audiosamples. Metadaten müssen trotzdem geprüft werden.

`review`
: Struktur, Layout, Metadaten, Codecs, Ebenen oder Verschlüsselung können nicht
  pauschal sicher migriert werden. Vor einem späteren Run sind ein passender
  Konverter und Ergebnisvalidierung erforderlich.

## Eingebaute Policies

| Quelle | Vorgeschlagenes Ziel | Einstufung | Profil |
| --- | --- | --- | --- |
| BMP | PNG | `lossless-content` | `lossless-raster` |
| WAV | FLAC | `lossless-content` | `lossless-audio` |
| RTF | ODT | `review` | `open-document` |
| Microsoft Office (OLE, DOC, XLS, PPT, PUB) | ODF oder OOXML | `review` | `office-open-format` |
| Photoshop | TIFF | `review` | `archival-image` |
| AVI | Matroska | `review` | `archival-video` |
| QuickTime | Matroska | `review` | `archival-video` |
| RAR | ZIP | `review` | `open-archive-container` |

Diese Tabelle ist keine allgemeingültige Aussage, dass jedes Zielformat besser
ist. Beispielsweise können PSD-Ebenen, Office-Makros oder Video-Codecs eine
Migration ungeeignet machen. Die Begründung in der CLI-Ausgabe nennt deshalb
den wichtigsten Prüfpunkt.

## Optionen

Ein Ziel kann für alle bereits von einer Policy erkannten Kandidaten
überschrieben werden:

```bash
goarchive modernize plan ./photos --target-format avif
```

Weicht dieses Ziel von der eingebauten Empfehlung ab, wird die Sicherheitsstufe
automatisch `review`. GoArchive behauptet damit nicht, dass eine möglicherweise
verlustbehaftete Umwandlung inhaltserhaltend sei.

Symlinks werden standardmäßig nur gezählt und nicht verfolgt:

```bash
goarchive modernize plan ./photos --follow-symlinks
```

## Ausführen

Der erste registrierte Konverter überträgt erkannte BMP-Raster verlustfrei nach
PNG:

```bash
goarchive modernize run ./photos --target ./modernized
```

Eine Verzeichnisquelle `./photos` wird unter `./modernized/photos` abgebildet.
Bei einer einzelnen Quelldatei liegt die PNG-Datei direkt im Ziel. Die
Dateiendung ist für die Auswahl nicht maßgeblich; entscheidend ist der erkannte
Dateiinhalt.

Für jede Konvertierung führt GoArchive folgende Prüfungen aus:

1. SHA-256 und Größe der Quelle vor der Konvertierung erfassen,
2. BMP dekodieren und PNG temporär kodieren,
3. das Ergebnis erneut dekodieren sowie Dimensionen und RGBA-Pixel vergleichen,
4. die Quelle erneut hashen, um Änderungen während des Laufs zu erkennen,
5. das Ergebnis atomar veröffentlichen und `modernization.json` zuletzt
   schreiben.

Nach der Inventur zeigt der Run eine bytebasierte Progressbar über alle
Kandidaten sowie den aktuell konvertierten Quellpfad. Innerhalb einer Datei
werden Hashing, Konvertierung, Validierung, erneute Quellprüfung und
Veröffentlichung benannt. Das Veröffentlichen des Provenance-Berichts wird
anschließend als eigene Statusphase dargestellt.

Der Provenance-Bericht enthält Quell- und Zielpfad, Formate, Größen, SHA-256,
Konvertername und -version, Parameter sowie die ausgeführten Prüfungen.
Originale werden nie gelöscht. Bestehende Zieldateien, Symlink-Komponenten im
Ziel und ein Ziel innerhalb oder oberhalb einer Quelle werden abgelehnt. Bei
einem Fehler werden bereits veröffentlichte Ausgaben desselben Laufs entfernt.

`--target-format png` kann explizit angegeben werden. Für andere Ziele ist noch
kein BMP-Konverter registriert; der Run bricht dann vor dem Schreiben ab.

## Noch nicht implementiert

WAV→FLAC sowie die mit `review` eingestuften Dokument-, Archiv- und
Video-Konverter sind noch nicht implementiert. Solche Dateien erscheinen im
Plan, werden von `modernize run` aber übersprungen. Verlustbehaftete oder
strukturverändernde Konvertierungen bleiben deaktiviert.
