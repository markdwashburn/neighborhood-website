# Accessibility test image: Node, Playwright's headless Chromium and axe-core.
# Built in the setup step (needs the internet); the test itself runs offline.
# shortcut: Chromium's system libraries come from Debian's current packages (not
# pinned); pin them if a test run ever changes without a change here.
FROM node:26-trixie-slim@sha256:d1bc497dd8ceb2b022365a924f667bca16d1cfe64079911ede70f426a8346818
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright \
    NPM_CONFIG_UPDATE_NOTIFIER=false
WORKDIR /a11y
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund \
 && npx playwright install --with-deps --only-shell chromium \
 && rm -rf /var/lib/apt/lists/* /root/.npm
COPY check.mjs ./
# The image's unprivileged node user, by number so any host can resolve it.
USER 1000
CMD ["node", "check.mjs"]
