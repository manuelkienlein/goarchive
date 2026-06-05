---
title: "Legacy: Hetzner Object Storage einrichten"
description: "Archivierte Fassung der früheren Anleitung zur Einrichtung und Prüfung eines GoArchive-Repositorys in Hetzner Object Storage."
---

Diese Anleitung richtet GoArchive mit einem privaten Bucket in Hetzner Object
Storage ein. Hetzner stellt dafür eine S3-kompatible API bereit; GoArchive
verwendet den AWS SDK Credential Provider und speichert keine Zugangsdaten in
seiner YAML-Konfiguration.

## Voraussetzungen

- ein Hetzner-Cloud-Projekt,
- ein privater Object-Storage-Bucket,
- ein S3 Access Key und Secret Key aus demselben Projekt,
- ein gebautes GoArchive-Binary oder ein lokaler Checkout für `go run .`,
- ausreichend lokaler Speicher im `working_dir` für das größte ZIP-Part.

GoArchive erstellt den Bucket nicht selbst. `repository init` initialisiert
nur das konfigurierte Prefix und schreibt dort `repository.json`.

## 1. Bucket erstellen

In der [Hetzner Console](https://console.hetzner.com/) das gewünschte Projekt
öffnen und unter **Object Storage** einen Bucket erstellen:

1. Standort auswählen.
2. Einen Hetzner-weit eindeutigen Bucket-Namen vergeben.
3. Die Sichtbarkeit **Private** auswählen.

Hetzner dokumentiert die einzelnen Schritte unter
[Creating a Bucket](https://docs.hetzner.com/storage/object-storage/getting-started/creating-a-bucket/).

Der Standort bestimmt Region und Endpoint:

| Standort | Region | Endpoint |
| --- | --- | --- |
| Falkenstein | `fsn1` | `https://fsn1.your-objectstorage.com` |
| Nürnberg | `nbg1` | `https://nbg1.your-objectstorage.com` |
| Helsinki | `hel1` | `https://hel1.your-objectstorage.com` |

Die aktuelle Endpoint-Liste steht in der
[Hetzner Object Storage Overview](https://docs.hetzner.com/storage/object-storage/overview/).

## 2. S3-Zugangsdaten erzeugen

Im selben Hetzner-Projekt unter **Security → S3 Credentials** neue
Zugangsdaten erzeugen. Der Secret Key kann nach dem Schließen des Dialogs nicht
erneut angezeigt werden und muss sofort sicher gespeichert werden. Details
beschreibt Hetzner unter
[Generating S3 keys](https://docs.hetzner.com/storage/object-storage/getting-started/generating-s3-keys/).

Standardmäßig ist ein Schlüsselpaar für alle Buckets desselben Projekts gültig.
Für eine engere Trennung empfiehlt sich ein eigenes Projekt oder eine passende
Bucket Policy. Zugangsdaten gehören weder in `.goarchive.yaml` noch in das
Git-Repository.

### Variante A: AWS-Profil

Mit installierter AWS CLI ein eigenes Profil anlegen:

```bash
aws configure --profile goarchive-hetzner
```

Für einen Bucket in Falkenstein werden dabei Access Key, Secret Key und die
Region `fsn1` eingetragen. Danach das Profil für GoArchive auswählen:

```bash
export AWS_PROFILE=goarchive-hetzner
```

Die Erreichbarkeit lässt sich vor der GoArchive-Einrichtung testen:

```bash
aws \
  --profile goarchive-hetzner \
  --endpoint-url https://fsn1.your-objectstorage.com \
  s3 ls s3://<BUCKET-NAME>
```

### Variante B: Umgebungsvariablen

Ohne AWS CLI können die Zugangsdaten für den aktuellen Prozess oder die
aktuelle Shell bereitgestellt werden:

```bash
export AWS_ACCESS_KEY_ID="<HETZNER-ACCESS-KEY>"
export AWS_SECRET_ACCESS_KEY="<HETZNER-SECRET-KEY>"
```

Für Automatisierung sollten die Werte aus einem Secret Store oder der
geschützten Laufzeitumgebung kommen, nicht aus einem eingecheckten Skript.

Weitere Beispiele für AWS CLI und AWS SDK stellt Hetzner unter
[Using S3 compatible CLI tools](https://docs.hetzner.com/storage/object-storage/getting-started/using-s3-api-tools/)
und [Using libraries](https://docs.hetzner.com/storage/object-storage/getting-started/using-libraries/)
bereit.

## 3. GoArchive-Repository anlegen

Am einfachsten startet man den interaktiven Wizard und wählt dort **Hetzner
Object Storage** sowie den Bucket-Standort aus:

```bash
go run . repository add
```

Der Wizard setzt daraus Region und Basis-Endpoint, lässt optional ein Prefix
wählen und kann das Repository direkt initialisieren. Access Key und Secret
Key werden nicht abgefragt und nicht gespeichert; sie müssen vorher wie in
Abschnitt 2 beschrieben in der AWS Credential Chain verfügbar sein.

Für einen Bucket in Falkenstein kann das Repository vollständig über die CLI
angelegt und initialisiert werden:

```bash
go run . repository add hetzner-archive \
  --backend s3 \
  --bucket <BUCKET-NAME> \
  --prefix goarchive \
  --region fsn1 \
  --endpoint https://fsn1.your-objectstorage.com \
  --default \
  --init
```

Bei einem gebauten Binary wird `go run .` durch `./bin/goarchive` ersetzt.
Region und Endpoint müssen zum Standort des Buckets passen.

Wichtig ist der standortbezogene Basis-Endpoint
`https://fsn1.your-objectstorage.com`. Eine Bucket-Domain wie
`https://<BUCKET-NAME>.fsn1.your-objectstorage.com` darf nicht als
`--endpoint` eingetragen werden; der AWS SDK ergänzt den Bucket bei der
Virtual-Host-Adressierung selbst.

Für Hetzner wird Virtual-Host-Adressierung verwendet. Deshalb darf
`--path-style` nicht gesetzt werden. Die resultierenden Requests verwenden die
Bucket-Domain nach dem Schema
`<BUCKET-NAME>.fsn1.your-objectstorage.com`. Hetzners Hinweise zur Diagnose des
Host-Headers stehen unter
[HTTP 400](https://docs.hetzner.com/storage/object-storage/troubleshooting/http-400/).

Das gewählte Prefix muss bei der Initialisierung leer sein. Andere Objekte
außerhalb von `goarchive/` dürfen im Bucket vorhanden sein. Ein Prefix wird
ohne führenden oder abschließenden Slash konfiguriert.

Die erzeugte Konfiguration entspricht ungefähr:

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

`path_style` wird weggelassen und verwendet damit den Standardwert `false`.

Ist der Eintrag bereits manuell konfiguriert, erfolgt die Initialisierung
separat:

```bash
go run . repository init hetzner-archive
```

## 4. Verbindung und Archiv-Lifecycle testen

Zuerst Identität und Zugriff auf das Repository prüfen:

```bash
go run . repository check hetzner-archive
```

Anschließend ein kleines Testarchiv erstellen:

```bash
go run . --repository hetzner-archive \
  archive create ./testdata --name hetzner-smoke-test
```

Die ausgegebene Archiv-ID wird für die weiteren Prüfungen verwendet:

```bash
go run . --repository hetzner-archive archive list

go run . --repository hetzner-archive \
  archive verify <ARCHIVE-ID> --artifacts-only

go run . --repository hetzner-archive \
  archive verify <ARCHIVE-ID>

go run . --repository hetzner-archive \
  restore <ARCHIVE-ID> --target ./restore-test
```

Nach erfolgreichem Smoke-Test kann das Testarchiv ausdrücklich gelöscht
werden:

```bash
go run . --repository hetzner-archive \
  archive delete <ARCHIVE-ID> --yes
```

## 5. Lokalen Arbeitsbereich dimensionieren

S3-Uploads werden vor der Übertragung im `working_dir` gespult, damit Größe
und SHA-256 feststehen. Für Verify und Restore werden entfernte ZIP-Parts dort
ebenfalls temporär gespeichert. Das Verzeichnis braucht daher mindestens Platz
für das größte erzeugte beziehungsweise heruntergeladene ZIP-Part.

Im interaktiven Terminal fasst GoArchive Packing, Spooling,
Multipart-Vorbereitung und Upload eines ZIP-Parts in einer `Archive part`-Zeile
zusammen. Der Uploadbalken basiert auf den Bytes, die das AWS SDK tatsächlich
aus der vorbereiteten Datei liest.

Für größere Archive kann ein separates Volume verwendet werden:

```yaml
working_dir: /Volumes/FastDisk/goarchive-work
```

`archive.part_size` ist ein Zielwert anhand der unkomprimierten Quelldaten. Die
tatsächliche komprimierte ZIP-Größe kann davon abweichen.

## 6. Unvollständige Multipart-Uploads bereinigen

GoArchive lässt einen abgebrochenen Multipart-Upload zunächst bestehen, damit
bereits checksum-identische Parts beim erneuten Upload desselben Object Keys
wiederverwendet werden können. Alte Uploads sollten später durch eine
Lifecycle-Regel abgebrochen werden, da ihre Parts Speicher belegen. Hetzner
beschreibt das Verfahren unter
[Applying lifecycle policies](https://docs.hetzner.com/storage/object-storage/howto-protect-objects/manage-lifecycle/).

Eine Regel mit zehn Tagen Resume-Fenster und Beschränkung auf das
GoArchive-Prefix:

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

Als `lifecycle.json` gespeichert, wird die Regel mit der AWS CLI angewendet:

```bash
aws \
  --profile goarchive-hetzner \
  --endpoint-url https://fsn1.your-objectstorage.com \
  s3api put-bucket-lifecycle-configuration \
  --bucket <BUCKET-NAME> \
  --lifecycle-configuration file://lifecycle.json
```

Die Regel löscht keine fertiggestellten Archive. Vor dem Ändern einer bereits
vorhandenen Bucket-Lifecycle-Konfiguration sollte diese vollständig gelesen
und gesichert werden, da das Setzen der Konfiguration alle Regeln ersetzt.

## Fehlerdiagnose

`S3 repository destination is not empty`
: Unter dem konfigurierten Prefix liegen bereits Objekte. Ein neues leeres
  Prefix wählen oder die vorhandenen Daten bewusst prüfen und bereinigen.

`AccessDenied` oder HTTP 403
: Prüfen, ob `AWS_PROFILE` beziehungsweise die beiden AWS-Umgebungsvariablen
  im aktuellen Prozess gesetzt sind, die Schlüssel aus demselben
  Hetzner-Projekt stammen und eine Bucket Policy den Zugriff nicht blockiert.

HTTP 400 oder Signaturfehler
: Region und Standort-Endpoint müssen zum Bucket passen. Für den regulären
  Hetzner-Endpoint muss `path_style` deaktiviert bleiben, damit die korrekte
  Bucket-Domain als Host verwendet wird.

Fehler beim Multipart-Upload
: Freien Platz im lokalen `working_dir` kontrollieren. Verbliebene Uploads
  können mit `aws s3api list-multipart-uploads` angezeigt und über die oben
  beschriebene Lifecycle-Regel automatisch bereinigt werden.

`repository object already exists`
: Das Prefix wurde möglicherweise bereits initialisiert. Statt eines erneuten
  `repository init` zunächst `repository check hetzner-archive` ausführen.
