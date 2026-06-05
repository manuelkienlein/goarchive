---
title: "Modernize-Policy-Schema"
description: "Eine Policy beschreibt reproduzierbare Modernisierungsentscheidungen. Sie erweitert genau ein eingebautes Profil und darf nur registrierte Converter auswählen. Freie Shell-, FFmpeg-, LibreOffice- oder Ghostscript-Argumente sowie destruktive Laufparameter sind ausgeschlossen."
---
## Zwei Katalogvarianten

1. `modernize`-Abschnitt in `.goarchive.yaml` für persönliche Defaults.
2. Eigenständige YAML-Datei mit `--policy-file` für versionierte Projekte und
   Teams.

Eine eigenständige Datei ersetzt den Config-Katalog für den Aufruf vollständig.
Persönliche Defaults können ein portables Ergebnis daher nicht unbemerkt
beeinflussen.

## Auflösungspriorität

Von hoch nach niedrig:

1. explizite Flags des aktuellen `modernize`-Aufrufs,
2. mit `--policy` gewählte benannte Policy,
3. `default_policy` des aktiven Katalogs,
4. das in `extends` referenzierte eingebaute Profil.

`--profile` überschreibt für einen Lauf das `extends` der ausgewählten Policy.
Wiederholte `--rule` ergänzen die Policy und gewinnen pro normalisiertem
Quellformat. `--exclude-format` ergänzt die Ausschlüsse; Ausschluss gewinnt
gegen eine Regel.

## Hauptconfig-Form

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

In der Hauptconfig ist `schema_version` optional, aber empfohlen. Ohne
`default_policy` bleiben die Policies verfügbar und müssen mit `--policy`
gewählt werden. Relative ICC-Pfade beziehen sich auf den Ort der geladenen
Hauptconfig.

## Eigenständige Datei

An der Wurzel steht derselbe Katalog ohne `modernize`-Wrapper. Hier ist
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
    rules:
      wav: flac
      avi: mp4-hevc
    exclude_formats:
      - pdf
    strict_pdfa: false

  maximum-compression:
    extends: compact
    compression_level: 9
    video_codec: av1
    video_container: mp4
```

Ein Projektbeispiel liegt unter
[`modernize-policy.example.yaml`](/examples/modernize-policy.example.yaml).

Relative ICC-Pfade beziehen sich bei dieser Variante auf das Verzeichnis der
Policy-Datei.

## Katalogfelder

| Feld | Werte | Bedeutung |
| --- | --- | --- |
| `schema_version` | `1` | deklarative Schemaversion; eigenständig Pflicht |
| `default_policy` | definierter Name | Auswahl ohne `--policy` |
| `policies` | Mapping | beliebig viele benannte Policies |

Eine eigenständige Datei ohne `default_policy` ist gültig, verlangt bei
`scan`/`run` aber `--policy <name>`.

## Felder einer Policy

| Feld | Pflicht/Standard | Werte und Wirkung |
| --- | --- | --- |
| `extends` | Pflicht | `compatible`, `archive`, `balanced`, `compact` |
| `compression_level` | Profil/`5` | `1..9`; lossy Video und `compact`-WebP; gesetzt erzwingt Video-Neukodierung |
| `video_codec` | Profildefault | `h264`, `hevc`, `av1`, `ffv1` |
| `video_container` | Profildefault | `mp4`, `webm`, `mkv`; Kombination wird validiert |
| `rules` | keine | Mapping vom erkannten Inhaltsformat zum Zielpreset |
| `exclude_formats` | keine | Formate vollständig ausnehmen |
| `pdfa_icc_profile` | automatische Suche | sRGB-Profil für PDF/A |
| `strict_pdfa` | `false` | veraPDF als verpflichtende zweite Prüfung |

`extends` darf nicht auf eine andere Custom-Policy zeigen. Dadurch gibt es
keine rekursive Vererbung, Zyklen oder schwer nachvollziehbare Ketten.

## Namen

Policy-Namen:

- enthalten Buchstaben, Ziffern, Punkt, Unterstrich und Bindestrich,
- beginnen alphanumerisch,
- sind case-sensitive,
- dürfen nicht `compatible`, `archive`, `balanced` oder `compact` heißen.

Die Profilnamen sind reserviert, damit `--profile` und `--policy` eindeutig
bleiben.

## Gültige Video-Kombinationen

| Codec | Container | Audio |
| --- | --- | --- |
| `h264` | `mp4` | AAC |
| `hevc` | `mp4` | AAC |
| `av1` | `webm` | Opus |
| `av1` | `mp4` | AAC |
| `ffv1` | `mkv` | FLAC |

Nur ein Codec-Override wählt seinen Standardcontainer: H.264/HEVC → MP4, AV1
→ WebM, FFV1 → MKV.

## Regelziele

Keys in `rules` sind inhaltsbasiert erkannte Formate, keine blind gelesenen
Endungen. Zielnamen und Aliase:

| Familie | Ziele/Aliase |
| --- | --- |
| Bilder | `png`, `webp` |
| Audio | `flac`, `m4a`, `aac` |
| H.264-Video | `mp4`, `h264`, `avc` |
| HEVC-Video | `h265`, `hevc`, `mp4-hevc` |
| AV1-Video | `webm`, `av1`, `mp4-av1` |
| Archivvideo | `mkv`, `ffv1` |
| vorhandenes PDF/PostScript | `pdf`, `pdf-a`, `pdfa` → PDF/A-2b |
| Writer | `odt`, `docx`, `pdf` |
| Calc | `ods`, `xlsx`, `pdf` |
| Impress | `odp`, `pptx`, `pdf` |
| familienabhängiges ODF | `odf`, `open-document`, `opendocument` |

Bei einer Office-Quelle bedeutet `pdf` eine normale PDF-Ausgabe des
Dokument-Converters. PDF/A für ein Office-Dokument erfordert zwei Schritte:
Office → PDF, dann PDF → PDF/A-2b.

RTF → ODT/PDF und DOCX → PDF sind nativ. DOC/XLS/PPT, RTF → DOCX,
DOCX → ODT und übrige Calc-/Impress-Ziele benötigen LibreOffice. Alle
Office-Ausgaben bleiben `review`.

## Beispiel: offene Dokumentformate

```yaml
modernize:
  policies:
    open-documents:
      extends: compatible
      rules:
        rtf: odt
        doc: odt
        docx: odt
        xls: ods
        xlsx: ods
        ppt: odp
        pptx: odp
```

## Beispiel: Referenz-PDFs

```yaml
modernize:
  policies:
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

## Sicherheitsgrenzen des Schemas

Nicht zulässig sind `mode`, `target`, `suffix`, `report` und `yes`. Eine
fremde Policy kann deshalb weder Originale ersetzen noch einen Zielpfad
bestimmen. Sie kann auch keine beliebigen Prozesse oder Argumente starten,
sondern nur in GoArchive registrierte Presets auswählen.

## Validieren und inspizieren

```bash
goarchive modernize policy validate ./modernize-policy.yaml
goarchive modernize policy list --policy-file ./modernize-policy.yaml
goarchive modernize policy show mac-compatible \
  --policy-file ./modernize-policy.yaml
```

`validate` lädt keine Hauptconfig. Es lehnt unbekannte Felder, mehrere
YAML-Dokumente, falsches Schema, ungültige Namen, fehlende Profile,
unzulässige Kombinationen und Level außerhalb `1..9` vor jedem Scan ab.

Verwendung:

```bash
goarchive modernize scan ./bestand \
  --policy-file ./modernize-policy.yaml \
  --policy maximum-compression

goarchive modernize run ./bestand \
  --policy-file ./modernize-policy.yaml \
  --policy archive-master \
  --mode suffix
```
