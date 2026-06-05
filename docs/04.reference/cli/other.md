---
title: "config, version und completion"
description: "Referenz für die GoArchive-Befehle config, version und completion einschließlich typischer Aufrufe und Ausgaben."
---
## `config`

```bash
goarchive config
goarchive --config ./config.yaml config
GOARCHIVE_LOG_LEVEL=debug goarchive --working-dir ./work config
```

Zeigt die effektiv geladene Konfiguration, insbesondere:

- Pfad der verwendeten Config-Datei,
- globale Werte,
- Anzahl konfigurierter Repositorys,
- Zusammenfassung der Modernize-Config,
- Standardpolicy, Basisprofil, Kompressionslevel,
- Anzahl Regeln und Ausschlüsse.

Der Befehl hilft, Flag- und Umgebungsvariablen-Overrides zu diagnostizieren.
Eine nur für einen Modernize-Aufruf mit `--policy-file` geladene Policy
erscheint hier nicht; dafür `modernize policy show --policy-file` oder
`modernize scan` verwenden.

## `version`

```bash
goarchive version
```

Gibt Version und Commit des Builds aus. Eigene Werte werden beim Bauen gesetzt:

```bash
go build \
  -ldflags "-X GoArchive/cmd.Version=1.0.0 -X GoArchive/cmd.Commit=abc1234" \
  -o bin/goarchive .
```

## `completion <shell>`

Erzeugt Shell-Completion für `bash`, `zsh`, `fish` oder `powershell`.

```bash
goarchive completion bash --help
goarchive completion zsh --help
goarchive completion fish --help
goarchive completion powershell --help
```

Die Unterkommando-Hilfe enthält die vom verwendeten Cobra-Build empfohlene
dauerhafte Installation. Für eine aktuelle Zsh-Sitzung beispielsweise:

```bash
source <(goarchive completion zsh)
```

## `help`

Jeder Befehl unterstützt `--help`; zusätzlich ist die Cobra-Form möglich:

```bash
goarchive help
goarchive help repository
goarchive help archive create
```
