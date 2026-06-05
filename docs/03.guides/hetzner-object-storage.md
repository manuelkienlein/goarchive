---
title: "Hetzner Object Storage einrichten"
description: "Diese Anleitung verbindet GoArchive mit einem privaten Hetzner-Bucket. Hetzner bietet eine S3-kompatible API; GoArchive verwendet dafür die AWS Credential Chain und speichert keine Zugangsdaten in seiner YAML-Konfiguration."
---
## Voraussetzungen

- ein Hetzner-Cloud-Projekt,
- ein privater Object-Storage-Bucket,
- Access Key und Secret Key aus demselben Projekt oder eine passende
  Bucket-Policy,
- ein gebautes GoArchive-Binary,
- ausreichend lokaler Speicher im `working_dir` für das größte ZIP-Part.

GoArchive erstellt den Bucket nicht. `repository init` initialisiert nur ein
leeres Prefix und schreibt dort `repository.json`.

## 1. Bucket und Standort wählen

Öffne in der [Hetzner Console](https://console.hetzner.com/) das gewünschte
Projekt und erstelle unter **Object Storage** einen privaten Bucket. Die
offizielle Schrittfolge steht unter
[Creating a Bucket](https://docs.hetzner.com/storage/object-storage/getting-started/creating-a-bucket/).

Die derzeit dokumentierten Standorte und Basis-Endpoints sind:

| Standort | Region | Endpoint für GoArchive |
| --- | --- | --- |
| Falkenstein | `fsn1` | `https://fsn1.your-objectstorage.com` |
| Nürnberg | `nbg1` | `https://nbg1.your-objectstorage.com` |
| Helsinki | `hel1` | `https://hel1.your-objectstorage.com` |

Vor einer neuen Einrichtung empfiehlt sich ein Abgleich mit der aktuellen
[Hetzner Object Storage Overview](https://docs.hetzner.com/storage/object-storage/overview/).

## 2. S3-Zugangsdaten erzeugen

Erzeuge im selben Projekt unter **Security → S3 Credentials** neue
Zugangsdaten. Der Secret Key kann nach dem Schließen des Dialogs nicht erneut
angezeigt werden und muss sofort sicher gespeichert werden. Siehe
[Generating S3 keys](https://docs.hetzner.com/storage/object-storage/getting-started/generating-s3-keys/).

Ein Key-Paar ist standardmäßig innerhalb seines Projekts gültig. Eine engere
Trennung erfordert separate Projekte oder passende Bucket-Policies.
Zugangsdaten gehören weder in `.goarchive.yaml` noch in Git.

### Variante A: eigenes AWS-Profil

```bash
aws configure --profile goarchive-hetzner
export AWS_PROFILE=goarchive-hetzner
```

Für Falkenstein wird als Region `fsn1` eingetragen. Verbindung vor GoArchive
testen:

```bash
aws \
  --profile goarchive-hetzner \
  --endpoint-url https://fsn1.your-objectstorage.com \
  s3 ls s3://<BUCKET-NAME>
```

### Variante B: Umgebungsvariablen

```bash
export AWS_ACCESS_KEY_ID="<HETZNER-ACCESS-KEY>"
export AWS_SECRET_ACCESS_KEY="<HETZNER-SECRET-KEY>"
```

Für Automation sollten die Werte aus einem Secret Store kommen. Hetzner zeigt
weitere Varianten unter
[Using S3 compatible CLI tools](https://docs.hetzner.com/storage/object-storage/getting-started/using-s3-api-tools/)
und [Using libraries](https://docs.hetzner.com/storage/object-storage/getting-started/using-libraries/).

## 3. Repository anlegen

Der interaktive Wizard besitzt ein Hetzner-Preset und setzt Region und
Basis-Endpoint anhand des Standorts:

```bash
goarchive repository add
```

Er fragt keine Credentials ab. Diese müssen vorher über die AWS Credential
Chain verfügbar sein.

Explizites Beispiel für Falkenstein:

```bash
goarchive repository add hetzner-archive \
  --backend s3 \
  --bucket <BUCKET-NAME> \
  --prefix goarchive \
  --region fsn1 \
  --endpoint https://fsn1.your-objectstorage.com \
  --default \
  --init
```

Region und Endpoint müssen zum Bucket-Standort passen. Wichtig ist der
standortbezogene Basis-Endpoint. Verwende nicht
`https://<BUCKET-NAME>.fsn1.your-objectstorage.com` als `--endpoint`: Das AWS
SDK ergänzt den Bucket bei Virtual-Host-Adressierung selbst.

Für den regulären Hetzner-Endpoint bleibt `--path-style` deaktiviert. Requests
verwenden dann die dokumentierte Form
`<BUCKET-NAME>.fsn1.your-objectstorage.com`. Hinweise zu falschen Host-Headern
stehen unter [HTTP 400](https://docs.hetzner.com/storage/object-storage/troubleshooting/http-400/).

Das Prefix muss für `repository init` leer sein. Andere Objekte außerhalb von
`goarchive/` dürfen im Bucket liegen. Konfiguriere das Prefix ohne führenden
oder abschließenden Slash.

Die YAML-Datei sieht danach ungefähr so aus:

```yaml
working_dir: ./.goarchive-work
default_repository: hetzner-archive

repositories:
  hetzner-archive:
    description: Archiv in Hetzner Object Storage
    backend: s3
    s3:
      bucket: <BUCKET-NAME>
      prefix: goarchive
      region: fsn1
      endpoint: https://fsn1.your-objectstorage.com
    archive:
      format: zip
      compression: deflate
      level: 6
      part_size: 1GiB
```

`path_style` fehlt und hat damit den Standardwert `false`.

Bei bereits manuell angelegtem Config-Eintrag:

```bash
goarchive repository init hetzner-archive
```

## 4. Vollständigen Smoke-Test ausführen

```bash
goarchive repository check hetzner-archive

goarchive --repository hetzner-archive \
  archive create ./testdata --name hetzner-smoke-test

goarchive --repository hetzner-archive archive list
goarchive --repository hetzner-archive \
  archive verify <ARCHIVE-ID> --artifacts-only
goarchive --repository hetzner-archive \
  archive verify <ARCHIVE-ID>
goarchive --repository hetzner-archive \
  restore <ARCHIVE-ID> --target ./restore-test
```

Erst nach erfolgreichem Restore das Testarchiv bei Bedarf entfernen:

```bash
goarchive --repository hetzner-archive \
  archive delete <ARCHIVE-ID> --yes
```

## 5. Lokalen Arbeitsbereich dimensionieren

S3-Uploads werden in `working_dir` gespult, damit Größe und SHA-256 vor der
Veröffentlichung feststehen. Verify und Restore speichern entfernte ZIP-Parts
dort ebenfalls temporär. Das Verzeichnis benötigt mindestens Platz für das
größte erzeugte oder heruntergeladene Part.

```yaml
working_dir: /Volumes/FastDisk/goarchive-work
```

`archive.part_size` ist ein Ziel anhand unkomprimierter Quelldaten. Die reale
komprimierte ZIP-Größe kann abweichen.

Im Terminal fasst GoArchive Packing, Spooling, Multipart-Vorbereitung und
Upload in einer `Archive part`-Zeile zusammen. Der Uploadfortschritt basiert
auf den Bytes, die das AWS SDK tatsächlich aus der vorbereiteten Datei liest.

## 6. Unvollständige Multipart-Uploads bereinigen

Nach einem Abbruch bleiben Multipart-Parts zunächst für Resume erhalten. Eine
Lifecycle-Regel sollte alte Uploads nach einem angemessenen Fenster abbrechen.
Beispiel für zehn Tage und nur das GoArchive-Prefix:

```json
{
  "Rules": [
    {
      "ID": "cleanup-goarchive-multipart",
      "Status": "Enabled",
      "Prefix": "goarchive/",
      "AbortIncompleteMultipartUpload": {
        "DaysAfterInitiation": 10
      }
    }
  ]
}
```

Als `lifecycle.json` gespeichert:

```bash
aws \
  --profile goarchive-hetzner \
  --endpoint-url https://fsn1.your-objectstorage.com \
  s3api put-bucket-lifecycle-configuration \
  --bucket <BUCKET-NAME> \
  --lifecycle-configuration file://lifecycle.json
```

Aktuelle Regeln vorher sichern:

```bash
aws \
  --profile goarchive-hetzner \
  --endpoint-url https://fsn1.your-objectstorage.com \
  s3api get-bucket-lifecycle-configuration \
  --bucket <BUCKET-NAME> \
  --output json > lifecycle-backup.json
```

Das Setzen ersetzt die Bucket-Lifecycle-Konfiguration. Die obige Regel löscht
keine abgeschlossenen Archive. Hetzners aktuelle Anleitung steht unter
[Applying lifecycle policies](https://docs.hetzner.com/storage/object-storage/howto-protect-objects/manage-lifecycle/).

## Typische Fehler

`S3 repository destination is not empty`
: Unter dem Prefix liegen bereits Objekte. Ein neues leeres Prefix wählen oder
  die vorhandenen Daten bewusst untersuchen.

`AccessDenied` oder HTTP 403
: Prüfe Credential-Quelle, Projektzugehörigkeit und Bucket-Policy.

HTTP 400 oder Signaturfehler
: Prüfe Region, Standort-Endpoint und dass `path_style` für den regulären
  Hetzner-Endpoint deaktiviert ist.

Fehler beim Multipart-Upload
: Kontrolliere freien Platz im `working_dir`. Serverreste lassen sich mit
  `aws s3api list-multipart-uploads` anzeigen.

`repository object already exists`
: Das Prefix ist möglicherweise initialisiert. Führe zuerst
  `repository check hetzner-archive` statt eines erneuten `init` aus.
