---
seo:
  title: GoArchive – Dateien nachvollziehbar archivieren
  description: Dokumentation für Analyse, Archivierung, Integritätsprüfung, Restore und Modernisierung lokaler und S3-basierter Dateibestände.
  ogImage: /og.png
---

::u-page-hero
#title
Dateien langfristig sichern. [Nachvollziehbar.]{.text-primary}

#description
GoArchive begleitet den gesamten Lebenszyklus eines Dateibestands: analysieren, inventarisieren, modernisieren, archivieren, verifizieren und sicher wiederherstellen – lokal oder in S3-kompatiblem Object Storage.

#links
  :::u-button
  ---
  color: primary
  size: xl
  to: /docs/getting-started/quickstart
  trailing-icon: i-lucide-arrow-right
  ---
  Erstes Archiv erstellen
  :::

  :::u-button
  ---
  color: neutral
  icon: i-lucide-terminal
  size: xl
  to: /docs/reference/cli-reference
  variant: outline
  ---
  CLI-Referenz öffnen
  :::
::

::u-page-section
#title
Ein Werkzeug, der vollständige Lebenszyklus

#description
Von der Bestandsaufnahme bis zum geprüften Restore sind alle Arbeitsschritte dokumentiert – einschließlich Sicherheitsgrenzen, Speicherformat und Automatisierung.

#features
  :::u-page-feature
  ---
  icon: i-lucide-scan-search
  to: /docs/features/analysis-and-inventories
  ---
  #title
  Bestände verstehen

  #description
  Dateitypen, Größen, Altersstruktur und mögliche Duplikate untersuchen, bevor Daten verändert oder übertragen werden.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-archive
  to: /docs/features/archives
  ---
  #title
  Reproduzierbar archivieren

  #description
  Unveränderliche Snapshots mit Manifest und Prüfsummen erstellen und anschließend gezielt verwalten.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-shield-check
  to: /docs/features/concepts#integrität-und-restore-sicherheit
  ---
  #title
  Integrität nachweisen

  #description
  Archive vollständig prüfen und verstehen, welche Garantien GoArchive bei Übertragung und Wiederherstellung gibt.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-rotate-ccw
  to: /docs/getting-started/quickstart#7-in-ein-neues-ziel-wiederherstellen
  ---
  #title
  Sicher wiederherstellen

  #description
  Ein Archiv in ein neues Ziel zurückspielen, Pfadkonflikte erkennen und den Restore kontrolliert validieren.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-cloud
  to: /docs/features/repositories#amazon-s3-und-kompatible-object-stores
  ---
  #title
  Lokal oder S3

  #description
  Lokale Repositorys ebenso nutzen wie Amazon S3, Hetzner Object Storage und andere S3-kompatible Dienste.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-wand-sparkles
  to: /docs/features/modernization
  ---
  #title
  Formate modernisieren

  #description
  Legacy-Formate regelbasiert in langfristig besser nutzbare Zielformate überführen – mit dokumentierten Backends und Grenzen.
  :::
::

::u-page-section
#title
In drei Schritten zum geprüften Snapshot

#features
  :::u-page-feature
  ---
  icon: i-lucide-folder-search-2
  to: /docs/features/analysis-and-inventories
  ---
  #title
  1. Untersuchen

  #description
  Mit `inspect` und `inventory` Umfang, Formate und Auffälligkeiten des Quellbestands erfassen.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-package-check
  to: /docs/getting-started/quickstart
  ---
  #title
  2. Archivieren und prüfen

  #description
  Repository konfigurieren, Snapshot erzeugen und das Ergebnis direkt mit `archive verify` kontrollieren.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-history
  to: /docs/reference/cli-reference#restore-archive-id
  ---
  #title
  3. Restore erproben

  #description
  Die Wiederherstellung in einem separaten Ziel testen und damit nicht nur das Archiv, sondern den gesamten Rückweg absichern.
  :::
::

::u-page-section
#title
Bereit für den ersten geprüften Snapshot?

#description
Der Quickstart führt in wenigen Minuten durch Konfiguration, Archivierung, Prüfung und Restore. Die Installationsseite deckt Binärdatei, Quellcode-Build und Voraussetzungen ab.

#links
  :::u-button
  ---
  color: primary
  size: lg
  to: /docs/getting-started/quickstart
  trailing-icon: i-lucide-arrow-right
  ---
  Quickstart starten
  :::

  :::u-button
  ---
  color: neutral
  size: lg
  to: /docs/getting-started/installation
  variant: outline
  ---
  Installation ansehen
  :::
::
