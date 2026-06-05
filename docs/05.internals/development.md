---
title: "Entwicklung, Build und Tests"
description: "Diese Seite richtet sich an Beitragende, die GoArchive lokal bauen, testen oder erweitern."
---
## Toolchain

Das Modul heißt `GoArchive` und verlangt gemäß `go.mod` Go 1.26.4.

```bash
go version
go mod download
go test ./...
go build -o bin/goarchive .
```

Die Modulabhängigkeiten umfassen unter anderem Cobra/Viper, Charm-Terminal-
Bibliotheken, AWS SDK v2, Inhaltsformat-Erkennung und die nativen
Dokument-/WebP-Bibliotheken. Externe Converter sind Laufzeitabhängigkeiten und
keine Go-Build-Abhängigkeiten.

## Standardprüfungen

```bash
gofmt -w <geänderte-go-dateien>
go test ./...
go vet ./...
go build -o bin/goarchive .
```

Für eine reine Dokumentationsänderung ist mindestens `go test ./...` ein
nützlicher Regressionstest, wenn Toolchain und Zeit verfügbar sind. Relative
Markdown-Links sollten zusätzlich separat geprüft werden.

## Versionierter Build

```bash
go build \
  -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=$(git rev-parse --short HEAD)" \
  -o bin/goarchive .
```

## Teststruktur

Tests liegen neben den Paketen:

- `cmd/*_test.go`: Cobra-Auflösung, Config-Mutationen, Wizards,
  Fortschrittsrendering und Service-Delegation,
- `internal/archive/*_test.go`: Packaging, Verify, Restore, S3-nahe Abläufe,
- `internal/repository/local/*_test.go`: lokale Objektsemantik,
- `internal/repository/s3/*_test.go`: S3-Store und Multipart-Verhalten,
- `internal/inspection/*_test.go`: Traversierung und Inhaltserkennung,
- `internal/modernize/*_test.go`: Profile, Adapter, Validierung und
  Transaktion,
- `internal/manifest/*_test.go`: Schemavalidierung,
- `internal/inventorycompare/*_test.go`: Snapshot-Differenzen.

Use-Case-Ports aus `internal/app` erlauben Fake-Services in CLI-Tests. Externe
Kommandos werden im Modernize-Paket über einen Runner abstrahiert, damit Tests
nicht von lokaler FFmpeg-/LibreOffice-Installation abhängen müssen.

## Einen CLI-Befehl ergänzen

1. Fachlichen Request/Result und bei Bedarf ein Interface in `internal/app`
   definieren.
2. Implementierung im passenden internen Paket erstellen.
3. Service in `cmd.NewRootCmdWithServices` verdrahten.
4. Cobra-Befehl in `cmd/` hinzufügen; Fachlogik nicht in `RunE` verlagern.
5. stdout für Resultate, stderr für Fortschritt/Diagnose beibehalten.
6. Nicht-interaktiven Pfad und optionalen Wizard getrennt testen.
7. Abbruch über den Command-Context an den Service weitergeben.
8. CLI-Referenz und Use-Case-Leitfäden aktualisieren.

## Einen Storage-Adapter ergänzen

Ein Adapter implementiert `repository.Store` mit `Put`, `Open`, `List` und
`Delete`. Er muss:

- `repository.ValidateKey`-Semantik einhalten,
- neue Objekte unveränderlich veröffentlichen,
- Größe und Checksum-Metadaten korrekt liefern,
- Context-Abbruch beachten,
- exakte Löschung ohne eigene unkontrollierte Retention ausführen,
- Fortschritt auf Use-Case-Ebene ermöglichen,
- mit Repository-Manager und Archive-Service verdrahtet werden.

Identitäts- und Bestätigungslogik gehört nicht in den Store.

## Einen Converter ergänzen

Ein Converter sollte Ziel, Namen, Verfügbarkeit, Parameter und Validierung
deklarieren. Danach wird er nur über eine bekannte Registry-Kombination aus
Quellmedientyp und Zielpreset auswählbar.

Wichtige Anforderungen:

- kein beliebiges Shellargument aus einer Policy übernehmen,
- Ausgabe in einen temporären Pfad schreiben,
- nicht leere Datei und erkanntes Zielformat prüfen,
- formatspezifische vollständige Validierung ergänzen,
- Sicherheitsstufe und Begründung dokumentieren,
- fehlende Laufzeitabhängigkeiten im Scan berichten,
- Context-Abbruch und Cleanup berücksichtigen,
- Provenance-Parameter und Prüfungen vollständig erfassen.

Eine technische Konvertierung darf nicht ohne Begründung als verlustfrei
eingestuft werden. Office- und ähnliche anwendungsnahe Formate bleiben
prüfpflichtig.

## Dauerhafte Schemata ändern

`repository.json`, `manifest.json`, eigenständige Policy-Dateien und
`modernization.json` sind dauerhafte Verträge. Änderungen benötigen:

- neue Schemaversion oder nachweislich kompatible optionale Felder,
- strikte Validierung unbekannter Versionen,
- Lesepfad für unterstützte ältere Versionen,
- Migrations-/Kompatibilitätstests,
- aktualisierte Format- und Referenzdokumentation.

Das Manifestpaket sollte frei von CLI-, Config- und Storage-Abhängigkeiten
bleiben.

## Dokumentation lokal prüfen

Die fachlichen Markdown-Inhalte liegen direkt unter `docs`. Die getrennte
Docus-Anwendung unter `docs/.docs-site` liest diesen Ordner ohne Kopie oder
Synchronisierung ein. Nach Änderungen führt die zentrale Prüfung Inhalts-,
Link-, Anker- und CLI-Abgleiche aus:

```bash
cd docs/.docs-site
npm run docs:check
```

Zusätzlich bei einer fachlichen Überarbeitung kontrollieren:

- Seitentitel und Beschreibung im Frontmatter, aber keine weitere H1 im Body,
- alle Seiten im Navigationsbaum und im Inhaltsverzeichnis,
- Beispiele ohne echte Secrets,
- keine Aussagen über noch nicht implementierte Funktionen als vorhanden.
