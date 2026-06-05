---
seo:
  title: GoArchive – Dateien nachvollziehbar archivieren
  description: Dokumentation für Analyse, Archivierung, Integritätsprüfung, Restore und Modernisierung lokaler und S3-basierter Dateibestände.
  ogImage: /og.png
---

::u-page-hero
#headline
  :::u-color-mode-image
  ---
  alt: GoArchive
  class: mx-auto h-auto w-full max-w-2xl
  dark: /logo-white.png
  light: /logo-default.png
  ---
  :::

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
Drei Funktionen für den gesamten Dateilebenszyklus

#description
GoArchive bündelt Archivierung, Inventarisierung und Modernisierung in einem Werkzeug – nachvollziehbar, prüfbar und für lokale sowie S3-basierte Bestände.

#features
  :::u-page-feature
  ---
  icon: i-lucide-archive
  to: /docs/archiving/archiving
  ---
  #title
  Dateiarchivierung

  #description
  Dateibestände als unveränderliche Snapshots mit Manifest und Prüfsummen lokal oder in S3 sichern, verifizieren und kontrolliert wiederherstellen.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-clipboard-list
  to: /docs/inventory/analysis-and-duplicates
  ---
  #title
  Dateiinventarisierung

  #description
  Formate, Größen, Alter und Duplikate analysieren, Inventare als CSV-Snapshots festhalten und Bestandsänderungen vergleichen.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-refresh-cw
  to: /docs/modernize/function-and-profiles
  ---
  #title
  Dateimodernisierung und Transformation

  #description
  Veraltete Formate regelbasiert in langfristig nutzbare Zielformate transformieren – mit sicheren Profilen, Validierung und dokumentierter Herkunft.
  :::
::

::u-page-section
#title
In drei Schritten zum geprüften Snapshot

#features
  :::u-page-feature
  ---
  icon: i-lucide-folder-search-2
  orientation: horizontal
  to: /docs/inventory/analysis-and-duplicates
  ui:
    leading: h-6 p-0
    leadingIcon: mt-0.5 size-5
    title: leading-6
  ---
  #title
  1. Untersuchen

  #description
  Mit `inspect` und `inventory` Umfang, Formate und Auffälligkeiten des Quellbestands erfassen.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-package-check
  orientation: horizontal
  to: /docs/getting-started/quickstart
  ui:
    leading: h-6 p-0
    leadingIcon: mt-0.5 size-5
    title: leading-6
  ---
  #title
  2. Archivieren und prüfen

  #description
  Repository konfigurieren, Snapshot erzeugen und das Ergebnis direkt mit `archive verify` kontrollieren.
  :::

  :::u-page-feature
  ---
  icon: i-lucide-history
  orientation: horizontal
  to: /docs/reference/cli-reference#restore-archive-id
  ui:
    leading: h-6 p-0
    leadingIcon: mt-0.5 size-5
    title: leading-6
  ---
  #title
  3. Restore erproben

  #description
  Die Wiederherstellung in einem separaten Ziel testen und damit nicht nur das Archiv, sondern den gesamten Rückweg absichern.
  :::
::

::u-page-section
#title
Bereit, deine Dateibestände in den Griff zu bekommen?

#description
Der Quickstart führt in wenigen Minuten durch Konfiguration, Archivierung, Prüfung und Restore. Danach kannst du direkt mit Inventarisierung oder Modernisierung weitermachen.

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
