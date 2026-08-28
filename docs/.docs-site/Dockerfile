# syntax=docker/dockerfile:1.7

ARG NODE_VERSION=24.11.0

FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-alpine AS build

ARG SITE_URL=http://localhost:8080
ENV NODE_ENV=production
ENV NUXT_PUBLIC_SITE_URL=${SITE_URL}

WORKDIR /workspace/docs/.docs-site

COPY docs/.docs-site/package.json docs/.docs-site/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm \
    npm ci

WORKDIR /workspace
COPY docs ./docs

WORKDIR /workspace/docs/.docs-site
RUN npm run generate

FROM nginxinc/nginx-unprivileged:1.29-alpine AS runtime

COPY --chown=101:101 docs/.docs-site/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build --chown=101:101 /workspace/docs/.docs-site/.output/public /usr/share/nginx/html

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
