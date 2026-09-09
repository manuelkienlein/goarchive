# GoArchive-Dokumentationswebsite

Diese Nuxt-/Docus-Anwendung rendert die GoArchive-Dokumentation und enthält
eine eigenständige Marketing-Startseite. Die fachlichen Markdown-Inhalte liegen
direkt im übergeordneten Ordner `docs`; `content.config.ts` bindet sie ohne
Kopie oder Synchronisierung als Nuxt-Content-Quelle ein.

## Lokal entwickeln

```bash
cd docs/.docs-site
npm ci
npm run dev
```

Die Website ist standardmäßig unter `http://localhost:3000` erreichbar.
Änderungen im übergeordneten Doku-Ordner sowie an `content/index.md` werden von
Nuxt Content direkt übernommen.

## Dokumentation prüfen

```bash
npm run docs:check
```

Die Prüfung kontrolliert:

- Frontmatter mit Seitentitel und Beschreibung,
- doppelte H1-Überschriften im Docus-Seitenkörper,
- eindeutige öffentliche Routen trotz numerischer Sortierpräfixe,
- Navigationstitel und Lucide-Icons der Menügruppen,
- interne Routen, Beispiel-Downloads und Überschriftenanker,
- vollständige und eindeutige Navigationsrouten,
- alle im aktuellen GoArchive-Binary vorhandenen Befehle,
- dokumentierte Befehlsüberschriften gegen `--help`,
- Shell-Beispiele auf bekannte Befehle und Flags, ohne sie auszuführen.

Der CLI-Teil baut dafür ein temporäres GoArchive-Binary und entfernt es nach
der Prüfung wieder.

## Inhalte bearbeiten

- `../index.md` und `../**/*.md`: vollständige Dokumentation
- `../**/.navigation.yml`: Titel und Icons des Menübaums
- `content/index.md`: Marketing-Startseite
- `content.config.ts`: direkte Einbindung des übergeordneten Doku-Ordners
- `app.config.ts`: Docus-Navigation, Suche, Sprache und Theme
- `public/logo-default.png`: Header-Logo im hellen Farbschema
- `public/logo-white.png`: Header-Logo im dunklen Farbschema
- `public/og.png`: Social-Preview der Startseite

Jede Dokumentationsseite besitzt `title` und `description` im Frontmatter. Im
Markdown-Body beginnt die Gliederung mit H2, weil Docus den H1-Seitentitel und
die Beschreibung bereits als Seitenkopf rendert. Nummerierte Datei- und
Ordnerpräfixe steuern nur die Reihenfolge und werden aus der öffentlichen Route
entfernt. Menügruppen benötigen keine zusätzliche `index.md`; die Navigation
führt direkt zu den gebündelten Fachseiten.

## Produktions-Build

Vor einem Release zuerst prüfen und anschließend statisch generieren:

```bash
npm run docs:check
NUXT_PUBLIC_SITE_URL=https://www.goarchive-cli.org npm run generate
```

Das auslieferbare Ergebnis liegt in `.output/public`. Die produktive Domain
wird über `NUXT_PUBLIC_SITE_URL` gesetzt; ein Beispiel steht in `.env.example`.
Für einen Nuxt-Server-Build steht zusätzlich `npm run build` bereit.
