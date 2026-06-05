---
title: "repository: Repositorys verwalten"
description: "repository verwaltet benannte Ziele in der YAML-Konfiguration und deren Lifecycle. repo ist ein Alias."
---
## `repository add [name]`

Fügt einen lokalen oder S3-Eintrag zur tatsächlich geladenen YAML-Datei hinzu.
Fehlt eine Config, wird `.goarchive.yaml` im aktuellen Verzeichnis angelegt.
Das erste Repository wird automatisch Standard. `--init` initialisiert das
Ziel im selben Lauf.

```bash
goarchive repository add local-main --path ./archives --init
goarchive repository add s3-cold \
  --backend s3 \
  --bucket archive-bucket \
  --prefix goarchive \
  --region eu-central-1 \
  --init
```

Ohne Namen öffnet ein TTY einen Wizard mit Presets für lokales Verzeichnis,
Amazon S3, Hetzner Object Storage und eigenen S3-kompatiblen Dienst. Credentials
werden nie abgefragt. Ohne TTY oder mit `--no-input` ist der Name Pflicht.

| Option | Standard | Bedeutung |
| --- | --- | --- |
| `--backend <local\|s3>` | `local` | Storage-Backend |
| `--path <pfad>` | – | Pflichtziel für `local` |
| `--bucket <name>` | – | Pflicht-Bucket für `s3` |
| `--prefix <key>` | leer | S3-Object-Prefix |
| `--region <name>` | leer | S3-Region |
| `--endpoint <url>` | leer | absoluter HTTP(S)-Endpoint eines kompatiblen Diensts |
| `--path-style` | `false` | S3-Path-Style-Adressierung |
| `--description <text>` | leer | erklärende Beschreibung |
| `--format <format>` | `zip` | Archivformat; aktuell `zip` |
| `--compression <methode>` | `deflate` | `deflate`, `store` oder `none` |
| `--compression-level <n>` | `6` | ZIP-Kompressionsstufe |
| `--part-size <größe>` | `1GiB` | Zielgröße pro ZIP-Part |
| `--default` | `false` | Eintrag als Standard setzen |
| `--init` | `false` | Ziel nach Validierung initialisieren |

Die CLI schreibt YAML atomar und erhält vorhandene Kommentare.

## `repository default [name]`

Ohne Namen zeigt der Befehl die effektive Standardauswahl. Mit Namen speichert
er sie in YAML. `repository use` ist ein Alias.

```bash
goarchive repository default
goarchive repository default s3-cold
goarchive repository use local-main
goarchive repository default --unset
```

| Option | Bedeutung |
| --- | --- |
| `--unset` | persistente Standardauswahl entfernen |

## `repository remove <name>`

Entfernt nur den Config-Eintrag. Repository-Daten bleiben unangetastet.

```bash
goarchive repository remove old-local
```

Das Standard-Repository kann erst nach einem Wechsel oder zusammen mit
`--unset-default` entfernt werden.

| Option | Bedeutung |
| --- | --- |
| `--unset-default` | Standardauswahl beim Entfernen desselben Eintrags löschen |

## `repository list`

```bash
goarchive repository list
goarchive repo list
```

Listet alle konfigurierten Namen mit Backend, Ziel und Markierung der
Standardauswahl. Der Befehl prüft nicht automatisch die entfernte Destination;
dafür dient `repository check`.

## `repository show <name>`

```bash
goarchive repository show local-main
```

Zeigt die aufgelöste Konfiguration eines Repositorys einschließlich
Archivparametern. Zugangsdaten erscheinen nicht, da sie nie Bestandteil des
Eintrags sind.

## `repository init [name]`

```bash
goarchive repository init local-main
goarchive repository init
```

Ohne Namen gilt die Standardauswahl. Der Befehl erzeugt die unveränderliche
Repository-Identität in `repository.json`.

Für ein lokales Ziel gilt:

- Es darf fehlen oder muss ein leeres reguläres Verzeichnis sein.
- Eine Symlink-Wurzel wird abgelehnt.
- Ein fremdes nicht leeres Verzeichnis wird nicht übernommen.

Für S3 gilt:

- Der Bucket muss bereits existieren.
- Das Prefix muss leer sein.
- List-, Lese-, Schreib- und Löschoperationen müssen erlaubt sein.

## `repository check [name]`

```bash
goarchive repository check local-main
goarchive --repository s3-cold repository check
```

Validiert Schema, ID, Namen und Object-Layout von `repository.json` gegen die
Konfiguration. Die Ausgabe enthält Objektanzahl und Gesamtgröße. Unsichere
Object Keys, lokale Symlinks innerhalb des Repository-Baums oder verbliebene
Temp-Objekte führen zu einem Fehler.

## `repository delete <name>`

Löscht die initialisierte Destination dauerhaft, lässt aber den Config-Eintrag
stehen.

```bash
goarchive repository delete obsolete --yes
goarchive repository delete nonempty --yes --force
```

| Option | Bedeutung |
| --- | --- |
| `--yes` | verpflichtende Bestätigung der dauerhaften Löschung |
| `--force` | auch Repository mit Archiven oder weiteren Objekten löschen |

Bei S3 werden nur Objekte unter dem Prefix gelöscht, nicht der Bucket. In einem
versionierten Bucket können nicht aktuelle Versionen weiter existieren und
Kosten verursachen.

## `remove` oder `delete`?

| Absicht | Befehl |
| --- | --- |
| Ziel vorübergehend nicht mehr konfigurieren, Daten behalten | `repository remove` |
| Repository-Daten dauerhaft vernichten, Config behalten | `repository delete --yes` |
| Beides | zuerst bewusst `delete`, danach `remove` |
