const siteUrl = process.env.NUXT_PUBLIC_SITE_URL
  || (process.env.NODE_ENV === 'production' ? 'https://docs.example.com' : 'http://localhost:3000')

export default defineNuxtConfig({
  extends: ['docus'],

  devtools: {
    enabled: false,
  },

  site: {
    name: 'GoArchive Docs',
    url: siteUrl,
  },

  llms: {
    domain: siteUrl,
  },

  icon: {
    clientBundle: {
      icons: ['lucide:terminal'],
    },
  },

  routeRules: {
    '/docs/help': { redirect: '/docs/help/uebersicht' },
  },

  nitro: {
    prerender: {
      crawlLinks: true,
      failOnError: true,
    },
  },
})
