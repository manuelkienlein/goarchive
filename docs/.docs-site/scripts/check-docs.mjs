import { readFile, readdir } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import GithubSlugger from 'github-slugger'

const scriptDirectory = path.dirname(fileURLToPath(import.meta.url))
const siteDirectory = path.resolve(scriptDirectory, '..')
const landingDirectory = path.join(siteDirectory, 'content')
const docsDirectory = path.resolve(siteDirectory, '..')
const publicDirectory = path.join(siteDirectory, 'public')

async function listFiles(directory, extension, prefix = '', ignoredDirectories = new Set()) {
  const entries = await readdir(directory, { withFileTypes: true })
  const files = []

  for (const entry of entries) {
    const relativePath = path.posix.join(prefix, entry.name)
    if (entry.isDirectory() && !ignoredDirectories.has(entry.name)) {
      files.push(...await listFiles(path.join(directory, entry.name), extension, relativePath, ignoredDirectories))
    }
    else if (entry.isFile() && entry.name.endsWith(extension)) {
      files.push(relativePath)
    }
  }

  return files.sort()
}

function routeForFile(relativePath, prefix = '') {
  const segments = relativePath
    .replace(/\.md$/, '')
    .split('/')
    .map(segment => segment.replace(/^\d+\./, ''))
  if (segments.at(-1) === 'index') segments.pop()
  return `/${[prefix, ...segments].filter(Boolean).join('/')}`.replace(/\/$/, '') || '/'
}

function frontmatterValue(frontmatter, key) {
  const match = frontmatter.match(new RegExp(`^${key}:\\s*(.+)$`, 'm'))
  if (!match) return undefined
  const value = match[1].trim()
  if (value.startsWith('"')) {
    try {
      return JSON.parse(value)
    }
    catch {
      return undefined
    }
  }
  return value.replace(/^['"]|['"]$/g, '')
}

function markdownText(value) {
  return value
    .replace(/\{#[^}]+\}\s*$/, '')
    .replace(/\[([^\]]+)]\([^)]+\)/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/<([^>]+)>/g, '$1')
    .replace(/[*_~]/g, '')
    .trim()
}

function analyzableLines(body) {
  const result = []
  let inFence = false

  for (const [index, line] of body.split('\n').entries()) {
    if (/^\s*```/.test(line)) {
      inFence = !inFence
      continue
    }
    if (!inFence) result.push({ line, number: index + 1 })
  }

  return result
}

const ignoredDocsDirectories = new Set(['.docs-site'])
const landingMarkdownPaths = await listFiles(landingDirectory, '.md')
const docsMarkdownPaths = await listFiles(docsDirectory, '.md', '', ignoredDocsDirectories)
const navigationPaths = (await listFiles(docsDirectory, '.yml', '', ignoredDocsDirectories))
  .filter(relativePath => path.posix.basename(relativePath) === '.navigation.yml')

const markdownFiles = [
  ...landingMarkdownPaths.map(relativePath => ({
    relativePath,
    baseDirectory: landingDirectory,
    displayPath: `content/${relativePath}`,
    routePrefix: '',
    isLandingPage: true,
  })),
  ...docsMarkdownPaths.map(relativePath => ({
    relativePath,
    baseDirectory: docsDirectory,
    displayPath: `docs/${relativePath}`,
    routePrefix: 'docs',
    isLandingPage: false,
  })),
]
const pages = new Map()
const errors = []

for (const relativePath of navigationPaths) {
  const source = await readFile(path.join(docsDirectory, relativePath), 'utf8')
  if (!/^title:\s*.+$/m.test(source)) errors.push(`docs/${relativePath}: Navigationstitel fehlt`)
  if (!/^icon:\s*i-lucide-.+$/m.test(source)) errors.push(`docs/${relativePath}: Lucide-Icon fehlt`)
}

for (const { relativePath, baseDirectory, displayPath, routePrefix, isLandingPage } of markdownFiles) {
  const route = routeForFile(relativePath, routePrefix)
  const source = await readFile(path.join(baseDirectory, relativePath), 'utf8')
  const frontmatterMatch = source.match(/^---\n([\s\S]*?)\n---\n?/)

  if (!frontmatterMatch) {
    errors.push(`${displayPath}: Frontmatter fehlt`)
    continue
  }

  const frontmatter = frontmatterMatch[1]
  const body = source.slice(frontmatterMatch[0].length)
  const title = isLandingPage
    ? frontmatter.match(/^\s{2}title:\s*(.+)$/m)?.[1]
    : frontmatterValue(frontmatter, 'title')
  const description = isLandingPage
    ? frontmatter.match(/^\s{2}description:\s*(.+)$/m)?.[1]
    : frontmatterValue(frontmatter, 'description')

  if (!title?.trim()) errors.push(`${displayPath}: title fehlt`)
  if (!description?.trim()) errors.push(`${displayPath}: description fehlt`)
  if (description && description.length < 50) errors.push(`${displayPath}: description ist zu kurz`)

  const slugger = new GithubSlugger()
  const anchors = new Set()
  const lines = analyzableLines(body)

  for (const { line, number } of lines) {
    if (/^#\s+/.test(line)) {
      errors.push(`${displayPath}:${number}: H1 im Seiteninhalt erzeugt einen doppelten Docus-Titel`)
    }

    const heading = line.match(/^#{2,6}\s+(.+)$/)
    if (heading) anchors.add(slugger.slug(markdownText(heading[1])))
  }

  if (pages.has(route)) {
    errors.push(`${displayPath}: Route ist nach Entfernen der Nummerierungspräfixe doppelt: ${route}`)
    continue
  }

  pages.set(route, {
    relativePath: displayPath,
    source,
    lines,
    anchors,
  })
}

const internalLinks = []
for (const [sourceRoute, page] of pages) {
  for (const { line, number } of page.lines) {
    const markdownLinks = line.matchAll(/(?<!!)\[[^\]]+]\(([^)]+)\)/g)
    for (const match of markdownLinks) internalLinks.push({ sourceRoute, source: page.relativePath, number, href: match[1] })

    const componentLink = line.match(/^\s*to:\s*([^\s]+)\s*$/)
    if (componentLink) internalLinks.push({ sourceRoute, source: page.relativePath, number, href: componentLink[1] })
  }
}

for (const { sourceRoute, source, number, href } of internalLinks) {
  if (/^(?:https?:|mailto:|tel:)/i.test(href)) continue

  const [rawTarget, rawHash = ''] = href.split('#', 2)
  const targetRoute = rawTarget || sourceRoute

  if (targetRoute.startsWith('/examples/')) {
    const publicPath = path.join(publicDirectory, targetRoute)
    try {
      await readFile(publicPath)
    }
    catch {
      errors.push(`${source}:${number}: Beispiel fehlt: ${targetRoute}`)
    }
    continue
  }

  if (!targetRoute.startsWith('/')) {
    errors.push(`${source}:${number}: relativer Link ist nicht Docus-stabil: ${href}`)
    continue
  }

  const target = pages.get(targetRoute.replace(/\/$/, '') || '/')
  if (!target) {
    errors.push(`${source}:${number}: Zielroute fehlt: ${targetRoute}`)
    continue
  }

  const hash = decodeURIComponent(rawHash)
  if (hash && !target.anchors.has(hash)) {
    errors.push(`${source}:${number}: Anker fehlt: ${targetRoute}#${hash}`)
  }
}

const cliIndex = pages.get('/docs/reference/cli')
if (!cliIndex) {
  errors.push('Route /docs/reference/cli fehlt')
}
else if (!/^navigation:\s*false$/m.test(cliIndex.source)) {
  errors.push(`${cliIndex.relativePath}: navigation: false fehlt; die CLI-Referenz erscheint sonst doppelt`)
}

if (errors.length) {
  console.error(`Dokumentationsprüfung fehlgeschlagen (${errors.length}):`)
  for (const error of errors) console.error(`- ${error}`)
  process.exit(1)
}

console.log(`Dokumentation geprüft: ${markdownFiles.length} Seiten, ${internalLinks.length} interne Links und alle Anker sind gültig.`)
