import { mkdtemp, readFile, readdir, rm } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const scriptDirectory = path.dirname(fileURLToPath(import.meta.url))
const siteDirectory = path.resolve(scriptDirectory, '..')
const repositoryDirectory = path.resolve(siteDirectory, '..', '..')
const docsDirectory = path.resolve(siteDirectory, '..')
const temporaryDirectory = await mkdtemp(path.join(os.tmpdir(), 'goarchive-docs-check-'))
const binary = path.join(temporaryDirectory, 'goarchive')

async function listMarkdownFiles(directory) {
  const entries = await readdir(directory, { withFileTypes: true })
  const files = []
  for (const entry of entries) {
    const absolutePath = path.join(directory, entry.name)
    if (entry.isDirectory() && entry.name !== '.docs-site') files.push(...await listMarkdownFiles(absolutePath))
    else if (entry.isFile() && entry.name.endsWith('.md')) files.push(absolutePath)
  }
  return files
}

function run(args) {
  return spawnSync(binary, args, {
    cwd: repositoryDirectory,
    encoding: 'utf8',
    maxBuffer: 10 * 1024 * 1024,
  })
}

function normalizedDocsPath(file) {
  return path.relative(docsDirectory, file)
    .split(path.sep)
    .map(segment => segment.replace(/^\d+\./, ''))
    .join('/')
}

function tokenize(command) {
  const tokens = []
  let current = ''
  let quote = ''

  for (let index = 0; index < command.length; index++) {
    const character = command[index]
    if (quote) {
      if (character === quote) quote = ''
      else if (character === '\\' && quote === '"' && index + 1 < command.length) current += command[++index]
      else current += character
    }
    else if (character === '"' || character === "'") quote = character
    else if (/\s/.test(character)) {
      if (current) tokens.push(current)
      current = ''
    }
    else current += character
  }

  if (current) tokens.push(current)
  return tokens
}

function shellCommands(markdown) {
  const commands = []
  for (const block of markdown.matchAll(/```(?:bash|sh)\n([\s\S]*?)```/g)) {
    let logicalLine = ''
    for (const sourceLine of block[1].split('\n')) {
      const line = sourceLine.trim()
      if (!logicalLine && (!line || line.startsWith('#'))) continue
      logicalLine += `${logicalLine ? ' ' : ''}${line.replace(/\\$/, '').trim()}`
      if (line.endsWith('\\')) continue
      if (logicalLine) commands.push(logicalLine)
      logicalLine = ''
    }
    if (logicalLine) commands.push(logicalLine)
  }
  return commands
}

function availableCommands(helpOutput) {
  const section = helpOutput.match(/Available Commands:\n([\s\S]*?)(?:\n\n|$)/)?.[1] || ''
  return [...section.matchAll(/^\s{2}([a-z][a-z0-9-]*)\s{2,}/gm)].map(match => match[1])
}

async function collectCommandTree(prefix = [], result = []) {
  const help = run([...prefix, '--help'])
  if (help.status !== 0) throw new Error(`Hilfe fehlgeschlagen: goarchive ${prefix.join(' ')}`)

  for (const command of availableCommands(help.stdout)) {
    const commandPath = [...prefix, command]
    result.push(commandPath)
    await collectCommandTree(commandPath, result)
  }
  return result
}

const errors = []

try {
  const build = spawnSync('go', ['build', '-o', binary, '.'], {
    cwd: repositoryDirectory,
    encoding: 'utf8',
    env: {
      ...process.env,
      GOCACHE: path.join(temporaryDirectory, 'go-cache'),
    },
    maxBuffer: 10 * 1024 * 1024,
  })
  if (build.status !== 0) {
    throw new Error(`GoArchive konnte nicht gebaut werden:\n${build.stderr || build.stdout}`)
  }

  const markdownFiles = await listMarkdownFiles(docsDirectory)
  const documents = await Promise.all(markdownFiles.map(async file => ({ file, source: await readFile(file, 'utf8') })))
  const cliDocuments = documents.filter(({ file }) => normalizedDocsPath(file) === 'reference/cli-reference.md')
  const cliText = cliDocuments.map(({ source }) => source.toLowerCase()).join('\n')
  const commandTree = await collectCommandTree()

  for (const commandPath of commandTree) {
    const command = commandPath.join(' ')
    if (!cliText.includes(command)) errors.push(`Aktueller CLI-Befehl ist nicht in der Referenz erwähnt: ${command}`)
  }

  const documentedPaths = new Map()
  for (const { file, source } of cliDocuments) {
    for (const match of source.matchAll(/^#{2,3} `([^`]+)`$/gm)) {
      if (match[1].includes(' oder ')) continue
      const commandPath = match[1].split(/\s+/).filter(token => !/^[<[].*[>\]]$/.test(token))
      documentedPaths.set(commandPath.join(' '), { commandPath, file })
    }
  }

  for (const { commandPath, file } of documentedPaths.values()) {
    const help = run([...commandPath, '--help'])
    if (help.status !== 0) {
      errors.push(`${path.relative(siteDirectory, file)} dokumentiert unbekannten Befehl: ${commandPath.join(' ')}`)
    }
  }

  let checkedExamples = 0
  for (const { file, source } of documents) {
    for (const command of shellCommands(source)) {
      const tokens = tokenize(command)
      const goRunIndex = tokens.findIndex((token, index) => token === 'go' && tokens[index + 1] === 'run' && tokens[index + 2] === '.')
      const executableIndex = goRunIndex === -1
        ? tokens.findIndex(token => token === 'goarchive' || token === './bin/goarchive')
        : goRunIndex
      if (executableIndex === -1) continue

      const shellOperatorIndex = tokens.findIndex((token, index) => index > executableIndex && ['|', '||', '&&', ';', '>', '>>'].includes(token))
      const argumentsStart = goRunIndex === -1 ? executableIndex + 1 : executableIndex + 3
      const args = tokens
        .slice(argumentsStart, shellOperatorIndex === -1 ? undefined : shellOperatorIndex)
        .filter(token => token !== '<kommando>')
      if (!args.includes('--help') && !args.includes('-h')) args.push('--help')

      const help = run(args)
      checkedExamples++
      if (help.status !== 0) {
        errors.push(`${path.relative(siteDirectory, file)} enthält einen ungültigen Beispielaufruf: ${command}\n  ${String(help.stderr || help.stdout).trim()}`)
      }
    }
  }

  if (errors.length) {
    console.error(`CLI-Dokumentationsprüfung fehlgeschlagen (${errors.length}):`)
    for (const error of errors) console.error(`- ${error}`)
    process.exitCode = 1
  }
  else {
    console.log(`CLI geprüft: ${commandTree.length} aktuelle Befehle, ${documentedPaths.size} Referenzeinträge und ${checkedExamples} Beispielaufrufe.`)
  }
}
finally {
  await rm(temporaryDirectory, { recursive: true, force: true })
}
