---
title: "CLI-Referenz"
description: "Vollständige Übersicht des GoArchive-Kommandobaums, der Aufrufform, Argumentnotation und weiterführenden Referenzseiten."
navigation: false
---
```text
goarchive [globale optionen] <kommando> [optionen] [argumente]
```

Die eingebaute Hilfe ist die Referenz für das konkret verwendete Binary:

```bash
goarchive --help
goarchive repository --help
goarchive archive create --help
```

## Kommandobaum

```text
goarchive
├── repository (Alias: repo)
│   ├── add
│   ├── default (Alias: use)
│   ├── remove
│   ├── list
│   ├── show
│   ├── init
│   ├── check
│   └── delete
├── archive
│   ├── create
│   ├── list
│   ├── verify
│   └── delete
├── restore
├── inspect
│   ├── stats
│   └── formats
├── inventory (Alias: inv)
│   ├── create
│   └── compare
├── modernize
│   ├── policy
│   │   ├── list
│   │   ├── show
│   │   └── validate
│   ├── scan (Alias: plan)
│   └── run
├── config
├── version
└── completion
    ├── bash
    ├── zsh
    ├── fish
    └── powershell
```

## Referenzseiten

- [Globale Optionen und Terminalverhalten](/docs/reference/cli/global-options)
- [`repository`](/docs/reference/cli/repository)
- [`archive` und `restore`](/docs/reference/cli/archive-and-restore)
- [`inspect` und `inventory`](/docs/reference/cli/inspect-and-inventory)
- [`modernize`](/docs/reference/cli/modernize)
- [`config`, `version` und `completion`](/docs/reference/cli/other)

## Argumentnotation

- `<wert>` ist verpflichtend.
- `[wert]` ist optional.
- `<path>...` erlaubt einen oder mehrere Werte.
- Wiederholbare String-Listenflags akzeptieren je nach Flag mehrere
  Vorkommen und/oder kommaseparierte Werte.
- Boolesche Flags werden durch ihre Anwesenheit aktiviert. Bei Flags mit
  explizitem booleschem Wert wie `--verify=false` ist die Zuweisung möglich.

## Fehler und Exit-Code

Fehler werden auf Standardfehler geschrieben und liefern einen Exit-Code
ungleich null. Cobra druckt bei Laufzeitfehlern nicht automatisch die gesamte
Usage, damit die eigentliche Diagnose sichtbar bleibt. Ein erfolgreicher
Aufruf endet mit `0`.
