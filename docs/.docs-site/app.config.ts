export default defineAppConfig({
  docus: {
    locale: 'de',
    colorMode: '',
    shortcuts: {
      toggleColorMode: 'd',
    },
  },

  seo: {
    title: 'GoArchive Docs',
    description: 'Ausführliche Dokumentation zu Installation, Archivierung, Restore, Inventaren, S3 und Modernisierung mit GoArchive.',
  },

  header: {
    title: 'GoArchive',
    logo: {
      light: '/logo-default.png',
      dark: '/logo-white.png',
      alt: 'GoArchive Dokumentation',
      class: '!h-14 w-auto -my-4',
      display: 'logo',
    },
  },

  github: false,

  search: {
    fts: true,
  },

  assistant: {
    floatingInput: false,
    explainWithAi: false,
    shortcuts: {
      focusInput: '',
    },
  },

  toc: {
    title: 'Auf dieser Seite',
    bottom: {
      title: 'Schnellzugriff',
      links: [
        {
          icon: 'i-lucide-terminal',
          label: 'CLI-Referenz',
          to: '/docs/reference/cli-reference',
        },
        {
          icon: 'i-lucide-message-circle-question',
          label: 'Fehlerbehebung',
          to: '/docs/help/troubleshooting',
        },
      ],
    },
  },

  ui: {
    colors: {
      primary: 'blue',
      neutral: 'zinc',
    },
  },
})
