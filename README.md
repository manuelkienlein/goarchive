<p align="center">
  <img src="docs/.docs-site/public/logo-readme.png" alt="GoArchive" width="600">
</p>

<p align="center">
  <strong>Long-term archiving you can verify.</strong><br>
  Inspect · Inventory · Modernize · Archive · Verify · Restore
</p>

<p align="center">
  <a href="https://github.com/manuelkienlein/goarchive/actions/workflows/test.yml"><img src="https://img.shields.io/github/actions/workflow/status/manuelkienlein/goarchive/test.yml?branch=main&amp;style=flat-square&amp;label=Tests" alt="Build and test status"></a>
  <img src="https://img.shields.io/badge/Go-1.26.4-00ADD8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.26.4">
  <img src="https://img.shields.io/badge/Platforms-Linux%20%7C%20macOS%20%7C%20Windows-253858?style=flat-square" alt="Linux, macOS, and Windows">
  <img src="https://img.shields.io/badge/Storage-local%20%7C%20S3-8A2BE2?style=flat-square" alt="Local and S3 repositories">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-D22128?style=flat-square" alt="Apache License 2.0"></a>
</p>

<p align="center">
  <a href="#your-first-archive-in-60-seconds">Quickstart</a> ·
  <a href="docs/01.getting-started/01.introduction.md">Documentation</a> ·
  <a href="docs/07.reference/01.cli-reference.md">CLI Reference</a> ·
  <a href="docs/02.archiving/03.concepts-and-safety.md">Security Model</a> ·
  <a href="https://goarchive-cli.com">goarchive-cli.com</a>
</p>

---

GoArchive brings the complete lifecycle of a file archive into a single CLI:
inspect collections, capture them as CSV inventories, modernize legacy formats
in a controlled workflow, store immutable snapshots locally or in S3, verify
them with SHA-256, and restore them safely.

Interactive wizards provide a smooth path for people. Explicit flags,
machine-readable output, and clean `stdout`/`stderr` separation make the same
workflows reliable in automation.

## Why GoArchive?

| | |
| --- | --- |
| **🔐 Provable integrity**<br>SHA-256 for every stored ZIP part and every original file. | **☁️ Local or S3**<br>One workflow for local directories, Amazon S3, and compatible object stores. |
| **🔎 Understand before you archive**<br>Detect formats by content, find duplicates, and compare inventories. | **♻️ Keep formats usable**<br>Modernize images, audio, video, Office documents, and PDF/A through profiles or custom policies. |
| **🧭 Built for people and automation**<br>Guided terminal wizards plus reproducible, non-interactive commands. | **📦 Portable storage model**<br>Independent ZIP parts, a versioned manifest, and documented durable formats. |

## Your first archive in 60 seconds

Building from source requires Go **1.26.4** or newer.

```bash
git clone https://github.com/manuelkienlein/goarchive.git
cd goarchive
go build -o ./bin/goarchive .

mkdir -p ./demo/source
printf 'My first GoArchive\n' > ./demo/source/readme.txt

./bin/goarchive repository add local-main \
  --path ./demo/repository \
  --default \
  --init

./bin/goarchive inspect stats ./demo/source
./bin/goarchive archive create ./demo/source --name first-backup
./bin/goarchive archive list
./bin/goarchive archive verify <ARCHIVE-ID>
./bin/goarchive restore <ARCHIVE-ID> --target ./demo/restore-test
```

`archive create` prints the `<ARCHIVE-ID>`, and `archive list` lets you look it
up again at any time. If you prefer a guided workflow, omit the arguments:

```bash
./bin/goarchive repository add
./bin/goarchive archive create
./bin/goarchive archive verify
./bin/goarchive restore
```

The detailed [local and S3 quickstart](docs/01.getting-started/03.quickstart.md)
explains every step and includes a safe test restore.

## Installation

### Release binaries

Versioned archives for Linux, macOS, and Windows, together with a central
`checksums.txt`, are available from [GitHub Releases](https://github.com/manuelkienlein/goarchive/releases).
After extracting the archive, run:

```bash
./goarchive version
./goarchive --help
```

### Container

The multi-architecture Linux image (`amd64` and `arm64`) runs without root
privileges by default:

```bash
docker run --rm ghcr.io/manuelkienlein/goarchive:latest version

docker run --rm \
  --user "$(id -u):$(id -g)" \
  --volume "$PWD:/data" \
  ghcr.io/manuelkienlein/goarchive:latest inspect stats .
```

### Build from source

```bash
go test ./...
go build -o ./bin/goarchive .
./bin/goarchive version
```

See the [installation guide](docs/01.getting-started/02.installation.md) for
checksum verification, shell completion, container operation, and optional
converters.

## The typical workflow

```mermaid
flowchart LR
    A["Inspect"] --> B["Inventory"]
    B --> C{"Legacy formats?"}
    C -- "yes" --> D["Modernize"]
    C -- "no" --> E["Archive"]
    D --> E
    E --> F["Verify"]
    F --> G["Test restore"]
```

| Task | Example |
| --- | --- |
| Review a collection | `goarchive inspect stats ./photos --checksums` |
| Detect formats by content | `goarchive inspect formats ./documents` |
| Create a CSV inventory | `goarchive inventory create ./data --output inventory.csv` |
| Compare inventories | `goarchive inventory compare old.csv new.csv --output changes.csv` |
| Plan modernization | `goarchive modernize scan ./media --profile compatible` |
| Convert in a controlled workflow | `goarchive modernize run ./media --target ./modernized` |
| Archive a snapshot | `goarchive archive create ./photos ./documents --name 2026-08` |
| Fully verify an archive | `goarchive archive verify <ARCHIVE-ID>` |
| Restore safely | `goarchive restore <ARCHIVE-ID> --target ./restore-test` |

Every command and option is documented in the
[CLI reference](docs/07.reference/01.cli-reference.md).

## Security is not an afterthought

GoArchive treats integrity as part of the archive format:

- `manifest.json` is published only after every artifact has been stored and
  validated successfully.
- ZIP parts have their own SHA-256 checksums; regular files also carry checksums
  of their original content.
- `archive verify` validates the manifest, part checksums, ZIP structure, CRC,
  and every contained file.
- Restore writes files to temporary paths, verifies them, and publishes them
  atomically. Existing targets are never replaced without `--overwrite`.
- Empty directories and symlinks are preserved; symlinks are not followed
  during archiving by default.
- Destructive commands and the `modernize` `replace` mode require explicit
  confirmation.

| Check | What is read? | Guarantee |
| --- | --- | --- |
| `archive verify --artifacts-only` | Manifest and complete ZIP parts | Stored artifacts match their expected size and SHA-256. |
| `archive verify` | All decompressed entries as well | ZIP/CRC plus the size and SHA-256 of every original file match. |
| `restore` | Every entry actually restored | Written files are always verified, even with `--verify=false`. |

Read more in [Concepts and security](docs/02.archiving/03.concepts-and-safety.md).

## Documentation

| Area | Start here |
| --- | --- |
| Getting started | [Introduction](docs/01.getting-started/01.introduction.md) · [Installation](docs/01.getting-started/02.installation.md) · [Quickstart](docs/01.getting-started/03.quickstart.md) |
| Archiving | [Archives](docs/02.archiving/01.archiving.md) · [Repositories and S3](docs/02.archiving/02.repositories.md) · [Security model](docs/02.archiving/03.concepts-and-safety.md) |
| Analysis and inventory | [Analysis and duplicates](docs/03.inventory/01.analysis-and-duplicates.md) · [Inventories](docs/03.inventory/02.inventories.md) |
| Modernization | [Features and profiles](docs/04.modernize/01.function-and-profiles.md) · [Converters](docs/04.modernize/02.converters.md) · [Policies](docs/04.modernize/03.execution-and-policies.md) |
| Operations | [Automation](docs/05.automation/01.automation-and-workflows.md) · [Configuration](docs/06.configuration/01.configuration.md) · [Environment variables](docs/06.configuration/02.environment-variables.md) |
| Reference | [CLI reference](docs/07.reference/01.cli-reference.md) · [Formats and exit codes](docs/07.reference/02.formats-and-exit-codes.md) · [Troubleshooting](docs/09.help/02.troubleshooting.md) |
| Development | [Development environment](docs/08.developers/01.development.md) · [Architecture](docs/08.developers/02.architecture-and-modules.md) · [Process flows](docs/08.developers/03.process-flows.md) |

## Configuration and automation

GoArchive looks for `.goarchive.yaml` in the current directory and in the
operating system's user configuration directory. A complete template is
available in [`.goarchive.example.yaml`](.goarchive.example.yaml). Precedence
is always:

```text
Flags > environment variables > configuration file > defaults
```

Scripts, cron jobs, and CI workflows can use flags such as `--no-input`,
`--no-progress`, `--no-color`, and `--repository`:

```bash
goarchive --no-input --no-progress \
  --repository s3-cold \
  archive create /data --name nightly
```

S3 credentials stay out of the YAML file and are loaded through the AWS
credential chain.

## Development

```bash
go test ./...
go vet ./...
go build -o ./bin/goarchive .
```

Tests run in GitHub Actions on Linux, macOS, and Windows. See the
[development documentation](docs/08.developers/01.development.md) for the
project structure, extension points, and durable schemas.

## License

Copyright 2026 Manuel Kienlein. GoArchive is licensed under the
[Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for attribution information.
Third-party components remain subject to their respective licenses.

## Maintainer

| Name | Role | Contact |
| --- | --- | --- |
| Manuel Kienlein | Founder & Core Maintainer | [manuel.kienlein@ulinky.de](mailto:manuel.kienlein@ulinky.de) |
