FROM mcr.microsoft.com/playwright:v1.65.2-noble

WORKDIR /tests

# Lockfile und Abhängigkeiten zuerst, damit dieser Layer gecacht wird.
COPY package.json package-lock.json ./
RUN npm ci

COPY playwright.config.ts ./
COPY tests ./tests

CMD ["npx", "playwright", "test"]
