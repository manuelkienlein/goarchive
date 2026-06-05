---
title: "Grenzen und bewusste Nicht-Ziele"
description: "Diese Seite beschreibt den aktuellen Funktionsumfang, damit GoArchive nicht für Garantien eingesetzt wird, die es nicht liefert."
---
## Speicher und Archivierung

- Nur ZIP wird als Daten-Part-Format geschrieben.
- `part_size` ist ein Ziel anhand unkomprimierter Größen, keine exakte
  Objektgröße.
- Es gibt keine repository-weite oder blockbasierte Deduplizierung.
- Es gibt keine eingebaute Verschlüsselung.
- Automatische Retention und Garbage Collection sind nicht implementiert.
- Ein abgebrochener Lauf kann unveröffentlichte lokale/S3-Objekte hinterlassen.
- Ein neuer `archive create`-Aufruf erhält eine neue ID; S3-Resume wirkt auf
  einen konkreten Objekt-Upload, nicht einen gesamten früheren CLI-Lauf.
- Ein einzelnes JSON-Manifest kann bei Millionen Dateien groß werden.

## Metadaten

Archive erhalten grundlegende Modi, Zeitstempel, Verzeichnisse und Symlinks.
Plattformspezifische ACLs, Extended Attributes und jede denkbare
Dateisystemsemantik sind nicht als allgemeine Garantie dokumentiert.

## Analyse

- Inhaltserkennung ist konservativ, aber kein forensischer Beweis.
- `unknown` wird nicht aus der Endung erraten.
- Duplikate bedeuten identische SHA-256-Bytes, nicht gleichen semantischen
  Inhalt.
- Keeper-Empfehlungen kennen keine fachlichen Referenzen oder Aufbewahrungspflichten.
- Inventardaten werden bis zum Scanende im Speicher gehalten, um globale
  Duplikatgruppen zu bestimmen.

## Modernisierung

- Lossy-Konvertierung kann sicht- oder hörbare Information verlieren.
- Metadaten und Farbprofile können bei Bildtranskodierung entfallen.
- GIF-Animation, PSD-Ebenen und vorhandenes WebP sind nicht Teil der
  automatischen `compact`-Bildregel.
- FFV1 kann deutlich größer sein und ist nicht allgemein direkt abspielbar.
- Office-Layout, Schriften, Formeln, Makros, Links und eingebettete Objekte
  können sich ändern oder verloren gehen. Alle Office-Ausgaben sind `review`.
- PDF/A-Migration kann Signaturen und interaktive Strukturen ungültig machen.
- Die interne PDF/A-Baseline ersetzt keine volle Normprüfung; dafür ist
  `--strict-pdfa` plus veraPDF vorgesehen.
- Nicht verfolgte Symlinks, Spezialdateien und leere Verzeichnisse werden im
  Modernize-Verzeichnismodus nicht gespiegelt.
- Nicht jeder beratend erkannte Legacy-Typ besitzt einen ausführbaren Converter.

## Sicherheit und Betrieb

- SHA-256 erkennt Veränderungen, verschlüsselt oder authentifiziert aber keine
  Daten gegen einen Angreifer, der Manifest und Artifacts gemeinsam ersetzen
  kann.
- S3-Zugriffsschutz und Versionierung sind Aufgabe des Providers und der
  Credentials.
- Repository-Löschung in einem versionierten Bucket kann alte Versionen
  zurücklassen.
- Ein erfolgreicher Verify ersetzt keine Restore-Übung und keine zweite
  unabhängige Kopie.

## Formatstatus

Repository- und Manifestschemata sind versioniert; unbekannte Versionen werden
abgelehnt und Manifest v1 bleibt lesbar. Das Projekt ist dennoch in früher
Entwicklung. Bewahre für langfristig wichtige Archive die verwendete Version,
idealerweise das Binary und diese Formatdokumentation mit auf.

## Mögliche zukünftige Richtungen

Der Aufbau lässt weitere Storage-Adapter, kompaktere oder geshardete Manifeste,
selektiven Restore, zusätzliche fachlich abgesicherte Converter, Retention und
Garbage Collection zu. Diese Punkte sind Architekturspielraum, keine Zusage
für einen bestimmten Release.
