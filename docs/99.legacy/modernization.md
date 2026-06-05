---
title: "Legacy: Dateibestände modernisieren"
description: "Archivierte Fassung des früheren GoArchive-Leitfadens zu Profilen, Policies, Konvertern, Validierung und Provenance."
---

`modernize` ist ein eigenständiger Migrationsworkflow. Er erkennt Formate anhand
des Inhalts, untersucht bei Videos zusätzlich die enthaltenen Codecs und trennt
eine unverbindliche Empfehlung strikt von der tatsächlichen Konvertierung.

```bash
goarchive modernize scan ./altbestand
```

Der Scan verändert nichts. In der ersten Zeile zeigt er außerdem die wirksam
aufgelöste Policy mit Profil, Kompressionslevel, Videoziel sowie der Anzahl
eigener Regeln und Ausschlüsse. Danach weist er je Formatgruppe aus:

- Kategorie, erkanntes Format und Medientyp,
- erkannte Video-Codecs, sofern `ffprobe` verfügbar ist,
- Zielformat und konkretes Konvertierungs-Preset,
- Sicherheitsstufe und Begründung,
- betroffene Dateien und Datenmenge,
- ob alle benötigten Programme und Encoder installiert sind.

`plan` bleibt ein Alias für `scan`.

## Profile

Das Profil ist eine zusammenhängende Strategie, keine pauschale Aussage, dass
ein Format immer „besser“ ist.

| Profil | Bilder | Audio | Legacy-Video | Ziel |
| --- | --- | --- | --- | --- |
| `compatible` (Standard) | BMP/Legacy-Raster → PNG | WAV/AIFF/AU → AAC in M4A | Stream-Copy oder H.264/AVC + AAC in MP4 | kleinere Dateien und möglichst breite Wiedergabe |
| `archive` | BMP/Legacy-Raster → PNG | WAV/AIFF/AU → FLAC | FFV1 + FLAC in Matroska | Erhaltung vor Dateigröße |
| `balanced` | BMP/Legacy-Raster → PNG | WAV/AIFF/AU → AAC in M4A | Stream-Copy oder HEVC/H.265 + AAC in MP4 | bessere Kompression bei weiterhin guter Geräteunterstützung |
| `compact` | BMP, PNG, JPEG, TIFF und Legacy-Raster → WebP | WAV/AIFF/AU → AAC in M4A | AV1 + Opus in WebM | einstellbare, moderne Kompression |

Alle Profile verwenden PDF → PDF/A-2b. `compatible`, `balanced` und `compact`
sind für Audio und Video ausdrücklich verlustbehaftet, sofern
kein Stream-Copy möglich ist. Für Bilder arbeitet nur `compact`
verlustbehaftet; die übrigen Profile behalten BMP und Legacy-Raster als PNG.
Ein bereits
verlustbehaftetes Signal wird durch eine spätere FLAC- oder FFV1-Kodierung nicht
wieder zum Original; `decoded-lossless` bedeutet nur, dass ab dem dekodierten
Signal kein weiterer Verlust beabsichtigt ist.

Das Profil `archive` ist absichtlich kein Kompressionsprofil: FFV1 speichert
dekodierte Frames verlustfrei und kann deshalb um ein Vielfaches größer als ein
bereits komprimiertes MOV werden. Matroska/FFV1 ist außerdem kein allgemeines
Finder-/QuickTime-Wiedergabeformat. Es bleibt vollständig erhalten, wird aber
nur bewusst mit `--profile archive` ausgewählt. Für normale Massenbestände ist
`compatible` der Standard.

```bash
goarchive modernize scan ./videos --profile compact
```

### Video-Codec und Container manuell wählen

Ohne Video-Flags gelten weiterhin exakt die Profildefaults aus der Tabelle.
`--video-codec` und `--video-container` überschreiben nur das Videoziel; Bild-,
Audio- und Dokumentregeln des Profils bleiben erhalten.

| Codec | Container | Audio | Einordnung |
| --- | --- | --- | --- |
| `h264` | `mp4` | AAC | breiteste Wiedergabekompatibilität; Default von `compatible` |
| `hevc` | `mp4` | AAC | bessere Kompression und mit `hvc1` für Finder/QuickTime; Default von `balanced` |
| `av1` | `webm` | Opus | offene Hochkompressionskombination; Default von `compact` |
| `av1` | `mp4` | AAC | AV1-Kompression im MP4-Container, aber geringere Geräteunterstützung |
| `ffv1` | `mkv` | FLAC | dekodierverlustfreies Archivmaster; Default von `archive` |

Für auf aktuellen Macs möglichst direkt abspielbare, kleinere Dateien ist
HEVC in MP4 die empfohlene manuelle Kombination. Apple dokumentiert die native
[HEVC-Unterstützung ab macOS High Sierra](https://support.apple.com/en-us/116944).
AV1 in MP4 ist technisch unterstützt, kann aber besonders auf älteren Macs,
Fernsehern und Drittprogrammen nicht abspielbar sein.

```bash
goarchive modernize run ./videos \
  --video-codec hevc \
  --video-container mp4 \
  --compression-level 7 \
  --mode suffix

goarchive modernize run ./videos \
  --video-codec av1 \
  --video-container mp4 \
  --compression-level 7 \
  --mode suffix
```

Kürzer sind dieselben Profildefaults beispielsweise als
`--profile balanced --compression-level 7` für HEVC/MP4 oder als
`--profile compact --video-container mp4 --compression-level 7` für AV1/MP4.

Wird nur ein Codec angegeben, wählt GoArchive dessen Standardcontainer:
H.264/HEVC → MP4, AV1 → WebM und FFV1 → MKV. Ein expliziter Container wird mit
dem Profilcodec kombiniert, sofern die Kombination unterstützt wird. WebM ist
nur mit AV1, MKV derzeit nur mit FFV1 freigegeben.

Ohne expliziten Kompressionslevel werden bereits passende MP4-Streams nach
Möglichkeit verlustfrei kopiert. Ein ausdrücklich gesetzter Level bedeutet
hingegen, dass eine Neukodierung gewünscht ist; dadurch werden auch bereits
moderne Videos als Kandidaten betrachtet.

### Kompressionsstärke für Videos und `compact`-Bilder

Mit `--compression-level 1..9` wird die verlustbehaftete Kompression von H.264-,
HEVC- und AV1-Videos gesteuert. Beim Profil `compact` gilt derselbe Level auch
für statische WebP-Bilder. Standard ist `5`; ein höherer Wert erzeugt in der
Regel kleinere Dateien, verwirft aber mehr Bildinformation und verwendet ab
Level 6 gründlichere, langsamere H.264-/HEVC-Presets. Audio bleibt bei AAC
beziehungsweise Opus mit dem profilfesten Bitratenziel.

```bash
goarchive modernize scan ./medien --profile compact --compression-level 7
goarchive modernize run ./medien \
  --profile compact \
  --compression-level 7 \
  --mode suffix
```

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

CRF ist qualitätsorientiert und garantiert keine exakte Dateigröße. Deshalb
prüft GoArchive zusätzlich die reale Ausgabegröße und veröffentlicht ein
verlustbehaftetes Bild oder Video nur, wenn es kleiner als die Quelle ist.
Animationen wie GIF, Ebenendateien wie PSD und bereits vorhandene WebP-Dateien
werden von dieser automatischen Bildregel bewusst nicht erfasst. Metadaten und
Farbprofile können bei der Bildtranskodierung entfallen; die Originale sollten
deshalb im `suffix`- oder `directory`-Modus aufbewahrt werden.

## Eingebaute Regeln

| Quelle | Standardziel | Status |
| --- | --- | --- |
| BMP | PNG mit exaktem RGBA-Pixelvergleich; in `compact` WebP | PNG intern; WebP mit FFmpeg-Dekodierung und internem Encoder |
| PNG, JPEG, TIFF | nur in `compact`: verlustbehaftetes WebP | ausführbar mit FFmpeg-Dekodierung und internem WebP-Encoder |
| TGA 2.0, PCX, SGI, Sun Raster, XPM, PBM/PGM/PPM | PNG | ausführbar mit FFmpeg |
| WAV, AIFF, AU | FLAC oder M4A/AAC je Profil | ausführbar mit FFmpeg |
| WMA | FLAC oder M4A/AAC je Profil | ausführbar, aber vorhandener Verlust bleibt |
| AVI, MOV, WMV/ASF, FLV, MPEG, 3GP, RealMedia und erkannte Legacy-Codecs | MP4/H.264, MP4/HEVC, MP4/AV1, WebM/AV1 oder MKV/FFV1 | ausführbar mit FFmpeg |
| Nicht als PDF/A gekennzeichnetes PDF, PostScript | PDF/A-2b | ausführbar mit Ghostscript; veraPDF ist optional |
| RTF | ODT; per Regel auch PDF | Pure Go ohne externe Installation, immer `review` |
| DOC, XLS, PPT | DOCX, XLSX, PPTX | ausführbar mit LibreOffice, immer `review` |
| DOCX | per Regel nach PDF oder ODT | PDF nativ; ODT mit LibreOffice, immer `review` |
| ODT, XLSX/ODS, PPTX/ODP und jeweilige Template-/Makrovarianten | per Regel nach ODF, OOXML oder PDF | ausführbar mit LibreOffice, immer `review` |
| PSD | manuelle Ebenen-/Master-Strategie | nur Empfehlung |
| PUB, mehrdeutige OLE-Dateien, Lotus 1-2-3 | anwendungsspezifisches offenes Ziel | nur Empfehlung |
| RAR | bewusstes Repacking in ein offenes Archivformat | nur Empfehlung |
| Flash, MOBI, EOT | medien-/anwendungsspezifisches modernes Ziel | nur Empfehlung |

Moderne beziehungsweise nicht von einer Modernisierungsregel betroffene
Formate werden als `current` gezählt. Inhaltlich nicht identifizierbare Dateien
erscheinen separat als `unknown`; GoArchive leitet für sie bewusst keine
Konvertierung aus der Dateiendung ab.
Enthält ein MOV bereits H.264 und nur MP4-kompatible Audiospuren, kopiert
`compatible` die Streams unverändert nach MP4. `balanced` kann zusätzlich HEVC
unverändert übernehmen und setzt dafür den weit verbreiteten `hvc1`-Tag. Ist
kein Stream-Copy möglich, transkodiert `compatible` nach H.264/AAC und
`balanced` nach HEVC/AAC. Bei `compatible`, `balanced` und `compact` wird ein
Videoergebnis nur veröffentlicht, wenn es tatsächlich kleiner als die Quelle
ist.

Eine PDF/A-Kennzeichnung wird beim Scan erkannt. Neu erzeugte Dateien werden
immer vollständig durch Ghostscript dekodiert und innerhalb der CLI auf
PDF/A-2b-Identifikation, Output Intent und fehlende Verschlüsselung geprüft.
Ist veraPDF installiert, läuft zusätzlich dessen formale Prüfung. Mit
`--strict-pdfa` wird diese formale Prüfung verpflichtend.

## Voraussetzungen

BMP → PNG benötigt kein externes Programm. Für Medienkonvertierung müssen
`ffmpeg` und `ffprobe` im `PATH` liegen. GoArchive prüft zusätzlich den jeweils
benötigten Encoder:

- FLAC und AAC für Audio,
- FFV1 + FLAC für `archive`,
- `libx264` + AAC für `compatible`,
- `libx265` + AAC für `balanced`,
- `libsvtav1` + `libopus` für `compact`,
- `libsvtav1` + AAC für AV1 in MP4,
- PNG für zusätzliche Legacy-Bildformate.

Für `compact`-Bilder dekodiert FFmpeg die Quelle und wendet dabei unter anderem
Bildorientierung an. Die WebP-Kodierung selbst kommt aus der eingebetteten,
[CGo-freien Go-Bibliothek `gen2brain/webp`](https://github.com/gen2brain/webp);
eine separate WebP-Installation ist nicht nötig.

RTF → ODT/PDF und DOCX → PDF sind in das GoArchive-Binary eingebettet und
benötigen weder LibreOffice noch ein anderes installiertes Office-Paket. Für
RTF wird der Inhalt mit [`go-rtf/rtf`](https://github.com/go-rtf/rtf) in das
neutrale [`go-richdoc/richdoc`](https://github.com/go-richdoc/richdoc)-Modell
geparst. [`go-odf/odf`](https://github.com/go-odf/odf) schreibt daraus ODT;
[`docx2pdf-go`](https://github.com/bobyeoh/docx2pdf-go) rendert die unterstützte
Dokumentstruktur als PDF. Die Abhängigkeiten sind Pure Go und werden statisch
mit GoArchive gebaut.

Der native RTF-Pfad deckt unter anderem Text, Unicode, Absätze,
Überschriften, Listen, Hervorhebungen, Links, einfache Fußnoten und Lesezeichen
ab. RTF-Farben, exotische Kontrollwörter, komplexe Tabellen, frei
positioniertes Layout und eingebettete Bilder oder OLE-Objekte sind nicht
vollständig abbildbar. Der native DOCX-Renderer deckt einen großen, aber nicht
vollständigen Teil von WordprocessingML ab. Deshalb tragen diese Ausgaben
weiterhin `review`; für besonders komplexe oder beweisrelevante Dokumente
sollten Original und Ausgabe visuell verglichen werden.

Die übrigen Office-Konvertierungen benötigen LibreOffice. Dazu zählen alte
DOC/XLS/PPT-Dateien, RTF → DOCX, DOCX → ODT sowie Calc- und Impress-Ziele.
GoArchive sucht `soffice` und `libreoffice` im `PATH`; auf macOS wird zusätzlich
eine reguläre Installation unter `/Applications/LibreOffice.app` erkannt. Jeder
Aufruf verwendet einen eigenen temporären Arbeitsbereich und ein isoliertes
LibreOffice-Benutzerprofil, damit eine laufende Desktop-Instanz und persönliche
Erweiterungen oder Einstellungen nicht in den Batch-Lauf hineinwirken. Auf
macOS ist die Installation beispielsweise möglich mit:

```bash
brew install --cask libreoffice
"/Applications/LibreOffice.app/Contents/MacOS/soffice" --version
```

Die offiziellen Namen der verwendeten Writer-, Calc- und Impress-Exportfilter
stammen aus der
[LibreOffice-Filtertabelle](https://help.libreoffice.org/latest/en-US/text/shared/guide/convertfilters.html).
GoArchive prüft automatisch, dass genau eine nicht leere Ausgabe entstand und
dass deren inhaltsbasiert erkanntes Format dem Ziel entspricht. Diese
technischen Prüfungen beweisen jedoch keine semantische Gleichheit: Ersetzte
Schriften, verschobenes Layout, externe Links, Formeln, Makros und eingebettete
Objekte müssen weiterhin am Original kontrolliert werden.

PDF/A benötigt `gs` (Ghostscript) und ein sRGB-ICC-Profil. GoArchive führt die
Erzeugung und Baseline-Validierung selbst im CLI-Workflow aus; ein separater
veraPDF-Aufruf durch den Benutzer ist nicht nötig. GoArchive sucht übliche
Ghostscript-Installationen und deren Profile automatisch; ein Profil kann
explizit angegeben werden:

```bash
goarchive modernize scan ./documents \
  --pdfa-icc-profile /path/to/srgb.icc
```

### veraPDF: optionale vollständige Prüfung

Die Standardprüfung und die strenge Prüfung unterscheiden sich bewusst:

| Modus | veraPDF fehlt | Prüfung |
| --- | --- | --- |
| Standard | Konvertierung bleibt ausführbar | Ghostscript-Dekodierung plus integrierte PDF/A-2b-Baseline |
| veraPDF installiert | wird automatisch verwendet | Baseline plus veraPDF-Profil `2b` |
| `--strict-pdfa` | Scan meldet `READY=no`, Run bricht vor dem Schreiben ab | veraPDF-Profil `2b` ist verpflichtend |

Auf macOS können beide Programme über Homebrew installiert werden:

```bash
brew install ghostscript
brew install verapdf
gs --version
verapdf --version
```

Für Windows, Linux oder eine manuelle Installation beschreibt die
[offizielle veraPDF-Anleitung](https://docs.verapdf.org/install/) den stabilen
Installer. `verapdf` beziehungsweise unter Windows `verapdf.bat` muss über den
`PATH` erreichbar sein. Die [veraPDF-CLI-Dokumentation](https://docs.verapdf.org/cli/terminal/)
zeigt die plattformspezifischen Aufrufe.

Eine vollständige Normprüfung kann anschließend erzwungen werden:

```bash
goarchive modernize run ./document.pdf --mode suffix --strict-pdfa
```

### Warum Ghostscript noch benötigt wird

GoArchive benötigt Ghostscript weiterhin als eigentliche Konvertierungs- und
Rendering-Engine für beliebige vorhandene PDFs. Eine Kennung und ein
ICC-Profil in ein PDF zu schreiben reicht nicht: Schriften, Farbräume,
Transparenz, JavaScript, Formulare und externe Inhalte müssen regelkonform
umgebaut oder abgelehnt werden.

Eine passende reife Open-Source-Go-Bibliothek für die hier verwendete
PDF/A-2b-Migration ist derzeit nicht vorhanden. `pdfcpu` führt PDF/A-Unterstützung
noch als [offenen Funktionsbereich](https://github.com/pdfcpu/pdfcpu/issues/832).
UniPDF besitzt einen Pure-Go-PDF/A-Pfad, ist jedoch
[lizenzpflichtig](https://github.com/unidoc/unipdf) und dokumentiert seinen
Applier für PDF/A-1b statt des hier gewählten PDF/A-2b. Ghostscript in das
GoArchive-Binary einzubetten würde außerdem plattformspezifische große Pakete
und eine bewusste AGPL- oder kommerzielle Lizenzentscheidung erfordern; darauf
weist auch die [Ghostscript-FAQ](https://ghostscript.com/faq/index.html) hin.

Deshalb wird Ghostscript nicht still in das Binary eingebettet. Ein späteres
Release-Paket kann es als klar lizenziertes, plattformspezifisches Bundle
mitliefern; die aktuelle saubere Grenze bleibt ein austauschbarer
PDF-Konverteradapter.

Fehlt etwas, bleibt die Empfehlung sichtbar und erhält `READY=no` mit einer
konkreten Liste. `run` bricht vor dem Schreiben ab, wenn ein benötigtes Backend
für einen ausführbaren Kandidaten fehlt. Rein beratende Regeln werden im
Verzeichnismodus unverändert kopiert und in den beiden anderen Modi
übersprungen.

## Policies, Config und einzelne Overrides

Die vier eingebauten Profile bleiben die sichere und kurze Standardoberfläche.
Eine benannte eigene Policy ersetzt keinen Convertercode, sondern erweitert
über `extends` genau eines der eingebauten Profile und überschreibt nur die für
den eigenen Bestand abweichenden Werte. In einem Policy-Katalog können beliebig
viele Strategien nebeneinander liegen, beispielsweise ein verlustfreies
Archivmaster, eine Mac-kompatible Alltagspolicy und maximale Kompression.

Es gibt zwei dauerhafte Varianten:

- eine `modernize`-Sektion in der normalen `.goarchive.yaml` für persönliche
  Standardwerte;
- eine eigenständige, portable YAML-Datei über `--policy-file`, beispielsweise
  für ein bestimmtes Migrationsprojekt oder zur Versionsverwaltung im Team.

Die Auflösung ist deterministisch. Von hoher zu niedriger Priorität gilt:

1. explizite Flags des aktuellen `modernize`-Aufrufs,
2. die mit `--policy` ausgewählte benannte Policy aus dem aktiven Katalog,
3. `default_policy` aus dem aktiven Katalog,
4. das über `extends` referenzierte eingebaute Profil.

Der aktive Katalog und seine aufgelösten Werte lassen sich prüfen, ohne einen
Dateibestand zu scannen:

```bash
goarchive modernize policy list
goarchive modernize policy show mac-compatible
goarchive modernize policy list --policy-file ./modernize-policy.yaml
goarchive modernize policy show maximum-compression \
  --policy-file ./modernize-policy.yaml
```

`list` sortiert alle Namen und markiert die Standardpolicy mit `*`. `show`
zeigt neben der Quelle auch die aus `extends` geerbten Werte. Ein nicht
gesetzter Kompressionslevel erscheint deshalb als effektiver Standard `5`, ein
`compact`-Profil ohne Codec-Override beispielsweise als `av1/webm`. Regeln und
Ausschlüsse sind dagegen ausschließlich die in der benannten Policy
deklarierten Overlays.

Ohne Custom-Policy gilt weiterhin direkt das eingebaute Profil `compatible`
oder der Wert von `--profile`. Eine explizite Policy-Datei ersetzt den gesamten
Policy-Katalog der Hauptkonfiguration. Das verhindert, dass eine portable
Policy unbemerkt von persönlichen Einstellungen eines Rechners abhängt.
`--profile` kann das `extends` der ausgewählten Policy für einen einzelnen
Aufruf überschreiben. Wiederholte `--rule`-Flags ergänzen die aktive Policy und
überschreiben Regeln mit derselben Quelle. `--exclude-format` ergänzt deren
Ausschlussliste.

### Policy in `.goarchive.yaml`

```yaml
modernize:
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
        avi: mp4-hevc
      exclude_formats:
        - pdf
      pdfa_icc_profile: ./profiles/srgb.icc
      strict_pdfa: false

    maximum-compression:
      extends: compact
      compression_level: 9
      video_codec: av1
      video_container: mp4
```

`schema_version` ist in der Hauptkonfiguration optional, aber zur eindeutigen
Dokumentation empfohlen. `default_policy` wird verwendet, wenn kein `--policy`
gesetzt ist. Ohne `default_policy` bleiben die Policies verfügbar, werden aber
nur explizit ausgewählt. Ein relativer `pdfa_icc_profile`-Pfad wird relativ zur
tatsächlich geladenen Config-Datei aufgelöst.

```bash
goarchive modernize scan ./wichtige-videos --policy archive-master
goarchive modernize scan ./alltag --policy mac-compatible
goarchive modernize scan ./unwichtig --policy maximum-compression
```

### Eigenständige Policy-Datei

Eine eigenständige Datei verwendet dasselbe Schema an der Wurzel. Hier ist
`schema_version: 1` verpflichtend:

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

  maximum-compression:
    extends: compact
    compression_level: 9
    video_codec: av1
    video_container: mp4
```

```bash
goarchive modernize scan ./bestand \
  --policy-file ./modernize-policy.yaml \
  --policy maximum-compression

goarchive modernize run ./bestand \
  --policy-file ./modernize-policy.yaml \
  --policy archive-master \
  --mode suffix
```

Policy-Dateien werden streng gelesen: unbekannte oder falsch geschriebene
Felder, eine fehlende/falsche Schema-Version, mehrere YAML-Dokumente und ein
ungültiger Policy-Name, ein fehlendes `extends`, eine unzulässige
Codec-/Container-Kombination oder ein Kompressionslevel außerhalb `1..9`
führen zum Abbruch, bevor der Bestand gescannt oder eine Ausgabe geschrieben
wird. Hat die Datei kein `default_policy`, muss beim Aufruf `--policy` gesetzt
sein. Relative ICC-Pfade beziehen sich auf das Verzeichnis der Policy-Datei.
Ein vollständiges Beispiel liegt als
[`modernize-policy.example.yaml`](/examples/modernize-policy.example.yaml) im
Projekt.

Vor einem Scan oder einer Massenkonvertierung kann der eigenständige Katalog
isoliert geprüft werden:

```bash
goarchive modernize policy validate ./modernize-policy.yaml
```

Bei Erfolg nennt der Befehl den absoluten Pfad, `schema_version`,
`default_policy` und die Anzahl der Policies. Er lädt bewusst nicht die lokale
`.goarchive.yaml`; deren Zustand kann die Validierung der portablen Datei daher
nicht beeinflussen. Ein fachlicher oder syntaktischer Fehler führt zu einem
Exit-Code ungleich `0` und einer konkreten Fehlermeldung.

| Katalog-Feld | Werte | Wirkung |
| --- | --- | --- |
| `schema_version` | `1` | Version des deklarativen Policy-Schemas; in separaten Dateien Pflicht |
| `default_policy` | definierter Policy-Name | Auswahl ohne `--policy`; in separaten Dateien alternativ explizites `--policy` |
| `policies` | Mapping `name: policy` | Beliebig viele benannte Custom-Policies |

Policy-Namen verwenden Buchstaben, Ziffern, Punkt, Unterstrich und Bindestrich,
beginnen mit einem alphanumerischen Zeichen und sind case-sensitive. Die vier
eingebauten Profilnamen sind als Policy-Namen reserviert, damit `--profile`
und `--policy` eindeutig bleiben.

| Feld einer benannten Policy | Werte | Wirkung |
| --- | --- | --- |
| `extends` | `compatible`, `archive`, `balanced`, `compact` | Verpflichtendes eingebautes Basisprofil |
| `compression_level` | `1..9` | Lossy-Stärke für Video und `compact`-Bilder; erzwingt bei Video Neukodierung |
| `video_codec` | `h264`, `hevc`, `av1`, `ffv1` | Codec-Override für Videos |
| `video_container` | `mp4`, `webm`, `mkv` | Container-Override; Kombination wird fachlich validiert |
| `rules` | Mapping `quelle: ziel` | Zielpreset je inhaltsbasiert erkanntem Quellformat |
| `exclude_formats` | Liste | Formate vollständig von Empfehlung und Konvertierung ausnehmen |
| `pdfa_icc_profile` | Dateipfad | Explizites sRGB-ICC-Profil für PDF/A |
| `strict_pdfa` | `true`/`false` | veraPDF als zwingende zweite Prüfung ein- oder ausschalten |

`extends` verweist absichtlich nur auf eingebaute Profile, nicht auf eine
andere Custom-Policy. Damit gibt es keine mehrstufigen, schwer
nachzuvollziehenden Vererbungsketten oder Zyklen.

Ausgabemodus, Zielpfad, Suffix, Reportpfad und die Bestätigung `--yes` gehören
absichtlich nicht in eine Policy. Damit kann das Laden einer fremden Policy
weder Originale ersetzen noch einen Zielort festlegen. Policies enthalten auch
keine freien Shell-, FFmpeg-, LibreOffice- oder Ghostscript-Argumente; sie
können nur Converter auswählen, die GoArchive registriert und validiert hat.

### Regeln per Flag überschreiben

Für einmalige Abweichungen bleibt `--rule source=target` verfügbar. Quelle ist
das erkannte Format, nicht blind die Dateiendung:

```bash
goarchive modernize scan ./bestand \
  --rule wav=m4a \
  --rule avi=webm \
  --exclude-format pdf
```

Unterstützte Zielnamen und Aliase sind:

- `png`, `webp`, `flac`,
- `m4a` oder `aac` für `m4a-aac`,
- `mp4`, `h264` oder `avc` für `mp4-h264` bei Video,
- `h265`, `hevc` oder `mp4-hevc` für HEVC in MP4,
- `mp4-av1` für AV1 im MP4-Container,
- `mkv` oder `ffv1` für `mkv-ffv1`,
- `webm` oder `av1` für `webm-av1`,
- `pdf`, `pdf-a` oder `pdfa` für `pdfa-2b`, wenn die Quelle bereits PDF oder
  PostScript ist,
- `odt`, `docx` oder `pdf` für Writer-Dokumente,
- `ods`, `xlsx` oder `pdf` für Calc-Tabellen,
- `odp`, `pptx` oder `pdf` für Impress-Präsentationen,
- `odf`, `open-document` oder `opendocument` als familienabhängiger Alias für
  ODT, ODS beziehungsweise ODP.

Bei Office-Quellen bedeutet `pdf` eine normale PDF-Ausgabe über den jeweils
registrierten Dokument-Converter, nicht PDF/A. RTF und DOCX nutzen dafür den
nativen Go-Pfad; andere Writer-, Calc- und Impress-Quellen LibreOffice. Für ein
PDF/A-Ergebnis sind bewusst zwei kontrollierbare Schritte nötig: zuerst Office
→ PDF, anschließend PDF → PDF/A-2b. Aktuelle Office- und ODF-Dateien gelten
ohne eigene Regel weiterhin als `current`.

Beispiele für einmalige Konvertierungen mit Kopie neben dem Original:

```bash
goarchive modernize run ./legacy.rtf --mode suffix
goarchive modernize run ./legacy.rtf --mode suffix --rule rtf=pdf
goarchive modernize run ./bericht.docx --mode suffix --rule docx=odt
goarchive modernize run ./bericht.docx --mode suffix --rule docx=pdf
goarchive modernize run ./tabellen --mode suffix --rule xlsx=ods
goarchive modernize run ./folien --mode suffix --rule pptx=pdf
```

Wiederkehrende Dokumentstrategien gehören in benannte Policies:

```yaml
modernize:
  policies:
    open-documents:
      extends: compatible
      rules:
        doc: odt
        docx: odt
        xls: ods
        xlsx: ods
        ppt: odp
        pptx: odp

    reference-pdfs:
      extends: compatible
      rules:
        rtf: pdf
        doc: pdf
        docx: pdf
        xls: pdf
        xlsx: pdf
        ppt: pdf
        pptx: pdf
```

Ein unbekanntes oder für den tatsächlich erkannten Quellmedientyp nicht
registriertes Ziel ist ein Fehler. Ein Formatausschluss hat Vorrang vor einer
Regel für dasselbe Quellformat.

## Ausgabemodi

### Vollständiger Zielbaum

```bash
goarchive modernize run ./altbestand \
  --mode directory \
  --target ./modernisiert
```

`directory` ist der Standard. Das Ziel muss leer sein und darf keine Quelle
überlappen. Der komplette reguläre Dateibaum wird gespiegelt: Kandidaten werden
modernisiert, alle übrigen Dateien bytegenau kopiert. Mehrere Quellen erhalten
jeweils ihren Basisnamen als oberste Ebene. Wenn beispielsweise `bild.bmp` nach
`bild.png` abgebildet würde, aber bereits eine unveränderte `bild.png` existiert,
bricht der Lauf wegen der Namenskollision vor dem Staging ab.

### Kopie neben dem Original

```bash
goarchive modernize run ./altbestand \
  --mode suffix \
  --suffix _archive
```

Es entstehen standardmäßig beispielsweise `scan_archive.png`,
`audio_archive.m4a`, `video_archive.mp4` und `document_archive.pdf`. Nur ausführbare Kandidaten
erhalten eine neue Datei; Originale und übrige Dateien bleiben unverändert.

### Original ersetzen

```bash
goarchive modernize run ./altbestand \
  --mode replace \
  --yes
```

`in-place` und `inplace` sind Aliase für `replace`. Das Zielformat bestimmt die
neue Endung. `video.avi` wird beispielsweise zu
`video.mp4` im Standardprofil; das AVI wird erst nach erfolgreicher Konvertierung und Validierung
entfernt. Bei PDF → PDF/A bleibt der Pfad gleich. Dieser Modus ist ohne `--yes`
nicht ausführbar.

## Transaktion und Validierung

Ein Run besteht aus Analyse, Staging, erneuter Quellprüfung und Commit:

1. alle Zielpfade, Kollisionen, vorhandenen Dateien und Abhängigkeiten prüfen,
2. SHA-256 und Größe jeder Quelle erfassen,
3. sämtliche Konvertierungen und Kopien als temporäre Dateien neben ihrem Ziel
   erzeugen,
4. Ausgaben formatabhängig validieren,
5. alle Quellen unmittelbar vor dem Commit erneut hashen,
6. erst danach alle Ergebnisse ohne Überschreiben veröffentlichen,
7. `modernization.json` zuletzt veröffentlichen.

BMP/PNG wird dekodiert und Pixel für Pixel verglichen. Medienausgaben werden
mit `ffprobe` auf die erwarteten Codecs geprüft und anschließend vollständig
mit FFmpeg dekodiert. Größenorientierte Video-Transkodierungen werden nur
veröffentlicht, wenn sie wirklich kleiner als die Quelle sind. PDF/A wird durch
Ghostscript dekodiert und mit den integrierten Baseline-Prüfungen kontrolliert;
veraPDF läuft automatisch mit Profil `2b`, wenn es verfügbar ist, und ist mit
`--strict-pdfa` zwingend. Ghostscript läuft mit einer
Kompatibilitätspolitik, die bei nicht abbildbaren PDF/A-Eigenschaften abbricht,
anstatt sie still zu übernehmen oder zu entfernen.
Native RTF-/DOCX-Ausgaben und LibreOffice-Ausgaben werden auf reguläre, nicht
leere Dateien und das inhaltsbasiert erkannte Zielformat geprüft. ODT wird
zusätzlich wieder in das neutrale Dokumentmodell geparst. Wegen möglicher
semantischer Änderungen bleibt die Sicherheitsstufe unabhängig vom Ziel immer
`review`.

Im Modus `replace` werden beim Commit die Originale zunächst innerhalb ihres
Verzeichnisses auf temporäre Backupnamen verschoben. Schlägt irgendeine
Veröffentlichung oder der Provenance-Bericht fehl, werden bereits ersetzte
Dateien zurückgerollt. Erst nach erfolgreichem Gesamtcommit werden die Backups
gelöscht.

## Provenance

Der JSON-Bericht verwendet Schema 3 und enthält:

- Schema-, Tool-, Profil- und Modusversion,
- Name und eingebautes Basisprofil der ausgewählten Policy sowie die effektiv
  aufgelösten Werte für Kompressionslevel, Videoziel, Regeln, Ausschlüsse,
  expliziten ICC-Pfad und PDF/A-Strict-Modus,
- Quellen und Statistiken,
- Operation `convert` oder `copy`,
- absolute Quell- und Zielpfade,
- Quell- und Zielformat,
- SHA-256 und Größe beider Dateien,
- Konverter, Parameter und ausgeführte Validierungsschritte.

Im Verzeichnismodus liegt er standardmäßig als `modernization.json` im Ziel.
Bei `suffix` und `replace` wird ein Zeitstempelbericht neben der ersten Quelle
angelegt. `--report <pfad>` setzt den Ort explizit.

## Wichtige Grenzen

- Eine Transkodierung beweist technische Lesbarkeit, nicht semantische oder
  ästhetische Gleichheit. Stichproben bleiben bei lossy Profilen erforderlich.
- Office-Ausgaben können Layout, Seitenumbrüche, Schriften, Formeln, Makros,
  externe Links und eingebettete Objekte verändern oder verlieren. GoArchive
  führt deshalb keine Office-Konvertierung als verlustfrei und ersetzt die
  fachliche Sichtprüfung nicht.
- PDF/A-Erzeugung schreibt ein neues PDF. Digitale Signaturen, interaktive
  Funktionen, Kommentare oder andere nicht sichtbare Strukturen können dabei
  unbrauchbar werden oder die Konvertierung zum Abbruch bringen.
- Die integrierte PDF/A-Baseline-Prüfung ist keine vollständige
  ISO-Konformitätszertifizierung. Dafür `--strict-pdfa` zusammen mit veraPDF
  verwenden.
- Der Verzeichnismodus spiegelt reguläre Dateien. Nicht verfolgte Symlinks,
  Spezialdateien und leere Verzeichnisse werden nicht veröffentlicht.
- Dateimodus und Änderungszeit werden übernommen; plattformspezifische ACLs und
  Extended Attributes sind nicht Bestandteil der Migration.
