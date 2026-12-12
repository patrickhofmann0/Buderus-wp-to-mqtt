FROM node:26-trixie-slim

WORKDIR /tests

# Lockfile und Abhängigkeiten zuerst, damit dieser Layer gecacht wird.
# Der Browser wird passend zur @playwright/test-Version aus dem Lockfile installiert,
# daher gibt es keine zweite Versionsangabe, die abweichen könnte.
COPY package.json package-lock.json ./
RUN npm ci \
    && npx playwright install --with-deps --only-shell chromium

COPY playwright.config.ts ./
COPY tests ./tests

CMD ["npx", "playwright", "test"]
