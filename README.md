# GoArchive

Grundgerüst für eine Go-CLI mit [Cobra](https://github.com/spf13/cobra) und
[Viper](https://github.com/spf13/viper).

## Starten

```bash
go run . --help
go run . version
go run . config
```

Eine Beispielkonfiguration liegt in `.goarchive.yaml.example`. Die Anwendung
sucht automatisch nach `.goarchive.yaml` im aktuellen Verzeichnis und unter
`$XDG_CONFIG_HOME/goarchive`. Alternativ kann eine Datei explizit angegeben
werden:

```bash
go run . config --config ./config.yaml
```

Alle Werte können auch per Umgebungsvariable oder Flag überschrieben werden:

```bash
GOARCHIVE_LOG_LEVEL=debug go run . config --output-dir ./backup
```

Die Priorität ist: Flags, Umgebungsvariablen, Konfigurationsdatei, Standardwerte.

## Bauen und testen

```bash
go test ./...
mkdir -p bin
go build -o bin/goarchive .
```

Versionsinformationen lassen sich beim Build setzen:

```bash
mkdir -p bin
go build -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=$(git rev-parse --short HEAD)" -o bin/goarchive .
```
