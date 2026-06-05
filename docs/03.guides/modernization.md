---
title: "Dateibestände modernisieren"
description: "modernize ist ein vom Archiv-Lifecycle unabhängiger Migrationsworkflow. Er erkennt Formate anhand des Inhalts, analysiert bei Videos die Streams und trennt Planung strikt von tatsächlicher Konvertierung."
---
## Sicher beginnen: erst scannen

```bash
goarchive modernize scan ./altbestand
```

`scan` verändert nichts; `plan` ist ein Alias. Die Ausgabe zeigt zuerst die
effektive Policy mit Basisprofil, Kompressionslevel, Videoziel und Anzahl
eigener Regeln beziehungsweise Ausschlüsse. Danach erscheinen pro Gruppe:

- Kategorie, erkanntes Format und Medientyp,
- erkannte Video-Codecs, wenn `ffprobe` verfügbar ist,
- Zielformat und konkretes Converter-Preset,
- Sicherheitsstufe und Begründung,
- Datei- und Byteanzahl,
- Verfügbarkeit aller Programme und Encoder als `READY`.

Eine Empfehlung bleibt auch dann sichtbar, wenn ein Backend fehlt. `run`
bricht dagegen vor dem Schreiben ab, sobald ein benötigter Converter nicht
bereit ist.

## Profile als Strategie

Ein Profil bündelt Formatziele und Prioritäten. Es ist keine allgemeingültige
Aussage, dass ein Zielformat immer besser ist.

| Profil | Bilder | Audio | Legacy-Video | Priorität |
| --- | --- | --- | --- | --- |
| `compatible` (Standard) | BMP und Legacy-Raster → PNG | WAV/AIFF/AU → AAC in M4A | Stream-Copy oder H.264/AAC in MP4 | kleinere Dateien, breite Wiedergabe |
| `archive` | BMP und Legacy-Raster → PNG | WAV/AIFF/AU → FLAC | FFV1/FLAC in MKV | Erhaltung vor Größe |
| `balanced` | BMP und Legacy-Raster → PNG | WAV/AIFF/AU → AAC in M4A | Stream-Copy oder HEVC/AAC in MP4 | bessere Kompression bei guter Geräteunterstützung |
| `compact` | statische BMP/PNG/JPEG/TIFF und Legacy-Raster → WebP | WAV/AIFF/AU → AAC in M4A | AV1/Opus in WebM | einstellbare moderne Kompression |

Alle Profile migrieren nicht PDF/A-gekennzeichnete PDFs und PostScript nach
PDF/A-2b. `compatible`, `balanced` und `compact` sind bei Audio und Video
verlustbehaftet, sofern kein Stream-Copy möglich ist. Bei Bildern ist nur
`compact` verlustbehaftet.

Ein bereits verlustbehaftetes Signal wird durch FLAC oder FFV1 nicht wieder zum
Original. `decoded-lossless` bedeutet nur, dass ab dem dekodierten Signal kein
weiterer Verlust beabsichtigt ist.

`archive` ist bewusst kein Kompressionsprofil: FFV1 kann ein bereits
komprimiertes MOV um ein Vielfaches vergrößern. MKV/FFV1 ist außerdem kein
allgemeines Finder-/QuickTime-Wiedergabeformat. Für normale Massenbestände ist
`compatible` der konservative Standard.

```bash
goarchive modernize scan ./videos --profile archive
goarchive modernize scan ./videos --profile balanced
goarchive modernize scan ./videos --profile compact
```

## Video-Codec und Container wählen

Ohne Override gelten die Profildefaults. `--video-codec` und
`--video-container` ändern nur Videos; Bild-, Audio-, PDF- und Dokumentregeln
bleiben aus dem Profil erhalten.

| Codec | Container | Audio | Einordnung |
| --- | --- | --- | --- |
| `h264` | `mp4` | AAC | breiteste Kompatibilität; Default von `compatible` |
| `hevc` | `mp4` | AAC | bessere Kompression, `hvc1` für Finder/QuickTime; Default von `balanced` |
| `av1` | `webm` | Opus | offene Hochkompressionskombination; Default von `compact` |
| `av1` | `mp4` | AAC | AV1 in MP4, aber geringere Geräteunterstützung |
| `ffv1` | `mkv` | FLAC | dekodierverlustfreies Master; Default von `archive` |

Wird nur ein Codec angegeben, wählt GoArchive seinen Standardcontainer:
H.264/HEVC → MP4, AV1 → WebM, FFV1 → MKV. WebM ist nur mit AV1 und MKV derzeit
nur mit FFV1 freigegeben.

Für aktuelle Macs ist HEVC in MP4 eine typische platzsparende Wahl; Apple
dokumentiert [HEVC-Unterstützung ab macOS High Sierra](https://support.apple.com/en-us/116944).
AV1 in MP4 kann auf älteren Geräten oder in Drittsoftware nicht abspielbar sein.

```bash
goarchive modernize run ./videos \
  --video-codec hevc \
  --video-container mp4 \
  --compression-level 7 \
  --mode suffix
```

Ohne expliziten Kompressionslevel kopiert GoArchive bereits passende
MP4-Streams nach Möglichkeit verlustfrei. Ein ausdrücklich gesetzter Level
fordert Neukodierung an und macht deshalb auch bereits moderne Videos zu
Kandidaten.

## Kompressionslevel 1 bis 9

Der Level steuert verlustbehaftete H.264-, HEVC- und AV1-Videos sowie bei
`compact` statische WebP-Bilder. Standard ist `5`. Ein höherer Wert erzeugt in
der Regel kleinere Dateien, entfernt aber mehr Bildinformation und nutzt ab
Level 6 langsamere H.264-/HEVC-Presets. Die Audio-Bitrate bleibt profilfest.

| Level | WebP-Qualität | H.264 CRF | HEVC CRF | AV1 CRF | SVT-AV1-Preset |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 95 | 16 | 18 | 18 | 8 |
| 2 | 90 | 18 | 20 | 21 | 8 |
| 3 | 85 | 20 | 22 | 24 | 7 |
| 4 | 80 | 21 | 24 | 27 | 7 |
| 5 | 75 | 22 | 27 | 30 | 6 |
| 6 | 68 | 25 | 30 | 34 | 6 |
| 7 | 60 | 28 | 33 | 38 | 5 |
| 8 | 50 | 32 | 37 | 43 | 5 |
| 9 | 40 | 36 | 41 | 48 | 4 |

CRF garantiert keine Dateigröße. GoArchive misst die echte Ausgabe und
veröffentlicht ein verlustbehaftetes Bild oder Video nur, wenn es kleiner als
die Quelle ist.

```bash
goarchive modernize scan ./medien --profile compact --compression-level 7
goarchive modernize run ./medien \
  --profile compact \
  --compression-level 7 \
  --mode suffix
```

GIF-Animationen, PSD-Ebenendateien und vorhandene WebP-Dateien fallen nicht
unter die automatische Bildregel. Bildtranskodierung kann Metadaten und
Farbprofile verlieren; bewahre Originale zunächst per `suffix` oder
`directory` auf.

## Eingebaute Regeln und Sicherheitsstufen

| Quelle | Ziel | Umsetzung und Einordnung |
| --- | --- | --- |
| BMP | PNG; in `compact` WebP | PNG intern mit exaktem RGBA-Vergleich; WebP nach FFmpeg-Dekodierung intern kodiert |
| PNG, JPEG, TIFF | nur in `compact` nach WebP | verlustbehaftet, nur statisch |
| TGA 2.0, PCX, SGI, Sun Raster, XPM, PBM/PGM/PPM | PNG | FFmpeg |
| WAV, AIFF, AU | FLAC oder M4A/AAC | FFmpeg, profilabhängig |
| WMA | FLAC oder M4A/AAC | FFmpeg; vorhandener Verlust bleibt |
| AVI, MOV, WMV/ASF, FLV, MPEG, 3GP, RealMedia und Legacy-Codecs | MP4/H.264, MP4/HEVC, MP4/AV1, WebM/AV1 oder MKV/FFV1 | FFmpeg/ffprobe |
| PDF ohne PDF/A-Kennung, PostScript | PDF/A-2b | Ghostscript, optional veraPDF |
| RTF | ODT; per Regel PDF | Pure Go, immer `review` |
| DOC, XLS, PPT | DOCX, XLSX, PPTX oder explizite Ziele | LibreOffice, immer `review` |
| DOCX | per Regel PDF oder ODT | PDF nativ, ODT mit LibreOffice, immer `review` |
| ODT, XLSX/ODS, PPTX/ODP und Template-/Makrovarianten | per Regel ODF, OOXML oder PDF | LibreOffice, immer `review` |
| PSD | manuelle Ebenen-/Master-Strategie | nur Empfehlung |
| PUB, mehrdeutiges OLE, Lotus 1-2-3 | anwendungsspezifisches offenes Ziel | nur Empfehlung |
| RAR | bewusstes Repacking | nur Empfehlung |
| Flash, MOBI, EOT | anwendungs-/medienspezifisches Ziel | nur Empfehlung |

Aktuelle, nicht betroffene Formate werden als `current` gezählt. Nicht sicher
erkannte Inhalte erscheinen als `unknown`; eine Dateiendung allein löst keine
Konvertierung aus.

Ein MOV mit H.264 und MP4-kompatiblen Audiospuren wird unter `compatible`
verlustfrei umverpackt. `balanced` kann auch HEVC übernehmen und setzt den
`hvc1`-Tag. Andernfalls wird transkodiert. Unter `compatible`, `balanced` und
`compact` wird eine Videoausgabe nur veröffentlicht, wenn sie kleiner ist.

Die in der Scan-Ausgabe verwendeten Sicherheitsstufen bedeuten:

| Stufe | Bedeutung |
| --- | --- |
| `lossless` | Ausgabe wird gegen denselben Inhalt beziehungsweise exakte Pixel validiert |
| `decoded-lossless` | ab dem dekodierten Signal ist kein weiterer Verlust beabsichtigt; frühere Verluste bleiben |
| `lossy` | Ausgabe verwirft bewusst Information und benötigt Stichproben |
| `review` | Zielformat ist technisch validiert, semantische/visuelle Prüfung bleibt erforderlich |

Rein beratende Empfehlungen ohne Converter erscheinen ebenfalls, sind aber
nicht als automatisch ausführbare Migration freigegeben.

## Abhängigkeiten und Backends

### FFmpeg und Encoder

BMP → PNG benötigt kein externes Programm. Für Medien sind `ffmpeg` und
`ffprobe` im `PATH` erforderlich. GoArchive prüft außerdem die konkrete
Encoderkombination:

- FLAC und AAC für Audio,
- FFV1 und FLAC für `archive`,
- `libx264` und AAC für `compatible`,
- `libx265` und AAC für `balanced`,
- `libsvtav1` und `libopus` für `compact`,
- `libsvtav1` und AAC für AV1 in MP4,
- PNG-Encoding für zusätzliche Legacy-Raster.

Für `compact`-Bilder dekodiert FFmpeg einschließlich Orientierung; das
WebP-Encoding stammt aus der eingebetteten CGo-freien Bibliothek
[`gen2brain/webp`](https://github.com/gen2brain/webp).

### Native Office-Konverter

RTF → ODT/PDF und DOCX → PDF sind im Binary enthalten. Der RTF-Pfad nutzt
[`go-rtf/rtf`](https://github.com/go-rtf/rtf), das neutrale
[`go-richdoc/richdoc`](https://github.com/go-richdoc/richdoc)-Modell und für
ODT [`go-odf/odf`](https://github.com/go-odf/odf). DOCX/PDF nutzt
[`docx2pdf-go`](https://github.com/bobyeoh/docx2pdf-go). Diese Pfade sind Pure
Go und werden statisch gebaut.

Der RTF-Pfad deckt Text, Unicode, Absätze, Überschriften, Listen,
Hervorhebungen, Links, einfache Fußnoten und Lesezeichen ab. Farben, exotische
Kontrollwörter, komplexe Tabellen, frei positioniertes Layout sowie
eingebettete Bilder oder OLE-Objekte sind nicht vollständig abbildbar. Auch der
DOCX-Renderer deckt WordprocessingML nicht vollständig ab. Deshalb bleibt die
Sicherheitsstufe `review`.

### LibreOffice

LibreOffice wird für alte DOC/XLS/PPT-Dateien, RTF → DOCX, DOCX → ODT und
nicht native Writer-/Calc-/Impress-Ziele benötigt. GoArchive sucht `soffice`
und `libreoffice` im `PATH` und auf macOS zusätzlich unter
`/Applications/LibreOffice.app`.

```bash
brew install --cask libreoffice
"/Applications/LibreOffice.app/Contents/MacOS/soffice" --version
```

Jeder Aufruf läuft mit eigenem temporären Bereich und isoliertem
LibreOffice-Benutzerprofil. Eine laufende Desktop-Instanz und persönliche
Erweiterungen beeinflussen den Batch-Lauf dadurch nicht. Die Exportfilter
folgen der offiziellen
[LibreOffice-Filtertabelle](https://help.libreoffice.org/latest/en-US/text/shared/guide/convertfilters.html).

GoArchive fordert genau eine nicht leere Ausgabe und prüft deren erkanntes
Format. Das beweist keine semantische Gleichheit: Schriften, Layout, Formeln,
Makros, externe Links und eingebettete Objekte müssen am Original geprüft
werden.

### Ghostscript und PDF/A

PDF/A benötigt `gs` und ein sRGB-ICC-Profil. GoArchive sucht übliche
Installationsorte oder verwendet einen expliziten Pfad:

```bash
goarchive modernize scan ./documents \
  --pdfa-icc-profile /path/to/srgb.icc
```

Die Standardvalidierung dekodiert die Ausgabe mit Ghostscript und prüft intern
PDF/A-2b-Kennung, Output Intent und fehlende Verschlüsselung. Ist veraPDF
installiert, wird es zusätzlich mit Profil `2b` verwendet.

| Modus | Wenn veraPDF fehlt | Prüfung |
| --- | --- | --- |
| Standard | Konvertierung bleibt ausführbar | Ghostscript-Dekodierung und interne Baseline |
| veraPDF vorhanden | automatische Zusatzprüfung | Baseline plus veraPDF `2b` |
| `--strict-pdfa` | `READY=no`, Run bricht vor Schreiben ab | veraPDF ist verpflichtend |

```bash
brew install ghostscript
brew install verapdf
gs --version
verapdf --version

goarchive modernize run ./document.pdf --mode suffix --strict-pdfa
```

Andere Plattformen beschreibt die
[veraPDF-Installation](https://docs.verapdf.org/install/); `verapdf` oder
`verapdf.bat` muss im `PATH` liegen. Die
[CLI-Dokumentation](https://docs.verapdf.org/cli/terminal/) enthält die
plattformabhängigen Aufrufe.

Ghostscript bleibt die eigentliche Konvertierungs- und Rendering-Engine. Eine
PDF/A-Kennung und ein ICC-Profil allein reichen nicht: Schriften, Farbräume,
Transparenz, JavaScript, Formulare und externe Inhalte müssen regelkonform
umgebaut oder abgelehnt werden. `pdfcpu` führt PDF/A weiterhin als
[offenen Funktionsbereich](https://github.com/pdfcpu/pdfcpu/issues/832);
UniPDF ist [lizenzpflichtig](https://github.com/unidoc/unipdf) und sein
dokumentierter Applier zielt auf PDF/A-1b. Ein eingebettetes Ghostscript würde
große plattformspezifische Pakete und eine bewusste AGPL-/kommerzielle
Lizenzentscheidung erfordern; siehe
[Ghostscript-FAQ](https://ghostscript.com/faq/index.html). Deshalb bleibt es
ein austauschbares externes Backend.

## Eigene Regeln und Policies

Einmalige Abweichungen werden als `source=target` gesetzt. Die Quelle ist das
erkannte Inhaltsformat:

```bash
goarchive modernize scan ./bestand \
  --rule wav=m4a \
  --rule avi=webm \
  --exclude-format pdf
```

Beispiele für Dokumente:

```bash
goarchive modernize run ./legacy.rtf --mode suffix
goarchive modernize run ./legacy.rtf --mode suffix --rule rtf=pdf
goarchive modernize run ./bericht.docx --mode suffix --rule docx=pdf
goarchive modernize run ./bericht.docx --mode suffix --rule docx=odt
goarchive modernize run ./tabellen --mode suffix --rule xlsx=ods
goarchive modernize run ./folien --mode suffix --rule pptx=pdf
```

Wiederkehrende Entscheidungen gehören als benannte Policy in
`.goarchive.yaml` oder eine portable `--policy-file`. Eine Policy kann nur
registrierte Converter auswählen und keine freien Prozessargumente oder
destruktiven Laufparameter enthalten. Das vollständige Schema steht in der
[Modernize-Policy-Referenz](/docs/reference/modernize-policy).

Die Auflösung von hoher zu niedriger Priorität:

1. explizite Flags,
2. mit `--policy` gewählte Policy,
3. `default_policy`,
4. mit `extends` gewähltes eingebautes Profil.

Eine `--policy-file` ersetzt den Config-Katalog vollständig. Das verhindert,
dass portable Projektregeln unbemerkt von persönlichen Defaults abhängen.

## Ausgabemodus `directory`: vollständiger Zielbaum

```bash
goarchive modernize run ./altbestand \
  --mode directory \
  --target ./modernisiert
```

Dies ist der Standardmodus. Das Ziel muss leer sein und darf keine Quelle
überlappen. Kandidaten werden konvertiert, andere reguläre Dateien bytegenau
kopiert. Mehrere Quellen erhalten ihren Basisnamen als oberste Ebene.

Alle Zielpfade werden vorab auf Kollisionen geprüft. Würden beispielsweise
`bild.bmp` → `bild.png` und eine vorhandene unveränderte `bild.png` denselben
Zielpfad beanspruchen, bricht der Lauf vor dem Staging ab.

## Ausgabemodus `suffix`: Kopien neben Originalen

```bash
goarchive modernize run ./altbestand \
  --mode suffix \
  --suffix _archive
```

Nur ausführbare Kandidaten erhalten Dateien wie `scan_archive.png`,
`audio_archive.m4a` oder `video_archive.mp4`. Originale und nicht betroffene
Dateien bleiben unverändert. Dieser Modus eignet sich für Sichtprüfung und
stufenweise Migration.

## Ausgabemodus `replace`: Quellen ersetzen

```bash
goarchive modernize run ./altbestand --mode replace --yes
```

`in-place` und `inplace` sind Aliase. Das Zielformat bestimmt die neue Endung;
`video.avi` wird beispielsweise zu `video.mp4`. PDF → PDF/A behält denselben
Pfad. Ohne `--yes` ist der Modus nicht ausführbar.

::caution
Quellen werden erst nach erfolgreichem Staging und Validierung ersetzt. Trotz
Rollback-Mechanismus sollte dieser Modus erst nach Scan, Testlauf und Backup
verwendet werden.
::

## Transaktion und Validierung

Ein Run folgt einer festen Reihenfolge:

1. Kandidaten, Abhängigkeiten, Zielpfade, Kollisionen und vorhandene Ziele
   vollständig prüfen.
2. SHA-256 und Größe jeder Quelle erfassen.
3. Konvertierungen und Kopien als temporäre Dateien neben dem Ziel erzeugen.
4. Jede Ausgabe formatabhängig validieren.
5. Quellen unmittelbar vor dem Commit erneut hashen.
6. Ergebnisse ohne Überschreiben veröffentlichen.
7. `modernization.json` zuletzt veröffentlichen.

Validierungen umfassen:

- exakten RGBA-Pixelvergleich für BMP → PNG,
- erwartete Codecs via `ffprobe` und vollständige Dekodierung via FFmpeg,
- echten Größenvergleich bei größenorientierter lossy-Konvertierung,
- Ghostscript-Dekodierung, interne PDF/A-Baseline und optional veraPDF,
- reguläre, nicht leere, inhaltsbasiert korrekt erkannte Office-Ausgaben,
- erneutes Parsen von ODT in das neutrale Dokumentmodell.

Die Ghostscript-Kompatibilitätspolitik bricht bei nicht abbildbaren
PDF/A-Eigenschaften ab, statt sie still zu übernehmen oder zu entfernen.

Im `replace`-Commit werden Originale zunächst im selben Verzeichnis auf
temporäre Backupnamen verschoben. Schlägt eine Veröffentlichung oder der
Bericht fehl, werden bereits ersetzte Dateien zurückgerollt. Backups werden
erst nach dem Gesamtcommit entfernt.

## Provenance-Bericht

Der JSON-Bericht verwendet Schema 3 und enthält:

- Schema, Tool-Version, Profil und Modus,
- Policy-Name, Basisprofil und alle effektiv aufgelösten Werte,
- Regeln, Ausschlüsse, ICC-Pfad und Strict-PDF/A-Modus,
- Quellen und Statistiken,
- Operation `convert` oder `copy`,
- absolute Quell- und Zielpfade,
- Quell- und Zielformat,
- SHA-256 und Größe beider Dateien,
- Converter, Parameter und Validierungsschritte.

Im `directory`-Modus liegt er als `modernization.json` im Ziel. `suffix` und
`replace` legen standardmäßig einen Zeitstempelbericht neben der ersten Quelle
an. `--report <pfad>` setzt einen expliziten Ort.

## Wichtige Grenzen

- Technische Lesbarkeit beweist keine semantische oder ästhetische Gleichheit.
  Lossy-Ergebnisse benötigen Stichproben.
- Office-Ausgaben können Layout, Seitenumbrüche, Schriften, Formeln, Makros,
  Links und eingebettete Objekte verändern oder verlieren. Sie bleiben immer
  `review`.
- PDF/A-Erzeugung schreibt ein neues PDF. Signaturen, interaktive Funktionen,
  Kommentare oder nicht sichtbare Strukturen können unbrauchbar werden oder
  die Konvertierung stoppen.
- Die interne PDF/A-Baseline ist keine ISO-Zertifizierung. Dafür veraPDF mit
  `--strict-pdfa` verwenden.
- `directory` spiegelt reguläre Dateien. Nicht verfolgte Symlinks,
  Spezialdateien und leere Verzeichnisse werden nicht veröffentlicht.
- Modus und Änderungszeit werden übernommen; ACLs und Extended Attributes sind
  nicht Teil der Migration.
- Ein beratender Kandidat ohne registrierten Converter wird im
  Verzeichnismodus unverändert kopiert und in `suffix`/`replace` übersprungen.
- Repository-weite Deduplizierung, Verschlüsselung und automatische Retention
  sind kein Bestandteil dieses Workflows.
