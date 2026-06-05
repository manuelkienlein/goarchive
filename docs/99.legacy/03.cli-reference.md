---
title: "Legacy: CLI-Referenz"
description: "Archivierte Fassung der früheren zusammenhängenden CLI-Referenz für GoArchive-Kommandos, Optionen und Beispiele."
---

Die allgemeine Form eines Aufrufs lautet:

```text
goarchive [globale Optionen] <kommando> [optionen] [argumente]
```

Alle Detail-Hilfen sind auch direkt über `goarchive <kommando> --help`
verfügbar. Fehler werden auf Standardfehler ausgegeben und führen zu einem
Exit-Code ungleich null.

## Globale Optionen

| Option | Bedeutung |
| --- | --- |
| `--config <datei>` | Bestimmte YAML-Konfiguration laden |
| `--log-level <level>` | Log-Stufe überschreiben |
| `--working-dir <pfad>` | Arbeitsverzeichnis überschreiben |
| `--repository <name>` | Repository für den Aufruf auswählen |
| `--no-input` | Interaktive Rückfragen deaktivieren |
| `--no-progress` | Interaktive Fortschrittsanzeige deaktivieren |
| `--accessible` | Zeilenorientierte, Screenreader-freundliche Prompts verwenden |
| `--color <auto\|always\|never>` | Farbausgabe steuern; Standard ist `auto` |

In einem Terminal zeigt GoArchive länger laufende Phasen wie Traversierung,
Formaterkennung, Hashing, Konvertierung, Inventarisierung, Packen, S3-Spooling,
Upload, Download, Prüfung, Restore und Löschung mit Status, Fortschritt,
Datenrate und – soweit berechenbar – ETA an. Diese Anzeige wird auf
Standardfehler geschrieben; weiterzuverarbeitende Ergebnisse bleiben auf
Standardausgabe. Bei Umleitung oder `TERM=dumb` wird die Anzeige automatisch
deaktiviert. `NO_COLOR` und `--color=never` deaktivieren Farben.

## Repository-Verwaltung

### `repository add [name]`

Fügt der YAML-Konfiguration ein lokales oder ein S3-Repository hinzu. Das erste
Repository wird automatisch Standard. Mit `--init` wird die Destination im
selben Aufruf initialisiert.

Ohne Namen startet in einem interaktiven Terminal ein Wizard. Er bietet
Presets für ein lokales Verzeichnis, Amazon S3, Hetzner Object Storage und
einen benutzerdefinierten S3-kompatiblen Dienst. Beim Hetzner-Preset werden
Region und Basis-Endpoint passend zu `fsn1`, `nbg1` oder `hel1` gesetzt. Der
Wizard fragt keine Zugangsdaten ab: S3-Credentials kommen weiterhin aus
Umgebungsvariablen, AWS-Profilen oder der übrigen AWS Credential Chain.

```bash
goarchive repository add
```

Ohne Terminal oder mit `--no-input` ist der Name verpflichtend. Damit bleibt
die flag-basierte Form stabil für Skripte und CI.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--backend <local\|s3>` | `local` | Backend auswählen |
| `--path <pfad>` | keiner | Pflichtpfad für ein lokales Repository |
| `--bucket <name>` | keiner | Pflichtangabe für ein S3-Repository |
| `--prefix`, `--region`, `--endpoint` | leer | Weitere S3-Einstellungen |
| `--path-style` | `false` | Path-Style-Adressierung für S3 aktivieren |
| `--description <text>` | leer | Beschreibung |
| `--format <format>` | `zip` | Archivformat |
| `--compression <methode>` | `deflate` | `deflate`, `store` oder `none` |
| `--compression-level <n>` | `6` | Kompressionsstufe |
| `--part-size <größe>` | `1GiB` | Zielgröße je Part |
| `--default` | `false` | Als Standard speichern |
| `--init` | `false` | Destination direkt initialisieren |

### `repository default [name]`

Ohne Namen wird das aktuell effektive Standard-Repository ausgegeben. Mit
einem Namen wird die Auswahl in der YAML-Datei gespeichert. Das Alias
`repository use <name>` ist gleichbedeutend. `--unset` entfernt die persistente
Standardauswahl.

### `repository remove <name>`

Entfernt einen Repository-Eintrag aus der YAML-Konfiguration, ohne gespeicherte
Daten anzufassen. Das aktuelle Standard-Repository kann nur nach vorherigem
Wechsel oder mit `--unset-default` entfernt werden.

### `repository list`

Listet alle konfigurierten Repositories einschließlich Backend, Ziel und
Kennzeichnung des Standard-Repositories. Das Alias `repo list` ist ebenfalls
gültig.

### `repository show <name>`

Zeigt die aufgelöste Konfiguration eines Repositories.

### `repository init [name]`

Initialisiert ein konfiguriertes lokales oder S3-Repository. Ohne Namen wird
das Standard-Repository verwendet. Ein lokales Ziel muss fehlen oder ein
leeres, reguläres Verzeichnis sein; Symlinks als Repository-Wurzel werden
abgelehnt. Ein S3-Prefix muss leer sein und die nötigen List-, Lese-, Schreib-
und Löschrechte besitzen.

### `repository check [name]`

Validiert `repository.json` und die konfigurierte Repository-Identität. Die
Ausgabe enthält außerdem Objektanzahl und Gesamtgröße.

### `repository delete <name>`

Löscht die initialisierte Destination dauerhaft, behält aber ihren
Config-Eintrag. Der Befehl verlangt immer `--yes`. Ein Repository mit Archiven
oder anderen Objekten wird nur mit zusätzlichem `--force` gelöscht. Bei S3
werden die Objekte unter dem Prefix gelöscht, nicht der Bucket. In einem
versionierten Bucket können ältere Objektversionen weiterhin Speicher belegen.

## Analyse

### `inspect stats <path>...`

Zählt Dateien, Verzeichnisse, Symlinks und andere Einträge und gruppiert Dateien
nach Endung und Größe.

| Option | Bedeutung |
| --- | --- |
| `--checksums` | SHA-256 berechnen und mögliche Duplikate ausweisen |
| `--follow-symlinks` | Symlinks bei der Traversierung verfolgen |

Überlappende Eingabepfade werden nur einmal gezählt.

Während der Traversierung zeigt ein interaktives Terminal die Anzahl bereits
besuchter Einträge. Mit `--checksums` wird zusätzlich die bisher gehashte
Datenmenge und die aktuell bearbeitete Datei angezeigt. Da der Gesamtumfang
nicht vorab doppelt gescannt wird, läuft diese Phase als Spinner ohne
irreführenden Prozentwert.

### `inspect formats <path>...`

Erkennt über 200 Datei- und MIME-Typen anhand ihres Inhalts und gruppiert
Format, Medientyp, Anzahl und Größe. Neben verbreiteten Bild-, Audio-, Video-,
Archiv-, Dokument-, Font-, Binär- und strukturierten Textformaten wird bei
ZIP-Containern das Central Directory ausgewertet. Dadurch lassen sich unter
anderem Office Open XML samt Makro-, Template- und Slideshowvarianten,
OpenDocument, EPUB, Java-/Android-Pakete, KMZ, 3MF, XPS, IPA, Python Wheels und
NuGet-Pakete unterscheiden. Die Dateiendung fließt nicht in die Erkennung ein;
nicht eindeutig erkennbare Inhalte erscheinen als `unknown`.

Traversierung und Formaterkennung erscheinen im Terminal als getrennte
Statuszeilen mit laufenden Eintrags- beziehungsweise Dateizählern.

| Option | Bedeutung |
| --- | --- |
| `--follow-symlinks` | Symlinks bei der Traversierung verfolgen |

### `inventory create [path]...`

Durchsucht Dateien und Verzeichnisbäume rekursiv, erkennt Formate anhand des
Inhalts, berechnet SHA-256 und schreibt das gefilterte Ergebnis als CSV. Jede
Zeile enthält absoluten Pfad, Verzeichnis, Dateiname, Endung, Größe, Typ,
Format, Medientyp, Prüfsumme, Duplikatstatus, Anzahl identischer Kopien,
Änderungszeit und Dateimodus.

```bash
goarchive inventory create ./photos ./documents --output inventory.csv
goarchive inventory create ./photos --type png --min-size 10MiB --duplicates \
  --output large-duplicate-pngs.csv
goarchive inventory create . --include-path 'photos/**' --exclude-name '*.tmp' \
  --ignore-file .gitignore --ignore-file .archiveignore --output photos.csv
goarchive inventory create /data --follow-symlinks --on-error skip \
  --error-output inventory-errors.csv --output inventory.csv
goarchive inventory create /data --duplicates --duplicate-details \
  --output duplicate-review.csv
```

`--type` und das gleichbedeutende `--include-type` vergleichen ohne Beachtung
der Groß-/Kleinschreibung mit erkanntem Format (`png`), Typkategorie (`image`),
Medientyp (`image/png`) oder Endung (`.png`). `--exclude-type` verwendet
dieselben Werte; Ausschlüsse haben Vorrang vor Einschlüssen. Mehrere Werte sind
durch wiederholte Flags oder Kommas möglich und werden innerhalb eines Filters
als Alternativen behandelt. Größenfilter werden mit den Typfiltern kombiniert.
`MB` verwendet dezimale, `MiB` binäre Einheiten.

`--exclude-dir` überspringt passende Verzeichnisse samt vollständigem Inhalt
bereits während der Traversierung. Ein einfacher Name wie `node_modules`
passt an jeder Stelle des Baums. Pfade wie `cache/thumbnails` werden relativ zu
den jeweiligen Quellwurzeln ausgewertet; Shell-Platzhalter wie `cache/*` sind
möglich.

Pfadfilter werden relativ zu jeder Quellwurzel ausgewertet und unterstützen
`**` über Verzeichnisgrenzen hinweg. `--exclude-path` hat Vorrang vor
`--include-path`; ein Muster ohne Pfadtrenner passt auf den Dateinamen.
`--exclude-name` vergleicht ausschließlich den Basisnamen. Ignore-Dateien
werden nicht automatisch geladen. `.gitignore`, `.archiveignore` und weitere
gitignore-artige Dateien müssen jeweils explizit mit `--ignore-file` angegeben
werden; das Flag ist wiederholbar. Die Regeln gelten relativ zum Verzeichnis
der jeweiligen Ignore-Datei, unterstützen Negationen und werden in der
angegebenen Reihenfolge ausgewertet. Shell-Globs sollten in Anführungszeichen
gesetzt werden.

Standardmäßig beendet ein nicht lesbarer Pfad, ein defekter verfolgter Symlink
oder ein Fehler beim Erkennen beziehungsweise Hashen den Lauf. Mit
`--on-error skip` wird nur der betroffene Eintrag übersprungen und der übrige
Baum weiter verarbeitet. `--error-output` schreibt dazu eine separate CSV mit
`path`, `operation` und `error`; sie wird auch dann mit Kopfzeile erzeugt, wenn
kein Fehler auftrat. Ungültige Filter, nicht lesbare explizite Ignore-Dateien
und Abbruchsignale bleiben immer fatal.

Duplikate werden vor dem Filtern über den vollständigen gescannten Bestand
bestimmt. Daher werden alle Kopien derselben SHA-256-Gruppe mit `duplicate=true`
und derselben `duplicate_copies`-Anzahl ausgegeben. Reguläre Dateien werden
standardmäßig unabhängig von ihrer Endung vollständig gehasht; Symlinks werden
nur mit `--follow-symlinks` verfolgt. `--ignore-hidden` berücksichtigt Namen mit
vorangestelltem Punkt, das Windows-Hidden-Attribut, macOS `UF_HIDDEN` sowie
bekannte Betriebssystem-Metadateien wie `.DS_Store` und `Thumbs.db`. Passende
Verzeichnisse werden mitsamt ihrem vollständigen Inhalt übersprungen.

Das Standard-CSV-Schema bleibt kompakt und enthält weiterhin `duplicate` und
`duplicate_copies`. `--duplicate-details` ergänzt opt-in die Spalten
`duplicate_group`, `duplicate_wasted_bytes`, `oldest_copy`, `newest_copy` und
`keeper_candidate`. Die Gruppe ist eine stabile `sha256:<checksum>`-Kennung;
die verschwendeten Bytes entsprechen der Größe aller entbehrlichen Kopien. Als
Keeper wird die älteste Kopie empfohlen, bei identischen Zeitstempeln
deterministisch nach Pfad. Das ist ausschließlich eine Empfehlung: Der Befehl
verändert oder löscht keine Datei.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--output`, `-o <datei>` | `inventory.csv` | CSV-Ziel; `-` schreibt CSV auf Standardausgabe |
| `--type`, `-t <wert>` | alle | Format, Kategorie, Medientyp oder Endung einschließen; wiederholbar |
| `--include-type <wert>` | alle | Explizites Alias für den einschließenden Typfilter |
| `--exclude-type <wert>` | keiner | Format, Kategorie, Medientyp oder Endung ausschließen; wiederholbar |
| `--exclude-dir <muster>` | keiner | Verzeichnisname oder relativen Pfad ausschließen; wiederholbar |
| `--include-path <muster>` | alle | Relatives Pfadmuster einschließen; `**` wird unterstützt |
| `--exclude-path <muster>` | keiner | Relatives Pfadmuster ausschließen; `**` wird unterstützt |
| `--exclude-name <muster>` | keiner | Dateinamenmuster ausschließen; wiederholbar |
| `--ignore-file <datei>` | keiner | Zusätzliche gitignore-artige Regeldatei; wiederholbar |
| `--on-error <modus>` | `fail` | Bei Pfadfehlern abbrechen (`fail`) oder fortfahren (`skip`) |
| `--error-output <datei>` | keiner | Separate CSV für übersprungene Fehler; erfordert `--on-error skip` |
| `--min-size <größe>` | keiner | Dateien ab dieser Größe exportieren |
| `--max-size <größe>` | keiner | Dateien bis zu dieser Größe exportieren |
| `--duplicates` | `false` | Nur Dateien aus Duplikatgruppen exportieren |
| `--unique` | `false` | Nur Dateien ohne identische Kopie exportieren |
| `--duplicate-details` | `false` | Zusätzliche Duplikat- und Keeper-Spalten ausgeben |
| `--follow-symlinks` | `false` | Symbolische Links verfolgen |
| `--ignore-hidden` | `false` | Versteckte Einträge und bekannte Betriebssystem-Metadateien ignorieren |
| `--force`, `-f` | `false` | Vorhandene Ziel-CSV ersetzen |

Ohne Pfade und lokale Optionen startet in einem interaktiven Terminal ein
Charm-Wizard für eine primäre und zusätzliche Quellen, Include-/Exclude- und
Größenfilter, Duplikatmodus, Symlink-Verhalten und CSV-Ziel. Im Dateidialog
öffnet `Enter` oder `→` ein Verzeichnis, `Backspace` oder `←` wechselt zum
Elternverzeichnis und die Leertaste wählt die markierte Datei oder das markierte
Verzeichnis aus. In nicht-interaktiven Aufrufen oder wenn nur Optionen
angegeben werden, ist das aktuelle Verzeichnis die Standardquelle. Eine
existierende Ziel-CSV wird bei direkten Aufrufen nicht ohne `--force` verändert.

### `inventory compare <old.csv> <new.csv>`

Vergleicht zwei von `inventory create` erzeugte Snapshots und schreibt eine
zentrale Vergleichs-CSV. Standardmäßig geht sie auf Standardausgabe; mit
`--output` kann sie als Datei gespeichert werden. Eine zentrale Datei hält den
Vergleich atomar und lässt sich über die Spalte `change` oder bereits beim
Aufruf mit `--change` in einzelne Sichten zerlegen.

```bash
goarchive inventory compare old.csv new.csv > changes.csv
goarchive inventory compare old.csv new.csv --output changes.csv
goarchive inventory compare old.csv new.csv --change modified,moved
```

Die Vergleichs-CSV enthält `change`, alte und neue Pfade, gemeinsame oder alte
und neue Prüfsummen, Größen sowie die jeweilige Anzahl checksum-identischer
Kopien. Unterstützte Änderungstypen sind:

| `change` | Bedeutung |
| --- | --- |
| `added` | Pfad und Inhalt existieren nur im neuen Inventar |
| `removed` | Pfad und Inhalt existieren nur im alten Inventar |
| `modified` | Derselbe Pfad besitzt eine andere SHA-256-Prüfsumme |
| `moved` | Fehlender alter und neuer Pfad wurden über dieselbe Prüfsumme gepaart |
| `duplicate_created` | Eine Prüfsumme hat neu mindestens zwei Kopien |
| `duplicate_removed` | Eine frühere Duplikatgruppe hat weniger als zwei Kopien |
| `duplicate_copies_added` | Eine bestehende Duplikatgruppe ist gewachsen |
| `duplicate_copies_removed` | Eine bestehende Duplikatgruppe ist kleiner geworden |

Bei mehreren identischen verschobenen Kopien erfolgt die Zuordnung
deterministisch nach Pfad. Unveränderte Dateien werden nicht ausgegeben. Der
Vergleich liest ausschließlich CSV-Dateien und verändert keine Quelldateien.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--output`, `-o <datei>` | `-` | Zentrale Vergleichs-CSV; `-` schreibt auf Standardausgabe |
| `--change <typ>` | alle | Nur ausgewählte Änderungstypen ausgeben; wiederholbar |
| `--force`, `-f` | `false` | Vorhandene Vergleichs-CSV ersetzen |

## Archive

### `archive create [path]...`

Inventarisiert die Quellen, erstellt ZIP-Parts und veröffentlicht danach ein
`manifest.json`. Das Repository muss zuvor initialisiert worden sein.

Ohne Quellpfade startet im Terminal ein Wizard für Repository, primäre Datei
oder Verzeichnis, weitere Quellen, Archivname und abschließende Bestätigung.
Bei expliziten Pfaden bleibt der direkte Aufruf unverändert.

| Option | Bedeutung |
| --- | --- |
| `--name <text>` | Lesbarer Name des Archivs |

Mehrere Quellen werden im Archiv unter eindeutigen Präfixen abgelegt.
Symlinks werden erfasst, aber nicht verfolgt. Leere Verzeichnisse bleiben im
Manifest erhalten. Für S3 werden erzeugte Objekte zunächst im Working Directory
gespult, damit Größe und SHA-256 vor der Veröffentlichung feststehen.
Packaging, S3-Spooling und Upload desselben ZIP-Parts erscheinen dabei in
einer gemeinsamen `Archive part`-Zeile. Der abgeschlossene Packing-Status
bleibt sichtbar, während Multipart-Prüfsummen vorbereitet oder Bytes
übertragen werden. Single- und Multipart-Uploads aktualisieren den
Uploadfortschritt während des tatsächlichen Lesens durch das AWS SDK. Beim
lokalen Backend bleibt die ebenfalls abgeschlossene Part-Zeile zusammen mit
den übrigen erfolgreichen Phasen im Terminal stehen. Die abschließende
Zusammenfassung nennt Datei-, Verzeichnis- und Symlink-Anzahl, Quell- und
Artifact-Größe, Part-Anzahl und Gesamtdauer.

### `archive list`

Listet die vollständigen Archive des ausgewählten Repositories, absteigend nach
Erstellungszeit. Ein Archiv ohne gültiges Manifest gilt als unvollständig und
wird nicht gelistet.

### `archive verify [archive-id]`

Prüft standardmäßig Manifest, Layout, Artifact-Prüfsummen, ZIP-Struktur, CRC
und die SHA-256-Prüfsummen jeder Datei.

Ohne Archiv-ID kann im Terminal zunächst das Repository und anschließend ein
vollständiges Archiv ausgewählt werden.

| Option | Bedeutung |
| --- | --- |
| `--artifacts-only` | Nur Manifest und gespeicherte ZIP-Parts prüfen |

### `archive delete [archive-id]`

Löscht genau ein Archiv aus dem ausgewählten Repository. Ohne Archiv-ID kann
es im Terminal ausgewählt werden; die anschließende Sicherheitsabfrage ist
standardmäßig mit „Nein“ vorbelegt. `--yes` überspringt diese Rückfrage und ist
in nicht-interaktiven Aufrufen verpflichtend. Das Repository selbst und andere
Archive bleiben erhalten.

## Wiederherstellung

### `restore [archive-id]`

Stellt ein Archiv in ein lokales Zielverzeichnis wieder her. Reguläre Dateien
werden atomar geschrieben; Verzeichnisse und Metadaten werden angewendet,
Symlinks zuletzt erstellt. Unsichere Pfade und Symlink-Komponenten im Ziel
werden abgelehnt.

Ohne Archiv-ID führt ein Wizard durch Repository- und Archivauswahl,
Zielverzeichnis, vollständige Vorprüfung, Überschreibverhalten und eine
abschließende Bestätigung.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--target <pfad>` | `.` | Restore-Ziel |
| `--verify=<bool>` | `true` | Vollständige Vorprüfung aktivieren |
| `--overwrite` | `false` | Vorhandene Dateien und Symlinks ersetzen |

Auch mit `--verify=false` wird jede restaurierte reguläre Datei gegen ihre
Manifest-Prüfsumme geprüft.

## Modernisierung

### `modernize policy list`

Listet alle benannten Policies des Katalogs aus der geladenen Hauptconfig
alphabetisch auf. Die Tabelle markiert `default_policy` mit `*` und zeigt
Basisprofil, effektiven Kompressionslevel, den nach Vererbung aufgelösten
Video-Codec und -Container sowie die Anzahl eigener Regeln und Ausschlüsse.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--policy-file <datei>` | Katalog der Hauptconfig | Statt der Hauptconfig einen eigenständigen, streng validierten Policy-Katalog anzeigen |

Ohne benannte Policies liefert der Befehl eine entsprechende Leermeldung und
Exit-Code `0`.

### `modernize policy show <name>`

Zeigt genau eine benannte Policy zeilenorientiert an. Skalare Werte wie
Kompressionslevel, Videoziel und `strict_pdfa` sind bereits gegen das mit
`extends` gewählte Basisprofil aufgelöst. Eigene Regeln und Ausschlüsse folgen
in stabiler alphabetischer Reihenfolge; `source` nennt die geladene
Konfigurations- oder Policy-Datei.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--policy-file <datei>` | Katalog der Hauptconfig | Policy aus einem eigenständigen Katalog statt aus der Hauptconfig anzeigen |

Ein unbekannter Name führt zu Exit-Code ungleich `0` und nennt die verfügbaren
Policy-Namen.

### `modernize policy validate <policy.yaml>`

Liest einen eigenständigen Policy-Katalog mit verpflichtendem
`schema_version: 1`, prüft YAML-Schema und sämtliche fachlichen Regeln und
gibt bei Erfolg den absoluten Dateipfad, die Schema-Version, Standardpolicy und
Policy-Anzahl aus. Unbekannte Felder, mehrere YAML-Dokumente, ungültige Namen,
fehlende Basisprofile sowie unzulässige Level- oder Video-Kombinationen führen
zu Exit-Code ungleich `0`.

Der Befehl lädt absichtlich keine `.goarchive.yaml`: Dadurch kann eine
Policy-Datei auch dann isoliert geprüft werden, wenn die lokale
Anwendungskonfiguration fehlt oder fehlerhaft ist.

### `modernize scan <path>...`

Analysiert Formate und Video-Codecs, gruppiert begründete Empfehlungen und
prüft, ob die benötigten Backends und Encoder verfügbar sind. Der Befehl ist
read-only. `modernize plan` ist ein Alias.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--profile <name>` | `compatible` oder Policy-`extends` | Eingebautes Basisprofil `compatible`, `archive`, `balanced` oder `compact` |
| `--policy <name>` | `default_policy` oder keine Custom-Policy | Benannte Policy aus dem aktiven Katalog auswählen |
| `--policy-file <datei>` | Katalog der Hauptconfig | Streng validierter Policy-Katalog mit `schema_version: 1`; ersetzt den Config-Katalog |
| `--compression-level <1..9>` | `5` | Stärke für H.264/HEVC/AV1 und bei `compact` für WebP; explizit gesetzt erzwingt der Level eine Video-Neukodierung |
| `--video-codec <codec>` | Profildefault | Videoziel `h264`, `hevc`, `av1` oder `ffv1` |
| `--video-container <format>` | Profildefault | Videocontainer `mp4`, `webm` oder `mkv` |
| `--rule <source=target>` | – | Wiederholbare Regel, etwa `wav=m4a`, `docx=odt` oder `pptx=pdf` |
| `--exclude-format <format>` | – | Erkanntes Format ausnehmen; wiederholbar |
| `--pdfa-icc-profile <pfad>` | automatische Suche | sRGB-Profil für PDF/A |
| `--strict-pdfa` | `false` | Formale PDF/A-2b-Prüfung mit veraPDF verlangen |
| `--follow-symlinks` | `false` | Symlinks bei der Analyse verfolgen |

### `modernize run <path>...`

Erzeugt sämtliche Ausgaben zuerst temporär, validiert sie und veröffentlicht
erst danach. Vorhandene Ziele werden nie überschrieben. Der abschließende
JSON-Provenance-Bericht enthält SHA-256, Größen, Konverterparameter und
Validierungsschritte.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--mode <mode>` | `directory` | `directory`, `suffix` oder `replace` |
| `--target <pfad>` | – | Leeres Ziel; nur im `directory`-Modus und dort erforderlich |
| `--suffix <text>` | `_archive` | Namenszusatz im `suffix`-Modus |
| `--report <pfad>` | modusabhängig | Expliziter Pfad für den Provenance-Bericht |
| `--yes` | `false` | Quellersetzung im `replace`-Modus bestätigen |
| `--profile <name>` | `compatible` oder Policy-`extends` | Eingebautes Basisprofil `compatible`, `archive`, `balanced` oder `compact` |
| `--policy <name>` | `default_policy` oder keine Custom-Policy | Benannte Policy aus dem aktiven Katalog auswählen |
| `--policy-file <datei>` | Katalog der Hauptconfig | Streng validierter Policy-Katalog mit `schema_version: 1`; ersetzt den Config-Katalog |
| `--compression-level <1..9>` | `5` | Stärke für H.264/HEVC/AV1 und bei `compact` für WebP; explizit gesetzt erzwingt der Level eine Video-Neukodierung |
| `--video-codec <codec>` | Profildefault | Videoziel `h264`, `hevc`, `av1` oder `ffv1` |
| `--video-container <format>` | Profildefault | Videocontainer `mp4`, `webm` oder `mkv` |
| `--rule <source=target>` | – | Wiederholbare Regelüberschreibung, etwa `docx=pdf` oder `xlsx=ods` |
| `--exclude-format <format>` | – | Erkanntes Format ausnehmen |
| `--pdfa-icc-profile <pfad>` | automatische Suche | sRGB-Profil für PDF/A |
| `--strict-pdfa` | `false` | Formale PDF/A-2b-Prüfung mit veraPDF verlangen |
| `--follow-symlinks` | `false` | Symlinks beim Scan verfolgen |

Die Policy-Priorität lautet Flags vor `--policy`, `default_policy` und dem mit
`extends` gewählten eingebauten Profil. `--policy-file` ersetzt zunächst den
gesamten Katalog der Hauptconfig. Eine Policy darf ausschließlich registrierte
Converter auswählen; Ausgabemodus und `--yes` bleiben immer Laufparameter.

`directory` spiegelt alle regulären Dateien und modernisiert Kandidaten im
Zielbaum. `suffix` erzeugt nur modernisierte Kopien neben den Quellen.
`replace` ersetzt die Quellen in einer rückrollbaren Commit-Phase und verlangt
`--yes`. Details zu Profilen, Regeln, Abhängigkeiten und Grenzen stehen in der
[Modernisierungsdokumentation](/docs/legacy/modernization).

RTF wird standardmäßig ohne externe Office-Installation nach ODT konvertiert;
`--rule rtf=pdf` und `--rule docx=pdf` verwenden ebenfalls Pure-Go-Converter.
DOC, XLS und PPT erhalten moderne OOXML-Ziele und benötigen dafür LibreOffice.
LibreOffice bleibt außerdem für nicht nativ abgedeckte Writer-, Calc- und
Impress-Ziele nötig, beispielsweise `--rule docx=odt`, `--rule xlsx=ods` oder
`--rule pptx=pdf`. Aktuelle Office-Formate bleiben ohne Regel unverändert.
Alle Office-Ergebnisse haben wegen möglicher semantischer Änderungen die
Sicherheitsstufe `review`.

## Sonstige Kommandos

### `config`

Zeigt geladene Datei, globale Werte, die Anzahl konfigurierter Repositories und
eine Zusammenfassung der Modernize-Config mit Anzahl und Name der
Standardpolicy, Basisprofil, Kompressionslevel sowie Regel- und
Ausschlussanzahl. Das ist besonders
hilfreich, um Flag- und Umgebungsvariablen-Overrides zu prüfen. Eine nur per
`--policy-file` für einen Modernize-Aufruf geladene Policy wird stattdessen von
`modernize scan` als effektive Policy ausgewiesen.

### `version`

Gibt Version und Commit des Builds aus. Die Werte können beim Bauen per
Linker-Flags gesetzt werden:

```bash
go build \
  -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=abc1234" \
  -o bin/goarchive .
```

## Noch nicht ausführbare Funktionen

Modernisierungsziele ohne registrierten Konverter werden vor dem Schreiben
ausdrücklich abgelehnt.
