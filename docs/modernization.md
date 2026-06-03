# Modernisierungsplanung

`modernize plan` untersucht Dateien read-only und schlägt für ausgewählte
Legacy-Formate ein moderneres oder offeneres Zielformat vor. Der Planner ist
eine Entscheidungshilfe: Er konvertiert, verschiebt und löscht keine Dateien.

```bash
goarchive modernize plan ./photos ./documents
```

Die Erkennung verwendet den Dateiinhalt und bei Containerformaten ausgewählte
interne Merkmale. Eine irreführende Dateiendung allein löst deshalb keine
Modernisierungsempfehlung aus.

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
| OLE Compound | ODF oder OOXML | `review` | `office-open-format` |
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

## Noch nicht implementiert

`modernize run` und konkrete Konverter sind bewusst noch deaktiviert. Die
spätere Ausführung soll in ein separates Ziel schreiben, Originale behalten,
Ein- und Ausgabe prüfen und Konverter, Version, Parameter sowie Checksums als
Provenance dokumentieren.
